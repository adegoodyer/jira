package jira

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// IssueType is a kind of issue. Its field names are what --json prints, so they have
// to stay the same between releases.
type IssueType struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Subtask bool   `json:"subtask"`
	// Level is 1 for an epic, 0 for a story, task or bug, and -1 for a sub-task.
	Level int `json:"hierarchyLevel"`
}

// Field is a field an issue has, and what can go in it.
type Field struct {
	ID, Name   string
	Required   bool
	HasDefault bool
	// Type is the kind of value, such as number. For a list it's the kind of each one.
	Type    string
	List    bool
	Custom  string // the type of custom field, such as textarea
	Options []Option
}

type Option struct {
	ID, Name string
	Children []Option
}

type apiOption struct {
	ID, Name, Value string
	Children        []apiOption
}

type apiField struct {
	FieldID, Name   string
	Required        bool
	HasDefaultValue bool
	Schema          struct{ Type, Items, Custom string }
	AllowedValues   []apiOption
}

func (f apiField) field(id string) Field {
	_, custom, _ := strings.Cut(f.Schema.Custom, ":")
	out := Field{ID: id, Name: f.Name, Required: f.Required, HasDefault: f.HasDefaultValue, Type: f.Schema.Type, Custom: custom,
		Options: options(f.AllowedValues)}
	if f.Schema.Type == "array" {
		out.Type, out.List = f.Schema.Items, true
	}
	return out
}

func options(in []apiOption) []Option {
	var out []Option
	for _, o := range in {
		name := o.Value
		if name == "" {
			name = o.Name
		}
		out = append(out, Option{o.ID, name, options(o.Children)})
	}
	return out
}

// IssueTypes returns the types of issue that can be created in a project.
func (c *Client) IssueTypes(ctx context.Context, project string) ([]IssueType, error) {
	var out []IssueType
	for {
		var page struct {
			IssueTypes []IssueType
			Total      int
		}
		q := url.Values{"startAt": {strconv.Itoa(len(out))}, "maxResults": {"100"}}
		if err := c.get(ctx, "read:jira-work", "issue/createmeta/"+url.PathEscape(project)+"/issuetypes", q, &page); err != nil {
			return nil, err
		}
		out = append(out, page.IssueTypes...)
		if len(page.IssueTypes) == 0 || len(out) >= page.Total {
			return out, nil
		}
	}
}

// CreateFields returns the fields a new issue can have.
func (c *Client) CreateFields(ctx context.Context, project, typeID string) ([]Field, error) {
	var out []Field
	for {
		var page struct {
			Fields []apiField
			Total  int
		}
		q := url.Values{"startAt": {strconv.Itoa(len(out))}, "maxResults": {"100"}}
		path := "issue/createmeta/" + url.PathEscape(project) + "/issuetypes/" + url.PathEscape(typeID)
		if err := c.get(ctx, "read:jira-work", path, q, &page); err != nil {
			return nil, err
		}
		for _, f := range page.Fields {
			out = append(out, f.field(f.FieldID))
		}
		if len(page.Fields) == 0 || len(out) >= page.Total {
			return out, nil
		}
	}
}

// EditFields returns the fields of an issue that can be changed.
func (c *Client) EditFields(ctx context.Context, key string) ([]Field, error) {
	var in struct{ Fields map[string]apiField }
	err := c.get(ctx, "read:jira-work", "issue/"+url.PathEscape(key)+"/editmeta", nil, &in)
	return fieldList(in.Fields), err
}

func fieldList(in map[string]apiField) []Field {
	var out []Field
	for id, f := range in {
		out = append(out, f.field(id))
	}
	return out
}

// Create makes an issue and returns its key.
func (c *Client) Create(ctx context.Context, fields map[string]any) (string, error) {
	var out struct{ Key string }
	err := c.change(ctx, http.MethodPost, "issue", map[string]any{"fields": fields}, &out)
	return out.Key, err
}

// Change is what to change on an issue: whole fields, and things to add to or take from lists.
type Change struct {
	Fields map[string]any              `json:"fields,omitempty"`
	Update map[string][]map[string]any `json:"update,omitempty"`
}

func (c *Client) Edit(ctx context.Context, key string, change Change) error {
	return c.change(ctx, http.MethodPut, "issue/"+url.PathEscape(key), change, nil)
}

// Assign gives an issue to someone, or to nobody when id is "".
func (c *Client) Assign(ctx context.Context, key, id string) error {
	var who *string
	if id != "" {
		who = &id
	}
	return c.change(ctx, http.MethodPut, "issue/"+url.PathEscape(key)+"/assignee", map[string]*string{"accountId": who}, nil)
}

// Transition is a way from an issue's status to another.
type Transition struct {
	ID, Name, To string
	// Category is the new status's: todo, in-progress or done.
	Category string
	Fields   []Field
}

func (c *Client) Transitions(ctx context.Context, key string) ([]Transition, error) {
	var in struct {
		Transitions []struct {
			ID, Name string
			To       struct {
				Name           string
				StatusCategory struct{ Key string }
			}
			Fields map[string]apiField
		}
	}
	q := url.Values{"expand": {"transitions.fields"}}
	if err := c.get(ctx, "read:jira-work", "issue/"+url.PathEscape(key)+"/transitions", q, &in); err != nil {
		return nil, err
	}
	var out []Transition
	for _, t := range in.Transitions {
		out = append(out, Transition{t.ID, t.Name, t.To.Name, category(t.To.StatusCategory.Key), fieldList(t.Fields)})
	}
	return out, nil
}

func (c *Client) Move(ctx context.Context, key, transition string, change Change) error {
	body := struct {
		Transition struct {
			ID string `json:"id"`
		} `json:"transition"`
		Change
	}{Change: change}
	body.Transition.ID = transition
	return c.change(ctx, http.MethodPost, "issue/"+url.PathEscape(key)+"/transitions", body, nil)
}

// Comment adds a comment and returns its address.
func (c *Client) Comment(ctx context.Context, key string, body json.RawMessage) (string, error) {
	var out struct{ ID string }
	err := c.change(ctx, http.MethodPost, "issue/"+url.PathEscape(key)+"/comment", map[string]json.RawMessage{"body": body}, &out)
	return c.BrowseURL(key) + "?focusedCommentId=" + url.QueryEscape(out.ID), err
}

// Source is the part of an issue that's edited as text, with the description as Jira keeps it.
type Source struct {
	Summary        string
	Type           string
	Status         string
	StatusCategory string
	Assignee       *User
	Description    json.RawMessage
}

func (c *Client) Source(ctx context.Context, key string) (Source, error) {
	var in struct {
		Fields struct {
			Summary   string
			IssueType named
			Status    struct {
				Name           string
				StatusCategory struct{ Key string }
			}
			Assignee    *apiUser
			Description json.RawMessage
		}
	}
	q := url.Values{"fields": {"summary,issuetype,status,assignee,description"}}
	err := c.get(ctx, "read:jira-work", "issue/"+url.PathEscape(key), q, &in)
	f := in.Fields
	out := Source{f.Summary, f.IssueType.Name, f.Status.Name, category(f.Status.StatusCategory.Key), nil, f.Description}
	if f.Assignee != nil {
		u := f.Assignee.user()
		out.Assignee = &u
	}
	return out, err
}
