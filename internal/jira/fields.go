package jira

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// FieldInfo is a field as an admin sees it. Its field names are what --json prints,
// so they have to stay the same between releases.
type FieldInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Custom      bool   `json:"custom"`
	Description string `json:"description"`
	// Type is the kind of field, such as select, or Jira's own key for one this
	// program has no name for.
	Type string `json:"type"`
	// TypeKey is Jira's key for the type of a custom field.
	TypeKey  string `json:"typeKey,omitempty"`
	Searcher string `json:"searcher,omitempty"`
	// Locked fields belong to Jira or an app, and can't be changed.
	Locked   bool `json:"locked"`
	Contexts int  `json:"contexts"`
	Screens  int  `json:"screens"`
	// JQL is how a search names it.
	JQL string `json:"jql"`
}

const customPrefix = "com.atlassian.jira.plugin.system.customfieldtypes:"

// FieldTypes are the kinds of custom field that can be made, by the names this
// program gives them, with Jira's key and the searcher that makes it searchable.
var FieldTypes = map[string][2]string{
	"text":        {"textfield", "textsearcher"},
	"paragraph":   {"textarea", "textsearcher"},
	"number":      {"float", "exactnumber"},
	"date":        {"datepicker", "daterange"},
	"datetime":    {"datetime", "datetimerange"},
	"select":      {"select", "multiselectsearcher"},
	"multiselect": {"multiselect", "multiselectsearcher"},
	"checkboxes":  {"multicheckboxes", "multiselectsearcher"},
	"radio":       {"radiobuttons", "multiselectsearcher"},
	"user":        {"userpicker", "userpickergroupsearcher"},
	"users":       {"multiuserpicker", "userpickergroupsearcher"},
	"labels":      {"labels", "labelsearcher"},
	"url":         {"url", "exacttextsearcher"},
}

// HasOptions says whether a kind of field takes its values from a list of options.
func HasOptions(kind string) bool {
	switch kind {
	case "select", "multiselect", "checkboxes", "radio":
		return true
	}
	return false
}

// fieldType names a custom field's type as FieldTypes does, or gives Jira's own
// name for it.
func fieldType(key string) string {
	if short, ok := strings.CutPrefix(key, customPrefix); ok {
		for name, t := range FieldTypes {
			if t[0] == short {
				return name
			}
		}
		return short
	}
	_, short, _ := strings.Cut(key, ":")
	return short
}

type apiFieldInfo struct {
	ID, Name, Description, SearcherKey string
	Custom, IsLocked                   bool
	ContextsCount, ScreensCount        int
	ClauseNames                        []string
	Schema                             struct{ Type, System, Custom string }
}

func (in apiFieldInfo) info(custom bool) FieldInfo {
	out := FieldInfo{ID: in.ID, Name: in.Name, Custom: custom, Description: in.Description, Type: in.Schema.Type,
		Searcher: fieldType(in.SearcherKey), Locked: in.IsLocked || !custom, Contexts: in.ContextsCount, Screens: in.ScreensCount}
	if custom {
		out.Type, out.TypeKey = fieldType(in.Schema.Custom), in.Schema.Custom
		out.JQL = "cf[" + strings.TrimPrefix(in.ID, "customfield_") + "]"
	} else if len(in.ClauseNames) > 0 {
		out.JQL = in.ClauseNames[0]
	}
	return out
}

// CustomFields returns the custom fields whose names or descriptions have query in
// them, or all of them when it's "", by name.
func (c *Client) CustomFields(ctx context.Context, query string) ([]FieldInfo, error) {
	out := []FieldInfo{}
	q := url.Values{"type": {"custom"}, "orderBy": {"name"}, "maxResults": {"100"},
		"expand": {"searcherKey,isLocked,contextsCount,screensCount"}}
	if query != "" {
		q.Set("query", query)
	}
	for {
		var page struct {
			IsLast bool
			Values []apiFieldInfo
		}
		q.Set("startAt", strconv.Itoa(len(out)))
		if err := c.get(ctx, "read:jira-work", "field/search", q, &page); err != nil {
			return nil, err
		}
		for _, f := range page.Values {
			out = append(out, f.info(true))
		}
		if page.IsLast || len(page.Values) == 0 {
			return out, nil
		}
	}
}

