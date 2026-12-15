// Package jira talks to Jira Cloud's REST API and turns its answers into simpler types.
package jira

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const gateway = "https://api.atlassian.com/ex/jira/"

// Client makes requests to one site as one user.
type Client struct {
	HTTP      *http.Client
	UserAgent string
	Host      string
	CloudID   string
	// Gateway sends requests through api.atlassian.com, the only way in for tokens
	// with scopes. Tokens without scopes only work on the site's own address.
	Gateway bool
	Email   string
	Token   string
}

// Error is an answer from Jira that isn't a success.
type Error struct {
	Host     string
	Status   int
	Messages []string
	// Fields has what's wrong with each field, by ID.
	Fields map[string]string
	// Scope is the one the token is missing, if that's the reason, or several separated
	// by spaces when it's one of those. ScopeUnknown means one is missing, but it isn't
	// known which.
	Scope        string
	ScopeUnknown bool
	// Explained is true when Jira itself said what's wrong, as opposed to the gateway
	// refusing the login.
	Explained bool
}

func (e *Error) Error() string {
	switch {
	case strings.Contains(e.Scope, " "):
		return fmt.Sprintf("the token for %s is missing one of the scopes %s", e.Host, strings.Join(strings.Fields(e.Scope), ", "))
	case e.Scope != "":
		return fmt.Sprintf("the token for %s is missing the scope %s", e.Host, e.Scope)
	case e.ScopeUnknown:
		return fmt.Sprintf("the token for %s is missing a scope this needs, or there's no such endpoint", e.Host)
	case e.Status == http.StatusTooManyRequests:
		return e.Host + " is getting too many requests; try again in a minute"
	}
	lines := slices.Clone(e.Messages)
	for _, id := range slices.Sorted(maps.Keys(e.Fields)) {
		lines = append(lines, id+": "+e.Fields[id])
	}
	if len(lines) > 0 {
		return strings.Join(lines, "\n")
	}
	return fmt.Sprintf("%s answered %d %s", e.Host, e.Status, http.StatusText(e.Status))
}

// IsStatus says whether err is an answer from Jira with this status.
func IsStatus(err error, status int) bool {
	e, ok := errors.AsType[*Error](err)
	return ok && e.Status == status
}

// ErrNoSite means there's no Jira at an address.
var ErrNoSite = errors.New("no Jira site")

// Connect finds out how to reach a site with a token, and checks that it works.
func Connect(ctx context.Context, hc *http.Client, userAgent, host, email, token string) (*Client, User, error) {
	c := &Client{HTTP: hc, UserAgent: userAgent, Host: host, Gateway: true, Email: email, Token: token}
	var err error
	if c.CloudID, err = c.cloudID(ctx); err != nil {
		return nil, User{}, err
	}
	me, err := c.Myself(ctx)
	if e, ok := errors.AsType[*Error](err); ok && e.Status == http.StatusUnauthorized && e.Scope == "" {
		c.Gateway = false
		me, err = c.Myself(ctx)
	}
	return c, me, err
}

// cloudID reads the site's ID from an address that needs no login, so no credentials are sent.
func (c *Client) cloudID(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+c.Host+"/_edge/tenant_info", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	var info struct{ CloudID string }
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&info) != nil || info.CloudID == "" {
		return "", fmt.Errorf("%w at %s", ErrNoSite, c.Host)
	}
	return info.CloudID, nil
}

func (c *Client) get(ctx context.Context, scope, path string, query url.Values, out any) error {
	return c.send(ctx, request{method: http.MethodGet, scope: scope, path: path, query: query, out: out})
}

// change makes a request that changes something.
func (c *Client) change(ctx context.Context, method, path string, body, out any) error {
	return c.send(ctx, request{method: method, scope: "write:jira-work", path: path, body: body, out: out, changes: true})
}

// agile is the start of a path in Jira Software's API, for boards and sprints.
const agile = "/rest/agile/1.0/"

type request struct {
	// path is in the platform API unless it starts with /rest/.
	method, path string
	// scope is what a token needs for it, for the error when it doesn't have it.
	scope string
	query url.Values
	body  any
	// out is what the answer is decoded into, if anything.
	out any
	// changes means it isn't safe to repeat unless Jira says it did nothing.
	changes bool
}

func (c *Client) send(ctx context.Context, r request) error {
	var body []byte
	if r.body != nil {
		var err error
		if body, err = json.Marshal(r.body); err != nil {
			return err
		}
	}
	u := r.path
	if !strings.HasPrefix(u, "/rest/") {
		u = "/rest/api/3/" + u
	}
	if len(r.query) > 0 {
		u += "?" + r.query.Encode()
	}
	status, answer, err := c.do(ctx, r, u, body)
	if err != nil {
		return err
	}
	if status >= 300 {
		return c.failure(status, answer, r.scope)
	}
	if r.out == nil {
		return nil
	}
	if err := json.Unmarshal(answer, r.out); err != nil {
		return fmt.Errorf("unexpected answer from %s: %w", c.Host, err)
	}
	return nil
}

