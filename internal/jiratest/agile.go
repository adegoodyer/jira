package jiratest

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// agileScopes are the scopes each endpoint of Jira Software's API needs, from its
// published description. ok is false for one the fake doesn't answer.
func agileScopes(method, path string) (scopes []string, ok bool) {
	parts := strings.Split(path, "/")
	route := method + " " + parts[0]
	for _, p := range parts[1:] {
		if _, err := strconv.Atoi(p); err == nil {
			p = "{id}"
		}
		route += "/" + p
	}
	switch route {
	case "GET board":
		return []string{"read:board-scope:jira-software", "read:project:jira"}, true
	case "GET board/{id}":
		return []string{"read:board-scope:jira-software", "read:issue-details:jira"}, true
	case "GET board/{id}/sprint", "GET sprint/{id}":
		return []string{"read:sprint:jira-software"}, true
	case "POST sprint", "POST sprint/{id}", "POST sprint/{id}/issue":
		return []string{"write:sprint:jira-software"}, true
	case "POST backlog/issue":
		return []string{"write:board-scope:jira-software"}, true
	}
	return nil, false
}

var noBoard = encode(map[string]any{"errorMessages": []string{},
	"errors": map[string]string{"rapidViewId": "The requested board cannot be viewed because it either does not exist or you do not have permission to view it."}})

var noSprint = encode(map[string]any{"errorMessages": []string{"We could not find the sprint"}, "errors": map[string]string{}})

func (s *Server) agile(site *Site, path string, q url.Values) (int, []byte) {
	parts := strings.Split(path, "/")
	id := 0
	if len(parts) > 1 {
		id, _ = strconv.Atoi(parts[1])
	}
	switch {
	case path == "board":
		boards := site.Boards
		if p := q.Get("projectKeyOrId"); p != "" {
			if !slices.Contains(site.Projects, p) {
				return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{"No project could be found with key '" + p + "'."}, "errors": map[string]string{}})
			}
			boards = slices.DeleteFunc(slices.Clone(boards), func(b Board) bool { return b.Project != p })
		}
		if n := strings.ToLower(q.Get("name")); n != "" {
			boards = slices.DeleteFunc(slices.Clone(boards), func(b Board) bool { return !strings.Contains(strings.ToLower(b.Name), n) })
		}
		return agilePage(site, q, boards, board)
	case parts[0] == "board":
		i := slices.IndexFunc(site.Boards, func(b Board) bool { return b.ID == id })
		if i < 0 {
			return http.StatusNotFound, noBoard
		}
		if len(parts) == 2 {
			return http.StatusOK, encode(board(site.Boards[i]))
		}
		if site.Boards[i].Type == "kanban" {
			return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{"The board does not support sprints"}, "errors": map[string]string{}})
		}
		var states []string
		if v := q.Get("state"); v != "" {
			states = strings.Split(v, ",")
		}
		for _, st := range states {
			if !slices.Contains([]string{"future", "active", "closed"}, st) {
				return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{"Illegal value " + st + " for param state."}, "errors": map[string]string{}})
			}
		}
		sprints := slices.DeleteFunc(slices.Clone(site.Sprints), func(sp Sprint) bool {
			return sp.Board != id || len(states) > 0 && !slices.Contains(states, sp.State)
		})
		return agilePage(site, q, sprints, sprint)
	case parts[0] == "sprint" && len(parts) == 2:
		i := slices.IndexFunc(site.Sprints, func(sp Sprint) bool { return sp.ID == id })
		if i < 0 {
			return http.StatusNotFound, noSprint
		}
		return http.StatusOK, encode(sprint(site.Sprints[i]))
	}
	s.t.Errorf("unexpected request: GET %s", path)
	return http.StatusNotFound, nil
}

// agileWrite makes or changes a sprint, or moves issues to a sprint or the backlog.
// A move is recorded, but changes nothing else.
func (s *Server) agileWrite(site *Site, path string, body map[string]any) (int, []byte) {
	if f := site.BeforeWrite; f != nil {
		site.BeforeWrite = nil
		f()
	}
	if site.WriteError != "" {
		return http.StatusBadRequest, []byte(site.WriteError)
	}
	if path == "sprint" {
		return createSprint(site, body)
	}
	if id, ok := strings.CutPrefix(path, "sprint/"); ok && !strings.Contains(id, "/") {
		n, _ := strconv.Atoi(id)
		i := slices.IndexFunc(site.Sprints, func(sp Sprint) bool { return sp.ID == n })
		if i < 0 {
			return http.StatusNotFound, noSprint
		}
		return changeSprint(&site.Sprints[i], body)
	}
	raw, _ := body["issues"].([]any)
	if len(raw) == 0 || len(raw) > 50 {
		return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{fmt.Sprintf("There must be between 1 and 50 issues, not %d", len(raw))}})
	}
	var keys []string
	for _, k := range raw {
		key := fmt.Sprint(k)
		if _, ok := site.Issues[key]; !ok {
			return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{"Issue does not exist or you do not have permission to see it."}})
		}
		keys = append(keys, key)
	}
	to := 0
	if id, ok := strings.CutPrefix(path, "sprint/"); ok {
		to, _ = strconv.Atoi(strings.TrimSuffix(id, "/issue"))
		i := slices.IndexFunc(site.Sprints, func(sp Sprint) bool { return sp.ID == to })
		if i < 0 {
			return http.StatusNotFound, noSprint
		}
		if site.Sprints[i].State == "closed" {
			return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{"Issues can only be moved to open or active sprints."}})
		}
	}
	if site.Moved == nil {
		site.Moved = map[int][]string{}
	}
	site.Moved[to] = append(site.Moved[to], keys...)
	return http.StatusNoContent, nil
}

