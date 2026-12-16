// Package jiratest is a fake Jira Cloud for tests. It copies the behaviour that
// matters to the client: the two ways in (gateway and site), token scopes, paging
// and the shape of error messages.
package jiratest

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const Gateway = "api.atlassian.com"

// AllScopes is what a token needs for everything the fake answers.
var AllScopes = []string{"read:jira-work", "read:jira-user", "write:jira-work",
	"read:board-scope:jira-software", "read:project:jira", "read:issue-details:jira", "read:sprint:jira-software",
	"write:sprint:jira-software", "write:board-scope:jira-software", "manage:jira-project", "manage:jira-configuration"}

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
	// Unassignable are the IDs of people who can't be given issues.
	Unassignable []string
	// Issues are raw "fields" objects by key.
	Issues   map[string]string
	Names    map[string]string
	Schema   map[string]string
	Comments map[string][]string
	// Results are the keys a search returns, whatever the JQL, unless Find is set.
	Results []string
	// Find answers a search: the keys found, or what's wrong with the JQL, which Jira
	// only reports through jql/parse.
	Find func(jql string) (keys []string, wrong string)
	// PageSize caps every page, as Jira may return fewer than asked for.
	PageSize int
	// SyntaxError makes searches fail with a 400 and this message.
	SyntaxError string
	// QueryErrors are what's wrong with the next searches apart from syntax, such as a
	// status that doesn't exist. As on the real Jira, a search then finds nothing and
	// says nothing; only jql/parse reports them.
	QueryErrors []string
	Types       []Type
	// EditFields are the fields that can be changed on every issue.
	EditFields  map[string]string
	Transitions []Transition
	// WriteError makes every change fail with a 400 and this body.
	WriteError string
	// BeforeWrite runs just before a change is made.
	BeforeWrite func()
	Boards      []Board
	Sprints     []Sprint
	// Moved are the issues put in each sprint, by ID; 0 is the backlog.
	Moved map[int][]string
	// Files are the attachments' contents, by ID. Their names and sizes are in the
	// issues' fields.
	Files map[string]string
	// UploadLimit is the largest attachment the site takes: 1 MiB unless set, and
	// none when it's negative.
	UploadLimit int64
	// Created are the keys of new issues, which count up from 10.
	Created []string
	// CantDelete refuses to delete issues, as a project can.
	CantDelete bool
	// ProjectInfo is what's known of a project beyond its key, as Jira describes it.
	ProjectInfo map[string]string
	Versions    []Version
	Components  []Component
	// NotProjectAdmin refuses to delete versions and components, as Jira does without
	// the Administer projects permission: with a 400.
	NotProjectAdmin bool
	// Trash holds the keys of deleted projects, which can be restored.
	Trash []string
	// Fields are the custom fields.
	Fields    []Field
	Statuses  []Status
	Workflows []Workflow
	// WorkflowProblems are what Jira's own checks find in any workflow change, as
	// "ERROR: message" or "WARNING: message".
	WorkflowProblems []string
	// Saved are the workflow changes made.
	Saved         []map[string]any
	Screens       []Screen
	ScreenSchemes []ScreenScheme
	Schemes       []Scheme
	seq           int
}

type Board struct {
	ID         int
	Name, Type string
	Project    string
}

// Sprint is one sprint. Its dates are as Jira writes them, or "" for none.
type Sprint struct {
	ID, Board             int
	Name, State, Goal     string
	Start, End, Completed string
}

// Type is an issue type, with the fields an issue of it can have. Fields are in the
// form Jira describes them, by ID.
type Type struct {
	ID, Name string
	// Project is the key of the team-managed project the type belongs to, or "".
	Project string
	Subtask bool
	// Level is 1 for an epic, 0 for most types, and -1 for a sub-task, which Subtask
	// sets too.
	Level  int
	Fields map[string]string
}

// Transition is one way out of an issue's status.
type Transition struct {
	ID, Name, To string
	// Category is the new status's: new, indeterminate or done.
	Category string
	Fields   map[string]string
}

