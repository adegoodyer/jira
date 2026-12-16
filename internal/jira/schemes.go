package jira

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// SchemeKinds are the kinds of scheme a project uses, by the names this program
// gives them, in the order they're shown.
var SchemeKinds = []string{"workflow", "issue-type", "issue-type-screen", "screen", "field-configuration", "permission", "notification", "issue-security"}

// Scheme is what --json prints, so its field names have to stay the same between releases.
type Scheme struct {
	Kind        string `json:"kind"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// UsedBy are the keys of the projects that use it, or for a screen scheme the
	// issue type screen schemes, by name.
	UsedBy []string `json:"usedBy"`
}

type schemeKind struct {
	list string // where they're listed
	// mapping is where a project's scheme is found for several projects at once, and
	// key the field that holds the scheme; "" where it's one project at a time.
	mapping, key string
	scope        string
}

var schemeKinds = map[string]schemeKind{
	"workflow":            {"workflowscheme", "workflowscheme/project", "workflowScheme", scopeJiraAdmin},
	"issue-type":          {"issuetypescheme", "issuetypescheme/project", "issueTypeScheme", scopeJiraAdmin},
	"issue-type-screen":   {"issuetypescreenscheme", "issuetypescreenscheme/project", "issueTypeScreenScheme", scopeJiraAdmin},
	"screen":              {"screenscheme", "", "", scopeScreens},
	"field-configuration": {"fieldconfigurationscheme", "fieldconfigurationscheme/project", "fieldConfigurationScheme", scopeJiraAdmin},
	"permission":          {"permissionscheme", "", "", "read:jira-work"},
	"notification":        {"notificationscheme", "", "", scopeJiraAdmin},
	"issue-security":      {"issuesecurityschemes", "", "", scopeJiraAdmin},
}

type apiScheme struct {
	ID                flexID
	Name, Description string
}

// Schemes returns every scheme of a kind, with the projects that use each, out of
// projects, whose IDs map to their keys.
func (c *Client) Schemes(ctx context.Context, kind string, projects map[string]string) ([]Scheme, error) {
	k, ok := schemeKinds[kind]
	if !ok {
		return nil, fmt.Errorf("there's no kind of scheme %q", kind)
	}
	var in []apiScheme
	var err error
	switch kind {
	case "permission":
		var out struct{ PermissionSchemes []apiScheme }
		err = c.get(ctx, k.scope, k.list, nil, &out)
		in = out.PermissionSchemes
	case "issue-security":
		var out struct{ IssueSecuritySchemes []apiScheme }
		err = c.get(ctx, k.scope, k.list, nil, &out)
		in = out.IssueSecuritySchemes
	default:
		err = pages(ctx, c, k.scope, k.list, nil, 50, func(s apiScheme) { in = append(in, s) })
	}
	if err != nil {
		return nil, err
	}
	users, err := c.schemeUsers(ctx, kind, projects)
	if err != nil {
		return nil, err
	}
	out := []Scheme{}
	for _, s := range in {
		out = append(out, Scheme{Kind: kind, ID: string(s.ID), Name: s.Name, Description: s.Description, UsedBy: append([]string{}, users[string(s.ID)]...)})
	}
	return out, nil
}

// schemeUsers maps each scheme of a kind to the projects that use it.
func (c *Client) schemeUsers(ctx context.Context, kind string, projects map[string]string) (map[string][]string, error) {
	users := map[string][]string{}
	if kind == "screen" { // screen schemes are used by issue type screen schemes, not projects
		names := map[string]string{}
		err := pages(ctx, c, scopeJiraAdmin, "issuetypescreenscheme", nil, 50, func(s apiScheme) { names[string(s.ID)] = s.Name })
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		err = pages(ctx, c, scopeJiraAdmin, "issuetypescreenscheme/mapping", nil, 50, func(m struct{ IssueTypeScreenSchemeID, ScreenSchemeID string }) {
			if !seen[m.IssueTypeScreenSchemeID+"/"+m.ScreenSchemeID] {
				seen[m.IssueTypeScreenSchemeID+"/"+m.ScreenSchemeID] = true
				users[m.ScreenSchemeID] = append(users[m.ScreenSchemeID], names[m.IssueTypeScreenSchemeID])
			}
		})
		return users, err
	}
	for id, key := range projects {
		s, err := c.ProjectScheme(ctx, kind, id)
		if err != nil {
			return nil, err
		}
		if s != nil {
			users[s.ID] = append(users[s.ID], key)
		}
	}
	for id := range users {
		slices.Sort(users[id])
	}
	return users, nil
}

// ProjectScheme returns a project's scheme of a kind, by the project's ID, or nil when
// it uses none, or Jira's default.
func (c *Client) ProjectScheme(ctx context.Context, kind, projectID string) (*Scheme, error) {
	k := schemeKinds[kind]
	switch kind {
	case "permission", "notification", "issue-security":
		path := map[string]string{"permission": "permissionscheme", "notification": "notificationscheme", "issue-security": "issuesecuritylevelscheme"}[kind]
		var in apiScheme
		err := c.get(ctx, "read:jira-work", "project/"+url.PathEscape(projectID)+"/"+path, nil, &in)
		if IsStatus(err, http.StatusNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return &Scheme{Kind: kind, ID: string(in.ID), Name: in.Name, Description: in.Description}, nil
	case "screen":
		return nil, nil
	}
	var found *Scheme
	err := pages(ctx, c, k.scope, k.mapping, url.Values{"projectId": {projectID}}, 50, func(m map[string]any) {
		s, _ := m[k.key].(map[string]any)
		if s != nil {
			found = &Scheme{Kind: kind, ID: fmt.Sprint(s["id"]), Name: fmt.Sprint(s["name"]), Description: fmt.Sprint(s["description"])}
			if id, ok := s["id"].(float64); ok {
				found.ID = strconv.Itoa(int(id))
			}
		}
	})
	return found, err
}

// StatusMove is where a project's issues in a status go when its workflow scheme
// changes, by status ID.
type StatusMove struct{ From, To string }

// AssignScheme makes a project use a scheme. A workflow scheme can need moves for
// issues whose statuses the new workflows don't have; the switch is a task, which
// this waits for.
func (c *Client) AssignScheme(ctx context.Context, kind, projectKey, projectID, schemeID string, moves []StatusMove, issueTypes []string) error {
	k := schemeKinds[kind]
	n, _ := strconv.Atoi(schemeID)
	switch kind {
	case "permission":
		return c.send(ctx, request{method: http.MethodPut, scope: "manage:jira-project", path: "project/" + url.PathEscape(projectKey) + "/permissionscheme",
			body: map[string]int{"id": n}, changes: true})
	case "notification":
		return c.send(ctx, request{method: http.MethodPut, scope: "manage:jira-project", path: "project/" + url.PathEscape(projectKey),
			body: map[string]int{"notificationScheme": n}, changes: true})
	case "workflow":
		body := map[string]any{"projectId": projectID, "targetSchemeId": schemeID}
		if len(moves) > 0 {
			var byType []any
			for _, t := range issueTypes {
				var m []map[string]string
				for _, mv := range moves {
					m = append(m, map[string]string{"oldStatusId": mv.From, "newStatusId": mv.To})
				}
				byType = append(byType, map[string]any{"issueTypeId": t, "statusMappings": m})
			}
			body["mappingsByIssueTypeOverride"] = byType
		}
		var task struct{ ID string }
		if err := c.send(ctx, request{method: http.MethodPost, scope: k.scope, path: "workflowscheme/project/switch", body: body, out: &task, changes: true}); err != nil {
			return err
		}
		return c.waitTask(ctx, task.ID)
	case "issue-type", "issue-type-screen", "field-configuration":
		idKey := map[string]string{"issue-type": "issueTypeSchemeId", "issue-type-screen": "issueTypeScreenSchemeId",
			"field-configuration": "fieldConfigurationSchemeId"}[kind]
		return c.send(ctx, request{method: http.MethodPut, scope: k.scope, path: k.mapping,
			body: map[string]string{idKey: schemeID, "projectId": projectID}, changes: true})
	}
	return fmt.Errorf("a project's %s scheme can't be changed here", kind)
}

// waitTask waits for one of Jira's background tasks to end, and says how it went.
func (c *Client) waitTask(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	for wait := time.Second; ; wait = min(wait*2, 5*time.Second) {
		var t struct {
			Status, Message string
			Result          json.RawMessage // what's in it depends on the task
		}
		if err := c.get(ctx, "read:jira-work", "task/"+url.PathEscape(id), nil, &t); err != nil {
			return err
		}
		switch t.Status {
		case "COMPLETE":
			return nil
		case "FAILED", "CANCELLED", "DEAD":
			return &Error{Host: c.Host, Status: http.StatusConflict, Explained: true,
				Messages: []string{"Jira's task " + strings.ToLower(t.Status) + ": " + strings.TrimSpace(t.Message+" "+string(t.Result))}}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w; Jira's task %s goes on without us", ctx.Err(), id)
		case <-time.After(wait):
		}
	}
}
