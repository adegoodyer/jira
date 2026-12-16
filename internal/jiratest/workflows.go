package jiratest

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// Status is a status issues can have.
type Status struct {
	ID, Name string
	// Category is new, indeterminate or done.
	Category string
	// Project is the key of the team-managed project it belongs to, or "".
	Project string
}

// Workflow is a workflow, its statuses by ID, and the projects that use it.
type Workflow struct {
	ID, Name, Description string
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