// Request is one request the fake received.
type Request struct {
	Method, Host, Path string
	Query              map[string][]string
	Body               map[string]any
}

// Server answers for any number of sites. Use it as an http.RoundTripper.
type Server struct {
	t     testing.TB
	mu    sync.Mutex
	sites []*Site
	// Busy makes the next n authenticated requests fail with 429, Down with 503, and
	// Broken with 500.
	Busy, Down, Broken int
	Requests           []Request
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
	r := Request{Method: req.Method, Host: req.URL.Host, Path: req.URL.Path, Query: req.URL.Query()}
	if req.Body != nil {
		b, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		if req.ContentLength >= 0 && int64(len(b)) != req.ContentLength {
			s.t.Errorf("%s %s: said %d bytes, sent %d", req.Method, req.URL.Path, req.ContentLength, len(b))
		}
		if strings.HasPrefix(req.Header.Get("Content-Type"), "multipart/form-data") {
			r.Body = s.upload(req, b)
		} else if len(b) > 0 {
			var v any
			if err := json.Unmarshal(b, &v); err != nil || req.Header.Get("Content-Type") != "application/json" {
				s.t.Errorf("%s %s: bad body %q", req.Method, req.URL.Path, b)
			}
			if r.Body, _ = v.(map[string]any); r.Body == nil { // a body that's a lone value, as some endpoints take
				r.Body = map[string]any{"value": v}
			}
		}
	}
	s.Requests = append(s.Requests, r)
	status, body := s.answer(req, r.Body)
	h := http.Header{"Content-Type": {"application/json"}}
	if status == http.StatusSeeOther { // a task was started: the client is sent to it
		var task struct{ ID string }
		_ = json.Unmarshal(body, &task)
		u := *req.URL
		u.Path, u.RawQuery = u.Path[:strings.Index(u.Path, "/rest/api/3/")]+"/rest/api/3/task/"+task.ID, ""
		h.Set("Location", u.String())
	}
	if status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable {
		h.Set("Retry-After", "0")
	}
	return &http.Response{
		StatusCode: status, Status: fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header: h, Body: io.NopCloser(bytes.NewReader(body)), Request: req,
	}, nil
}

