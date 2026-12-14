// Package jiratest is a fake Jira Cloud for tests. It copies the behaviour that
// matters to the client: the two ways in (gateway and site), token scopes, paging
// and the shape of error messages.
package jiratest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const Gateway = "api.atlassian.com"

// AllScopes is what a token needs for everything the fake answers.
var AllScopes = []string{"read:jira-work", "read:jira-user"}

// Token is a credential the fake accepts.
type Token struct {
	Email  string
	Secret string
	// Scopes is nil for a token made without scopes, which only works on the site's own address.
	Scopes []string
}

type User struct {
	ID    string
	Name  string
	Email string
}

type Site struct {
	Host     string
	CloudID  string
	Tokens   []Token
	Me       User
	Users    []User
	Projects []string
	// Issues are raw "fields" objects by key.
	Issues   map[string]string
	Names    map[string]string
	Schema   map[string]string
	Comments map[string][]string
	// Results are the keys a search returns, whatever the JQL.
	Results []string
	// PageSize caps every page, as Jira may return fewer than asked for.
	PageSize int
	// SyntaxError makes searches fail with a 400 and this message.
	SyntaxError string
	// QueryErrors are what's wrong with the next searches apart from syntax, such as a
	// status that doesn't exist. As on the real Jira, a search then finds nothing and
	// says nothing; only jql/parse reports them.
	QueryErrors []string
}

// Request is one request the fake received.
type Request struct {
	Method, Host, Path string
	Query              map[string][]string
}

// Server answers for any number of sites. Use it as an http.RoundTripper.
type Server struct {
	t     testing.TB
	mu    sync.Mutex
	sites []*Site
	// Busy makes the next n authenticated requests fail with 429.
	Busy     int
	Requests []Request
}

func New(t testing.TB, sites ...*Site) *Server {
	return &Server{t: t, sites: sites}
}

// Count says how many requests had a path containing part.
func (s *Server) Count(part string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, r := range s.Requests {
		if strings.Contains(r.Path, part) {
			n++
		}
	}
	return n
}

// Last returns the latest request whose path contains part.
func (s *Server) Last(part string) Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range slices.Backward(s.Requests) {
		if strings.Contains(r.Path, part) {
			return r
		}
	}
	s.t.Fatalf("no request for %q", part)
	return Request{}
}

func (s *Server) RoundTrip(req *http.Request) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if req.URL.Scheme != "https" {
		s.t.Errorf("request over %s: %s", req.URL.Scheme, req.URL)
	}
	s.Requests = append(s.Requests, Request{req.Method, req.URL.Host, req.URL.Path, req.URL.Query()})
	status, body := s.answer(req)
	h := http.Header{"Content-Type": {"application/json"}}
	if status == http.StatusTooManyRequests {
		h.Set("Retry-After", "0")
	}
	return &http.Response{
		StatusCode: status, Status: fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header: h, Body: io.NopCloser(bytes.NewReader(body)), Request: req,
	}, nil
}

func (s *Server) answer(req *http.Request) (int, []byte) {
	path := req.URL.Path
	if req.URL.Host == Gateway {
		for _, site := range s.sites {
			if rest, ok := strings.CutPrefix(path, "/ex/jira/"+site.CloudID); ok {
				return s.api(site, req, rest, true)
			}
		}
		return http.StatusNotFound, []byte(`{"code":404,"message":"Not Found"}`)
	}
	for _, site := range s.sites {
		if req.URL.Host != site.Host {
			continue
		}
		if path == "/_edge/tenant_info" {
			if req.Header.Get("Authorization") != "" {
				s.t.Error("credentials sent to tenant_info, which is public")
			}
			return http.StatusOK, encode(map[string]string{"cloudId": site.CloudID})
		}
		return s.api(site, req, path, false)
	}
	return http.StatusNotFound, []byte(`<html>Site unavailable</html>`)
}

