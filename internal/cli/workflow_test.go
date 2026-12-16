package cli

import (
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jiratest"
)

// flowing has a site-wide workflow APP uses, OPS's own team-managed one, and one
// nothing uses.
func flowing(site *jiratest.Site) *jiratest.Site {
	site.ProjectInfo = map[string]string{"OPS": `{"id":"10001","key":"OPS","name":"Operations","style":"next-gen"}`}
	site.Statuses = []jiratest.Status{{ID: "1", Name: "To Do", Category: "new"}, {ID: "3", Name: "In Progress", Category: "indeterminate"},
		{ID: "5", Name: "In Review", Category: "indeterminate"}, {ID: "6", Name: "Done", Category: "done"},
		{ID: "10", Name: "To Do", Category: "new", Project: "OPS"}, {ID: "11", Name: "Done", Category: "done", Project: "OPS"}}
	site.Workflows = []jiratest.Workflow{
		{ID: "w-1", Name: "Shop flow", Description: "How the shop works", Statuses: []string{"1", "3", "5", "6"}, UsedBy: []string{"APP"},
			Transitions: []jiratest.WorkflowTransition{{ID: "1", Name: "Create", Type: "INITIAL", To: "1"},
				{ID: "11", Name: "Start", Type: "DIRECTED", From: []string{"1"}, To: "3"},
				{ID: "21", Name: "Review", Type: "DIRECTED", From: []string{"3"}, To: "5"},
				{ID: "31", Name: "Finish", Type: "GLOBAL", To: "6"}}},
		{ID: "w-2", Name: "Ops flow", Project: "OPS", Statuses: []string{"10", "11"}, UsedBy: []string{"OPS"},
			Transitions: []jiratest.WorkflowTransition{{ID: "1", Name: "Create", Type: "INITIAL", To: "10"}, {ID: "11", Name: "Done", Type: "GLOBAL", To: "11"}}},
		{ID: "w-3", Name: "Unused", Statuses: []string{"1", "6"},
			Transitions: []jiratest.WorkflowTransition{{ID: "1", Name: "Create", Type: "INITIAL", To: "1"}}},
	}
	return site
}

func TestWorkflowStatuses(t *testing.T) {
	e := newEnv(t, flowing(acme())).login("acme")
	r := e.ok("workflow", "statuses")
	if !strings.HasPrefix(r.out, "1\tTo Do\ttodo\t\n3\tIn Progress\tin-progress\t\n") || !strings.Contains(r.out, "10\tTo Do\ttodo\tOPS\n") {
		t.Errorf("got:\n%s", r.out)
	}
	r = e.tty().ok("workflow", "statuses")
	has(t, r.out, "NAME", "CATEGORY", "PROJECT", "In Review    in-progress", "OPS")
	e.app.OutTTY = false
	if r := e.ok("workflow", "statuses", "-p", "APP"); strings.Count(r.out, "\n") != 4 || strings.Contains(r.out, "OPS") {
		t.Errorf("got:\n%s", r.out)
	}
}

func TestWorkflowList(t *testing.T) {
	e := newEnv(t, flowing(acme())).login("acme")
	r := e.ok("workflow", "list")
	want := "w-1\tShop flow\t\t4\t4\nw-2\tOps flow\tOPS\t2\t2\nw-3\tUnused\t\t2\t1\n"
	if r.out != want {
		t.Errorf("got:\n%q\nwant:\n%q", r.out, want)
	}
	e.ok("workflow", "list", "--search", "shop")
	if got := e.jira.Last("workflows/search").Query["queryString"]; len(got) != 1 || got[0] != "shop" {
		t.Errorf("searched %v", got)
	}
	r = e.tty().ok("workflow", "list")
	has(t, r.out, "NAME", "PROJECT", "STATUSES", "TRANSITIONS", "Ops flow   OPS")
}

func TestWorkflowView(t *testing.T) {
	e := newEnv(t, flowing(acme())).login("acme").tty()
	r := e.ok("workflow", "view", "shop flow")
	has(t, r.out, "Shop flow\nw-1\n\nUsed by  APP\n", "How the shop works",
		"Statuses", "To Do        todo", "In Progress  in-progress", "Done         done",
		"Transitions", "Create  create → To Do", "Start   To Do → In Progress", "Finish  any → Done")
	has(t, e.ok("workflow", "view", "w-3").out, "Used by  nothing")
	has(t, e.ok("workflow", "view", "Ops flow").out, "Project  OPS, team-managed")
	e.run("workflow", "view", "Nope").fails(t, exitError, `there's no workflow "Nope" on acme.atlassian.net`)
}

func TestWorkflowViewJSON(t *testing.T) {
	e := newEnv(t, flowing(acme())).login("acme")
	r := e.ok("workflow", "view", "Shop flow", "--jq", "[.usedBy, (.transitions | map([.name, .from, .to])), .statuses[1].category]")
	want := `[["APP"],[["Create",["create"],"To Do"],["Start",["To Do"],"In Progress"],["Review",["In Progress"],"In Review"],["Finish",[],"Done"]],"in-progress"]`
	if strings.TrimSpace(r.out) != want {
		t.Errorf("got  %s\nwant %s", r.out, want)
	}
}

func TestWorkflowsNeedJiraAdmin(t *testing.T) {
	site := flowing(acme())
	site.Tokens[0].Scopes = []string{"read:jira-work", "read:jira-user", "write:jira-work", "manage:jira-project"}
	e := newEnv(t, site).login("acme")
	e.ok("workflow", "statuses")
	e.run("workflow", "list").fails(t, exitAuth, "missing the scope manage:jira-configuration")
}
