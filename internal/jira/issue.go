package jira

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/adegoodyer/jira/internal/adf"
)

// Issue is what --json prints, so its field names have to stay the same between releases.
type Issue struct {
	Key     string `json:"key"`
	URL     string `json:"url"`
	Site    string `json:"site"`
	Project string `json:"project"`
	Type    string `json:"type"`
	Summary string `json:"summary"`
	Status  string `json:"status"`
	// StatusCategory is todo, in-progress or done, whatever the project calls its statuses.
	StatusCategory string    `json:"statusCategory"`
	Priority       *string   `json:"priority"`
	Assignee       *User     `json:"assignee"`
	Reporter       *User     `json:"reporter"`
	Parent         *Parent   `json:"parent"`
	Labels         []string  `json:"labels"`
	Due            *string   `json:"due"`
	Created        time.Time `json:"created"`
	Updated        time.Time `json:"updated"`
	// Level is 1 for an epic, 0 for a story, task or bug, and -1 for a sub-task.
	Level int `json:"-"`
	// Subtasks is how many sub-tasks it has, when Jira was asked; Brief and Issue ask.
	Subtasks int `json:"-"`
}

type Parent struct {
	Key     string `json:"key"`
	Summary string `json:"summary"`
	Epic    bool   `json:"-"`
}

// Detail is an issue with everything on it.
type Detail struct {
	Issue
	Description string `json:"description"`
	// Fields are the custom fields that have a value, by name.
	Fields       map[string]any `json:"fields"`
	CommentCount int            `json:"commentCount"`
	Comments     []Comment      `json:"comments"`
	// Children are an epic's issues, or an issue's sub-tasks, in the board's order.
	Children []Issue     `json:"children"`
	Links    []IssueLink `json:"links"`
	Watchers int         `json:"watchers"`
	// Watching says whether you're one of them.
	Watching bool `json:"watching"`
	// Time is nil when nothing's estimated or logged.
	Time        *Time        `json:"time"`
	Attachments []Attachment `json:"attachments"`
}

