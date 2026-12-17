package cli

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jiratest"
)

func TestSprintList(t *testing.T) {
	// APP's other board is kanban, so the one with sprints is meant.
	e := newEnv(t, acme()).login("acme")
	r := e.ok("sprint", "list", "-p", "APP")
	want := "2\tactive\t2026-12-07\t2026-12-21\tAPP Sprint 2\n3\tfuture\t\t\tAPP Sprint 3\n4\tfuture\t\t\tHardening\n"
	if r.out != want {
		t.Errorf("got:\n%q\nwant:\n%q", r.out, want)
	}
	if got := e.jira.Last("/sprint").Path; !strings.HasSuffix(got, "/board/1/sprint") {
		t.Errorf("asked %s", got)
	}
	has(t, e.ok("sprint", "list", "-p", "APP", "--all").out, "APP Sprint 1")
}

func TestSprintListInATerminal(t *testing.T) {
	e := newEnv(t, acme()).login("acme").tty()
	r := e.ok("sprint", "list", "--board", "1")
	lines := strings.Split(strings.TrimSpace(r.out), "\n")
	if len(lines) != 4 {
		t.Fatalf("got:\n%s", r.out)
	}
	has(t, lines[0], "ID", "NAME", "STATE", "START", "END", "GOAL")
	has(t, lines[1], "2", "APP Sprint 2", "active", "2026-12-07", "2026-12-21", "Ship login")
}

func TestSprintListKanban(t *testing.T) {
	e := newEnv(t, acme()).login("acme")
	e.run("sprint", "list", "--board", "2").fails(t, exitError, "APP triage is a kanban board, which has no sprints")
}

func sprintIssues(site *jiratest.Site) *jiratest.Site {
	withIssues(site)
	site.Issues["APP-3"] = fields("Old work", "Done", "done", "")
	site.Find = func(jql string) ([]string, string) {
		if strings.HasPrefix(jql, "sprint = 2 ") {
			return []string{"APP-1", "APP-2", "APP-3"}, ""
		}
		return nil, ""
	}
	return site
}

func TestSprintViewTheActiveOne(t *testing.T) {
	e := newEnv(t, sprintIssues(acme())).login("acme").tty()
	r := e.ok("sprint", "view", "-p", "APP")
	has(t, r.out, "APP Sprint 2", "active", "2026-12-07 to 2026-12-21, 7 days left", "Goal: Ship login",
		"RapidBoard.jspa?rapidView=1", "ASSIGNEE", "APP-1", "Login times out", "APP-3",
		"1 to do, 1 in progress, 1 done")
	if got := jql(e); got != "sprint = 2 ORDER BY Rank ASC" {
		t.Errorf("searched %s", got)
	}
}

func TestSprintViewPiped(t *testing.T) {
	e := newEnv(t, sprintIssues(acme())).login("acme")
	r := e.ok("sprint", "view", "2")
	if !strings.HasPrefix(r.out, "APP-1\tBug\tIn Progress\tHigh\tAda Lovelace\t") || strings.Count(r.out, "\n") != 3 {
		t.Errorf("got:\n%s", r.out)
	}
	// A number is the sprint's ID, which needs no board.
	if n := e.jira.Count("/board"); n != 0 {
		t.Errorf("asked for boards %d times", n)
	}
}

func TestSprintViewByName(t *testing.T) {
	e := newEnv(t, sprintIssues(acme())).login("acme").tty()
	for arg, want := range map[string]string{"next": "APP Sprint 3", "hardening": "Hardening", "Sprint 3": "APP Sprint 3", "active": "APP Sprint 2"} {
		has(t, e.ok("sprint", "view", arg, "-p", "APP").out, want)
	}
	has(t, e.ok("sprint", "view", "sprint 1", "-p", "APP").out, "APP Sprint 1", "closed", "completed 2026-11-30")
	has(t, e.tty("APP Sprint 3").ok("sprint", "view", "APP Sprint", "-p", "APP").out, "APP Sprint 3")
	piped := newEnv(t, acme()).login("acme")
	piped.run("sprint", "view", "APP Sprint", "-p", "APP").fails(t, exitUsage, `"APP Sprint" matches several sprints; use an ID`, "3  APP Sprint 3 (future)")
	e.run("sprint", "view", "nope", "-p", "APP").fails(t, exitError, `APP board has no sprint called "nope"`)
	e.run("sprint", "view", "99").fails(t, exitError, "there's no sprint 99 on acme.atlassian.net")
}

