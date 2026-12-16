package jiratest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Version is one of a project's versions.
type Version struct {
	ID, Project, Name, Description string
	Start, Release                 string // dates, or "" for none
	Released, Archived, Overdue    bool
	// ToDo, InProgress and Done count the issues it's the fix version of; Affected
	// those it's an affected version of.
	ToDo, InProgress, Done, Affected int
}

// Component is one of a project's components.
type Component struct {
	ID, Project, Name, Description string
	Lead                           *User
	Issues                         int
}

func (site *Site) projectID(key string) string {
	return strconv.Itoa(10000 + slices.Index(site.Projects, key))
}

func version(v Version, progress bool) map[string]any {
	out := map[string]any{"id": v.ID, "name": v.Name, "released": v.Released, "archived": v.Archived, "overdue": v.Overdue}
	for k, s := range map[string]string{"description": v.Description, "startDate": v.Start, "releaseDate": v.Release} {
		if s != "" {
			out[k] = s
		}
	}
	if progress {
		out["issuesStatusForFixVersion"] = map[string]int{"unmapped": 0, "toDo": v.ToDo, "inProgress": v.InProgress, "done": v.Done}
	}
	return out
}

func component(c Component) map[string]any {
	out := map[string]any{"id": c.ID, "name": c.Name, "issueCount": c.Issues}
	if c.Description != "" {
		out["description"] = c.Description
	}
	if c.Lead != nil {
		out["lead"] = user(*c.Lead)
	}
	return out
}

// projectRead answers for a project's versions and components.
func (s *Server) projectRead(site *Site, key, what string, q url.Values) (int, []byte) {
	if k := site.keyOf(key); k != "" {
		key = k // it can be the project's ID
	}
	if !slices.Contains(site.Projects, key) {
		return http.StatusNotFound, encode(map[string]any{"errorMessages": []string{"No project could be found with key '" + key + "'."}})
	}
	var all []map[string]any
	switch what {
	case "statuses":
		return site.projectStatuses(key)
	case "permissionscheme", "notificationscheme", "issuesecuritylevelscheme":
		return site.projectScheme(key, what)
	case "version":
		for _, v := range site.Versions {
			if v.Project == key {
				all = append(all, version(v, q.Get("expand") == "issuesstatus"))
			}
		}
	case "component":
		for _, c := range site.Components {
			if c.Project == key {
				all = append(all, component(c))
			}
		}
	default:
		s.t.Errorf("unexpected request for project %s: %s", key, what)
		return http.StatusNotFound, nil
	}
	start, end := site.page(q.Get("startAt"), q.Get("maxResults"), len(all))
	return http.StatusOK, encode(map[string]any{"values": append([]map[string]any{}, all[start:end]...), "startAt": start,
		"total": len(all), "isLast": end == len(all)})
}

func (s *Server) versionRead(site *Site, rest string) (int, []byte) {
	id, sub, _ := strings.Cut(strings.TrimPrefix(rest, "version/"), "/")
	i := slices.IndexFunc(site.Versions, func(v Version) bool { return v.ID == id })
	if i < 0 {
		return http.StatusNotFound, encode(map[string]any{"errorMessages": []string{"Could not find version for id '" + id + "'"}})
	}
	v := site.Versions[i]
	if sub == "relatedIssueCounts" {
		return http.StatusOK, encode(map[string]int{"issuesFixedCount": v.ToDo + v.InProgress + v.Done, "issuesAffectedCount": v.Affected})
	}
	return http.StatusOK, encode(version(v, false))
}

func badRequest(msg string) (int, []byte) {
	return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{msg}, "errors": map[string]string{}})
}