func (s *Server) api(site *Site, req *http.Request, path string, gateway bool) (int, []byte) {
	email, secret, _ := req.BasicAuth()
	i := slices.IndexFunc(site.Tokens, func(t Token) bool {
		return t.Email == email && t.Secret == secret && (t.Scopes != nil) == gateway
	})
	if i < 0 {
		return http.StatusUnauthorized, []byte(`{"code":401,"message":"Unauthorized"}`)
	}
	if s.Busy > 0 {
		s.Busy--
		return http.StatusTooManyRequests, []byte(`{"message":"Rate limited"}`)
	}
	need := "read:jira-work"
	if strings.HasSuffix(path, "/myself") || strings.Contains(path, "/user/") {
		need = "read:jira-user"
	}
	if gateway && !slices.Contains(site.Tokens[i].Scopes, need) {
		return http.StatusUnauthorized, []byte(`{"code":401,"message":"Unauthorized; scope does not match"}`)
	}
	rest, ok := strings.CutPrefix(path, "/rest/api/3/")
	if ok && rest == "jql/parse" && req.Method == http.MethodPost && req.URL.Query().Get("validation") == "strict" {
		var in struct{ Queries []string }
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil || len(in.Queries) != 1 || req.Header.Get("Content-Type") != "application/json" {
			s.t.Errorf("bad request to jql/parse: %v %v", in, err)
		}
		return http.StatusOK, encode(map[string]any{"queries": []any{map[string]any{"query": in.Queries[0], "errors": site.QueryErrors}}})
	}
	if !ok || req.Method != http.MethodGet {
		s.t.Errorf("unexpected request: %s %s", req.Method, req.URL)
		return http.StatusNotFound, nil
	}
	q := req.URL.Query()
	switch {
	case rest == "myself":
		return http.StatusOK, encode(user(site.Me))
	case rest == "project/search":
		start, end := site.page(q.Get("startAt"), q.Get("maxResults"), len(site.Projects))
		var values []map[string]string
		for _, p := range site.Projects[start:end] {
			values = append(values, map[string]string{"key": p, "name": p + " project"})
		}
		return http.StatusOK, encode(map[string]any{"values": values, "isLast": end == len(site.Projects), "total": len(site.Projects)})
	case rest == "user/search":
		found := []map[string]any{}
		for _, u := range site.Users {
			text := strings.ToLower(u.Name + " " + u.Email)
			if strings.Contains(text, strings.ToLower(q.Get("query"))) {
				found = append(found, user(u))
			}
		}
		return http.StatusOK, encode(found)
	case rest == "search/jql":
		if site.SyntaxError != "" {
			return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{site.SyntaxError}, "errors": map[string]string{}})
		}
		if len(site.QueryErrors) > 0 {
			return http.StatusOK, encode(map[string]any{"issues": []any{}, "isLast": true})
		}
		start, end := site.page(q.Get("nextPageToken"), q.Get("maxResults"), len(site.Results))
		issues := []any{}
		for _, key := range site.Results[start:end] {
			issues = append(issues, site.issue(s.t, key))
		}
		out := map[string]any{"issues": issues, "isLast": end == len(site.Results)}
		if end < len(site.Results) {
			out["nextPageToken"] = strconv.Itoa(end)
		}
		return http.StatusOK, encode(out)
	case strings.HasPrefix(rest, "issue/"):
		key, sub, _ := strings.Cut(strings.TrimPrefix(rest, "issue/"), "/")
		if _, ok := site.Issues[key]; !ok {
			return http.StatusNotFound, encode(map[string]any{
				"errorMessages": []string{"Issue does not exist or you do not have permission to see it."}, "errors": map[string]string{}})
		}
		switch sub {
		case "":
			out := site.issue(s.t, key)
			if strings.Contains(q.Get("expand"), "names") {
				out["names"] = site.Names
			}
			if strings.Contains(q.Get("expand"), "schema") {
				schema := map[string]any{}
				for id, custom := range site.Schema {
					schema[id] = map[string]string{"custom": custom}
				}
				out["schema"] = schema
			}
			return http.StatusOK, encode(out)
		case "comment":
			all := slices.Clone(site.Comments[key])
			if q.Get("orderBy") == "-created" {
				slices.Reverse(all)
			}
			start, end := site.page(q.Get("startAt"), q.Get("maxResults"), len(all))
			comments := []json.RawMessage{}
			for _, c := range all[start:end] {
				comments = append(comments, raw(s.t, c))
			}
			return http.StatusOK, encode(map[string]any{"comments": comments, "startAt": start, "total": len(all)})
		}
	}
	s.t.Errorf("unexpected request: %s %s", req.Method, req.URL)
	return http.StatusNotFound, nil
}

func (site *Site) issue(t testing.TB, key string) map[string]any {
	return map[string]any{"id": "1", "key": key, "fields": raw(t, site.Issues[key])}
}

func (site *Site) page(start, size string, total int) (int, int) {
	from, _ := strconv.Atoi(start)
	n, err := strconv.Atoi(size)
	if err != nil {
		n = 50
	}
	if site.PageSize > 0 {
		n = min(n, site.PageSize)
	}
	from = min(from, total)
	return from, min(from+n, total)
}

func user(u User) map[string]any {
	return map[string]any{"accountId": u.ID, "displayName": u.Name, "emailAddress": u.Email, "active": true, "accountType": "atlassian"}
}

func raw(t testing.TB, s string) json.RawMessage {
	if !json.Valid([]byte(s)) {
		t.Fatalf("fixture isn't JSON: %s", s)
	}
	return json.RawMessage(s)
}

func encode(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
