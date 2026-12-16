package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jiratest"
)

func admin() *jiratest.Site {
	site := described(acme())
	site.Users = []jiratest.User{{ID: "id-bob", Name: "Bob Stone", Email: "bob@example.com"}}
	return site
}

func TestProjectCreate(t *testing.T) {
	site := admin()
	e := newEnv(t, site).login("acme")
	r := e.ok("project", "create", "zzt", "--name", "Zed test")
	has(t, r.err, "Created project ZZT, Zed test")
	if r.out != "https://acme.atlassian.net/browse/ZZT\n" {
		t.Errorf("printed %q", r.out)
	}
	if got := e.sent("POST", "/rest/api/3/project"); got != `{"key":"ZZT","leadAccountId":"id-ada","name":"Zed test","projectTemplateKey":"com.pyxis.greenhopper.jira:gh-simplified-agility-scrum","projectTypeKey":"software"}` {
		t.Errorf("sent %s", got)
	}
	// It's known straight away, with no need to look for it.
	n := e.jira.Count("project/search")
	e.ok("issue", "list", "-p", "ZZT")
	if e.jira.Count("project/search") != n {
		t.Error("looked for ZZT")
	}
}

func TestProjectCreateTemplates(t *testing.T) {
	e := newEnv(t, admin()).login("acme")
	for args, want := range map[string][2]string{
		"ZA --managed company --template kanban":                                   {"com.pyxis.greenhopper.jira:gh-simplified-kanban-classic", "software"},
		"ZB --managed company --template basic":                                    {"com.pyxis.greenhopper.jira:gh-simplified-basic", "software"},
		"ZC --template kanban":                                                     {"com.pyxis.greenhopper.jira:gh-simplified-agility-kanban", "software"},
		"ZD --template com.atlassian.servicedesk:simplified-it-service-management": {"com.atlassian.servicedesk:simplified-it-service-management", "service_desk"},
	} {
		e.ok(append(append([]string{"project", "create"}, strings.Fields(args)...), "--name", args)...)
		r := e.jira.Last("/rest/api/3/project")
		if r.Body["projectTemplateKey"] != want[0] || r.Body["projectTypeKey"] != want[1] {
			t.Errorf("%s: sent %v", args, r.Body)
		}
	}
	e.ok("project", "create", "ZE", "--name", "E", "--lead", "bob", "--description", "Plain")
	if r := e.jira.Last("/rest/api/3/project"); r.Body["leadAccountId"] != "id-bob" || r.Body["description"] != "Plain" {
		t.Errorf("sent %v", r.Body)
	}
}

func TestProjectCreateRefused(t *testing.T) {
	e := newEnv(t, admin()).login("acme")
	e.run("project", "create", "1AB", "--name", "x").fails(t, exitUsage, "a project key is 2 to 10 capital letters and digits, starting with a letter")
	e.run("project", "create", "ABCDEFGHIJK", "--name", "x").fails(t, exitUsage, "2 to 10")
	e.run("project", "create", "ZZ").fails(t, exitUsage, "--name")
	e.run("project", "create", "ZZ", "--name", "x", "--template", "basic").fails(t, exitUsage, "a team-managed project can be scrum or kanban")
	e.run("project", "create", "ZZ", "--name", "x", "--managed", "sort-of").fails(t, exitUsage, "--managed is team or company")
	e.run("project", "create", "ZZ", "--name", "x", "--template", "waterfall").fails(t, exitUsage, "--template is scrum, kanban, basic or the key of one of Jira's templates")
	e.run("project", "create", "APP", "--name", "x").fails(t, exitError, "Project 'APP' uses this project key.")
	if n := e.changes(); n != 1 { // only the one Jira refused
		t.Errorf("%d changes", n)
	}
	e.tty("Asked for")
	e.ok("project", "create", "ZQ")
	if e.jira.Last("/rest/api/3/project").Body["name"] != "Asked for" {
		t.Error("didn't ask for the name")
	}
}

func TestProjectEdit(t *testing.T) {
	e := newEnv(t, admin()).login("acme")
	has(t, e.ok("project", "edit", "APP", "--name", "Shop", "--lead", "bob", "--description", "").err, "Changed APP")
	if got := e.sent("PUT", "/project/APP"); got != `{"description":"","leadAccountId":"id-bob","name":"Shop"}` {
		t.Errorf("sent %s", got)
	}
	has(t, e.ok("project", "view", "APP").out, "APP  Shop")
	e.run("project", "edit", "APP").fails(t, exitUsage, "nothing to change")
	e.ok("config", "set", "project", "OPS", "--global")
	e.ok("project", "edit", "--name", "Ops")
	if r := e.jira.Last("/project/"); r.Path[len(r.Path)-3:] != "OPS" {
		t.Errorf("changed %s", r.Path)
	}
}

func TestProjectDelete(t *testing.T) {
	site := admin()
	// Two sites, so a project's key has to be on one's list to be found.
	e := newEnv(t, site, globex()).login("acme", "globex")
	e.run("project", "delete", "APP").fails(t, exitUsage, "type its name", `--confirm "Shop app"`)
	e.run("project", "delete", "APP", "--confirm", "Shop").fails(t, exitUsage, `--confirm has to be its name, "Shop app"`)
	r := e.ok("project", "delete", "APP", "--confirm", "Shop app")
	has(t, r.err, "Moved APP to the trash. Restore it within 60 days with: jira project restore APP", "Its workflow and schemes stay")
	if !slices.Contains(site.Trash, "APP") {
		t.Error("not in the trash")
	}
	e.run("issue", "list", "-p", "APP").fails(t, exitError, "none of your sites has a project APP")
	has(t, e.ok("project", "restore", "APP").err, "Restored APP")
	e.ok("issue", "list", "-p", "APP")
	e.run("project", "restore", "APP").fails(t, exitError, "isn't in the trash")
}

func TestProjectDeleteAsks(t *testing.T) {
	site := admin()
	e := newEnv(t, site).login("acme").tty("Shop", "Shop app")
	e.run("project", "delete", "APP").fails(t, exitError, "Nothing changed")
	e.ok("project", "delete", "APP")
	has(t, e.asked[0], "Delete APP, Shop app, and its 42 issues? To go ahead, type its name")
	if !slices.Contains(site.Trash, "APP") {
		t.Error("not deleted")
	}
}

func TestProjectAdminNeedsItsScope(t *testing.T) {
	site := admin()
	site.Tokens[0].Scopes = []string{"read:jira-work", "read:jira-user", "write:jira-work", "manage:jira-project"}
	e := newEnv(t, site).login("acme")
	e.run("project", "create", "ZZ", "--name", "x").fails(t, exitAuth, "missing the scope manage:jira-configuration")
	e.ok("project", "edit", "APP", "--name", "x")
}