func (s *Server) answer(req *http.Request, body map[string]any) (int, []byte) {
	path := req.URL.Path
	if req.URL.Host == Gateway {
		for _, site := range s.sites {
			if rest, ok := strings.CutPrefix(path, "/ex/jira/"+site.CloudID); ok {
				return s.api(site, req, body, rest, true)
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
		return s.api(site, req, body, path, false)
	}
	return http.StatusNotFound, []byte(`<html>Site unavailable</html>`)
}

func (s *Server) api(site *Site, req *http.Request, body map[string]any, path string, gateway bool) (int, []byte) {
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
	if s.Down > 0 {
		s.Down--
		return http.StatusServiceUnavailable, nil
	}
	if s.Broken > 0 {
		s.Broken--
		return http.StatusInternalServerError, []byte(`{"errorMessages":["Internal server error"]}`)
	}
	if rest, ok := strings.CutPrefix(path, "/rest/agile/1.0/"); ok {
		scopes, ok := agileScopes(req.Method, rest)
		if !ok {
			s.t.Errorf("unexpected request: %s %s", req.Method, req.URL)
			return http.StatusNotFound, nil
		}
		for _, need := range scopes {
			if gateway && !slices.Contains(site.Tokens[i].Scopes, need) {
				return http.StatusUnauthorized, []byte(`{"code":401,"message":"Unauthorized; scope does not match"}`)
			}
		}
		if req.Method != http.MethodGet {
			return s.agileWrite(site, rest, body)
		}
		return s.agile(site, rest, req.URL.Query())
	}
	need := "read:jira-work"
	isParse := strings.HasSuffix(path, "/jql/parse")
	if strings.HasSuffix(path, "/myself") || strings.Contains(path, "/user/") {
		need = "read:jira-user"
	} else if req.Method != http.MethodGet && !isParse {
		need = "write:jira-work"
		switch {
		case strings.HasPrefix(path, "/rest/api/3/version"), strings.HasPrefix(path, "/rest/api/3/component"), strings.HasPrefix(path, "/rest/api/3/screens"),
			strings.HasPrefix(path, "/rest/api/3/project/") && req.Method == http.MethodPut:
			need = "manage:jira-project"
		case strings.HasPrefix(path, "/rest/api/3/project"), strings.HasPrefix(path, "/rest/api/3/field"), strings.HasPrefix(path, "/rest/api/3/workflows"),
			adminScheme(path):
			need = "manage:jira-configuration"
		}
	} else if adminScheme(path) {
		need = "manage:jira-configuration" // even to read
	} else if strings.HasPrefix(path, "/rest/api/3/screens") || strings.HasPrefix(path, "/rest/api/3/screenscheme") {
		need = "manage:jira-project" // even to read
	} else if strings.HasPrefix(path, "/rest/api/3/workflow") || strings.HasPrefix(path, "/rest/api/3/statuses") ||
		strings.HasPrefix(path, "/rest/api/3/field/") && strings.Contains(path, "/context") {
		need = "manage:jira-configuration" // even to read
	}
	if gateway && !slices.Contains(site.Tokens[i].Scopes, need) {
		return http.StatusUnauthorized, []byte(`{"code":401,"message":"Unauthorized; scope does not match"}`)
	}
	rest, ok := strings.CutPrefix(path, "/rest/api/3/")
	if ok && isParse && req.Method == http.MethodPost && req.URL.Query().Get("validation") == "strict" {
		queries, _ := body["queries"].([]any)
		if len(queries) != 1 {
			s.t.Errorf("bad request to jql/parse: %v", body)
		}
		errs := site.QueryErrors
		if site.Find != nil {
			if _, wrong := site.Find(fmt.Sprint(queries[0])); wrong != "" {
				errs = []string{wrong}
			}
		}
		return http.StatusOK, encode(map[string]any{"queries": []any{map[string]any{"query": queries[0], "errors": errs}}})
	}
	if ok && req.Method != http.MethodGet {
		if f := site.BeforeWrite; f != nil {
			site.BeforeWrite = nil
			f()
		}
		return s.write(site, req.Method, rest, req.URL.Query(), body)
	}
	if !ok || req.Method != http.MethodGet {
		s.t.Errorf("unexpected request: %s %s", req.Method, req.URL)
		return http.StatusNotFound, nil
	}
	q := req.URL.Query()
	switch {
	case rest == "myself":
		return http.StatusOK, encode(user(site.Me))
	case rest == "status", rest == "workflows/search", rest == "statuses/search", strings.HasPrefix(rest, "workflow/"):
		return s.workflowRead(site, rest, q)
	case rest == "screenscheme" && len(site.Schemes) > 0, strings.HasPrefix(rest, "task/"),
		schemePaths[strings.Split(rest, "/")[0]] != "" && rest != "screenscheme":
		return s.schemeRead(site, rest, q)
	case rest == "screens", rest == "screenscheme", strings.HasPrefix(rest, "screens/"):
		return s.screenRead(site, rest, q)
	case rest == "field", strings.HasPrefix(rest, "field/"):
		return s.fieldRead(site, rest, q)
	case rest == "issuetype":
		var all []map[string]any
		for _, t := range site.Types {
			ty := map[string]any{"id": t.ID, "name": t.Name}
			if t.Project != "" {
				ty["scope"] = map[string]any{"type": "PROJECT", "project": map[string]string{"id": site.projectID(t.Project)}}
			}
			all = append(all, ty)
		}
		return http.StatusOK, encode(all)
	case rest == "attachment/meta":
		limit := cmp.Or(site.UploadLimit, 1<<20)
		return http.StatusOK, encode(map[string]any{"enabled": limit > 0, "uploadLimit": max(limit, 0)})
	case strings.HasPrefix(rest, "attachment/content/"):
		if q.Get("redirect") != "false" {
			s.t.Errorf("download without redirect=false: %s", req.URL)
		}
		content, ok := site.Files[strings.TrimPrefix(rest, "attachment/content/")]
		if !ok {
			return http.StatusNotFound, encode(map[string]any{"errorMessages": []string{"The attachment with id does not exist"}})
		}
		return http.StatusOK, []byte(content)
	case rest == "issueLinkType":
		return http.StatusOK, encode(map[string]any{"issueLinkTypes": linkTypes})
	case rest == "project/search":
		projects := site.Projects
		if k := q.Get("keys"); k != "" {
			projects = slices.DeleteFunc(slices.Clone(projects), func(p string) bool { return p != k })
		}
		start, end := site.page(q.Get("startAt"), q.Get("maxResults"), len(projects))
		values := []json.RawMessage{}
		for _, p := range projects[start:end] {
			values = append(values, site.project(s.t, p))
		}
		return http.StatusOK, encode(map[string]any{"values": values, "isLast": end == len(projects), "total": len(projects)})
	case strings.HasPrefix(rest, "project/") && strings.Count(rest, "/") == 2:
		parts := strings.Split(rest, "/")
		return s.projectRead(site, parts[1], parts[2], q)
	case strings.HasPrefix(rest, "version/"):
		return s.versionRead(site, rest)
	case strings.HasPrefix(rest, "project/") && strings.Count(rest, "/") == 1:
		key := strings.TrimPrefix(rest, "project/")
		if !slices.Contains(site.Projects, key) {
			return http.StatusNotFound, encode(map[string]any{"errorMessages": []string{"No project could be found with key '" + key + "'."}})
		}
		return http.StatusOK, site.project(s.t, key)
	case strings.HasPrefix(rest, "issue/createmeta/"):
		return s.createMeta(site, strings.Split(rest, "/")[2:], q.Get("startAt"), q.Get("maxResults"))
	case rest == "user/search", rest == "user/assignable/search":
		if rest != "user/search" && q.Get("issueKey") == "" && q.Get("project") == "" {
			s.t.Error("asked who can be assigned, but not to what")
		}
		found := []map[string]any{}
		for _, u := range site.Users {
			text := strings.ToLower(u.Name + " " + u.Email)
			if rest != "user/search" && slices.Contains(site.Unassignable, u.ID) {
				continue
			}
			if strings.Contains(text, strings.ToLower(q.Get("query"))) {
				found = append(found, user(u))
			}
		}
		return http.StatusOK, encode(found)
	case rest == "search/jql":
		if site.SyntaxError != "" {
			return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{site.SyntaxError}, "errors": map[string]string{}})
		}
		results := site.Results
		if site.Find != nil {
			results, _ = site.Find(q.Get("jql"))
		}
		if len(site.QueryErrors) > 0 {
			results = nil
		}
		start, end := site.page(q.Get("nextPageToken"), q.Get("maxResults"), len(results))
		issues := []any{}
		for _, key := range results[start:end] {
			issues = append(issues, site.issue(s.t, key))
		}
		out := map[string]any{"issues": issues, "isLast": end == len(results)}
		if end < len(results) {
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
		case "editmeta":
			return http.StatusOK, encode(map[string]any{"fields": rawFields(s.t, site.EditFields)})
		case "transitions":
			out := []any{}
			for _, tr := range site.Transitions {
				t := map[string]any{"id": tr.ID, "name": tr.Name, "to": map[string]any{"name": tr.To, "statusCategory": map[string]string{"key": tr.Category}}}
				if q.Get("expand") == "transitions.fields" {
					t["fields"] = rawFields(s.t, tr.Fields)
				}
				out = append(out, t)
			}
			return http.StatusOK, encode(map[string]any{"transitions": out})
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

func rawFields(t testing.TB, fields map[string]string) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for id, f := range fields {
		out[id] = raw(t, f)
	}
	return out
}

// createMeta answers for a project's types, or the fields of one.
func (s *Server) createMeta(site *Site, parts []string, start, size string) (int, []byte) {
	if !slices.Contains(site.Projects, parts[0]) {
		return http.StatusNotFound, encode(map[string]any{"errorMessages": []string{"No project could be found with key '" + parts[0] + "'."}})
	}
	if len(parts) == 2 {
		var out []any
		from, to := site.page(start, size, len(site.Types))
		for _, t := range site.Types[from:to] {
			level := t.Level
			if t.Subtask {
				level = -1
			}
			out = append(out, map[string]any{"id": t.ID, "name": t.Name, "subtask": t.Subtask, "hierarchyLevel": level})
		}
		return http.StatusOK, encode(map[string]any{"issueTypes": out, "total": len(site.Types), "startAt": from})
	}
	i := slices.IndexFunc(site.Types, func(t Type) bool { return t.ID == parts[2] })
	if i < 0 {
		s.t.Fatalf("no type %s", parts[2])
	}
	ids := slices.Sorted(maps.Keys(site.Types[i].Fields))
	from, to := site.page(start, size, len(ids))
	var out []any
	for _, id := range ids[from:to] {
		var f map[string]any
		_ = json.Unmarshal(raw(s.t, site.Types[i].Fields[id]), &f)
		f["fieldId"] = id
		out = append(out, f)
	}
	return http.StatusOK, encode(map[string]any{"fields": out, "total": len(ids), "startAt": from})
}

// write answers a change. It isn't made, but it's refused where Jira would refuse it.
func (s *Server) write(site *Site, method, path string, q url.Values, body map[string]any) (int, []byte) {
	if site.WriteError != "" {
		return http.StatusBadRequest, []byte(site.WriteError)
	}
	parts := strings.Split(path, "/")
	switch parts[0] { // their descriptions are plain text
	case "version", "component":
		return s.projectWrite(site, method, parts, q, body)
	case "project":
		return s.projectAdmin(site, method, parts, q, body)
	case "field":
		return s.fieldWrite(site, method, parts, body)
	case "workflows":
		return s.workflowWrite(site, path, body)
	case "screens":
		return s.screenWrite(site, method, parts, body)
	case "workflowscheme", "issuetypescheme", "issuetypescreenscheme", "fieldconfigurationscheme":
		return s.schemeWrite(site, method, parts, body)
	}
	s.checkText(body)
	fields, _ := body["fields"].(map[string]any)
	if parts[0] == "issueLink" {
		return s.link(site, method, parts, body)
	}
	if parts[0] == "attachment" && method == http.MethodDelete {
		if _, ok := site.Files[parts[1]]; !ok {
			return http.StatusNotFound, nil
		}
		delete(site.Files, parts[1])
		return http.StatusNoContent, nil
	}
	if method == http.MethodPost && path == "issue" {
		project, _ := fields["project"].(map[string]any)
		kind, _ := fields["issuetype"].(map[string]any)
		i := slices.IndexFunc(site.Types, func(t Type) bool { return t.ID == kind["id"] })
		if i < 0 {
			return http.StatusBadRequest, encode(map[string]any{"errors": map[string]string{"issuetype": "Specify a valid issue type"}})
		}
		if code, b := refuse(body, site.Types[i].Fields, true); code != 0 {
			return code, b
		}
		key := fmt.Sprintf("%v-%d", project["key"], 10+len(site.Created))
		site.Created = append(site.Created, key)
		if _, ok := site.Issues[key]; !ok { // a test can set what it'll be
			site.Issues[key] = string(encode(fields))
		}
		return http.StatusCreated, encode(map[string]string{"id": "10", "key": key})
	}
	if len(parts) < 2 || parts[0] != "issue" {
		s.t.Errorf("unexpected change: %s %s", method, path)
		return http.StatusNotFound, nil
	}
	if _, ok := site.Issues[parts[1]]; !ok {
		return http.StatusNotFound, encode(map[string]any{"errorMessages": []string{"Issue does not exist or you do not have permission to see it."}})
	}
	switch strings.Join(append([]string{method}, parts[2:]...), " ") {
	case "PUT":
		if code, b := refuse(body, site.EditFields, false); code != 0 {
			return code, b
		}
		return http.StatusNoContent, nil
	case "DELETE":
		if site.CantDelete {
			return http.StatusForbidden, encode(map[string]any{"errorMessages": []string{"You do not have permission to delete issues in this project."}})
		}
		var f struct{ Subtasks []any }
		_ = json.Unmarshal([]byte(site.Issues[parts[1]]), &f)
		if len(f.Subtasks) > 0 && q.Get("deleteSubtasks") != "true" {
			return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{"The issue has subtasks; set deleteSubtasks to delete them too."}})
		}
		delete(site.Issues, parts[1])
		return http.StatusNoContent, nil
	case "PUT assignee":
		if _, ok := body["accountId"]; !ok {
			s.t.Errorf("no accountId in %v", body)
		}
		return http.StatusNoContent, nil
	case "POST transitions":
		tr, _ := body["transition"].(map[string]any)
		i := slices.IndexFunc(site.Transitions, func(t Transition) bool { return t.ID == tr["id"] })
		if i < 0 {
			return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{"It is not on the appropriate screen, or unknown."}})
		}
		if code, b := refuse(body, site.Transitions[i].Fields, true); code != 0 {
			return code, b
		}
		return http.StatusNoContent, nil
	case "POST watchers", "DELETE watchers":
		if v, ok := body["value"]; ok && method == http.MethodPost && !slices.ContainsFunc(site.Users, func(u User) bool { return u.ID == v }) {
			return http.StatusNotFound, encode(map[string]any{"errorMessages": []string{"The user does not exist"}})
		}
		return http.StatusNoContent, nil
	case "POST attachments":
		f, _ := body["file"].(map[string]any)
		if f == nil {
			return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{"No file"}})
		}
		if int64(len(fmt.Sprint(f["content"]))) > cmp.Or(site.UploadLimit, 1<<20) {
			return http.StatusRequestEntityTooLarge, nil
		}
		id := strconv.Itoa(900 + len(site.Files))
		if site.Files == nil {
			site.Files = map[string]string{}
		}
		site.Files[id] = fmt.Sprint(f["content"])
		return http.StatusOK, encode([]map[string]any{{"id": id, "filename": f["name"], "size": len(site.Files[id]),
			"mimeType": "application/octet-stream", "created": "2026-12-14T12:00:00.000+0000"}})
	case "POST worklog":
		if !duration.MatchString(fmt.Sprint(body["timeSpent"])) {
			return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{}, "errors": map[string]string{"timeLogged": "Invalid time duration entered."}})
		}
		if _, err := time.Parse("2006-01-02T15:04:05.000-0700", fmt.Sprint(body["started"])); err != nil {
			s.t.Errorf("worklog started %v", body["started"])
		}
		return http.StatusCreated, encode(map[string]string{"id": "88"})
	case "POST comment":
		if _, ok := body["body"].(map[string]any); !ok {
			return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{"Comment body is not valid!"}})
		}
		return http.StatusCreated, encode(map[string]string{"id": "77"})
	}
	s.t.Errorf("unexpected change: %s %s", method, path)
	return http.StatusNotFound, nil
}

