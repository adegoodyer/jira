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
	ID, Name   string
	Projects   []string // keys
	IssueTypes []string // IDs
	Options    []string // values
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
			all = append(all, map[string]any{"id": c.ID, "name": c.Name, "isGlobalContext": len(c.Projects) == 0, "isAnyIssueType": len(c.IssueTypes) == 0})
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
		for n, o := range f.Contexts[i].Options {
			all = append(all, map[string]any{"id": strconv.Itoa(5000 + n), "value": o, "disabled": false})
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
	if len(parts) == 5 && parts[2] == "context" && parts[4] == "option" && method == http.MethodPost {
		i := slices.IndexFunc(f.Contexts, func(c FieldContext) bool { return c.ID == parts[3] })
		if i < 0 {
			return http.StatusNotFound, encode(map[string]any{"errorMessages": []string{"The context was not found."}})
		}
		opts, _ := body["options"].([]any)
		var added []any
		for _, o := range opts {
			v := fmt.Sprint(o.(map[string]any)["value"])
			if slices.Contains(f.Contexts[i].Options, v) {
				return badRequest("The option '" + v + "' already exists.")
			}
			f.Contexts[i].Options = append(f.Contexts[i].Options, v)
			added = append(added, map[string]any{"id": strconv.Itoa(5000 + len(f.Contexts[i].Options) - 1), "value": v})
		}
		return http.StatusOK, encode(map[string]any{"options": added})
	}
	s.t.Errorf("unexpected change: %s field/%s", method, strings.Join(parts[1:], "/"))
	return http.StatusNotFound, nil
}