// projectWrite makes, changes and deletes versions and components.
func (s *Server) projectWrite(site *Site, method string, parts []string, q url.Values, body map[string]any) (int, []byte) {
	if site.NotProjectAdmin && (method == http.MethodDelete || len(parts) == 3 && parts[2] == "removeAndSwap") {
		// A 400, as Jira answers it, though it's not the request's fault.
		return badRequest("This user does not have permission to complete this operation.")
	}
	str := func(k string) (string, bool) { v, ok := body[k].(string); return v, ok }
	switch {
	case method == http.MethodPost && len(parts) == 1 && parts[0] == "version":
		pid := fmt.Sprint(body["projectId"])
		p := slices.IndexFunc(site.Projects, func(k string) bool { return site.projectID(k) == pid })
		if p < 0 {
			return badRequest("Project must be specified to create a version.")
		}
		v := Version{ID: strconv.Itoa(800 + len(site.Versions)), Project: site.Projects[p]}
		if code, b := site.changeVersion(&v, body); code != 0 {
			return code, b
		}
		site.Versions = append(site.Versions, v)
		return http.StatusCreated, encode(version(v, false))
	case parts[0] == "version":
		i := slices.IndexFunc(site.Versions, func(v Version) bool { return v.ID == parts[1] })
		if i < 0 {
			return http.StatusNotFound, encode(map[string]any{"errorMessages": []string{"Could not find version for id '" + parts[1] + "'"}})
		}
		if method == http.MethodPut && len(parts) == 2 {
			v := site.Versions[i]
			if code, b := site.changeVersion(&v, body); code != 0 {
				return code, b
			}
			site.Versions[i] = v
			return http.StatusOK, encode(version(v, false))
		}
		if method == http.MethodPost && len(parts) == 3 && parts[2] == "removeAndSwap" {
			for _, k := range []string{"moveFixIssuesTo", "moveAffectedIssuesTo"} {
				if to, ok := body[k]; ok && !slices.ContainsFunc(site.Versions, func(v Version) bool { return v.ID == fmt.Sprint(to) }) {
					return badRequest("The version to move issues to doesn't exist")
				}
			}
			site.Versions = slices.Delete(site.Versions, i, i+1)
			return http.StatusNoContent, nil
		}
	case method == http.MethodPost && len(parts) == 1 && parts[0] == "component":
		project, _ := str("project")
		name, _ := str("name")
		switch {
		case !slices.Contains(site.Projects, project):
			return badRequest("A project id must be specified for this operation.")
		case name == "":
			return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{}, "errors": map[string]string{"name": "The component name must not be empty."}})
		case slices.ContainsFunc(site.Components, func(c Component) bool { return c.Project == project && strings.EqualFold(c.Name, name) }):
			return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{}, "errors": map[string]string{"name": "A component with the name " + name + " already exists in this project."}})
		}
		c := Component{ID: strconv.Itoa(600 + len(site.Components)), Project: project, Name: name}
		c.Description, _ = str("description")
		if id, ok := str("leadAccountId"); ok {
			u := slices.IndexFunc(site.Users, func(u User) bool { return u.ID == id })
			if u < 0 {
				return badRequest("The user does not exist")
			}
			c.Lead = &site.Users[u]
		}
		site.Components = append(site.Components, c)
		return http.StatusCreated, encode(component(c))
	case method == http.MethodDelete && parts[0] == "component" && len(parts) == 2:
		i := slices.IndexFunc(site.Components, func(c Component) bool { return c.ID == parts[1] })
		if i < 0 {
			return http.StatusNotFound, encode(map[string]any{"errorMessages": []string{"The component with id " + parts[1] + " does not exist."}})
		}
		if to := q.Get("moveIssuesTo"); to != "" && !slices.ContainsFunc(site.Components, func(c Component) bool { return c.ID == to }) {
			return badRequest("The component to move issues to doesn't exist")
		}
		site.Components = slices.Delete(site.Components, i, i+1)
		return http.StatusNoContent, nil
	}
	s.t.Errorf("unexpected change: %s %s", method, strings.Join(parts, "/"))
	return http.StatusNotFound, nil
}

var versionURL = regexp.MustCompile(`^https://` + regexp.QuoteMeta(Gateway) + `/ex/jira/([^/]+)/rest/api/3/version/([0-9]+)$`)

// changeVersion applies a version's fields from a request, as Jira checks them.
func (site *Site) changeVersion(v *Version, body map[string]any) (int, []byte) {
	for k, to := range map[string]*string{"name": &v.Name, "description": &v.Description, "startDate": &v.Start, "releaseDate": &v.Release} {
		if s, ok := body[k].(string); ok {
			*to = s
		}
	}
	if v.Name == "" {
		return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{}, "errors": map[string]string{"name": "You must specify a valid version name"}})
	}
	for _, other := range site.Versions {
		if other.ID != v.ID && other.Project == v.Project && strings.EqualFold(other.Name, v.Name) {
			return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{}, "errors": map[string]string{"name": "A version with this name already exists in this project."}})
		}
	}
	if r, ok := body["released"].(bool); ok {
		v.Released = r
	}
	if to, ok := body["moveUnfixedIssuesTo"]; ok {
		// Jira takes the other version's address, as it gives it.
		m := versionURL.FindStringSubmatch(fmt.Sprint(to))
		i := -1
		if m != nil && m[1] == site.CloudID {
			i = slices.IndexFunc(site.Versions, func(o Version) bool { return o.ID == m[2] })
		}
		if i < 0 {
			return badRequest("moveUnfixedIssuesTo: not a version's address: " + fmt.Sprint(to))
		}
		site.Versions[i].ToDo += v.ToDo + v.InProgress
		v.ToDo, v.InProgress = 0, 0
	}
	return 0, nil
}

// Templates are the project templates the fake knows, and the type each makes.
var Templates = map[string]string{
	"com.pyxis.greenhopper.jira:gh-simplified-agility-scrum":     "software",
	"com.pyxis.greenhopper.jira:gh-simplified-agility-kanban":    "software",
	"com.pyxis.greenhopper.jira:gh-simplified-scrum-classic":     "software",
	"com.pyxis.greenhopper.jira:gh-simplified-kanban-classic":    "software",
	"com.pyxis.greenhopper.jira:gh-simplified-basic":             "software",
	"com.atlassian.servicedesk:simplified-it-service-management": "service_desk",
}