type Comment struct {
	ID      string    `json:"id"`
	Author  User      `json:"author"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	Body    string    `json:"body"`
}

type apiTime struct{ time.Time }

func (t *apiTime) UnmarshalJSON(b []byte) error {
	s, err := strconv.Unquote(string(b))
	if err != nil || s == "" { // null
		return nil
	}
	t.Time, err = time.Parse("2006-01-02T15:04:05.999-0700", s)
	t.Time = t.UTC()
	return err
}

type named struct{ Name string }

type apiIssue struct {
	Key    string
	Fields json.RawMessage
	Names  map[string]string
	Schema map[string]struct{ Custom string }
}

type apiFields struct {
	Summary string
	Status  struct {
		Name           string
		StatusCategory struct{ Key string }
	}
	IssueType struct {
		Name           string
		HierarchyLevel int
	}
	Priority    *named
	Project     struct{ Key string }
	Assignee    *apiUser
	Reporter    *apiUser
	Labels      []string
	DueDate     *string
	Created     apiTime
	Updated     apiTime
	Description json.RawMessage
	Parent      *struct {
		Key    string
		Fields struct {
			Summary   string
			IssueType struct{ HierarchyLevel int }
		}
	}
	Subtasks   []json.RawMessage
	IssueLinks []apiLink
	Watches    struct {
		WatchCount int
		IsWatching bool
	}
	TimeTracking struct{ OriginalEstimate, RemainingEstimate, TimeSpent string }
	Attachment   []apiAttachment
}

// listFields are the ones Issue needs.
const listFields = "summary,status,issuetype,priority,project,assignee,reporter,parent,labels,duedate,created,updated"

func (c *Client) issue(in apiIssue) (Issue, apiFields, error) {
	var f apiFields
	if err := json.Unmarshal(in.Fields, &f); err != nil {
		return Issue{}, f, fmt.Errorf("unexpected answer from %s about %s: %w", c.Host, in.Key, err)
	}
	out := Issue{
		Key: in.Key, URL: c.BrowseURL(in.Key), Site: c.Host, Project: f.Project.Key, Type: f.IssueType.Name,
		Summary: f.Summary, Status: f.Status.Name, StatusCategory: category(f.Status.StatusCategory.Key),
		Labels: f.Labels, Due: f.DueDate, Created: f.Created.Time, Updated: f.Updated.Time, Level: f.IssueType.HierarchyLevel,
		Subtasks: len(f.Subtasks),
	}
	if out.Labels == nil {
		out.Labels = []string{}
	}
	if f.Priority != nil {
		out.Priority = &f.Priority.Name
	}
	if f.Assignee != nil {
		u := f.Assignee.user()
		out.Assignee = &u
	}
	if f.Reporter != nil {
		u := f.Reporter.user()
		out.Reporter = &u
	}
	if f.Parent != nil {
		out.Parent = &Parent{f.Parent.Key, f.Parent.Fields.Summary, f.Parent.Fields.IssueType.HierarchyLevel == 1}
	}
	return out, f, nil
}

func category(key string) string {
	switch key {
	case "new":
		return "todo"
	case "indeterminate":
		return "in-progress"
	}
	return key
}

func (c *Client) BrowseURL(key string) string { return "https://" + c.Host + "/browse/" + key }

func (c *Client) SearchURL(jql string) string {
	return "https://" + c.Host + "/issues/?" + url.Values{"jql": {jql}}.Encode()
}

// Brief reads one issue, with only what Issue has.
func (c *Client) Brief(ctx context.Context, key string) (Issue, error) {
	var in apiIssue
	if err := c.get(ctx, "read:jira-work", "issue/"+url.PathEscape(key), url.Values{"fields": {listFields + ",subtasks"}}, &in); err != nil {
		return Issue{}, err
	}
	i, _, err := c.issue(in)
	return i, err
}

// Delete deletes an issue. One with sub-tasks needs withSubtasks, which deletes them too.
func (c *Client) Delete(ctx context.Context, key string, withSubtasks bool) error {
	q := url.Values{"deleteSubtasks": {strconv.FormatBool(withSubtasks)}}
	return c.change(ctx, http.MethodDelete, "issue/"+url.PathEscape(key)+"?"+q.Encode(), nil, nil)
}

// Children returns up to limit of an epic's issues, or an issue's sub-tasks.
func (c *Client) Children(ctx context.Context, key string, limit int) ([]Issue, bool, error) {
	return c.Search(ctx, "parent = "+key+" ORDER BY Rank ASC", limit)
}

// SetParent puts an issue in an epic, or takes it out of one when parent is "".
func (c *Client) SetParent(ctx context.Context, key, parent string) error {
	var to any
	if parent != "" {
		to = map[string]string{"key": parent}
	}
	return c.change(ctx, http.MethodPut, "issue/"+url.PathEscape(key), map[string]any{"fields": map[string]any{"parent": to}}, nil)
}

// Search returns up to limit issues, and whether there are more. A field, status or
// other value that doesn't exist is an error.
func (c *Client) Search(ctx context.Context, jql string, limit int) (issues []Issue, more bool, err error) {
	issues = []Issue{}
	q := url.Values{"jql": {jql}, "fields": {listFields}}
	for {
		q.Set("maxResults", strconv.Itoa(min(limit-len(issues), 100)))
		var page struct {
			Issues        []apiIssue
			NextPageToken string
		}
		if err := c.get(ctx, "read:jira-work", "search/jql", q, &page); err != nil {
			return nil, false, err
		}
		for _, in := range page.Issues {
			i, _, err := c.issue(in)
			if err != nil {
				return nil, false, err
			}
			issues = append(issues, i)
		}
		if page.NextPageToken == "" {
			if len(issues) == 0 {
				return issues, false, c.checkJQL(ctx, jql)
			}
			return issues, false, nil
		}
		if len(issues) >= limit {
			return issues, true, nil
		}
		q.Set("nextPageToken", page.NextPageToken)
	}
}

// checkJQL asks Jira what's wrong with a query. A search only fails for broken syntax:
// for a field or value that doesn't exist, it just finds nothing.
func (c *Client) checkJQL(ctx context.Context, jql string) error {
	var out struct{ Queries []struct{ Errors []string } }
	if err := c.send(ctx, request{method: http.MethodPost, scope: "read:jira-work", path: "jql/parse", query: url.Values{"validation": {"strict"}},
		body: map[string][]string{"queries": {jql}}, out: &out}); err != nil {
		return err
	}
	for _, q := range out.Queries {
		if len(q.Errors) > 0 {
			return &QueryError{q.Errors}
		}
	}
	return nil
}

// QueryError is what's wrong with a query that Jira could read, such as a field it doesn't have.
type QueryError struct{ Problems []string }

func (e *QueryError) Error() string { return strings.Join(e.Problems, "\n") }

// IsQueryError says whether a search failed because of the query, and not because of
// the login, the connection or Jira.
func IsQueryError(err error) bool {
	if _, ok := errors.AsType[*QueryError](err); ok {
		return true
	}
	return IsStatus(err, http.StatusBadRequest)
}

// Issue reads one issue, with its newest comments, oldest first. maxComments of -1 means all of them.
func (c *Client) Issue(ctx context.Context, key string, maxComments int) (*Detail, error) {
	var in apiIssue
	path := "issue/" + url.PathEscape(key)
	if err := c.get(ctx, "read:jira-work", path, url.Values{"fields": {"*all,-comment"}, "expand": {"names,schema"}}, &in); err != nil {
		return nil, err
	}
	issue, f, err := c.issue(in)
	if err != nil {
		return nil, err
	}
	d := &Detail{Issue: issue, Comments: []Comment{}, Children: []Issue{}, Links: []IssueLink{},
		Watchers: f.Watches.WatchCount, Watching: f.Watches.IsWatching}
	for _, l := range f.IssueLinks {
		d.Links = append(d.Links, l.link())
	}
	d.Attachments = []Attachment{}
	for _, at := range f.Attachment {
		d.Attachments = append(d.Attachments, at.attachment())
	}
	if t := f.TimeTracking; t != (struct{ OriginalEstimate, RemainingEstimate, TimeSpent string }{}) {
		d.Time = &Time{Estimate: t.OriginalEstimate, Remaining: t.RemainingEstimate, Spent: t.TimeSpent}
	}
	if d.Description, err = text(f.Description); err != nil {
		return nil, err
	}
	if d.Fields, err = customFields(in); err != nil {
		return nil, err
	}
	return d, c.comments(ctx, path, d, maxComments)
}

func (c *Client) comments(ctx context.Context, path string, d *Detail, limit int) error {
	for limit < 0 || len(d.Comments) < limit {
		size := 100
		if limit >= 0 {
			size = min(size, limit-len(d.Comments))
		}
		var page struct {
			Total    int
			Comments []struct {
				ID               string
				Author           *apiUser
				Created, Updated apiTime
				Body             json.RawMessage
			}
		}
		q := url.Values{"orderBy": {"-created"}, "startAt": {strconv.Itoa(len(d.Comments))}, "maxResults": {strconv.Itoa(size)}}
		if err := c.get(ctx, "read:jira-work", path+"/comment", q, &page); err != nil {
			return err
		}
		d.CommentCount = page.Total
		for _, in := range page.Comments {
			body, err := text(in.Body)
			if err != nil {
				return err
			}
			out := Comment{ID: in.ID, Created: in.Created.Time, Updated: in.Updated.Time, Body: body}
			if in.Author != nil {
				out.Author = in.Author.user()
			}
			d.Comments = append(d.Comments, out)
		}
		if len(page.Comments) == 0 || len(d.Comments) >= page.Total {
			break
		}
	}
	slices.Reverse(d.Comments)
	return nil
}

func text(doc json.RawMessage) (string, error) {
	if len(doc) == 0 || bytes.Equal(doc, []byte("null")) {
		return "", nil
	}
	return adf.Markdown(doc)
}

// hidden are the types of custom field that Jira keeps for itself, and that mean nothing to a person.
var hidden = []string{
	"gh-lexo-rank", "jsw-issue-color", "gh-epic-color", // how boards order and colour issues
	"devsummarycf", // branches and pull requests, in a format of its own
	"timeinstatus", "firstresponsedate",
}

// customFields returns the custom fields with a value that can be shown simply.
func customFields(in apiIssue) (map[string]any, error) {
	var all map[string]any
	if err := json.Unmarshal(in.Fields, &all); err != nil {
		return nil, err
	}
	used := map[string]int{}
	for id := range all {
		used[in.Names[id]]++
	}
	out := map[string]any{}
	for id, v := range all {
		_, kind, _ := strings.Cut(in.Schema[id].Custom, ":")
		if !strings.HasPrefix(id, "customfield_") || slices.Contains(hidden, kind) {
			continue
		}
		name := in.Names[id]
		if name == "" {
			name = id
		} else if used[name] > 1 {
			name += " (" + id + ")"
		}
		if v, ok := simplify(v); ok {
			out[name] = v
		}
	}
	return out, nil
}

// simplify reduces a field to text, a number, true or false, or a list of those.
func simplify(v any) (any, bool) {
	switch v := v.(type) {
	case string:
		return v, v != ""
	case float64, bool:
		return v, true
	case []any:
		var out []any
		for _, e := range v {
			if s, ok := simplify(e); ok {
				out = append(out, s)
			}
		}
		return out, len(out) > 0
	case map[string]any:
		if v["type"] == "doc" {
			b, err := json.Marshal(v)
			if err != nil {
				return nil, false
			}
			s, err := adf.Markdown(b)
			return s, err == nil && s != ""
		}
		for _, k := range []string{"displayName", "name", "value", "key"} {
			if s, ok := v[k].(string); ok && s != "" {
				if child, ok := v["child"].(map[string]any); ok { // a list whose choices have their own choices
					if c, ok := child["value"].(string); ok {
						s += " / " + c
					}
				}
				return s, true
			}
		}
	}
	return nil, false
}
