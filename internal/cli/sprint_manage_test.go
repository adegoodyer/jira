package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jiratest"
)

func sprintNamed(site *jiratest.Site, id int) jiratest.Sprint {
	for _, sp := range site.Sprints {
		if sp.ID == id {
			return sp
		}
	}
	return jiratest.Sprint{}
}

func TestSprintCreateNamesItAfterTheLast(t *testing.T) {
	site := acme()
	e := newEnv(t, site).login("acme")
	r := e.ok("sprint", "create", "-p", "APP")
	if r.out != "6\n" {
		t.Errorf("printed %q", r.out)
	}
	has(t, r.err, "Created APP Sprint 4 on APP board")
	body := e.jira.Last("/sprint").Body
	if body["name"] != "APP Sprint 4" || body["originBoardId"] != 1.0 || len(body) != 2 {
		t.Errorf("sent %v", body)
	}
	// With no numbered sprint to follow, it's the project's first.
	e.ok("sprint", "create", "--board", "3", "--name", "x")
	site.Sprints = slices.DeleteFunc(site.Sprints, func(s jiratest.Sprint) bool { return s.Board == 3 })
	e.ok("sprint", "create", "--board", "3")
	if got := e.jira.Last("/sprint").Body["name"]; got != "OPS Sprint 1" {
		t.Errorf("named %v", got)
	}
}

func TestSprintCreateWithDates(t *testing.T) {
	e := newEnv(t, acme()).login("acme")
	r := e.ok("sprint", "create", "--board", "3", "--name", "Ops week", "--start", "2026-12-28", "--length", "1w", "--goal", "Patch", "--json")
	body := e.jira.Last("/sprint").Body
	want := map[string]any{"name": "Ops week", "originBoardId": 3.0, "goal": "Patch",
		"startDate": "2026-12-28T12:00:00.000Z", "endDate": "2027-01-04T12:00:00.000Z"}
	if !jsonEqual(body, want) {
		t.Errorf("sent %v", body)
	}
	has(t, r.out, `"name":"Ops week"`, `"state":"future"`)
	e.ok("sprint", "create", "--board", "3", "--start", "2026-12-28 09:30", "--end", "2027-01-08")
	if got := e.jira.Last("/sprint").Body; got["startDate"] != "2026-12-28T09:30:00.000Z" || got["endDate"] != "2027-01-08T12:00:00.000Z" {
		t.Errorf("sent %v", got)
	}
}

func TestSprintCreateRefused(t *testing.T) {
	e := newEnv(t, acme()).login("acme")
	e.run("sprint", "create", "--board", "3", "--length", "2w").fails(t, exitUsage, "--length needs --start")
	e.run("sprint", "create", "--board", "3", "--start", "2026-12-28", "--end", "2027-01-01", "--length", "2w").fails(t, exitUsage, "--end or --length")
	e.run("sprint", "create", "--board", "3", "--start", "28/12").fails(t, exitUsage, `--start has to be a date such as 2026-12-31, not "28/12"`)
	e.run("sprint", "create", "--board", "3", "--start", "2026-12-28", "--length", "2m").fails(t, exitUsage, "--length", "2w")
	e.run("sprint", "create", "--board", "3", "--start", "2026-12-28", "--end", "2026-12-20").fails(t, exitUsage, "has to end after it starts")
	e.run("sprint", "create", "--board", "2").fails(t, exitError, "kanban")
	if n := e.jira.Count("/sprint"); n != 0 {
		t.Errorf("%d sprint requests", n)
	}
}

func TestSprintStartTheNext(t *testing.T) {
	site := acme()
	e := newEnv(t, site).login("acme")
	has(t, e.ok("sprint", "start", "-p", "APP", "--yes").err, "Started APP Sprint 3: 2026-12-14 to 2026-12-28")
	body := e.jira.Last("/sprint/3").Body
	want := map[string]any{"state": "active", "startDate": "2026-12-14T12:00:00.000Z", "endDate": "2026-12-28T12:00:00.000Z"}
	if !jsonEqual(body, want) {
		t.Errorf("sent %v", body)
	}
	if sprintNamed(site, 3).State != "active" {
		t.Error("not started")
	}
}

