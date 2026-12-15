package cli

import (
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jiratest"
)

const (
	epicType    = `,"issuetype":{"name":"Epic","hierarchyLevel":1}`
	subtaskType = `,"issuetype":{"name":"Subtask","hierarchyLevel":-1}`
	inEpic      = `,"parent":{"key":"APP-40","fields":{"summary":"Login revamp","issuetype":{"hierarchyLevel":1}}}`
)

// epics has the epic APP-40, with APP-1 and the finished APP-3 in it, and APP-2,
// which isn't in an epic but has the sub-task APP-5.
func epics(site *jiratest.Site) *jiratest.Site {
	withIssues(site)
	site.Issues["APP-40"] = fields("Login revamp", "In Progress", "indeterminate", epicType)
	site.Issues["APP-1"] = fields("Login times out", "In Progress", "indeterminate", inEpic)
	site.Issues["APP-2"] = fields("Tidy the footer", "To Do", "new", `,"subtasks":[{"key":"APP-5"}]`)
	site.Issues["APP-3"] = fields("Old login", "Done", "done", inEpic)
	site.Issues["APP-5"] = fields("Footer links", "To Do", "new", subtaskType+`,"parent":{"key":"APP-2","fields":{"summary":"Tidy the footer","issuetype":{"hierarchyLevel":0}}}`)
	site.EditFields = map[string]string{"parent": `{"name":"Parent","schema":{"type":"issuelink","system":"parent"}}`}
	site.Find = func(jql string) ([]string, string) {
		switch {
		case strings.HasPrefix(jql, "parent = APP-40 "):
			return []string{"APP-1", "APP-3"}, ""
		case strings.HasPrefix(jql, "parent = APP-2 "):
			return []string{"APP-5"}, ""
		case strings.Contains(jql, "hierarchyLevel = 1"):
			return []string{"APP-40"}, ""
		}
		return nil, ""
	}
	return site
}

