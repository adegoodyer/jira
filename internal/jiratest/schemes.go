package jiratest

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// Scheme is a scheme of one kind: workflow, issue-type, issue-type-screen, screen,
// field-configuration, permission, notification or issue-security.
type Scheme struct {
	Kind, ID, Name string
	// Projects are the keys of the projects that use it.
	Projects []string
	// Uses are, for an issue type screen scheme, the screen schemes it uses, by ID.
	Uses []string
	// Moves are, for a workflow scheme, the IDs of statuses a project's issues are
	// in that its workflows don't have, which a switch to it has to move.
	Moves []string
}

var schemePaths = map[string]string{"workflowscheme": "workflow", "issuetypescheme": "issue-type", "issuetypescreenscheme": "issue-type-screen",
	"screenscheme": "screen", "fieldconfigurationscheme": "field-configuration", "permissionscheme": "permission",
	"notificationscheme": "notification", "issuesecurityschemes": "issue-security"}

var mappingKeys = map[string]string{"workflow": "workflowScheme", "issue-type": "issueTypeScheme", "issue-type-screen": "issueTypeScreenScheme",
	"field-configuration": "fieldConfigurationScheme"}

func (site *Site) schemesOf(kind string) []*Scheme {
	var out []*Scheme
	for i := range site.Schemes {
		if site.Schemes[i].Kind == kind {
			out = append(out, &site.Schemes[i])
		}
	}
	return out
}

func (site *Site) schemeFor(kind, project string) *Scheme {
	for _, s := range site.schemesOf(kind) {
		if slices.Contains(s.Projects, project) {
			return s
		}
	}
	return nil
}

func (site *Site) keyOf(idOrKey string) string {
	for _, k := range site.Projects {
		if k == idOrKey || site.projectID(k) == idOrKey {
			return k
		}
	}
	return ""
}

func schemeJSON(s *Scheme) map[string]any {
	return map[string]any{"id": number(s.ID), "name": s.Name, "description": ""}
}

// schemeRead answers for schemes, which projects use them, and tasks.
func (s *Server) schemeRead(site *Site, rest string, q url.Values) (int, []byte) {
	parts := strings.Split(rest, "/")
	if parts[0] == "task" {
		return http.StatusOK, encode(map[string]any{"id": parts[1], "status": "COMPLETE", "result": map[string]any{"projectId": 10000}})
	}
	kind := schemePaths[parts[0]]
	switch {
	case len(parts) == 1 && kind == "permission":
		var all []any
		for _, sc := range site.schemesOf(kind) {
			all = append(all, schemeJSON(sc))
		}
		return http.StatusOK, encode(map[string]any{"permissionSchemes": all})
	case len(parts) == 1 && kind == "issue-security":
		var all []any
		for _, sc := range site.schemesOf(kind) {
			all = append(all, schemeJSON(sc))
		}
		return http.StatusOK, encode(map[string]any{"issueSecuritySchemes": all})
	case len(parts) == 1:
		var all []any
		for _, sc := range site.schemesOf(kind) {
			all = append(all, schemeJSON(sc))
		}
		return pageOf(site, q, all)
	case rest == "issuetypescreenscheme/mapping":
		var all []any
		for _, sc := range site.schemesOf("issue-type-screen") {
			for _, u := range sc.Uses {
				all = append(all, map[string]string{"issueTypeScreenSchemeId": sc.ID, "screenSchemeId": u, "issueTypeId": "default"})
			}
		}
		return pageOf(site, q, all)
	case len(parts) == 2 && parts[1] == "project":
		all := []any{}
		for _, id := range q["projectId"] {
			if sc := site.schemeFor(kind, site.keyOf(id)); sc != nil {
				all = append(all, map[string]any{"projectIds": []string{id}, mappingKeys[kind]: schemeJSON(sc)})
			}
		}
		if kind == "workflow" { // not paged, as on Jira: the same values whatever startAt says
			return http.StatusOK, encode(map[string]any{"values": all})
		}
		return pageOf(site, q, all)
	}
	s.t.Errorf("unexpected request: GET %s", rest)
	return http.StatusNotFound, nil
}

