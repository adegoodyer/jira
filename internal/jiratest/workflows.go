package jiratest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Status is a status issues can have.
type Status struct {
	ID, Name string
	// Unused is a status no project's workflow has yet, which the plain list leaves out.
	Unused bool
	// Category is new, indeterminate or done.
	Category string
	// Project is the key of the team-managed project it belongs to, or "".
	Project string
}

// Workflow is a workflow, its statuses by ID, and the projects that use it.
type Workflow struct {
	ID, Name, Description string
	Version               int
	// Raw is the workflow in full, once it's been changed; the rest is as it was.
	Raw map[string]any
	// FreshRuleIDs gives its rules new IDs on every read, as Jira does for its own
	// read-only workflows.
	FreshRuleIDs bool
	// Project is the key of the team-managed project it belongs to, or "".
	Project     string
	Statuses    []string
	Transitions []WorkflowTransition
	UsedBy      []string
}

// WorkflowTransition is a way between statuses, by ID. Type is INITIAL, GLOBAL (from
// any status) or DIRECTED (from those in From).
type WorkflowTransition struct {
	ID, Name, Type, To string
	From               []string
}

func (site *Site) status(id string) (Status, bool) {
	i := slices.IndexFunc(site.Statuses, func(s Status) bool { return s.ID == id })
	if i < 0 {
		return Status{}, false
	}
	return site.Statuses[i], true
}

var categories = map[string]string{"new": "TODO", "indeterminate": "IN_PROGRESS", "done": "DONE"}

func (site *Site) scope(project string) map[string]any {
	if project == "" {
		return map[string]any{"type": "GLOBAL"}
	}
	return map[string]any{"type": "PROJECT", "project": map[string]string{"id": site.projectID(project)}}
}

// workflowRead answers for statuses and workflows.
func (s *Server) workflowRead(site *Site, rest string, q url.Values) (int, []byte) {
	switch {
	case rest == "status":
		var all []map[string]any
		for _, st := range site.Statuses {
			if st.Unused {
				continue
			}
			out := map[string]any{"id": st.ID, "name": st.Name, "description": "", "statusCategory": map[string]string{"key": st.Category}}
			if st.Project != "" {
				out["scope"] = site.scope(st.Project)
			}
			all = append(all, out)
		}
		return http.StatusOK, encode(all)
	case rest == "workflows/search":
		if q.Get("expand") != "values.transitions" {
			s.t.Errorf("workflows searched without their transitions")
		}
		var values, statuses []any
		seen := map[string]bool{}
		for _, w := range site.Workflows {
			if !strings.Contains(strings.ToLower(w.Name), strings.ToLower(q.Get("queryString"))) {
				continue
			}
			var refs, trs []any
			for _, id := range w.Statuses {
				refs = append(refs, map[string]any{"statusReference": id})
				if st, ok := site.status(id); ok && !seen[id] {
					seen[id] = true
					statuses = append(statuses, map[string]any{"id": id, "name": st.Name, "statusCategory": categories[st.Category], "statusReference": id})
				}
			}
			for _, t := range w.Transitions {
				var links []any
				for _, f := range t.From {
					links = append(links, map[string]any{"fromStatusReference": f})
				}
				trs = append(trs, map[string]any{"id": t.ID, "name": t.Name, "type": t.Type, "toStatusReference": t.To, "links": links})
			}
			values = append(values, map[string]any{"id": w.ID, "name": w.Name, "description": w.Description,
				"scope": site.scope(w.Project), "statuses": refs, "transitions": trs})
		}
		start, end := site.page(q.Get("startAt"), q.Get("maxResults"), len(values))
		return http.StatusOK, encode(map[string]any{"values": append([]any{}, values[start:end]...), "statuses": statuses,
			"startAt": start, "total": len(values), "isLast": end == len(values)})
	case rest == "statuses/search":
		var all []any
		for _, st := range site.Statuses {
			all = append(all, site.rawStatus(st))
		}
		return pageOf(site, q, all)
	case strings.HasPrefix(rest, "workflow/") && strings.HasSuffix(rest, "/projectUsages"):
		id := strings.TrimSuffix(strings.TrimPrefix(rest, "workflow/"), "/projectUsages")
		i := slices.IndexFunc(site.Workflows, func(w Workflow) bool { return w.ID == id })
		if i < 0 {
			return notFound("workflow")
		}
		var values []any
		for _, p := range site.Workflows[i].UsedBy {
			values = append(values, map[string]string{"id": site.projectID(p)})
		}
		return http.StatusOK, encode(map[string]any{"workflowId": id, "projects": map[string]any{"values": values, "nextPageToken": nil}})
	}
	s.t.Errorf("unexpected request: GET %s", rest)
	return http.StatusNotFound, nil
}

