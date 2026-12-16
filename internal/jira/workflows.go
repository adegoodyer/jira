package jira

import (
	"cmp"
	"context"
	"net/url"
	"strconv"
	"strings"
)

// Status is what --json prints, so its field names have to stay the same between releases.
type Status struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Category is todo, in-progress or done.
	Category string `json:"category"`
	// Project is the key of the team-managed project it belongs to, or "" for one
	// the whole site can use.
	Project string `json:"project"`
}

// Workflow is what --json prints, so its field names have to stay the same between releases.
type Workflow struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Project is the key of the team-managed project it belongs to, or "" for one
	// the whole site can use.
	Project     string               `json:"project"`
	Statuses    []Status             `json:"statuses"`
	Transitions []WorkflowTransition `json:"transitions"`
	// UsedBy are the keys of the projects that use it, when asked for.
	UsedBy []string `json:"usedBy,omitempty"`
}

// WorkflowTransition is a way between a workflow's statuses. Its field names are what
// --json prints, so they have to stay the same between releases.
type WorkflowTransition struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// From are the statuses it starts from: empty for any, or only "create" for the
	// way a new issue gets its first status.
	From []string `json:"from"`
	To   string   `json:"to"`
}

// workflowCategory turns the new API's status categories into the ones used elsewhere.
func workflowCategory(c string) string {
	switch c {
	case "TODO":
		return "todo"
	case "IN_PROGRESS":
		return "in-progress"
	case "DONE":
		return "done"
	}
	return strings.ToLower(c)
}

// Statuses returns every status on the site.
func (c *Client) Statuses(ctx context.Context) ([]Status, error) {
	var in []struct {
		ID, Name, Description string
		StatusCategory        struct{ Key string }
		Scope                 *struct{ Project struct{ ID string } }
	}
	if err := c.get(ctx, "read:jira-work", "status", nil, &in); err != nil {
		return nil, err
	}
	keys, _, err := c.idNames(ctx)
	if err != nil {
		return nil, err
	}
	out := []Status{}
	for _, s := range in {
		st := Status{ID: s.ID, Name: s.Name, Description: s.Description, Category: category(s.StatusCategory.Key)}
		if s.Scope != nil {
			st.Project = keys[s.Scope.Project.ID]
		}
		out = append(out, st)
	}
	return out, nil
}

// ProjectStatuses returns the statuses a project's issues can have, once each.
func (c *Client) ProjectStatuses(ctx context.Context, key string) ([]Status, error) {
	var in []struct {
		Statuses []struct {
			ID, Name, Description string
			StatusCategory        struct{ Key string }
		}
	}
	if err := c.get(ctx, "read:jira-work", "project/"+url.PathEscape(key)+"/statuses", nil, &in); err != nil {
		return nil, err
	}
	out := []Status{}
	seen := map[string]bool{}
	for _, t := range in {
		for _, s := range t.Statuses {
			if !seen[s.ID] {
				seen[s.ID] = true
				out = append(out, Status{ID: s.ID, Name: s.Name, Description: s.Description, Category: category(s.StatusCategory.Key)})
			}
		}
	}
	return out, nil
}

type apiWorkflow struct {
	ID, Name, Description string
	Scope                 struct {
		Type    string
		Project struct{ ID string }
	}
	Statuses    []struct{ StatusReference string }
	Transitions []struct {
		ID, Name, Type, ToStatusReference string
		Links                             []struct{ FromStatusReference string }
	}
}

type apiWorkflowStatus struct {
	ID, Name, Description, StatusCategory, StatusReference string
}

// workflow turns a workflow from the API into a Workflow, naming its statuses.
func workflow(in apiWorkflow, statuses map[string]apiWorkflowStatus, keys map[string]string) Workflow {
	status := func(ref string) Status {
		s := statuses[ref]
		return Status{ID: s.ID, Name: cmp.Or(s.Name, ref), Description: s.Description, Category: workflowCategory(s.StatusCategory)}
	}
	out := Workflow{ID: in.ID, Name: in.Name, Description: in.Description, Statuses: []Status{}, Transitions: []WorkflowTransition{}}
	if in.Scope.Type == "PROJECT" {
		out.Project = cmp.Or(keys[in.Scope.Project.ID], in.Scope.Project.ID)
	}
	for _, s := range in.Statuses {
		st := status(s.StatusReference)
		st.Project = out.Project
		out.Statuses = append(out.Statuses, st)
	}
	for _, t := range in.Transitions {
		tr := WorkflowTransition{ID: t.ID, Name: t.Name, From: []string{}, To: status(t.ToStatusReference).Name}
		switch t.Type {
		case "INITIAL":
			tr.From = []string{"create"}
		case "DIRECTED":
			for _, l := range t.Links {
				tr.From = append(tr.From, status(l.FromStatusReference).Name)
			}
		}
		out.Transitions = append(out.Transitions, tr)
	}
	return out
}

// Workflows returns the workflows whose names have query in them, or all of them
// when it's "", with their statuses and transitions.
func (c *Client) Workflows(ctx context.Context, query string) ([]Workflow, error) {
	keys, _, err := c.idNames(ctx)
	if err != nil {
		return nil, err
	}
	out := []Workflow{}
	q := url.Values{"expand": {"values.transitions"}, "maxResults": {"50"}}
	if query != "" {
		q.Set("queryString", query)
	}
	for {
		var page struct {
			IsLast   bool
			Values   []apiWorkflow
			Statuses []apiWorkflowStatus
		}
		q.Set("startAt", strconv.Itoa(len(out)))
		if err := c.get(ctx, scopeJiraAdmin, "workflows/search", q, &page); err != nil {
			return nil, err
		}
		statuses := map[string]apiWorkflowStatus{}
		for _, s := range page.Statuses {
			statuses[s.StatusReference] = s
		}
		for _, w := range page.Values {
			out = append(out, workflow(w, statuses, keys))
		}
		if page.IsLast || len(page.Values) == 0 {
			return out, nil
		}
	}
}

// WorkflowUsers returns the keys of the projects that use a workflow.
func (c *Client) WorkflowUsers(ctx context.Context, id string) ([]string, error) {
	keys, _, err := c.idNames(ctx)
	if err != nil {
		return nil, err
	}
	out := []string{}
	q := url.Values{}
	for {
		var page struct {
			Projects struct {
				NextPageToken *string
				Values        []struct{ ID string }
			}
		}
		if err := c.get(ctx, scopeJiraAdmin, "workflow/"+url.PathEscape(id)+"/projectUsages", q, &page); err != nil {
			return nil, err
		}
		for _, p := range page.Projects.Values {
			out = append(out, cmp.Or(keys[p.ID], p.ID))
		}
		if page.Projects.NextPageToken == nil || *page.Projects.NextPageToken == "" {
			return out, nil
		}
		q.Set("nextPageToken", *page.Projects.NextPageToken)
	}
}