func agilePage[T any](site *Site, q url.Values, all []T, out func(T) map[string]any) (int, []byte) {
	start, end := site.page(q.Get("startAt"), q.Get("maxResults"), len(all))
	values := []map[string]any{}
	for _, v := range all[start:end] {
		values = append(values, out(v))
	}
	return http.StatusOK, encode(map[string]any{"values": values, "startAt": start, "maxResults": end - start, "isLast": end == len(all)})
}

func board(b Board) map[string]any {
	return map[string]any{"id": b.ID, "name": b.Name, "type": b.Type,
		"location": map[string]any{"projectKey": b.Project, "displayName": b.Project + " project"}}
}

// sprint leaves out what isn't set, as Jira does.
func sprint(sp Sprint) map[string]any {
	out := map[string]any{"id": sp.ID, "name": sp.Name, "state": sp.State, "originBoardId": sp.Board}
	for k, v := range map[string]string{"goal": sp.Goal, "startDate": sp.Start, "endDate": sp.End, "completeDate": sp.Completed} {
		if v != "" {
			out[k] = v
		}
	}
	return out
}

func fieldError(field, msg string) []byte {
	return encode(map[string]any{"errorMessages": []string{}, "errors": map[string]string{field: msg}})
}

func createSprint(site *Site, body map[string]any) (int, []byte) {
	board, _ := body["originBoardId"].(float64)
	i := slices.IndexFunc(site.Boards, func(b Board) bool { return b.ID == int(board) })
	if i < 0 {
		return http.StatusNotFound, noBoard
	}
	if site.Boards[i].Type == "kanban" {
		return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{"The board does not support sprints"}, "errors": map[string]string{}})
	}
	if name, _ := body["name"].(string); name == "" {
		return http.StatusBadRequest, fieldError("name", "You must specify a sprint name.")
	}
	sp := Sprint{Board: int(board), State: "future"}
	for _, other := range site.Sprints {
		sp.ID = max(sp.ID, other.ID)
	}
	sp.ID++
	if code, b := changeSprint(&sp, body); code != http.StatusOK {
		return code, b
	}
	site.Sprints = append(site.Sprints, sp)
	return http.StatusCreated, encode(sprint(sp))
}

// changeSprint follows Jira's rules: a closed sprint keeps its dates whatever it's
// sent, only a future one starts, with both dates, and only an active one closes.
func changeSprint(sp *Sprint, body map[string]any) (int, []byte) {
	str := func(k string) (string, bool) { v, ok := body[k].(string); return v, ok }
	next := *sp
	if v, ok := str("name"); ok {
		next.Name = v
	}
	if v, ok := str("goal"); ok {
		next.Goal = v
	}
	if sp.State != "closed" {
		for k, to := range map[string]*string{"startDate": &next.Start, "endDate": &next.End} {
			if v, ok := str(k); ok {
				if !strings.HasSuffix(v, "Z") || len(v) != len("2026-12-14T09:00:00.000Z") {
					return http.StatusBadRequest, fieldError(k, "Invalid date format.")
				}
				*to = v
			}
		}
	}
	if next.Start != "" && next.End != "" && next.End <= next.Start {
		return http.StatusBadRequest, fieldError("endDate", "The end date must be after the start date.")
	}
	switch state, _ := str("state"); {
	case state == "" || state == sp.State:
	case state == "active" && sp.State == "future":
		if next.Start == "" {
			return http.StatusBadRequest, fieldError("startDate", "You must specify a start date for the sprint.")
		}
		if next.End == "" {
			return http.StatusBadRequest, fieldError("endDate", "You must specify an end date for the sprint.")
		}
		next.State = state
	case state == "closed" && sp.State == "active":
		next.State, next.Completed = state, "2026-12-14T12:00:00.000Z"
	default:
		return http.StatusBadRequest, encode(map[string]any{"errorMessages": []string{
			"Transitioning from " + strings.ToUpper(sp.State) + " state to " + strings.ToUpper(state) + " state is not supported"}})
	}
	*sp = next
	return http.StatusOK, encode(sprint(*sp))
}
