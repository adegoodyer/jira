package jira

import (
	"context"
	"encoding/json"
	"net/http"
)

// RawWorkflow is a workflow as Jira describes it, with everything an update has to
// send back.
type RawWorkflow struct {
	ID, Name, Description string
	Version               struct {
		ID            string `json:"id"`
		VersionNumber int    `json:"versionNumber"`
	}
	Scope struct {
		Type    string
		Project *struct{ ID string }
	}
	Statuses []struct {
		StatusReference    string
		Layout, Properties json.RawMessage
	}
	Transitions                                       []RawTransition
	StartPointLayout, LoopedTransitionContainerLayout json.RawMessage
}

// RawTransition is a transition as Jira describes it. Its rules are kept as Jira
// gives them.
type RawTransition struct {
	ID, Name, Description, Type, ToStatusReference string
	Links                                          []RawLink
	Actions, Validators, Triggers                  []json.RawMessage
	Conditions, TransitionScreen                   json.RawMessage
	Properties                                     map[string]string
}

type RawLink struct {
	FromStatusReference string `json:"fromStatusReference"`
	FromPort            *int   `json:"fromPort,omitempty"`
	ToPort              *int   `json:"toPort,omitempty"`
}

// RawStatus is a status as the workflows API describes it.
type RawStatus struct {
	ID, Name, Description string
	// StatusCategory is TODO, IN_PROGRESS or DONE.
	StatusCategory, StatusReference string
	Scope                           struct {
		Type    string
		Project *struct{ ID string }
	}
}

// ReadWorkflow returns a workflow in full, by ID, and the statuses it uses.
func (c *Client) ReadWorkflow(ctx context.Context, id string) (*RawWorkflow, []RawStatus, error) {
	var out struct {
		Workflows []RawWorkflow
		Statuses  []RawStatus
	}
	err := c.admin(ctx, http.MethodPost, "workflows", map[string]any{"workflowIds": []string{id}}, &out)
	if err != nil {
		return nil, nil, err
	}
	if len(out.Workflows) == 0 {
		return nil, nil, &Error{Host: c.Host, Status: http.StatusNotFound, Messages: []string{"there's no workflow " + id}, Explained: true}
	}
	return &out.Workflows[0], out.Statuses, nil
}

// AllStatuses returns every status, as the workflows API describes them, which is
// how new workflows have to name them.
func (c *Client) AllStatuses(ctx context.Context) ([]RawStatus, error) {
	var out []RawStatus
	err := pages(ctx, c, scopeJiraAdmin, "statuses/search", nil, 200, func(s RawStatus) { out = append(out, s) })
	return out, err
}

// WorkflowProblem is something Jira's validation found in a workflow.
type WorkflowProblem struct {
	// Level is ERROR or WARNING.
	Level, Code, Message string
	Status, Transition   string // references, where it's about one
	Rule                 string
}

func (c *Client) validateWorkflows(ctx context.Context, path string, payload map[string]any) ([]WorkflowProblem, error) {
	var out struct {
		Errors []struct {
			Level, Code, Message string
			ElementReference     *struct{ StatusReference, TransitionID, RuleID string }
		}
	}
	body := map[string]any{"payload": payload, "validationOptions": map[string]any{"levels": []string{"ERROR", "WARNING"}}}
	if err := c.send(ctx, request{method: http.MethodPost, scope: scopeJiraAdmin, path: path, body: body, out: &out}); err != nil {
		return nil, err
	}
	problems := []WorkflowProblem{}
	for _, e := range out.Errors {
		p := WorkflowProblem{Level: e.Level, Code: e.Code, Message: e.Message}
		if r := e.ElementReference; r != nil {
			p.Status, p.Transition, p.Rule = r.StatusReference, r.TransitionID, r.RuleID
		}
		problems = append(problems, p)
	}
	return problems, nil
}

// ValidateWorkflowUpdate asks Jira what's wrong with an update, without making it.
func (c *Client) ValidateWorkflowUpdate(ctx context.Context, payload map[string]any) ([]WorkflowProblem, error) {
	return c.validateWorkflows(ctx, "workflows/update/validation", payload)
}

// ValidateWorkflowCreate asks Jira what's wrong with a new workflow, without making it.
func (c *Client) ValidateWorkflowCreate(ctx context.Context, payload map[string]any) ([]WorkflowProblem, error) {
	return c.validateWorkflows(ctx, "workflows/create/validation", payload)
}

// UpdateWorkflows makes an update, and returns the workflows' new version numbers.
func (c *Client) UpdateWorkflows(ctx context.Context, payload map[string]any) error {
	return c.admin(ctx, http.MethodPost, "workflows/update", payload, nil)
}

// CreateWorkflows makes workflows, and returns their IDs.
func (c *Client) CreateWorkflows(ctx context.Context, payload map[string]any) ([]string, error) {
	var out struct{ Workflows []struct{ ID string } }
	err := c.admin(ctx, http.MethodPost, "workflows/create", payload, &out)
	var ids []string
	for _, w := range out.Workflows {
		ids = append(ids, w.ID)
	}
	return ids, err
}
