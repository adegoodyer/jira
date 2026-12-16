package jiratest

import (
	"cmp"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Field is a custom field.
type Field struct {
	ID, Name, Description string
	// Type is the last part of Jira's key for its type, such as select.
	Type            string
	Locked, Trashed bool
	Screens         int
	Contexts        []FieldContext
}

// FieldContext decides which projects and issue types a field is for; none of
// either means all of them.
type FieldContext struct {
	ID, Name, Description string
	Projects              []string // keys
	IssueTypes            []string // IDs
	Options               []Option
}

// Option is one of a select field's choices. One with no ID gets one when it's first seen.
type Option struct {
	ID, Value string
	Disabled  bool
}

// Options makes options with these values.
func Options(values ...string) []Option {
	var out []Option
	for _, v := range values {
		out = append(out, Option{Value: v})
	}
	return out
}

// next is a new ID, for something the fake makes.
func (site *Site) next() string {
	site.seq++
	return strconv.Itoa(5000 + site.seq)
}

// numbered gives a field's options their IDs.
func (site *Site) numbered(f *Field) {
	for i := range f.Contexts {
		for j := range f.Contexts[i].Options {
			if f.Contexts[i].Options[j].ID == "" {
				f.Contexts[i].Options[j].ID = site.next()
			}
		}
	}
}

const customType = "com.atlassian.jira.plugin.system.customfieldtypes:"

var searchers = map[string]string{"textfield": "textsearcher", "textarea": "textsearcher", "float": "exactnumber", "datepicker": "daterange",
	"datetime": "datetimerange", "select": "multiselectsearcher", "multiselect": "multiselectsearcher", "multicheckboxes": "multiselectsearcher",
	"radiobuttons": "multiselectsearcher", "userpicker": "userpickergroupsearcher", "multiuserpicker": "userpickergroupsearcher",
	"labels": "labelsearcher", "url": "exacttextsearcher"}

func (f Field) json() map[string]any {
	return map[string]any{"id": f.ID, "name": f.Name, "description": f.Description, "custom": true,
		"schema":      map[string]string{"type": "string", "custom": customType + f.Type},
		"searcherKey": customType + searchers[f.Type], "isLocked": f.Locked,
		"contextsCount": len(f.Contexts), "screensCount": f.Screens}
}

var systemFields = []map[string]any{
	{"id": "summary", "name": "Summary", "custom": false, "clauseNames": []string{"summary"}, "schema": map[string]string{"type": "string", "system": "summary"}},
	{"id": "priority", "name": "Priority", "custom": false, "clauseNames": []string{"priority"}, "schema": map[string]string{"type": "priority", "system": "priority"}},
}

func (site *Site) field(id string) *Field {
	for i := range site.Fields {
		if site.Fields[i].ID == id {
			return &site.Fields[i]
		}
	}
	return nil
}

func noField() (int, []byte) {
	return http.StatusNotFound, encode(map[string]any{"errorMessages": []string{"The custom field was not found."}, "errors": map[string]string{}})
}

func pageOf(site *Site, q url.Values, all []any) (int, []byte) {
	start, end := site.page(q.Get("startAt"), q.Get("maxResults"), len(all))
	return http.StatusOK, encode(map[string]any{"values": append([]any{}, all[start:end]...), "startAt": start, "total": len(all), "isLast": end == len(all)})
}

// fieldRead answers for fields, their contexts and their options.
func (s *Server) fieldRead(site *Site, rest string, q url.Values) (int, []byte) {
	switch rest {
	case "field":
		var all []any
		for _, f := range systemFields {
			all = append(all, f)
		}
		for _, f := range site.Fields {
			if !f.Trashed {
				all = append(all, f.json())
			}
		}
		return http.StatusOK, encode(all)
	case "field/search":
		if q.Get("type") != "custom" {
			s.t.Errorf("field search for %q", q.Get("type"))
		}
		var all []any
		fields := slices.Clone(site.Fields)
		slices.SortFunc(fields, func(a, b Field) int { return strings.Compare(a.Name, b.Name) })
		for _, f := range fields {
			text := strings.ToLower(f.Name + " " + f.Description)
			if !f.Trashed && strings.Contains(text, strings.ToLower(q.Get("query"))) {
				all = append(all, f.json())
			}
		}
		return pageOf(site, q, all)
	}
	parts := strings.Split(strings.TrimPrefix(rest, "field/"), "/")
	f := site.field(parts[0])
	if f == nil || len(parts) < 2 || parts[1] != "context" {
		return noField()
	}
	var all []any
	switch {
	case len(parts) == 2:
		for _, c := range f.Contexts {
			all = append(all, map[string]any{"id": c.ID, "name": c.Name, "description": c.Description,
				"isGlobalContext": len(c.Projects) == 0, "isAnyIssueType": len(c.IssueTypes) == 0})
		}
	case parts[2] == "projectmapping":
		for _, c := range f.Contexts {
			if len(c.Projects) == 0 {
				all = append(all, map[string]any{"contextId": c.ID, "isGlobalContext": true})
			}
			for _, p := range c.Projects {
				all = append(all, map[string]any{"contextId": c.ID, "projectId": site.projectID(p)})
			}
		}
	case parts[2] == "issuetypemapping":
		for _, c := range f.Contexts {
			if len(c.IssueTypes) == 0 {
				all = append(all, map[string]any{"contextId": c.ID, "isAnyIssueType": true})
			}
			for _, t := range c.IssueTypes {
				all = append(all, map[string]any{"contextId": c.ID, "issueTypeId": t})
			}
		}
	case len(parts) == 4 && parts[3] == "option":
		if !slices.Contains([]string{"select", "multiselect", "multicheckboxes", "radiobuttons"}, f.Type) {
			return badRequest("The custom field doesn't support options.")
		}
		i := slices.IndexFunc(f.Contexts, func(c FieldContext) bool { return c.ID == parts[2] })
		if i < 0 {
			return http.StatusNotFound, encode(map[string]any{"errorMessages": []string{"The context was not found."}})
		}
		site.numbered(f)
		for _, o := range f.Contexts[i].Options {
			all = append(all, map[string]any{"id": o.ID, "value": o.Value, "disabled": o.Disabled})
		}
	default:
		s.t.Errorf("unexpected request: GET %s", rest)
		return http.StatusNotFound, nil
	}
	return pageOf(site, q, all)
}

// fieldWrite makes, changes, trashes and restores fields, and adds options.
func (s *Server) fieldWrite(site *Site, method string, parts []string, body map[string]any) (int, []byte) {
	str := func(k string) string { v, _ := body[k].(string); return v }
	if method == http.MethodPost && len(parts) == 1 {
		kind, ok := strings.CutPrefix(str("type"), customType)
		switch {
		case str("name") == "":
			return fieldErrors(map[string]string{"name": "The custom field name can't be empty."})
		case !ok || searchers[kind] == "":
			return fieldErrors(map[string]string{"type": "The custom field type is invalid."})
		case str("searcherKey") != customType+searchers[kind]:
			return fieldErrors(map[string]string{"searcherKey": "The searcher isn't valid for the field type."})
		}
		id := "customfield_" + strconv.Itoa(10100+len(site.Fields))
		site.Fields = append(site.Fields, Field{ID: id, Name: str("name"), Description: str("description"), Type: kind,
			Contexts: []FieldContext{{ID: strconv.Itoa(20100 + len(site.Fields)), Name: "Default Configuration Scheme for " + str("name")}}})
		return http.StatusCreated, encode(map[string]string{"id": id, "name": str("name")})
	}
	f := site.field(parts[1])
	if f == nil {
		return noField()
	}
	switch strings.Join(append([]string{method}, parts[2:]...), " ") {
	case "PUT":
		if f.Locked {
			return http.StatusForbidden, encode(map[string]any{"errorMessages": []string{"Locked fields can't be changed."}})
		}
		f.Name = cmp.Or(str("name"), f.Name)
		if d, ok := body["description"].(string); ok {
			f.Description = d
		}
		return http.StatusNoContent, nil
	case "POST trash":
		if f.Locked {
			return badRequest("Locked fields can't be moved to the trash.")
		}
		f.Trashed = true
		return http.StatusNoContent, nil
	case "POST restore":
		if !f.Trashed {
			return badRequest("The custom field isn't in the trash.")
		}
		f.Trashed = false
		return http.StatusNoContent, nil
	}
	if len(parts) >= 3 && parts[2] == "context" {
		return s.contextWrite(site, f, method, parts[3:], body)
	}
	s.t.Errorf("unexpected change: %s field/%s", method, strings.Join(parts[1:], "/"))
	return http.StatusNotFound, nil
}

func notFound(what string) (int, []byte) {
	return http.StatusNotFound, encode(map[string]any{"errorMessages": []string{"The " + what + " was not found."}, "errors": map[string]string{}})
}

func ids(v any) []string {
	list, _ := v.([]any)
	var out []string
	for _, x := range list {
		out = append(out, fmt.Sprint(x))
	}
	return out
}

// contextWrite makes, changes and deletes a field's contexts and their options, with
// the rules Jira has: one global context, and a project in only one context.
func (s *Server) contextWrite(site *Site, f *Field, method string, parts []string, body map[string]any) (int, []byte) {
	site.numbered(f)
	keyOf := func(id string) string {
		i := slices.IndexFunc(site.Projects, func(k string) bool { return site.projectID(k) == id })
		if i < 0 {
			return ""
		}
		return site.Projects[i]
	}
	// Two contexts conflict when both cover a project for an issue type, where every
	// project and every issue type count as values of their own, as Jira has it.
	orAll := func(list []string) []string {
		if len(list) == 0 {
			return []string{""}
		}
		return list
	}
	conflict := func(skip string, projects, types []string) (int, []byte) {
		ps, ts := orAll(projects), orAll(types)
		for _, o := range f.Contexts {
			if o.ID == skip {
				continue
			}
			for _, p := range orAll(o.Projects) {
				for _, t := range orAll(o.IssueTypes) {
					if !slices.Contains(ps, p) || !slices.Contains(ts, t) {
						continue
					}
					if p == "" && t == "" {
						return badRequest("Conflict between context " + o.ID + " and new context: both cover all projects for all issue types.")
					}
					return badRequest("Conflict between context " + o.ID + " and new context: both cover projects [" + site.projectID(p) + "] for issue types [" + t + "].")
				}
			}
		}
		return 0, nil
	}
	types := func(list []string) (int, []byte) {
		for _, t := range list {
			if !slices.ContainsFunc(site.Types, func(x Type) bool { return x.ID == t && x.Project == "" }) {
				return badRequest("The issue type " + t + " can't be used: it doesn't exist or belongs to a team-managed project.")
			}
		}
		return 0, nil
	}
	if len(parts) == 0 && method == http.MethodPost {
		c := FieldContext{ID: site.next(), Name: fmt.Sprint(body["name"]), IssueTypes: ids(body["issueTypeIds"])}
		c.Description, _ = body["description"].(string)
		for _, id := range ids(body["projectIds"]) {
			key := keyOf(id)
			if key == "" || strings.Contains(site.ProjectInfo[key], `"next-gen"`) {
				return badRequest("These projects were not found: " + id + ".") // as Jira says of a team-managed one
			}
			c.Projects = append(c.Projects, key)
		}
		if code, b := types(c.IssueTypes); code != 0 {
			return code, b
		}
		if code, b := conflict("", c.Projects, c.IssueTypes); code != 0 {
			return code, b
		}
		f.Contexts = append(f.Contexts, c)
		return http.StatusCreated, encode(map[string]string{"id": c.ID, "name": c.Name})
	}
	i := slices.IndexFunc(f.Contexts, func(c FieldContext) bool { return len(parts) > 0 && c.ID == parts[0] })
	if i < 0 {
		return notFound("context")
	}
	cx := &f.Contexts[i]
	route := method + " " + strings.Join(parts[1:], "/")
	if len(parts) == 3 && parts[1] == "option" && parts[2] != "move" {
		route = method + " option/{id}"
	}
	switch route {
	case "PUT ":
		if v, ok := body["name"].(string); ok {
			cx.Name = v
		}
		if v, ok := body["description"].(string); ok {
			cx.Description = v
		}
		return http.StatusNoContent, nil
	case "DELETE ":
		f.Contexts = slices.Delete(f.Contexts, i, i+1)
		return http.StatusNoContent, nil
	case "PUT project", "POST project/remove":
		for _, id := range ids(body["projectIds"]) {
			key := keyOf(id)
			switch {
			case key == "":
				return badRequest("These projects were not found: " + id + ".")
			case method == http.MethodPut:
				if code, b := conflict(cx.ID, []string{key}, cx.IssueTypes); code != 0 {
					return code, b
				}
				if !slices.Contains(cx.Projects, key) {
					cx.Projects = append(cx.Projects, key)
				}
			default:
				cx.Projects = slices.DeleteFunc(cx.Projects, func(k string) bool { return k == key })
			}
		}
		return http.StatusNoContent, nil
	case "PUT issuetype", "POST issuetype/remove":
		list := ids(body["issueTypeIds"])
		if code, b := types(list); code != 0 {
			return code, b
		}
		for _, t := range list {
			cx.IssueTypes = slices.DeleteFunc(cx.IssueTypes, func(x string) bool { return x == t })
			if method == http.MethodPut {
				cx.IssueTypes = append(cx.IssueTypes, t)
			}
		}
		return http.StatusNoContent, nil
	case "POST option":
		opts, _ := body["options"].([]any)
		var added []any
		for _, o := range opts {
			v := fmt.Sprint(o.(map[string]any)["value"])
			if slices.ContainsFunc(cx.Options, func(x Option) bool { return strings.EqualFold(x.Value, v) }) {
				return badRequest("The option '" + v + "' already exists.")
			}
			cx.Options = append(cx.Options, Option{ID: site.next(), Value: v})
			added = append(added, map[string]any{"id": cx.Options[len(cx.Options)-1].ID, "value": v})
		}
		return http.StatusOK, encode(map[string]any{"options": added})
	case "PUT option":
		opts, _ := body["options"].([]any)
		for _, o := range opts {
			m := o.(map[string]any)
			j := slices.IndexFunc(cx.Options, func(x Option) bool { return x.ID == fmt.Sprint(m["id"]) })
			if j < 0 {
				return notFound("option")
			}
			v := fmt.Sprint(m["value"])
			if slices.ContainsFunc(cx.Options, func(x Option) bool { return x.ID != cx.Options[j].ID && strings.EqualFold(x.Value, v) }) {
				return badRequest("The option '" + v + "' already exists.")
			}
			cx.Options[j].Value, cx.Options[j].Disabled = v, m["disabled"] == true
		}
		return http.StatusOK, nil
	case "DELETE option/{id}":
		j := slices.IndexFunc(cx.Options, func(x Option) bool { return x.ID == parts[2] })
		if j < 0 {
			return notFound("option")
		}
		cx.Options = slices.Delete(cx.Options, j, j+1)
		return http.StatusNoContent, nil
	case "PUT option/move":
		moving := ids(body["customFieldOptionIds"])
		var picked, rest []Option
		for _, o := range cx.Options {
			if slices.Contains(moving, o.ID) {
				picked = append(picked, o)
			} else {
				rest = append(rest, o)
			}
		}
		if len(picked) != len(moving) {
			return notFound("option")
		}
		at := len(rest)
		switch after, _ := body["after"].(string); {
		case after != "":
			if at = slices.IndexFunc(rest, func(o Option) bool { return o.ID == after }); at < 0 {
				return badRequest("The option to move after isn't in the context.")
			}
			at++
		case body["position"] == "First":
			at = 0
		case body["position"] != "Last":
			return badRequest("position or after is needed")
		}
		cx.Options = slices.Concat(rest[:at], picked, rest[at:])
		return http.StatusNoContent, nil
	}
	s.t.Errorf("unexpected change: %s context %s", method, strings.Join(parts, "/"))
	return http.StatusNotFound, nil
}
