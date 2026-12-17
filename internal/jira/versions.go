package jira

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// Progress counts a version's issues by how far along they are.
type Progress struct {
	ToDo       int `json:"toDo"`
	InProgress int `json:"inProgress"`
	Done       int `json:"done"`
}

// apiVersion is a version as Jira names its fields, which Version doesn't.
type apiVersion struct {
	ID, Name, Description       string
	Released, Archived, Overdue bool
	StartDate, ReleaseDate      *string
	IssuesStatusForFixVersion   *struct{ Unmapped, ToDo, InProgress, Done int }
}

func (in apiVersion) version() Version {
	v := Version{ID: in.ID, Name: in.Name, Description: in.Description, Released: in.Released, Archived: in.Archived,
		Overdue: in.Overdue, StartDate: in.StartDate, ReleaseDate: in.ReleaseDate}
	if s := in.IssuesStatusForFixVersion; s != nil {
		v.Progress = &Progress{ToDo: s.ToDo + s.Unmapped, InProgress: s.InProgress, Done: s.Done}
	}
	return v
}

// Versions returns a project's versions in the order Jira keeps them, with how far
// along each one's issues are.
func (c *Client) Versions(ctx context.Context, project string) ([]Version, error) {
	out := []Version{}
	q := url.Values{"expand": {"issuesstatus"}, "orderBy": {"sequence"}, "maxResults": {"100"}}
	for {
		var page struct {
			IsLast bool
			Values []apiVersion
		}
		q.Set("startAt", strconv.Itoa(len(out)))
		if err := c.get(ctx, "read:jira-work", "project/"+url.PathEscape(project)+"/version", q, &page); err != nil {
			return nil, err
		}
		for _, v := range page.Values {
			out = append(out, v.version())
		}
		if page.IsLast || len(page.Values) == 0 {
			return out, nil
		}
	}
}

// ProjectID is a project's number, which some requests need in place of its key.
func (c *Client) ProjectID(ctx context.Context, key string) (string, error) {
	var in struct{ ID string }
	err := c.get(ctx, "read:jira-work", "project/"+url.PathEscape(key), nil, &in)
	return in.ID, err
}

// VersionChange is what to set on a version; nil leaves something as it is.
type VersionChange struct {
	Name, Description, StartDate, ReleaseDate *string
	Released                                  *bool
	// MoveUnfinishedTo is the ID of the version a release moves unfinished issues to.
	MoveUnfinishedTo string
}

func (c *Client) versionBody(ch VersionChange) map[string]any {
	out := map[string]any{}
	for k, v := range map[string]*string{"name": ch.Name, "description": ch.Description, "startDate": ch.StartDate, "releaseDate": ch.ReleaseDate} {
		if v != nil {
			out[k] = *v
		}
	}
	if ch.Released != nil {
		out["released"] = *ch.Released
	}
	if ch.MoveUnfinishedTo != "" {
		// Jira takes the other version's address, not its ID.
		out["moveUnfixedIssuesTo"] = c.apiURL("/rest/api/3/version/" + url.PathEscape(ch.MoveUnfinishedTo))
	}
	return out
}

// apiURL is the address Jira gives for something at path, as some requests want.
func (c *Client) apiURL(path string) string {
	if c.Gateway {
		return gateway + url.PathEscape(c.CloudID) + path
	}
	return "https://" + c.Host + path
}

const scopeProjectAdmin = "manage:jira-project"

func (c *Client) CreateVersion(ctx context.Context, projectID string, ch VersionChange) (Version, error) {
	body := c.versionBody(ch)
	body["projectId"] = projectID
	var out apiVersion
	err := c.send(ctx, request{method: http.MethodPost, scope: scopeProjectAdmin, path: "version", body: body, out: &out, changes: true})
	return out.version(), err
}

func (c *Client) UpdateVersion(ctx context.Context, id string, ch VersionChange) (Version, error) {
	var out apiVersion
	err := c.send(ctx, request{method: http.MethodPut, scope: scopeProjectAdmin, path: "version/" + url.PathEscape(id), body: c.versionBody(ch), out: &out, changes: true})
	return out.version(), err
}

// VersionUse counts the issues a version is set on.
type VersionUse struct{ Fixed, Affected int }

func (c *Client) VersionUse(ctx context.Context, id string) (VersionUse, error) {
	var in struct{ IssuesFixedCount, IssuesAffectedCount int }
	err := c.get(ctx, "read:jira-work", "version/"+url.PathEscape(id)+"/relatedIssueCounts", nil, &in)
	return VersionUse{in.IssuesFixedCount, in.IssuesAffectedCount}, err
}

// DeleteVersion deletes a version. Issues it's set on can move to another, by ID, or
// lose it when that's "".
func (c *Client) DeleteVersion(ctx context.Context, id, moveTo string) error {
	body := map[string]any{}
	if moveTo != "" {
		n, err := strconv.Atoi(moveTo)
		if err != nil {
			return err
		}
		body["moveFixIssuesTo"], body["moveAffectedIssuesTo"] = n, n
	}
	return c.send(ctx, request{method: http.MethodPost, scope: scopeProjectAdmin, path: "version/" + url.PathEscape(id) + "/removeAndSwap",
		body: body, changes: true})
}

type apiComponent struct {
	ID, Name, Description string
	Lead                  *apiUser
	IssueCount            int
}

func (in apiComponent) component() Component {
	out := Component{ID: in.ID, Name: in.Name, Description: in.Description, Issues: in.IssueCount}
	if in.Lead != nil {
		u := in.Lead.user()
		out.Lead = &u
	}
	return out
}

// Components returns a project's components, with how many issues each is on.
func (c *Client) Components(ctx context.Context, project string) ([]Component, error) {
	out := []Component{}
	q := url.Values{"maxResults": {"100"}}
	for {
		var page struct {
			IsLast bool
			Values []apiComponent
		}
		q.Set("startAt", strconv.Itoa(len(out)))
		if err := c.get(ctx, "read:jira-work", "project/"+url.PathEscape(project)+"/component", q, &page); err != nil {
			return nil, err
		}
		for _, in := range page.Values {
			out = append(out, in.component())
		}
		if page.IsLast || len(page.Values) == 0 {
			return out, nil
		}
	}
}

// CreateComponent makes a component; lead is an account ID, or "" for none.
func (c *Client) CreateComponent(ctx context.Context, project, name, description, lead string) (Component, error) {
	body := map[string]any{"project": project, "name": name}
	if description != "" {
		body["description"] = description
	}
	if lead != "" {
		body["leadAccountId"] = lead
	}
	var out apiComponent
	err := c.send(ctx, request{method: http.MethodPost, scope: scopeProjectAdmin, path: "component", body: body, out: &out, changes: true})
	return out.component(), err
}

// DeleteComponent deletes a component. Its issues can move to another, by ID, or lose
// it when that's "".
func (c *Client) DeleteComponent(ctx context.Context, id, moveTo string) error {
	path := "component/" + url.PathEscape(id)
	if moveTo != "" {
		path += "?" + url.Values{"moveIssuesTo": {moveTo}}.Encode()
	}
	return c.send(ctx, request{method: http.MethodDelete, scope: scopeProjectAdmin, path: path, changes: true})
}
