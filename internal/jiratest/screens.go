package jiratest

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Screen is a screen, and its tabs in order.
type Screen struct {
	ID, Name string
	// Project is the key of the team-managed project it belongs to, or "".
	Project string
	Tabs    []Tab
}

// Tab is one of a screen's tabs, and its fields by ID, in order.
type Tab struct {
	ID, Name string
	Fields   []string
}

// ScreenScheme maps default, create, edit and view to screens, by ID.
type ScreenScheme struct {
	Name    string
	Screens map[string]string
}

func (site *Site) screen(id string) *Screen {
	for i := range site.Screens {
		if site.Screens[i].ID == id {
			return &site.Screens[i]
		}
	}
	return nil
}

// fieldName is a field's name, from the custom fields or Jira's own.
func (site *Site) fieldName(id string) (string, bool) {
	if f := site.field(id); f != nil {
		return f.Name, true
	}
	for _, f := range systemFields {
		if f["id"] == id {
			return fmt.Sprint(f["name"]), true
		}
	}
	return "", false
}

func number(id string) any {
	if n, err := strconv.Atoi(id); err == nil {
		return n
	}
	return id
}

// screenRead answers for screens, their tabs and fields, and screen schemes.
func (s *Server) screenRead(site *Site, rest string, q url.Values) (int, []byte) {
	parts := strings.Split(rest, "/")
	switch rest {
	case "screens":
		var all []any
		for _, sc := range site.Screens {
			if !strings.Contains(strings.ToLower(sc.Name), strings.ToLower(q.Get("queryString"))) {
				continue
			}
			out := map[string]any{"id": number(sc.ID), "name": sc.Name, "description": ""}
			if sc.Project != "" {
				out["scope"] = site.scope(sc.Project)
			}
			all = append(all, out)
		}
		return pageOf(site, q, all)
	case "screenscheme":
		var all []any
		for _, ss := range site.ScreenSchemes {
			screens := map[string]any{}
			for k, v := range ss.Screens {
				screens[k] = number(v)
			}
			all = append(all, map[string]any{"name": ss.Name, "screens": screens})
		}
		return pageOf(site, q, all)
	}
	sc := site.screen(parts[1])
	if sc == nil {
		return notFound("screen")
	}
	switch {
	case len(parts) == 3 && parts[2] == "tabs":
		var tabs []any
		for _, t := range sc.Tabs {
			tabs = append(tabs, map[string]any{"id": number(t.ID), "name": t.Name})
		}
		return http.StatusOK, encode(tabs)
	case len(parts) == 5 && parts[4] == "fields":
		i := slices.IndexFunc(sc.Tabs, func(t Tab) bool { return t.ID == parts[3] })
		if i < 0 {
			return notFound("tab")
		}
		fields := []any{}
		for _, f := range sc.Tabs[i].Fields {
			name, _ := site.fieldName(f)
			fields = append(fields, map[string]string{"id": f, "name": name})
		}
		return http.StatusOK, encode(fields)
	}
	s.t.Errorf("unexpected request: GET %s", rest)
	return http.StatusNotFound, nil
}

// screenWrite changes a screen's tabs and fields.
func (s *Server) screenWrite(site *Site, method string, parts []string, body map[string]any) (int, []byte) {
	sc := site.screen(parts[1])
	if sc == nil {
		return notFound("screen")
	}
	if len(parts) == 3 && method == http.MethodPost { // a new tab
		name := fmt.Sprint(body["name"])
		if slices.ContainsFunc(sc.Tabs, func(t Tab) bool { return strings.EqualFold(t.Name, name) }) {
			return badRequest("A screen tab with name " + name + " already exists.")
		}
		sc.Tabs = append(sc.Tabs, Tab{ID: site.next(), Name: name})
		return http.StatusOK, encode(map[string]any{"id": number(sc.Tabs[len(sc.Tabs)-1].ID), "name": name})
	}
	i := slices.IndexFunc(sc.Tabs, func(t Tab) bool { return len(parts) > 3 && t.ID == parts[3] })
	if i < 0 {
		return notFound("tab")
	}
	tab := &sc.Tabs[i]
	route := method + " " + strings.Join(parts[4:], "/")
	if len(parts) == 6 && parts[4] == "fields" {
		route = method + " fields/{id}"
	}
	if len(parts) == 7 {
		route = method + " fields/{id}/move"
	}
	if len(parts) == 6 && parts[4] == "move" {
		route = method + " move/{pos}"
	}
	switch route {
	case "PUT ":
		tab.Name = fmt.Sprint(body["name"])
		return http.StatusOK, encode(map[string]any{"id": number(tab.ID), "name": tab.Name})
	case "DELETE ":
		sc.Tabs = slices.Delete(sc.Tabs, i, i+1)
		return http.StatusNoContent, nil
	case "POST move/{pos}":
		pos, err := strconv.Atoi(parts[5])
		if err != nil || pos < 0 || pos >= len(sc.Tabs) {
			return badRequest("The position is out of range.")
		}
		t := *tab
		sc.Tabs = slices.Insert(slices.Delete(sc.Tabs, i, i+1), pos, t)
		return http.StatusNoContent, nil
	case "POST fields":
		id := fmt.Sprint(body["fieldId"])
		name, ok := site.fieldName(id)
		switch {
		case !ok:
			return badRequest("The field " + id + " doesn't exist.")
		case slices.ContainsFunc(sc.Tabs, func(t Tab) bool { return slices.Contains(t.Fields, id) }):
			return badRequest("Field " + id + " already exists on the screen.")
		}
		tab.Fields = append(tab.Fields, id)
		return http.StatusOK, encode(map[string]string{"id": id, "name": name})
	case "DELETE fields/{id}":
		j := slices.Index(tab.Fields, parts[5])
		if j < 0 {
			return badRequest("The field isn't on the tab.")
		}
		tab.Fields = slices.Delete(tab.Fields, j, j+1)
		return http.StatusNoContent, nil
	case "POST fields/{id}/move":
		j := slices.Index(tab.Fields, parts[5])
		if j < 0 {
			return badRequest("The field isn't on the tab.")
		}
		f := tab.Fields[j]
		rest := slices.Delete(slices.Clone(tab.Fields), j, j+1)
		at := len(rest)
		switch after, _ := body["after"].(string); {
		case after != "":
			k := slices.Index(rest, after)
			if k < 0 {
				return badRequest("The field to move after isn't on the tab.")
			}
			at = k + 1
		case body["position"] == "First":
			at = 0
		case body["position"] != "Last":
			return badRequest("position or after is needed")
		}
		tab.Fields = slices.Insert(rest, at, f)
		return http.StatusNoContent, nil
	}
	s.t.Errorf("unexpected change: %s screens/%s", method, strings.Join(parts[1:], "/"))
	return http.StatusNotFound, nil
}