// refuse copies Jira's answer to a field an issue can't have, or a required one left out.
func refuse(body map[string]any, allowed map[string]string, needRequired bool) (int, []byte) {
	errs := map[string]string{}
	fields := map[string]any{}
	for _, part := range []string{"fields", "update"} {
		m, _ := body[part].(map[string]any)
		maps.Copy(fields, m)
	}
	for id := range fields {
		if _, ok := allowed[id]; !ok && id != "project" && id != "issuetype" {
			errs[id] = "Field '" + id + "' cannot be set. It is not on the appropriate screen, or unknown."
		}
	}
	for id, f := range allowed {
		var meta struct {
			Name                      string
			Required, HasDefaultValue bool
		}
		_ = json.Unmarshal([]byte(f), &meta)
		if _, given := fields[id]; needRequired && meta.Required && !meta.HasDefaultValue && !given {
			errs[id] = meta.Name + " is required."
		}
	}
	if len(errs) == 0 {
		return 0, nil
	}
	return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{}, "errors": errs})
}

// checkText makes sure every document in a change is one Jira would accept.
func (s *Server) checkText(v any) {
	switch v := v.(type) {
	case map[string]any:
		if v["type"] == "doc" {
			if err := CheckADF(encode(v)); err != nil {
				s.t.Errorf("Jira would refuse this text: %v", err)
			}
			return
		}
		for k, e := range v {
			if _, isText := e.(string); isText && (k == "description" || k == "environment") {
				s.t.Errorf("%s has to be a document", k)
			}
			s.checkText(e)
		}
	case []any:
		for _, e := range v {
			s.checkText(e)
		}
	}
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

var linkTypes = []map[string]string{
	{"id": "1", "name": "Blocks", "inward": "is blocked by", "outward": "blocks"},
	{"id": "2", "name": "Cloners", "inward": "is cloned by", "outward": "clones"},
	{"id": "3", "name": "Duplicate", "inward": "is duplicated by", "outward": "duplicates"},
	{"id": "4", "name": "Relates", "inward": "relates to", "outward": "relates to"},
}

// duration is a time Jira takes, such as 1h 30m or 2d.
var duration = regexp.MustCompile(`^([0-9]+(\.[0-9]+)?[wdhm] ?)+$`)

// link makes or removes a link between issues.
func (s *Server) link(site *Site, method string, parts []string, body map[string]any) (int, []byte) {
	if method == http.MethodDelete && len(parts) == 2 {
		return http.StatusNoContent, nil
	}
	kind, _ := body["type"].(map[string]any)
	if !slices.ContainsFunc(linkTypes, func(t map[string]string) bool { return t["name"] == kind["name"] }) {
		return http.StatusNotFound, encode(map[string]any{"errorMessages": []string{"No issue link type with name '" + fmt.Sprint(kind["name"]) + "' found."}})
	}
	for _, end := range []string{"inwardIssue", "outwardIssue"} {
		issue, _ := body[end].(map[string]any)
		if _, ok := site.Issues[fmt.Sprint(issue["key"])]; !ok {
			return http.StatusNotFound, encode(map[string]any{"errorMessages": []string{"Issue Does Not Exist"}})
		}
	}
	return http.StatusCreated, nil
}

// upload reads a file sent as Jira takes one, as the body {"file": {"name", "content"}}.
func (s *Server) upload(req *http.Request, b []byte) map[string]any {
	if req.Header.Get("X-Atlassian-Token") != "no-check" {
		s.t.Errorf("upload without X-Atlassian-Token: no-check, which Jira refuses")
	}
	_, params, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if err != nil {
		s.t.Errorf("upload: %v", err)
		return nil
	}
	form, err := multipart.NewReader(bytes.NewReader(b), params["boundary"]).ReadForm(1 << 20)
	if err != nil || len(form.File["file"]) != 1 {
		s.t.Errorf("upload: %v, %v", err, form)
		return nil
	}
	fh := form.File["file"][0]
	f, err := fh.Open()
	if err != nil {
		s.t.Errorf("upload: %v", err)
		return nil
	}
	defer func() { _ = f.Close() }()
	content, _ := io.ReadAll(f)
	return map[string]any{"file": map[string]any{"name": fh.Filename, "content": string(content)}}
}

// project is a project as Jira describes it: its ProjectInfo, or just its key and name.
func (site *Site) project(t testing.TB, key string) json.RawMessage {
	if info, ok := site.ProjectInfo[key]; ok {
		return raw(t, info)
	}
	return encode(map[string]string{"id": site.projectID(key), "key": key, "name": key + " project"})
}