// SystemFields returns Jira's own fields, which can't be changed.
func (c *Client) SystemFields(ctx context.Context) ([]FieldInfo, error) {
	var in []apiFieldInfo
	if err := c.get(ctx, "read:jira-work", "field", nil, &in); err != nil {
		return nil, err
	}
	out := []FieldInfo{}
	for _, f := range in {
		if !f.Custom {
			out = append(out, f.info(false))
		}
	}
	return out, nil
}

// Context decides which projects and issue types a custom field is for. Its field
// names are what --json prints, so they have to stay the same between releases.
type Context struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Projects are their keys, or empty for every project.
	Projects []string `json:"projects"`
	// IssueTypes are their names, or empty for every type.
	IssueTypes []string      `json:"issueTypes"`
	Options    []FieldOption `json:"options"`
}

type FieldOption struct {
	ID       string `json:"id"`
	Value    string `json:"value"`
	Disabled bool   `json:"disabled"`
	// Parent is the ID of the option this is a choice under, in a cascading select.
	Parent string `json:"parent,omitempty"`
}

// pages reads every page of a list that pages with startAt and isLast, size at a
// time. A list without isLast or total isn't paged at all: some of Jira's aren't,
// and give the same values whatever startAt says.
func pages[T any](ctx context.Context, c *Client, scope, path string, q url.Values, size int, each func(T)) error {
	if q == nil {
		q = url.Values{}
	}
	q.Set("maxResults", strconv.Itoa(size))
	for start := 0; ; {
		q.Set("startAt", strconv.Itoa(start))
		var page struct {
			IsLast *bool
			Total  *int
			Values []T
		}
		if err := c.get(ctx, scope, path, q, &page); err != nil {
			return err
		}
		for _, v := range page.Values {
			each(v)
		}
		start += len(page.Values)
		switch {
		case page.IsLast == nil && page.Total == nil, len(page.Values) == 0:
			return nil
		case page.IsLast != nil && *page.IsLast, page.Total != nil && start >= *page.Total:
			return nil
		}
	}
}