// Raw makes any request, and returns Jira's answer as it was sent. path starts with
// /rest/, and can have a query. An answer that isn't a success is an *Error as well.
func (c *Client) Raw(ctx context.Context, method, path string, body []byte) (int, []byte, error) {
	r := request{method: method, changes: method != http.MethodGet && method != http.MethodHead}
	status, answer, err := c.do(ctx, r, path, body)
	if err == nil && status >= 300 {
		err = c.failure(status, answer, "")
	}
	return status, answer, err
}

// do sends a request to path on the site's API, waiting and trying again when Jira is
// busy, if that's safe.
func (c *Client) do(ctx context.Context, r request, path string, body []byte) (int, []byte, error) {
	for attempt := 0; ; attempt++ {
		req, err := c.newRequest(ctx, r.method, path, bytes.NewReader(body))
		if err != nil {
			return 0, nil, err
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return 0, nil, r.unsure(err)
		}
		answer, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			return 0, nil, r.unsure(err)
		}
		if resp.StatusCode < 300 {
			return resp.StatusCode, answer, nil
		}
		if wait, ok := retryAfter(resp, attempt); ok && (!r.changes || resp.StatusCode == http.StatusTooManyRequests) {
			select {
			case <-ctx.Done():
				return 0, nil, ctx.Err()
			case <-time.After(wait):
				continue
			}
		}
		return resp.StatusCode, answer, nil
	}
}

// newRequest makes a request to path on the site's API, logged in.
func (c *Client) newRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	u := "https://" + c.Host
	if c.Gateway {
		u = gateway + url.PathEscape(c.CloudID)
	}
	req, err := http.NewRequestWithContext(ctx, method, u+path, body)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(c.Email, c.Token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.UserAgent)
	return req, nil
}

// unsure is for a connection that failed, when there's no telling how far it got.
func (r request) unsure(err error) error {
	if !r.changes {
		return err
	}
	return fmt.Errorf("%w\nThe change may have been made anyway, so check before trying again", err)
}

// retryAfter says how long to wait before asking again, if that's worth doing.
func retryAfter(resp *http.Response, attempt int) (time.Duration, bool) {
	busy := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable
	if !busy || attempt >= 3 {
		return 0, false
	}
	wait := time.Second << attempt
	if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil {
		wait = time.Duration(s) * time.Second
	}
	return wait, wait <= 30*time.Second
}

func (c *Client) failure(status int, body []byte, scope string) error {
	var in struct {
		Message       string
		ErrorMessages []string
		Errors        map[string]string
	}
	_ = json.Unmarshal(body, &in) // error pages aren't always JSON; the status is enough then
	e := &Error{Host: c.Host, Status: status, Messages: in.ErrorMessages, Fields: in.Errors, Explained: len(in.ErrorMessages)+len(in.Errors) > 0}
	if len(e.Messages)+len(e.Fields) == 0 && in.Message != "" {
		e.Messages = []string{in.Message}
	}
	if status == http.StatusUnauthorized && strings.Contains(in.Message, "scope does not match") {
		e.Scope, e.ScopeUnknown = scope, scope == ""
	}
	return e
}

type User struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email,omitempty"` // empty when the person hides it
}

type apiUser struct {
	AccountID    string
	DisplayName  string
	EmailAddress string
	AccountType  string
	Active       bool
}

func (u apiUser) user() User { return User{u.AccountID, u.DisplayName, u.EmailAddress} }

func (c *Client) Myself(ctx context.Context) (User, error) {
	var u apiUser
	err := c.get(ctx, "read:jira-user", "myself", nil, &u)
	return u.user(), err
}

// FindUsers returns the active people whose name or email matches.
func (c *Client) FindUsers(ctx context.Context, query string) ([]User, error) {
	return c.users(ctx, "user/search", url.Values{"query": {query}})
}

// Assignable is FindUsers for people an issue can be assigned to: key is the issue's,
// or the project's for one that doesn't exist yet.
func (c *Client) Assignable(ctx context.Context, key, query string) ([]User, error) {
	q := url.Values{"query": {query}, "project": {key}}
	if strings.Contains(key, "-") {
		q = url.Values{"query": {query}, "issueKey": {key}}
	}
	return c.users(ctx, "user/assignable/search", q)
}

func (c *Client) users(ctx context.Context, path string, q url.Values) ([]User, error) {
	q.Set("maxResults", "50")
	var in []apiUser
	if err := c.get(ctx, "read:jira-user", path, q, &in); err != nil {
		return nil, err
	}
	var out []User
	for _, u := range in {
		if u.Active && cmp.Or(u.AccountType, "atlassian") == "atlassian" { // not apps
			out = append(out, u.user())
		}
	}
	return out, nil
}

// ProjectKeys returns every project you can see on the site.
func (c *Client) ProjectKeys(ctx context.Context) ([]string, error) {
	keys := []string{}
	for {
		var page struct {
			IsLast bool
			Values []struct{ Key string }
		}
		q := url.Values{"startAt": {strconv.Itoa(len(keys))}, "maxResults": {"100"}}
		if err := c.get(ctx, "read:jira-work", "project/search", q, &page); err != nil {
			return nil, err
		}
		for _, p := range page.Values {
			keys = append(keys, p.Key)
		}
		if page.IsLast || len(page.Values) == 0 {
			return keys, nil
		}
	}
}
