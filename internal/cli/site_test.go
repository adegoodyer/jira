package cli

import (
	"strings"
	"testing"
)

func searched(e *env) string { return e.jira.Last("search/jql").Path }

func TestTheIssueKeyPicksTheSite(t *testing.T) {
	e := newEnv(t, acme(), detailedWeb()).login("acme", "globex")
	has(t, e.ok("issue", "view", "WEB-1").out, "On globex")
	e.ok("issue", "list", "-p", "WEB")
	has(t, searched(e), "cloud-globex")
	e.ok("issue", "list")
	has(t, searched(e), "cloud-acme")
	e.ok("issue", "list", "--site", "globex")
	has(t, searched(e), "cloud-globex")
}

func TestAKeyOnTwoSitesIsNeverGuessed(t *testing.T) {
	other := detailedWeb()
	other.Projects = []string{"WEB", "APP"}
	e := newEnv(t, detailed(acme()), other).login("acme", "globex")
	e.run("issue", "view", "APP-1").fails(t, exitUsage, "acme.atlassian.net", "globex.atlassian.net", "--site")
	has(t, e.ok("issue", "view", "APP-1", "--site", "acme").out, "Login times out")
	has(t, e.tty("acme.atlassian.net").ok("issue", "view", "APP-1").out, "Login times out")
	e.app.Prompt, e.app.OutTTY = nil, false
	e.branch("main").ok("config", "set", "site", "acme")
	has(t, e.ok("issue", "view", "APP-1").out, "Login times out")
}

func TestAProjectAddedSinceLoginIsFound(t *testing.T) {
	web := detailedWeb()
	web.Projects = []string{"OLD"}
	e := newEnv(t, acme(), web).login("acme", "globex")
	web.Projects = []string{"OLD", "WEB"}
	has(t, e.ok("issue", "view", "WEB-1").out, "On globex")
	before := e.jira.Count("project/search")
	e.ok("issue", "view", "WEB-1")
	if e.jira.Count("project/search") != before {
		t.Error("looked the project up again")
	}
	e.run("issue", "view", "NOPE-1").fails(t, exitError, "NOPE", "--site")
}

func TestProjectsBeyondTheFirstPage(t *testing.T) {
	web := detailedWeb()
	web.Projects, web.PageSize = []string{"A1", "A2", "A3", "A4", "WEB"}, 2
	e := newEnv(t, acme(), web).login("acme", "globex")
	has(t, e.ok("issue", "view", "WEB-1").out, "On globex")
}

func TestUnknownSite(t *testing.T) {
	e := newEnv(t, acme()).login("acme")
	e.run("issue", "list", "--site", "globex").fails(t, exitAuth, "globex.atlassian.net", "jira auth login --site globex")
}

func TestRepoSettingsBeatTheDefaults(t *testing.T) {
	e := newEnv(t, acme(), detailedWeb()).login("acme", "globex")
	e.run("config", "set", "project", "WEB").fails(t, exitUsage, "git repository", "--global")
	e.ok("config", "set", "project", "APP", "--global")
	e.branch("main").ok("config", "set", "project", "web")
	e.ok("issue", "list")
	has(t, searched(e), "cloud-globex")
	has(t, jql(e), `project = "WEB"`)
	has(t, e.ok("config", "list").out, "WEB", "APP")
	e.ok("config", "unset", "project")
	e.ok("issue", "list")
	has(t, jql(e), `project = "APP"`)
	e.run("config", "set", "project", "NOPE").fails(t, exitError, "NOPE")
	e.run("config", "set", "colour", "x").fails(t, exitUsage, "project", "site")
}

func TestUsageErrors(t *testing.T) {
	e := newEnv(t)
	e.run("issue", "lst").fails(t, exitUsage, "lst")
	e.run("isue").fails(t, exitUsage, "isue")
	e.run("issue", "list", "--nope").fails(t, exitUsage, "--nope")
	has(t, e.ok("--version").out, "test")
	has(t, e.ok("issue").out, "list", "view")
	has(t, e.ok().out, "auth", "config", "issue")
}

func TestConfigListJSON(t *testing.T) {
	e := newEnv(t, acme()).login("acme").branch("main")
	e.ok("config", "set", "project", "APP")
	r := e.ok("config", "list", "--jq", "[.[] | [.name, .value, .from]]")
	if want := `[["project","APP","repository"],["site","acme.atlassian.net","global"]]`; strings.TrimSpace(r.out) != want {
		t.Errorf("got  %s\nwant %s", r.out, want)
	}
}