func TestSprintViewNoneActive(t *testing.T) {
	site := acme()
	site.Sprints = slices.DeleteFunc(site.Sprints, func(s jiratest.Sprint) bool { return s.State == "active" })
	e := newEnv(t, site).login("acme")
	e.run("sprint", "view", "-p", "APP").fails(t, exitError, "APP board has no active sprint", "jira sprint list")
	e.run("sprint", "view", "next", "--board", "3").fails(t, exitError, "OPS board has no future sprint")
}

func TestSprintViewJSON(t *testing.T) {
	e := newEnv(t, sprintIssues(acme())).login("acme")
	r := e.ok("sprint", "view", "2", "--jq", "[.id, .name, .state, .goal, .start, .board, (.issues | map(.key))]")
	if want := `["2","APP Sprint 2","active","Ship login","2026-12-07T09:00:00Z","1",["APP-1","APP-2","APP-3"]]`; strings.TrimSpace(r.out) != want {
		t.Errorf("got  %s\nwant %s", r.out, want)
	}
}

func TestSprintViewWeb(t *testing.T) {
	e := newEnv(t, acme()).login("acme")
	e.ok("sprint", "view", "5", "--web")
	if len(e.opened) != 1 || e.opened[0] != "https://acme.atlassian.net/secure/RapidBoard.jspa?rapidView=3" {
		t.Errorf("opened %v", e.opened)
	}
}

func TestSprintAdd(t *testing.T) {
	site := withIssues(acme())
	e := newEnv(t, site).login("acme")
	r := e.ok("sprint", "add", "next", "APP-1", "app-2")
	has(t, r.err, "Added APP-1 and APP-2 to APP Sprint 3")
	if got := site.Moved[3]; !slices.Equal(got, []string{"APP-1", "APP-2"}) {
		t.Errorf("moved %v", got)
	}
}

func TestSprintAddTheBranchIssue(t *testing.T) {
	site := withIssues(acme())
	e := newEnv(t, site).login("acme").branch("feat/APP-2-footer")
	e.ok("sprint", "add", "active")
	if got := site.Moved[2]; !slices.Equal(got, []string{"APP-2"}) {
		t.Errorf("moved %v", got)
	}
}

func TestSprintAddManyIssues(t *testing.T) {
	site := acme()
	var keys []string
	for i := 1; i <= 60; i++ {
		key := fmt.Sprintf("APP-%d", i)
		site.Issues[key] = fields("x", "To Do", "new", "")
		keys = append(keys, key)
	}
	e := newEnv(t, site).login("acme")
	e.ok(append([]string{"sprint", "add", "2"}, keys...)...)
	if n := e.jira.Count("/sprint/2/issue"); n != 2 {
		t.Errorf("%d requests", n)
	}
	if got := site.Moved[2]; !slices.Equal(got, keys) {
		t.Errorf("moved %d", len(got))
	}
}

func TestSprintAddRefused(t *testing.T) {
	site := withIssues(acme())
	e := newEnv(t, site, detailedWeb()).login("acme", "globex")
	e.run("sprint", "add", "1", "APP-1").fails(t, exitError, "APP Sprint 1 is closed")
	e.run("sprint", "add", "2", "APP-9").fails(t, exitError, "Issue does not exist")
	e.run("sprint", "add", "2", "APP-1", "WEB-1").fails(t, exitUsage, "APP-1 and WEB-1 are on different sites")
	if len(site.Moved) != 0 {
		t.Errorf("moved %v", site.Moved)
	}
}

func TestSprintRemove(t *testing.T) {
	site := withIssues(acme())
	e := newEnv(t, site).login("acme")
	has(t, e.ok("sprint", "remove", "APP-1", "APP-2").err, "Moved APP-1 and APP-2 to the backlog")
	if got := site.Moved[0]; !slices.Equal(got, []string{"APP-1", "APP-2"}) {
		t.Errorf("moved %v", got)
	}
}

func TestSprintNeedsItsScopes(t *testing.T) {
	site := withIssues(acme())
	site.Tokens[0].Scopes = slices.DeleteFunc(slices.Clone(jiratest.AllScopes), func(s string) bool { return s == "write:sprint:jira-software" })
	e := newEnv(t, site).login("acme")
	e.run("sprint", "add", "2", "APP-1").fails(t, exitAuth, "missing the scope write:sprint:jira-software")
}
