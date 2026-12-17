package cli

import (
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jiratest"
)

// described has APP, a company-managed project with everything set up, and OPS, a
// team-managed one with nothing.
func described(site *jiratest.Site) *jiratest.Site {
	site.ProjectInfo = map[string]string{
		"APP": `{"key":"APP","name":"Shop app","style":"classic","projectTypeKey":"software","description":"The <b>shop</b>\n",
			"lead":{"accountId":"id-ada","displayName":"Ada Lovelace"},
			"insight":{"totalIssueCount":42,"lastIssueUpdateTime":"2026-12-14T10:00:00.000+0000"},
			"issueTypes":[{"id":"3","name":"Sub-task","subtask":true,"hierarchyLevel":-1},{"id":"1","name":"Story","hierarchyLevel":0},
				{"id":"4","name":"Epic","hierarchyLevel":1},{"id":"2","name":"Bug","hierarchyLevel":0}],
			"components":[{"id":"31","name":"API","description":"The backend","lead":{"accountId":"id-bob","displayName":"Bob Stone"}},{"id":"32","name":"Web"}],
			"versions":[{"id":"70","name":"1.0","released":true,"archived":true,"releaseDate":"2026-06-01"},
				{"id":"73","name":"1.3","released":true,"releaseDate":"2026-12-01"},
				{"id":"74","name":"1.4","released":false,"releaseDate":"2026-12-10","overdue":true},
				{"id":"75","name":"1.5","released":false}]}`,
		"OPS": `{"key":"OPS","name":"Operations","style":"next-gen","projectTypeKey":"software","lead":{"accountId":"id-ada","displayName":"Ada Lovelace"},
			"insight":{"totalIssueCount":0}}`,
	}
	return site
}

func TestProjectListEverySite(t *testing.T) {
	e := newEnv(t, described(acme()), globex()).login("acme", "globex").tty()
	r := e.ok("project", "list")
	lines := strings.Split(strings.TrimSpace(r.out), "\n")
	if len(lines) != 4 {
		t.Fatalf("got:\n%s", r.out)
	}
	has(t, lines[0], "KEY", "NAME", "MANAGED", "TYPE", "LEAD", "ISSUES", "UPDATED", "SITE")
	has(t, lines[1], "APP", "Shop app", "company", "software", "Ada Lovelace", "42", "2h ago", "acme")
	has(t, lines[2], "OPS", "Operations", "team", "0")
	has(t, lines[3], "WEB", "globex")
}

func TestProjectListOneSite(t *testing.T) {
	e := newEnv(t, described(acme()), globex()).login("acme", "globex")
	r := e.ok("project", "list", "--site", "acme")
	want := "APP\tShop app\tcompany\tsoftware\tAda Lovelace\t42\tacme.atlassian.net\nOPS\tOperations\tteam\tsoftware\tAda Lovelace\t0\tacme.atlassian.net\n"
	if r.out != want {
		t.Errorf("got:\n%q\nwant:\n%q", r.out, want)
	}
	r = e.tty().ok("project", "list", "--site", "acme")
	hasNot(t, r.out, "SITE")
}

func TestProjectListJSON(t *testing.T) {
	e := newEnv(t, described(acme())).login("acme")
	r := e.ok("project", "list", "--jq", `[.[] | [.key, .managed, .issueCount, .lead.name, .url]]`)
	if want := `[["APP","company",42,"Ada Lovelace","https://acme.atlassian.net/browse/APP"],["OPS","team",0,"Ada Lovelace","https://acme.atlassian.net/browse/OPS"]]`; strings.TrimSpace(r.out) != want {
		t.Errorf("got  %s\nwant %s", r.out, want)
	}
}

// Listing projects saves them, so a new one is found without asking again.
func TestProjectListRemembersProjects(t *testing.T) {
	site := described(acme())
	e := newEnv(t, site, globex()).login("acme", "globex")
	site.Projects = append(site.Projects, "NEW")
	e.ok("project", "list")
	n := e.jira.Count("project/search")
	e.ok("issue", "list", "-p", "NEW")
	if e.jira.Count("project/search") != n {
		t.Error("looked for NEW again")
	}
}

func TestProjectView(t *testing.T) {
	e := newEnv(t, described(acme())).login("acme").tty()
	r := e.ok("project", "view", "app")
	has(t, r.out, "APP  Shop app\nhttps://acme.atlassian.net/browse/APP\n\nManaged      company", "Type         software",
		"Lead         Ada Lovelace", "Issues       42, the latest updated 2h ago", "Issue types  Epic, Story, Bug, Sub-task",
		"The shop", "Components", "API  Bob Stone  The backend", "Web",
		"Versions", "1.4  overdue     2026-12-10", "1.5  unreleased", "1.3  released    2026-12-01")
	hasNot(t, r.out, "1.0")
	if i, j := strings.Index(r.out, "1.4"), strings.Index(r.out, "1.3"); i > j {
		t.Error("released before unreleased")
	}
	has(t, r.out, "and 1 archived")
}

func TestProjectViewBare(t *testing.T) {
	e := newEnv(t, described(acme())).login("acme").tty()
	r := e.ok("project", "view", "OPS")
	has(t, r.out, "OPS  Operations", "Managed  team", "Issues   none")
	hasNot(t, r.out, "Components", "Versions", "Issue types")
}

func TestProjectViewFindsTheProject(t *testing.T) {
	e := newEnv(t, described(acme()), detailedWeb()).login("acme", "globex")
	has(t, e.ok("project", "view", "WEB", "--json").out, `"site":"globex.atlassian.net"`)
	e.run("project", "view").fails(t, exitUsage, "which project?")
	e.ok("config", "set", "project", "APP", "--global")
	has(t, e.ok("project", "view", "--jq", ".key").out, "APP")
	e.run("project", "view", "NOPE").fails(t, exitError, "none of your sites has a project NOPE")
	e.ok("project", "view", "APP", "--web")
	if len(e.opened) != 1 || e.opened[0] != "https://acme.atlassian.net/browse/APP" {
		t.Errorf("opened %v", e.opened)
	}
}

func TestProjectViewJSON(t *testing.T) {
	e := newEnv(t, described(acme())).login("acme")
	r := e.ok("project", "view", "APP", "--jq", `[.issueTypes[0].name, .issueTypes[0].hierarchyLevel, .components[0].lead.name, (.versions | map(.name)), .issueCount, .versions[1].release]`)
	if want := `["Epic",1,"Bob Stone",["1.0","1.3","1.4","1.5"],42,"2026-12-01"]`; strings.TrimSpace(r.out) != want {
		t.Errorf("got  %s\nwant %s", r.out, want)
	}
}
