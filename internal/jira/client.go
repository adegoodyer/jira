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
	// Scope is the one the token is missing, if that's the reason.
	Scope string
}

func (e *Error) Error() string {
	switch {
	case e.Scope != "":
		return fmt.Sprintf("the token for %s is missing the scope %s", e.Host, e.Scope)
	case e.Status == http.StatusTooManyRequests:
		return e.Host + " is getting too many requests; try again in a minute"
	case len(e.Messages) > 0:
		return strings.Join(e.Messages, "\n")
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
	return c.read(ctx, http.MethodGet, scope, path, query, nil, out)
}

// read makes a request that changes nothing, so it's safe to repeat, and decodes the
// answer into out. scope is what a token needs for it, for the error when it doesn't have it.
func (c *Client) read(ctx context.Context, method, scope, path string, query url.Values, body []byte, out any) error {
	u := "https://" + c.Host
	if c.Gateway {
		u = gateway + url.PathEscape(c.CloudID)
	}
	u += "/rest/api/3/" + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.SetBasicAuth(c.Email, c.Token)
		req.Header.Set("Accept", "application/json")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("User-Agent", c.UserAgent)
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return err
		}
		answer, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			return err
		}
		if resp.StatusCode == http.StatusOK {
			if err := json.Unmarshal(answer, out); err != nil {
				return fmt.Errorf("unexpected answer from %s: %w", c.Host, err)
			}
			return nil
		}
		if wait, ok := retryAfter(resp, attempt); ok {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
				continue
			}
		}
		return c.failure(resp.StatusCode, answer, scope)
	}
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
	e := &Error{Host: c.Host, Status: status, Messages: in.ErrorMessages}
	for _, field := range slices.Sorted(maps.Keys(in.Errors)) {
		e.Messages = append(e.Messages, field+": "+in.Errors[field])
	}
	if len(e.Messages) == 0 && in.Message != "" {
		e.Messages = []string{in.Message}
	}
	if status == http.StatusUnauthorized && strings.Contains(in.Message, "scope does not match") {
		e.Scope = scope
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
	var in []apiUser
	if err := c.get(ctx, "read:jira-user", "user/search", url.Values{"query": {query}, "maxResults": {"50"}}, &in); err != nil {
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