// projectStatuses answers for the statuses a project's issues can have: those of the
// workflows it uses, for one issue type.
func (site *Site) projectStatuses(key string) (int, []byte) {
	var statuses []any
	for _, w := range site.Workflows {
		if !slices.Contains(w.UsedBy, key) {
			continue
		}
		for _, id := range w.Statuses {
			if st, ok := site.status(id); ok {
				statuses = append(statuses, map[string]any{"id": id, "name": st.Name, "statusCategory": map[string]string{"key": st.Category}})
			}
		}
	}
	return http.StatusOK, encode([]any{map[string]any{"name": "Task", "statuses": statuses}})
}

// raw is a workflow as the workflows API gives it in full. Once it's been updated,
// that's what's kept.
func (site *Site) raw(w *Workflow) map[string]any {
	if w.Raw != nil {
		return w.Raw
	}
	var statuses, transitions []any
	for _, id := range w.Statuses {
		statuses = append(statuses, map[string]any{"statusReference": id, "properties": map[string]any{}, "layout": map[string]any{"x": 1, "y": 2}})
	}
	for _, t := range w.Transitions {
		var links []any
		for _, f := range t.From {
			links = append(links, map[string]any{"fromStatusReference": f})
		}
		tr := map[string]any{"id": t.ID, "name": t.Name, "type": t.Type, "toStatusReference": t.To, "links": links,
			"properties": map[string]any{}, "actions": []any{}, "validators": []any{}, "triggers": []any{}}
		if t.Type == "GLOBAL" {
			rule := "00000000-0000-4000-8000-0000000000" + fmt.Sprintf("%02s", t.ID)
			if w.FreshRuleIDs {
				site.seq++
				rule = fmt.Sprintf("00000000-0000-4000-8000-%012d", site.seq)
			}
			tr["properties"] = map[string]any{"jira.i18n.title": "preset." + strings.ToLower(t.Name)}
			tr["actions"] = []any{map[string]any{"id": rule, "ruleKey": "system:update-field", "parameters": map[string]any{"field": "resolution"}}}
		}
		transitions = append(transitions, tr)
	}
	return map[string]any{"id": w.ID, "name": w.Name, "description": w.Description, "scope": site.scope(w.Project),
		"version": map[string]any{"id": "v-" + w.ID, "versionNumber": w.Version}, "statuses": statuses, "transitions": transitions,
		"startPointLayout": map[string]any{"x": 0, "y": 0}}
}

func (site *Site) rawStatus(st Status) map[string]any {
	return map[string]any{"id": st.ID, "name": st.Name, "statusCategory": categories[st.Category], "statusReference": st.ID, "scope": site.scope(st.Project)}
}