func TestSprintStartKeepsItsOwnDates(t *testing.T) {
	site := acme()
	site.Sprints[3].Start, site.Sprints[3].End = "2026-12-15T08:00:00.000Z", "2026-12-22T08:00:00.000Z"
	e := newEnv(t, site).login("acme")
	e.ok("sprint", "start", "hardening", "-p", "APP", "--yes")
	if body := e.jira.Last("/sprint/4").Body; len(body) != 1 || body["state"] != "active" {
		t.Errorf("sent %v", body)
	}
}

func TestSprintStartWithLength(t *testing.T) {
	e := newEnv(t, acme()).login("acme")
	e.ok("sprint", "start", "3", "--length", "10d", "--goal", "Ship", "--yes")
	body := e.jira.Last("/sprint/3").Body
	if body["endDate"] != "2026-12-24T12:00:00.000Z" || body["goal"] != "Ship" {
		t.Errorf("sent %v", body)
	}
}

func TestSprintStartAsksFirst(t *testing.T) {
	site := acme()
	e := newEnv(t, site).login("acme")
	e.run("sprint", "start", "3").fails(t, exitUsage, "can't be undone", "--yes")
	e.tty("n")
	e.run("sprint", "start", "3").fails(t, exitError, "Nothing changed")
	if sprintNamed(site, 3).State != "future" || e.jira.Count("/sprint/3") != 2 {
		t.Errorf("changed it: %d requests", e.jira.Count("/sprint/3"))
	}
	e.tty("y")
	e.ok("sprint", "start", "3")
	has(t, e.asked[1], "Start APP Sprint 3, 2026-12-14 to 2026-12-28?")
}

func TestSprintStartRefused(t *testing.T) {
	e := newEnv(t, acme()).login("acme")
	e.run("sprint", "start", "2", "--yes").fails(t, exitError, "APP Sprint 2 is active; only a future sprint can start")
	e.run("sprint", "start", "3", "--end", "2026-12-01", "--yes").fails(t, exitUsage, "has to end after it starts")
}

func closing(site *jiratest.Site, unfinished ...string) *jiratest.Site {
	withIssues(site)
	site.Find = func(jql string) ([]string, string) {
		if jql == "sprint = 2 AND statusCategory != Done ORDER BY Rank ASC" {
			return unfinished, ""
		}
		return nil, ""
	}
	return site
}

func TestSprintCloseLeavesUnfinishedInTheBacklog(t *testing.T) {
	site := closing(acme(), "APP-1", "APP-2")
	e := newEnv(t, site).login("acme")
	has(t, e.ok("sprint", "close", "-p", "APP", "--yes").err, "Closed APP Sprint 2; its 2 unfinished issues are in the backlog")
	if s := sprintNamed(site, 2); s.State != "closed" {
		t.Errorf("state %s", s.State)
	}
	if len(site.Moved) != 0 {
		t.Errorf("moved %v", site.Moved)
	}
}

func TestSprintCloseMovesUnfinished(t *testing.T) {
	site := closing(acme(), "APP-1", "APP-2")
	e := newEnv(t, site).login("acme")
	has(t, e.ok("sprint", "close", "--unfinished", "next", "-p", "APP", "--yes").err, "Closed APP Sprint 2; moved its 2 unfinished issues to APP Sprint 3")
	if got := site.Moved[3]; !slices.Equal(got, []string{"APP-1", "APP-2"}) {
		t.Errorf("moved %v", site.Moved)
	}
	// Closed first, as Jira's own Complete sprint does, so the sprint's report counts them as not done.
	var order []string
	for _, r := range e.jira.Requests {
		if r.Method == "POST" {
			order = append(order, r.Path[strings.LastIndex(r.Path, "1.0/"):])
		}
	}
	if !slices.Equal(order, []string{"1.0/sprint/2", "1.0/sprint/3/issue"}) {
		t.Errorf("order %v", order)
	}
}