var projectKey = regexp.MustCompile(`^[A-Z][A-Z0-9]+$`)

func fieldErrors(errs map[string]string) (int, []byte) {
	return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{}, "errors": errs})
}

// projectAdmin makes, changes, deletes and restores projects.
func (s *Server) projectAdmin(site *Site, method string, parts []string, q url.Values, body map[string]any) (int, []byte) {
	str := func(k string) string { v, _ := body[k].(string); return v }
	switch {
	case method == http.MethodPost && len(parts) == 1:
		key, name := str("key"), str("name")
		switch {
		case !projectKey.MatchString(key):
			return fieldErrors(map[string]string{"projectKey": "Project keys must start with an uppercase letter, followed by one or more uppercase alphanumeric characters."})
		case slices.Contains(site.Projects, key) || slices.Contains(site.Trash, key):
			return fieldErrors(map[string]string{"projectKey": "Project '" + key + "' uses this project key."})
		case Templates[str("projectTemplateKey")] != str("projectTypeKey"):
			return fieldErrors(map[string]string{"projectType": "An invalid project type was specified."})
		case !slices.ContainsFunc(site.Users, func(u User) bool { return u.ID == str("leadAccountId") }) && site.Me.ID != str("leadAccountId"):
			return fieldErrors(map[string]string{"projectLead": "You must specify a valid project lead."})
		}
		for k := range site.ProjectInfo {
			if strings.Contains(site.ProjectInfo[k], `"name":`+string(encode(name))) {
				return fieldErrors(map[string]string{"projectName": "A project with that name already exists."})
			}
		}
		site.Projects = append(site.Projects, key)
		if site.ProjectInfo == nil {
			site.ProjectInfo = map[string]string{}
		}
		style := "classic"
		if strings.Contains(str("projectTemplateKey"), "agility") {
			style = "next-gen"
		}
		site.ProjectInfo[key] = string(encode(map[string]any{"id": site.projectID(key), "key": key, "name": name, "style": style,
			"projectTypeKey": str("projectTypeKey"), "description": str("description"), "lead": map[string]string{"accountId": str("leadAccountId")}}))
		return http.StatusCreated, encode(map[string]any{"id": site.projectID(key), "key": key})
	case !slices.Contains(site.Projects, parts[1]) && (len(parts) != 3 || !slices.Contains(site.Trash, parts[1])):
		return http.StatusNotFound, encode(map[string]any{"errorMessages": []string{"No project could be found with key '" + parts[1] + "'."}})
	case method == http.MethodPut && len(parts) == 3 && parts[2] == "permissionscheme":
		if code, b := site.assign("permission", parts[1], fmt.Sprint(body["id"])); code != 0 {
			return code, b
		}
		return http.StatusOK, nil
	case method == http.MethodPut && len(parts) == 2 && body["notificationScheme"] != nil:
		if code, b := site.assign("notification", parts[1], fmt.Sprint(body["notificationScheme"])); code != 0 {
			return code, b
		}
		return http.StatusOK, site.project(s.t, parts[1])
	case method == http.MethodPut && len(parts) == 2:
		var info map[string]any
		_ = json.Unmarshal(site.project(s.t, parts[1]), &info)
		for in, out := range map[string]string{"name": "name", "description": "description"} {
			if v, ok := body[in]; ok {
				info[out] = v
			}
		}
		if v, ok := body["leadAccountId"]; ok {
			info["lead"] = map[string]any{"accountId": v}
		}
		if site.ProjectInfo == nil {
			site.ProjectInfo = map[string]string{}
		}
		site.ProjectInfo[parts[1]] = string(encode(info))
		return http.StatusOK, encode(info)
	case method == http.MethodDelete && len(parts) == 2:
		if q.Get("enableUndo") != "true" {
			s.t.Errorf("a project deleted for good")
		}
		site.Projects = slices.DeleteFunc(site.Projects, func(k string) bool { return k == parts[1] })
		site.Trash = append(site.Trash, parts[1])
		return http.StatusNoContent, nil
	case method == http.MethodPost && len(parts) == 3 && parts[2] == "restore":
		if !slices.Contains(site.Trash, parts[1]) {
			return badRequest("The project " + parts[1] + " isn't in the trash or archived.")
		}
		site.Trash = slices.DeleteFunc(site.Trash, func(k string) bool { return k == parts[1] })
		site.Projects = append(site.Projects, parts[1])
		return http.StatusOK, site.project(s.t, parts[1])
	}
	s.t.Errorf("unexpected change: %s %s", method, strings.Join(parts, "/"))
	return http.StatusNotFound, nil
}