// Contexts returns a custom field's contexts, with the projects and issue types each
// is for, and its options when withOptions is set.
func (c *Client) Contexts(ctx context.Context, field string, withOptions bool) ([]Context, error) {
	base := "field/" + url.PathEscape(field) + "/context"
	var out []Context
	err := pages(ctx, c, scopeJiraAdmin, base, nil, 100, func(in struct{ ID, Name, Description string }) {
		out = append(out, Context{ID: in.ID, Name: in.Name, Description: in.Description, Projects: []string{}, IssueTypes: []string{}, Options: []FieldOption{}})
	})
	if err != nil || len(out) == 0 {
		return []Context{}, err
	}
	at := map[string]*Context{}
	for i := range out {
		at[out[i].ID] = &out[i]
	}
	projects, types, err := c.idNames(ctx)
	if err != nil {
		return nil, err
	}
	err = pages(ctx, c, scopeJiraAdmin, base+"/projectmapping", nil, 100, func(in struct{ ContextID, ProjectID string }) {
		if cx := at[in.ContextID]; cx != nil && in.ProjectID != "" {
			cx.Projects = append(cx.Projects, cmp.Or(projects[in.ProjectID], in.ProjectID))
		}
	})
	if err != nil {
		return nil, err
	}
	err = pages(ctx, c, scopeJiraAdmin, base+"/issuetypemapping", nil, 100, func(in struct{ ContextID, IssueTypeID string }) {
		if cx := at[in.ContextID]; cx != nil && in.IssueTypeID != "" {
			cx.IssueTypes = append(cx.IssueTypes, cmp.Or(types[in.IssueTypeID], in.IssueTypeID))
		}
	})
	if err != nil || !withOptions {
		return out, err
	}
	for i := range out {
		err := pages(ctx, c, scopeJiraAdmin, base+"/"+url.PathEscape(out[i].ID)+"/option", nil, 100, func(in struct {
			ID, Value, OptionID string
			Disabled            bool
		}) {
			out[i].Options = append(out[i].Options, FieldOption{ID: in.ID, Value: in.Value, Disabled: in.Disabled, Parent: in.OptionID})
		})
		if IsStatus(err, http.StatusBadRequest) { // a kind of field that has no options
			return out, nil
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// idNames maps project and issue type IDs to their keys and names.
func (c *Client) idNames(ctx context.Context) (projects, types map[string]string, err error) {
	projects, types = map[string]string{}, map[string]string{}
	err = pages(ctx, c, "read:jira-work", "project/search", nil, 100, func(p struct{ ID, Key string }) { projects[p.ID] = p.Key })
	if err != nil {
		return nil, nil, err
	}
	var all []struct{ ID, Name string }
	if err := c.get(ctx, "read:jira-work", "issuetype", nil, &all); err != nil {
		return nil, nil, err
	}
	for _, t := range all {
		types[t.ID] = t.Name
	}
	return projects, types, nil
}

// CreateField makes a custom field of a kind FieldTypes names, and returns its ID.
func (c *Client) CreateField(ctx context.Context, name, description, kind string) (string, error) {
	t := FieldTypes[kind]
	body := map[string]any{"name": name, "type": customPrefix + t[0], "searcherKey": customPrefix + t[1]}
	if description != "" {
		body["description"] = description
	}
	var out struct{ ID string }
	err := c.send(ctx, request{method: http.MethodPost, scope: scopeJiraAdmin, path: "field", body: body, out: &out, changes: true})
	return out.ID, err
}

// AddOptions adds options to a field's context.
func (c *Client) AddOptions(ctx context.Context, field, contextID string, values []string) error {
	var opts []map[string]any
	for _, v := range values {
		opts = append(opts, map[string]any{"value": v, "disabled": false})
	}
	return c.send(ctx, request{method: http.MethodPost, scope: scopeJiraAdmin, changes: true,
		path: "field/" + url.PathEscape(field) + "/context/" + url.PathEscape(contextID) + "/option", body: map[string]any{"options": opts}})
}

// EditField changes a custom field's name or description; nil leaves one as it is.
func (c *Client) EditField(ctx context.Context, id string, name, description *string) error {
	body := map[string]any{}
	if name != nil {
		body["name"] = *name
	}
	if description != nil {
		body["description"] = *description
	}
	return c.send(ctx, request{method: http.MethodPut, scope: scopeJiraAdmin, path: "field/" + url.PathEscape(id), body: body, changes: true})
}

// TrashField moves a custom field to the trash, from which it can be restored for
// 60 days. Its values go with it.
func (c *Client) TrashField(ctx context.Context, id string) error {
	return c.send(ctx, request{method: http.MethodPost, scope: scopeJiraAdmin, path: "field/" + url.PathEscape(id) + "/trash", changes: true})
}

func (c *Client) RestoreField(ctx context.Context, id string) error {
	return c.send(ctx, request{method: http.MethodPost, scope: scopeJiraAdmin, path: "field/" + url.PathEscape(id) + "/restore", changes: true})
}

func contextPath(field, contextID string) string {
	return "field/" + url.PathEscape(field) + "/context/" + url.PathEscape(contextID)
}

func (c *Client) admin(ctx context.Context, method, path string, body, out any) error {
	return c.send(ctx, request{method: method, scope: scopeJiraAdmin, path: path, body: body, out: out, changes: true})
}

// UpdateOptions renames, disables or enables options, by ID.
func (c *Client) UpdateOptions(ctx context.Context, field, contextID string, opts []FieldOption) error {
	var body []map[string]any
	for _, o := range opts {
		body = append(body, map[string]any{"id": o.ID, "value": o.Value, "disabled": o.Disabled})
	}
	return c.admin(ctx, http.MethodPut, contextPath(field, contextID)+"/option", map[string]any{"options": body}, nil)
}

func (c *Client) DeleteOption(ctx context.Context, field, contextID, optionID string) error {
	return c.admin(ctx, http.MethodDelete, contextPath(field, contextID)+"/option/"+url.PathEscape(optionID), nil, nil)
}

// MoveOptions puts options first, last, or after another, by ID: position is First,
// Last or "".
func (c *Client) MoveOptions(ctx context.Context, field, contextID string, ids []string, position, after string) error {
	body := map[string]any{"customFieldOptionIds": ids}
	if after != "" {
		body["after"] = after
	} else {
		body["position"] = position
	}
	return c.admin(ctx, http.MethodPut, contextPath(field, contextID)+"/option/move", body, nil)
}

// CreateContext makes a context for projects and issue types, by ID; none of
// either means all of them. It returns the new context's ID.
func (c *Client) CreateContext(ctx context.Context, field, name, description string, projectIDs, typeIDs []string) (string, error) {
	body := map[string]any{"name": name, "projectIds": append([]string{}, projectIDs...), "issueTypeIds": append([]string{}, typeIDs...)}
	if description != "" {
		body["description"] = description
	}
	var out struct{ ID string }
	err := c.admin(ctx, http.MethodPost, "field/"+url.PathEscape(field)+"/context", body, &out)
	return out.ID, err
}

// EditContext changes a context's name or description; nil leaves one as it is.
func (c *Client) EditContext(ctx context.Context, field, contextID string, name, description *string) error {
	body := map[string]any{}
	if name != nil {
		body["name"] = *name
	}
	if description != nil {
		body["description"] = *description
	}
	return c.admin(ctx, http.MethodPut, contextPath(field, contextID), body, nil)
}

func (c *Client) DeleteContext(ctx context.Context, field, contextID string) error {
	return c.admin(ctx, http.MethodDelete, contextPath(field, contextID), nil, nil)
}

// ContextProjects adds projects to a context, or removes them, by ID.
func (c *Client) ContextProjects(ctx context.Context, field, contextID string, ids []string, add bool) error {
	if add {
		return c.admin(ctx, http.MethodPut, contextPath(field, contextID)+"/project", map[string]any{"projectIds": ids}, nil)
	}
	return c.admin(ctx, http.MethodPost, contextPath(field, contextID)+"/project/remove", map[string]any{"projectIds": ids}, nil)
}

// ContextTypes adds issue types to a context, or removes them, by ID.
func (c *Client) ContextTypes(ctx context.Context, field, contextID string, ids []string, add bool) error {
	if add {
		return c.admin(ctx, http.MethodPut, contextPath(field, contextID)+"/issuetype", map[string]any{"issueTypeIds": ids}, nil)
	}
	return c.admin(ctx, http.MethodPost, contextPath(field, contextID)+"/issuetype/remove", map[string]any{"issueTypeIds": ids}, nil)
}

// SiteIssueTypes returns the issue types every company-managed project can use, by
// name; a team-managed project's own types aren't among them.
func (c *Client) SiteIssueTypes(ctx context.Context) ([]IssueType, error) {
	var all []struct {
		IssueType
		Scope *struct{ Type string }
	}
	if err := c.get(ctx, "read:jira-work", "issuetype", nil, &all); err != nil {
		return nil, err
	}
	var out []IssueType
	for _, t := range all {
		if t.Scope == nil {
			out = append(out, t.IssueType)
		}
	}
	return out, nil
}
