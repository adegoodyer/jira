package jira

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
)

// Screen is what --json prints, so its field names have to stay the same between releases.
type Screen struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Project is the key of the team-managed project it belongs to, or "".
	Project string      `json:"project"`
	Tabs    []ScreenTab `json:"tabs,omitempty"`
	// UsedIn names the screen schemes that use it, and for what, when asked for.
	UsedIn []ScreenUse `json:"usedIn,omitempty"`
}

type ScreenTab struct {
	ID     string        `json:"id"`
	Name   string        `json:"name"`
	Fields []ScreenField `json:"fields"`
}

type ScreenField struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ScreenUse is a screen scheme that uses a screen: for default, create, edit or view.
type ScreenUse struct {
	Scheme string `json:"scheme"`
	For    string `json:"for"`
}

// flexID reads an ID Jira gives as a number in some places and a string in others.
type flexID string

func (f *flexID) UnmarshalJSON(b []byte) error {
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*f = flexID(n.String())
	return nil
}

const scopeScreens = "manage:jira-project"

func screenPath(screen string) string { return "screens/" + url.PathEscape(screen) }

func tabPath(screen, tab string) string { return screenPath(screen) + "/tabs/" + url.PathEscape(tab) }

// Screens returns the screens whose names have query in them, or all of them when it's "".
func (c *Client) Screens(ctx context.Context, query string) ([]Screen, error) {
	keys, _, err := c.idNames(ctx)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if query != "" {
		q.Set("queryString", query)
	}
	out := []Screen{}
	err = pages(ctx, c, scopeScreens, "screens", q, 100, func(in struct {
		ID                flexID
		Name, Description string
		Scope             *struct {
			Type    string
			Project *struct{ ID string }
		}
	}) {
		s := Screen{ID: string(in.ID), Name: in.Name, Description: in.Description}
		if in.Scope != nil && in.Scope.Project != nil {
			s.Project = keys[in.Scope.Project.ID]
		}
		out = append(out, s)
	})
	return out, err
}

// ScreenTabs returns a screen's tabs, in order, with their fields.
func (c *Client) ScreenTabs(ctx context.Context, screen string) ([]ScreenTab, error) {
	var tabs []struct {
		ID   flexID
		Name string
	}
	if err := c.get(ctx, scopeScreens, screenPath(screen)+"/tabs", nil, &tabs); err != nil {
		return nil, err
	}
	out := []ScreenTab{}
	for _, t := range tabs {
		var fields []ScreenField
		if err := c.get(ctx, scopeScreens, tabPath(screen, string(t.ID))+"/fields", nil, &fields); err != nil {
			return nil, err
		}
		out = append(out, ScreenTab{ID: string(t.ID), Name: t.Name, Fields: append([]ScreenField{}, fields...)})
	}
	return out, nil
}

// ScreenUses returns the screen schemes that use a screen.
func (c *Client) ScreenUses(ctx context.Context, screen string) ([]ScreenUse, error) {
	out := []ScreenUse{}
	err := pages(ctx, c, scopeScreens, "screenscheme", nil, 100, func(in struct {
		Name    string
		Screens map[string]flexID
	}) {
		for _, kind := range []string{"default", "create", "edit", "view"} {
			if id, ok := in.Screens[kind]; ok && string(id) == screen {
				out = append(out, ScreenUse{Scheme: in.Name, For: kind})
			}
		}
	})
	return out, err
}

func (c *Client) screenChange(ctx context.Context, method, path string, body, out any) error {
	return c.send(ctx, request{method: method, scope: scopeScreens, path: path, body: body, out: out, changes: true})
}

// AddScreenField puts a field at the end of a tab.
func (c *Client) AddScreenField(ctx context.Context, screen, tab, field string) error {
	return c.screenChange(ctx, http.MethodPost, tabPath(screen, tab)+"/fields", map[string]string{"fieldId": field}, nil)
}

func (c *Client) RemoveScreenField(ctx context.Context, screen, tab, field string) error {
	return c.screenChange(ctx, http.MethodDelete, tabPath(screen, tab)+"/fields/"+url.PathEscape(field), nil, nil)
}

// MoveScreenField moves a field within its tab: after another field, or First or Last.
func (c *Client) MoveScreenField(ctx context.Context, screen, tab, field, position, after string) error {
	body := map[string]string{"position": position}
	if after != "" {
		body = map[string]string{"after": after}
	}
	return c.screenChange(ctx, http.MethodPost, tabPath(screen, tab)+"/fields/"+url.PathEscape(field)+"/move", body, nil)
}

// AddScreenTab adds a tab at the end, and returns its ID.
func (c *Client) AddScreenTab(ctx context.Context, screen, name string) (string, error) {
	var out struct{ ID flexID }
	err := c.screenChange(ctx, http.MethodPost, screenPath(screen)+"/tabs", map[string]string{"name": name}, &out)
	return string(out.ID), err
}

func (c *Client) RenameScreenTab(ctx context.Context, screen, tab, name string) error {
	return c.screenChange(ctx, http.MethodPut, tabPath(screen, tab), map[string]string{"name": name}, nil)
}

// RemoveScreenTab removes a tab, and the fields on it from the screen.
func (c *Client) RemoveScreenTab(ctx context.Context, screen, tab string) error {
	return c.screenChange(ctx, http.MethodDelete, tabPath(screen, tab), nil, nil)
}

// MoveScreenTab puts a tab at a position, from 0.
func (c *Client) MoveScreenTab(ctx context.Context, screen, tab string, pos int) error {
	return c.screenChange(ctx, http.MethodPost, tabPath(screen, tab)+"/move/"+strconv.Itoa(pos), nil, nil)
}

// TabOf finds the tab a field is on, if it's on the screen.
func TabOf(tabs []ScreenTab, field string) (ScreenTab, bool) {
	for _, t := range tabs {
		if slices.ContainsFunc(t.Fields, func(f ScreenField) bool { return f.ID == field }) {
			return t, true
		}
	}
	return ScreenTab{}, false
}