// projectScheme answers for a project's permission, notification or issue security scheme.
func (site *Site) projectScheme(project, what string) (int, []byte) {
	kind := map[string]string{"permissionscheme": "permission", "notificationscheme": "notification", "issuesecuritylevelscheme": "issue-security"}[what]
	sc := site.schemeFor(kind, project)
	if sc == nil {
		return http.StatusNotFound, encode(map[string]any{"errorMessages": []string{"Security level for project " + project + " does not exist."}})
	}
	return http.StatusOK, encode(schemeJSON(sc))
}

// assign makes a project use a scheme of a kind.
func (site *Site) assign(kind, project, id string) (int, []byte) {
	i := slices.IndexFunc(site.Schemes, func(s Scheme) bool { return s.Kind == kind && s.ID == id })
	if i < 0 {
		return badRequest("The " + kind + " scheme " + id + " doesn't exist.")
	}
	if strings.Contains(site.ProjectInfo[project], `"next-gen"`) {
		return badRequest("Team-managed projects can't use shared schemes.")
	}
	for _, sc := range site.schemesOf(kind) {
		sc.Projects = slices.DeleteFunc(sc.Projects, func(k string) bool { return k == project })
	}
	site.Schemes[i].Projects = append(site.Schemes[i].Projects, project)
	return 0, nil
}

// schemeWrite assigns schemes to projects, and switches workflow schemes.
func (s *Server) schemeWrite(site *Site, method string, parts []string, body map[string]any) (int, []byte) {
	kind := schemePaths[parts[0]]
	switch {
	case method == http.MethodPut && len(parts) == 2 && parts[1] == "project":
		idKey := map[string]string{"issue-type": "issueTypeSchemeId", "issue-type-screen": "issueTypeScreenSchemeId", "field-configuration": "fieldConfigurationSchemeId"}[kind]
		if code, b := site.assign(kind, site.keyOf(fmt.Sprint(body["projectId"])), fmt.Sprint(body[idKey])); code != 0 {
			return code, b
		}
		return http.StatusNoContent, nil
	case method == http.MethodPost && strings.Join(parts, "/") == "workflowscheme/project/switch":
		key := site.keyOf(fmt.Sprint(body["projectId"]))
		target := fmt.Sprint(body["targetSchemeId"])
		i := slices.IndexFunc(site.Schemes, func(sc Scheme) bool { return sc.Kind == "workflow" && sc.ID == target })
		if i < 0 {
			return badRequest("The workflow scheme " + target + " doesn't exist.")
		}
		moved := map[string]bool{}
		overrides, _ := body["mappingsByIssueTypeOverride"].([]any)
		for _, o := range overrides {
			for _, m := range o.(map[string]any)["statusMappings"].([]any) {
				moved[fmt.Sprint(m.(map[string]any)["oldStatusId"])] = true
			}
		}
		for _, st := range site.Schemes[i].Moves {
			if !moved[st] { // Jira names the issue types, not the statuses
				return badRequest("Status mappings are required for issue type ID: 1.")
			}
		}
		if code, b := site.assign("workflow", key, target); code != 0 {
			return code, b
		}
		return http.StatusSeeOther, encode(map[string]string{"id": "9001"})
	}
	s.t.Errorf("unexpected change: %s %s", method, strings.Join(parts, "/"))
	return http.StatusNotFound, nil
}

// adminScheme says whether a request is about a kind of scheme only a Jira admin sees.
func adminScheme(path string) bool {
	for _, p := range []string{"workflowscheme", "issuetypescheme", "issuetypescreenscheme", "fieldconfigurationscheme", "notificationscheme", "issuesecurityschemes"} {
		if strings.HasPrefix(path, "/rest/api/3/"+p) {
			return true
		}
	}
	return false
}