func TestSprintCloseAsksWhereUnfinishedGo(t *testing.T) {
	site := closing(acme(), "APP-1", "APP-2")
	e := newEnv(t, site).login("acme").tty("Hardening", "y")
	e.ok("sprint", "close", "-p", "APP")
	has(t, e.asked[0], "APP Sprint 2 has 2 unfinished issues. Move them to")
	has(t, e.asked[1], "Close APP Sprint 2, and move its 2 unfinished issues to Hardening?")
	if got := site.Moved[4]; !slices.Equal(got, []string{"APP-1", "APP-2"}) {
		t.Errorf("moved %v", site.Moved)
	}
}

func TestSprintCloseOneUnfinished(t *testing.T) {
	site := closing(acme(), "APP-2")
	e := newEnv(t, site).login("acme")
	has(t, e.ok("sprint", "close", "2", "--yes").err, "Closed APP Sprint 2; its unfinished issue is in the backlog")
}

func TestSprintCloseAllDone(t *testing.T) {
	site := closing(acme())
	e := newEnv(t, site).login("acme").tty("y")
	r := e.ok("sprint", "close", "2")
	has(t, r.err, "Closed APP Sprint 2\n")
	if len(e.asked) != 1 || e.asked[0] != "Close APP Sprint 2? (y/N)" {
		t.Errorf("asked %v", e.asked)
	}
}

func TestSprintCloseRefused(t *testing.T) {
	site := closing(acme(), "APP-1")
	e := newEnv(t, site).login("acme")
	e.run("sprint", "close", "3", "--yes").fails(t, exitError, "APP Sprint 3 is future; only an active sprint can close")
	e.run("sprint", "close", "2", "--unfinished", "1", "--yes").fails(t, exitError, "APP Sprint 1 is closed")
	e.run("sprint", "close", "2", "--unfinished", "2", "--yes").fails(t, exitUsage, "somewhere other than the sprint")
	e.run("sprint", "close", "2").fails(t, exitUsage, "--yes")
	if s := sprintNamed(site, 2); s.State != "active" {
		t.Errorf("state %s", s.State)
	}
}

func TestSprintCloseThenMoveFails(t *testing.T) {
	site := closing(acme(), "APP-1", "APP-2")
	// The close works; the move after it doesn't.
	site.BeforeWrite = func() {
		site.BeforeWrite = func() {
			site.WriteError = `{"errorMessages":["Issue does not exist or you do not have permission to see it."]}`
		}
	}
	e := newEnv(t, site).login("acme")
	e.run("sprint", "close", "2", "--unfinished", "3", "--yes").fails(t, exitError,
		"APP Sprint 2 is closed, but its unfinished issues weren't moved", "Issue does not exist", "jira sprint add 3 APP-1 APP-2")
	if s := sprintNamed(site, 2); s.State != "closed" {
		t.Errorf("state %s", s.State)
	}
}

func TestSprintEdit(t *testing.T) {
	site := acme()
	e := newEnv(t, site).login("acme")
	has(t, e.ok("sprint", "edit", "-p", "APP", "--name", "Sprint Two", "--goal", "").err, "Changed Sprint Two")
	if body := e.jira.Last("/sprint/2").Body; !jsonEqual(body, map[string]any{"goal": "", "name": "Sprint Two"}) {
		t.Errorf("sent %v", body)
	}
	e.ok("sprint", "edit", "3", "--start", "2026-12-21", "--end", "2027-01-04")
	if body := e.jira.Last("/sprint/3").Body; body["startDate"] != "2026-12-21T12:00:00.000Z" || body["endDate"] != "2027-01-04T12:00:00.000Z" {
		t.Errorf("sent %v", body)
	}
	e.run("sprint", "edit", "2").fails(t, exitUsage, "nothing to change")
	e.run("sprint", "edit", "1", "--end", "2026-12-31").fails(t, exitUsage, "a closed sprint's dates can't change")
	e.run("sprint", "edit", "3", "--end", "2026-12-01").fails(t, exitUsage, "has to end after it starts")
}