func TestEpicList(t *testing.T) {
	e := newEnv(t, epics(acme())).login("acme")
	r := e.ok("epic", "list", "-p", "app")
	if !strings.HasPrefix(r.out, "APP-40\tEpic\tIn Progress\t") {
		t.Errorf("got %q", r.out)
	}
	if got, want := jql(e), `project = "APP" AND hierarchyLevel = 1 AND statusCategory != Done ORDER BY Rank ASC`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	e.ok("epic", "list", "-p", "APP", "--all")
	if got, want := jql(e), `project = "APP" AND hierarchyLevel = 1 ORDER BY Rank ASC`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestEpicView(t *testing.T) {
	e := newEnv(t, epics(acme())).login("acme").tty()
	r := e.ok("epic", "view", "APP-40")
	has(t, r.out, "APP-40  Login revamp", "In Progress", "https://acme.atlassian.net/browse/APP-40",
		"ASSIGNEE", "APP-1", "Login times out", "APP-3", "0 to do, 1 in progress, 1 done")
	if got := jql(e); got != "parent = APP-40 ORDER BY Rank ASC" {
		t.Errorf("searched %s", got)
	}
}

func TestEpicViewPipedAndJSON(t *testing.T) {
	e := newEnv(t, epics(acme())).login("acme")
	r := e.ok("epic", "view", "APP-40")
	if !strings.HasPrefix(r.out, "APP-1\tBug\tIn Progress\t") || strings.Count(r.out, "\n") != 2 {
		t.Errorf("got:\n%s", r.out)
	}
	r = e.ok("epic", "view", "APP-40", "--jq", "[.key, .summary, (.children | map(.key))]")
	if strings.TrimSpace(r.out) != `["APP-40","Login revamp",["APP-1","APP-3"]]` {
		t.Errorf("got %s", r.out)
	}
}

func TestEpicViewFromTheBranch(t *testing.T) {
	e := newEnv(t, epics(acme())).login("acme").tty().branch("feat/APP-1-login")
	has(t, e.ok("epic", "view").out, "APP-40  Login revamp")
	e.git("switch", "-q", "-c", "feat/APP-5-links")
	e.run("epic", "view").fails(t, exitError, "APP-5 isn't in an epic")
}

func TestEpicViewNotAnEpic(t *testing.T) {
	e := newEnv(t, epics(acme())).login("acme")
	e.run("epic", "view", "APP-2").fails(t, exitError, "APP-2 is a Bug, not an epic")
	e.run("epic", "view", "APP-99").fails(t, exitError, "there's no APP-99")
}

func TestEpicAdd(t *testing.T) {
	e := newEnv(t, epics(acme())).login("acme")
	r := e.ok("epic", "add", "APP-40", "APP-1", "APP-2")
	has(t, r.err, "APP-1 is already in APP-40", "Added APP-2 to APP-40")
	if got := e.sent("PUT", "issue/APP-2"); got != `{"fields":{"parent":{"key":"APP-40"}}}` {
		t.Errorf("sent %s", got)
	}
	if n := e.changes(); n != 1 {
		t.Errorf("%d changes", n)
	}
}

func TestEpicAddRefused(t *testing.T) {
	e := newEnv(t, epics(acme())).login("acme")
	e.run("epic", "add", "APP-40", "APP-5").fails(t, exitUsage, "APP-5 is a sub-task, so it stays with APP-2")
	e.run("epic", "add", "APP-40", "APP-40").fails(t, exitUsage, "APP-40 is an epic itself")
	e.run("epic", "add", "APP-2", "APP-1").fails(t, exitError, "APP-2 is a Bug, not an epic")
	e.run("epic", "add", "APP-40", "APP-2", "APP-5").fails(t, exitUsage, "APP-5 is a sub-task")
	if n := e.changes(); n != 0 {
		t.Errorf("%d changes", n)
	}
}

func TestEpicRemove(t *testing.T) {
	e := newEnv(t, epics(acme())).login("acme")
	r := e.ok("epic", "remove", "APP-1", "APP-2")
	has(t, r.err, "APP-2 isn't in an epic", "Took APP-1 out of APP-40")
	if got := e.sent("PUT", "issue/APP-1"); got != `{"fields":{"parent":null}}` {
		t.Errorf("sent %s", got)
	}
	e.run("epic", "remove", "APP-5").fails(t, exitUsage, "APP-5 is a sub-task, so it stays with APP-2")
}

func TestViewShowsChildren(t *testing.T) {
	e := newEnv(t, epics(acme())).login("acme").tty()
	has(t, e.ok("issue", "view", "APP-40").out, "Issues in this epic, 1 of 2 done", "APP-1", "In Progress", "Login times out", "APP-3")
	has(t, e.ok("issue", "view", "APP-2").out, "Sub-tasks, 0 of 1 done", "APP-5", "Footer links")
	n := e.jira.Count("search/jql")
	r := e.ok("issue", "view", "APP-1")
	hasNot(t, r.out, "Sub-tasks", "Issues in this epic")
	if e.jira.Count("search/jql") != n {
		t.Error("looked for children of an issue that has none")
	}
	r = e.ok("issue", "view", "APP-2", "--jq", ".children | map(.key)")
	if strings.Join(strings.Fields(r.out), "") != `["APP-5"]` {
		t.Errorf("got %s", r.out)
	}
}

func TestListByParent(t *testing.T) {
	e := newEnv(t, epics(acme())).login("acme")
	e.ok("issue", "list", "--parent", "app-40")
	// Asking for a parent's issues means everyone's.
	if got, want := jql(e), `parent = "APP-40" AND statusCategory != Done ORDER BY updated DESC`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	e.ok("issue", "list", "--parent", "APP-40", "--assignee", "me")
	has(t, jql(e), "assignee = currentUser()")
	e.run("issue", "list", "--parent", "nope").fails(t, exitUsage, "--parent")
}

func TestCreateUnderAParentPicksTheType(t *testing.T) {
	site := epics(editable())
	site.Types = append(site.Types, jiratest.Type{ID: "4", Name: "Epic", Level: 1, Fields: taskFields})
	e := newEnv(t, site).login("acme")
	// Under a bug, only a sub-task fits, and there's one.
	e.ok("issue", "create", "-p", "APP", "--parent", "APP-2", "--summary", "x")
	has(t, e.sent("POST", "/issue"), `"issuetype":{"id":"3"}`, `"parent":{"key":"APP-2"}`)
	// Under an epic, anything but an epic or sub-task.
	e.run("issue", "create", "-p", "APP", "--parent", "APP-40", "--summary", "x").fails(t, exitUsage, "which --type?", "Task, Bug")
	e.run("issue", "create", "-p", "APP", "--parent", "APP-40", "-t", "Subtask", "--summary", "x").fails(t, exitUsage, "a Subtask can't go under APP-40; there can be a Task or Bug")
	e.run("issue", "create", "-p", "APP", "--parent", "APP-2", "-t", "Task", "--summary", "x").fails(t, exitUsage, "a Task can't go under APP-2; there can be a Subtask")
	e.run("issue", "create", "-p", "APP", "--parent", "APP-5", "--summary", "x").fails(t, exitUsage, "APP-5 is a sub-task, so nothing can go under it")
	e.run("issue", "create", "-p", "APP", "--parent", "APP-99", "-t", "Task", "--summary", "x").fails(t, exitError, "there's no APP-99")
	// With no parent, a sub-task type isn't offered.
	e.tty("Task")
	e.ok("issue", "create", "-p", "APP", "--summary", "x", "--description", "")
	if e.asked[0] != "Type" {
		t.Errorf("asked %v", e.asked)
	}
}