// workflowWrite reads workflows in full, and checks, updates and makes them.
func (s *Server) workflowWrite(site *Site, path string, body map[string]any) (int, []byte) {
	switch path {
	case "workflows":
		var found, statuses []any
		for i := range site.Workflows {
			w := &site.Workflows[i]
			if slices.Contains(ids(body["workflowIds"]), w.ID) || slices.Contains(ids(body["workflowNames"]), w.Name) {
				found = append(found, site.raw(w))
				for _, id := range w.Statuses {
					if st, ok := site.status(id); ok {
						statuses = append(statuses, site.rawStatus(st))
					}
				}
			}
		}
		return http.StatusOK, encode(map[string]any{"workflows": found, "statuses": statuses})
	case "workflows/update/validation", "workflows/create/validation":
		payload, _ := body["payload"].(map[string]any)
		return http.StatusOK, encode(map[string]any{"errors": site.checkWorkflows(payload, strings.HasPrefix(path, "workflows/update"))})
	case "workflows/update", "workflows/create":
		update := path == "workflows/update"
		for _, p := range site.checkWorkflows(body, update) {
			if p["level"] == "ERROR" {
				return badRequest(fmt.Sprint(p["message"]))
			}
		}
		var saved map[string]any // as it was sent, before it's changed below
		_ = json.Unmarshal(encode(body), &saved)
		site.Saved = append(site.Saved, saved)
		// New statuses are made, with their reference as their ID.
		for _, raw := range body["statuses"].([]any) {
			st := raw.(map[string]any)
			if _, ok := st["id"]; !ok {
				cat := "new"
				for k, v := range categories {
					if v == st["statusCategory"] {
						cat = k
					}
				}
				site.Statuses = append(site.Statuses, Status{ID: fmt.Sprint(st["statusReference"]), Name: fmt.Sprint(st["name"]), Category: cat})
			}
		}
		for _, raw := range body["workflows"].([]any) {
			w := raw.(map[string]any)
			var refs []string
			for _, sr := range w["statuses"].([]any) {
				refs = append(refs, fmt.Sprint(sr.(map[string]any)["statusReference"]))
			}
			if update {
				i := slices.IndexFunc(site.Workflows, func(x Workflow) bool { return x.ID == w["id"] })
				site.Workflows[i].Version++
				w["name"] = site.Workflows[i].Name
				w["version"] = map[string]any{"id": "v-" + site.Workflows[i].ID, "versionNumber": site.Workflows[i].Version}
				w["scope"] = site.scope(site.Workflows[i].Project)
				site.Workflows[i].Raw, site.Workflows[i].Statuses = w, refs
				continue
			}
			id := "w-new-" + strconv.Itoa(len(site.Workflows))
			w["id"], w["version"] = id, map[string]any{"id": "v-" + id, "versionNumber": 0}
			site.Workflows = append(site.Workflows, Workflow{ID: id, Name: fmt.Sprint(w["name"]), Raw: w, Statuses: refs})
		}
		return http.StatusOK, encode(map[string]any{"workflows": body["workflows"]})
	}
	s.t.Errorf("unexpected change: POST %s", path)
	return http.StatusNotFound, nil
}

// checkWorkflows finds what Jira would refuse in an update or a new workflow, and
// adds the site's own Problems.
func (site *Site) checkWorkflows(payload map[string]any, update bool) []map[string]any {
	var problems []map[string]any
	add := func(msg string, ref map[string]any) {
		problems = append(problems, map[string]any{"level": "ERROR", "code": "INVALID", "message": msg, "elementReference": ref})
	}
	declared := map[string]bool{}
	for _, raw := range payload["statuses"].([]any) {
		st := raw.(map[string]any)
		declared[fmt.Sprint(st["statusReference"])] = true
		if id, ok := st["id"]; ok {
			if _, known := site.status(fmt.Sprint(id)); !known {
				add("The status "+fmt.Sprint(id)+" doesn't exist.", nil)
			}
		}
	}
	for _, raw := range payload["workflows"].([]any) {
		w := raw.(map[string]any)
		if update {
			i := slices.IndexFunc(site.Workflows, func(x Workflow) bool { return x.ID == w["id"] })
			v, _ := w["version"].(map[string]any)
			if i < 0 {
				add("The workflow doesn't exist.", nil)
				continue
			}
			if n, _ := v["versionNumber"].(float64); int(n) != site.Workflows[i].Version {
				add("The workflow has been updated since it was read.", nil)
			}
		} else if slices.ContainsFunc(site.Workflows, func(x Workflow) bool { return x.Name == w["name"] }) {
			add("A workflow with this name already exists.", nil)
		}
		for _, sr := range w["statuses"].([]any) {
			if ref := fmt.Sprint(sr.(map[string]any)["statusReference"]); !declared[ref] {
				add("The status reference "+ref+" isn't in the statuses.", map[string]any{"statusReference": ref})
			}
		}
		initial := 0
		for _, tr := range w["transitions"].([]any) {
			t := tr.(map[string]any)
			if t["type"] == "INITIAL" {
				initial++
			}
			if !declared[fmt.Sprint(t["toStatusReference"])] {
				add("The transition goes to a status the workflow doesn't have.", map[string]any{"transitionId": t["id"]})
			}
		}
		if initial != 1 {
			add("A workflow needs one initial transition.", nil)
		}
	}
	for _, p := range site.WorkflowProblems {
		level, msg, _ := strings.Cut(p, ": ")
		problems = append(problems, map[string]any{"level": level, "code": "SITE", "message": msg, "elementReference": map[string]any{"transitionId": "11"}})
	}
	return problems
}
