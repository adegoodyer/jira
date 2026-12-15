package cli

import (
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jira"
	"github.com/adegoodyer/jira/internal/jiratest"
)

// planned has APP's versions, from archived to not yet dated, and its components.
func planned(site *jiratest.Site) *jiratest.Site {
	withIssues(site)
	bob := jiratest.User{ID: "id-bob", Name: "Bob Stone", Email: "bob@example.com"}
	site.Users = []jiratest.User{bob}
	site.Versions = []jiratest.Version{
		{ID: "70", Project: "APP", Name: "1.0", Released: true, Archived: true, Release: "2026-06-01"},
		{ID: "73", Project: "APP", Name: "1.3", Released: true, Release: "2026-12-01", Done: 12},
		{ID: "74", Project: "APP", Name: "1.4", Description: "Login fixes", Release: "2026-12-10", Overdue: true, ToDo: 2, InProgress: 1, Done: 5},
		{ID: "75", Project: "APP", Name: "1.5", ToDo: 3, Affected: 1},
		{ID: "80", Project: "OPS", Name: "ops-1"},
	}
	site.Components = []jiratest.Component{
		{ID: "600", Project: "APP", Name: "API", Description: "The backend", Lead: &bob, Issues: 7},
		{ID: "601", Project: "APP", Name: "Web", Issues: 2},
	}
	return site
}

func version(site *jiratest.Site, name string) *jiratest.Version {
	for i, v := range site.Versions {
		if v.Name == name {
			return &site.Versions[i]
		}
	}
	return nil
}

func TestVersionList(t *testing.T) {
	e := newEnv(t, planned(acme())).login("acme").tty()
	r := e.ok("version", "list", "-p", "APP")
	lines := strings.Split(strings.TrimSpace(r.out), "\n")
	if len(lines) != 4 {
		t.Fatalf("got:\n%s", r.out)
	}
	has(t, lines[0], "NAME", "STATE", "START", "RELEASE", "DONE", "DESCRIPTION")
	has(t, lines[1], "1.4", "overdue", "2026-12-10", "5 of 8", "Login fixes")
	has(t, lines[2], "1.5", "unreleased", "0 of 3")
	has(t, lines[3], "1.3", "released", "2026-12-01", "12 of 12")
	has(t, e.ok("version", "list", "-p", "APP", "--all").out, "1.0", "archived")
}

func TestVersionListPiped(t *testing.T) {
	e := newEnv(t, planned(acme())).login("acme")
	r := e.ok("version", "list", "-p", "APP")
	want := "74\t1.4\toverdue\t\t2026-12-10\t5\t8\n75\t1.5\tunreleased\t\t\t0\t3\n73\t1.3\treleased\t\t2026-12-01\t12\t12\n"
	if r.out != want {
		t.Errorf("got:\n%q\nwant:\n%q", r.out, want)
	}
	r = e.ok("version", "list", "-p", "APP", "--jq", "[.[] | [.name, .progress.done]]")
	if strings.TrimSpace(r.out) != `[["1.4",5],["1.5",0],["1.3",12]]` {
		t.Errorf("got %s", r.out)
	}
	e.run("version", "list").fails(t, exitUsage, "which project?")
}

func TestVersionView(t *testing.T) {
	site := planned(acme())
	site.Find = func(jql string) ([]string, string) {
		if jql == "fixVersion = 74 ORDER BY Rank ASC" {
			return []string{"APP-1", "APP-2"}, ""
		}
		return nil, ""
	}
	e := newEnv(t, site).login("acme").tty()
	r := e.ok("version", "view", "1.4", "-p", "APP")
	has(t, r.out, "1.4  overdue", "Release  2026-12-10", "Login fixes", "APP-1", "Tidy the footer", "5 of 8 done")
	has(t, e.ok("version", "view", "74", "-p", "APP").out, "1.4  overdue")
	e.run("version", "view", "9.9", "-p", "APP").fails(t, exitError, `APP has no version "9.9"`)
}

func TestVersionCreate(t *testing.T) {
	site := planned(acme())
	e := newEnv(t, site).login("acme")
	r := e.ok("version", "create", "1.6", "-p", "APP", "--start", "2026-12-14", "--release-date", "2026-12-31", "--description", "Search")
	has(t, r.err, "Created version 1.6 in APP")
	if r.out != "805\n" {
		t.Errorf("printed %q", r.out)
	}
	if got := e.sent("POST", "/rest/api/3/version"); got != `{"description":"Search","name":"1.6","projectId":"10000","releaseDate":"2026-12-31","startDate":"2026-12-14"}` {
		t.Errorf("sent %s", got)
	}
	e.run("version", "create", "1.5", "-p", "APP").fails(t, exitError, "A version with this name already exists")
	e.run("version", "create", "1.7", "-p", "APP", "--release-date", "31/12").fails(t, exitUsage, "--release-date has to be a date such as 2026-12-31")
}

func TestVersionRelease(t *testing.T) {
	site := planned(acme())
	e := newEnv(t, site).login("acme")
	has(t, e.ok("version", "release", "1.4", "-p", "APP").err, "Released 1.4 on 2026-12-10; its 3 unfinished issues are still in it")
	if got := e.sent("PUT", "/version/74"); got != `{"releaseDate":"2026-12-10","released":true}` {
		t.Errorf("sent %s", got)
	}
	e.run("version", "release", "1.4", "-p", "APP").fails(t, exitError, "1.4 is already released")
	// No date of its own: today.
	has(t, e.ok("version", "release", "1.5", "-p", "APP", "--unfinished", "none").err, "Released 1.5 on 2026-12-14")
}

func TestVersionReleaseMovesUnfinished(t *testing.T) {
	site := planned(acme())
	site.Versions = append(site.Versions, jiratest.Version{ID: "76", Project: "APP", Name: "1.6"})
	e := newEnv(t, site).login("acme")
	has(t, e.ok("version", "release", "1.4", "-p", "APP", "--unfinished", "1.5", "--date", "2026-12-12").err,
		"Released 1.4 on 2026-12-12; moved its 3 unfinished issues to 1.5")
	if v := version(site, "1.5"); v.ToDo != 6 {
		t.Errorf("1.5 has %d to do", v.ToDo)
	}
	e.run("version", "release", "1.6", "-p", "APP", "--unfinished", "1.3").fails(t, exitError, "1.3 is released")
}

func TestVersionReleaseAsks(t *testing.T) {
	site := planned(acme())
	site.Versions = append(site.Versions, jiratest.Version{ID: "76", Project: "APP", Name: "1.6"})
	e := newEnv(t, site).login("acme").tty("1.6")
	e.ok("version", "release", "1.4", "-p", "APP")
	has(t, e.asked[0], "1.4 has 3 unfinished issues. Move them to")
	if v := version(site, "1.6"); v.ToDo != 3 {
		t.Errorf("1.6 has %d to do", v.ToDo)
	}
}

func TestVersionDelete(t *testing.T) {
	site := planned(acme())
	e := newEnv(t, site).login("acme")
	e.run("version", "delete", "1.5", "-p", "APP").fails(t, exitUsage, "--yes")
	has(t, e.ok("version", "delete", "1.5", "-p", "APP", "--move-to", "1.4", "--yes").err, "Deleted version 1.5; its 4 issues have 1.4 instead")
	if got := e.sent("POST", "/version/75/removeAndSwap"); got != `{"moveAffectedIssuesTo":74,"moveFixIssuesTo":74}` {
		t.Errorf("sent %s", got)
	}
	e.tty("y")
	e.ok("version", "delete", "1.4", "-p", "APP")
	has(t, e.asked[0], "Delete version 1.4 from APP? It's on 8 issues, which will have no version in its place")
	if version(site, "1.4") != nil {
		t.Error("not deleted")
	}
}

func TestComponentList(t *testing.T) {
	e := newEnv(t, planned(acme())).login("acme").tty()
	r := e.ok("component", "list", "-p", "APP")
	lines := strings.Split(strings.TrimSpace(r.out), "\n")
	has(t, lines[0], "NAME", "LEAD", "ISSUES", "DESCRIPTION")
	has(t, lines[1], "API", "Bob Stone", "7", "The backend")
	e.app.OutTTY = false
	if r := e.ok("component", "list", "-p", "APP"); r.out != "600\tAPI\tBob Stone\t7\tThe backend\n601\tWeb\t\t2\t\n" {
		t.Errorf("got %q", r.out)
	}
}

func TestComponentCreate(t *testing.T) {
	site := planned(acme())
	e := newEnv(t, site).login("acme")
	r := e.ok("component", "create", "Search", "-p", "APP", "--lead", "bob", "--description", "Finding things")
	has(t, r.err, "Created component Search in APP")
	if got := e.sent("POST", "/rest/api/3/component"); got != `{"description":"Finding things","leadAccountId":"id-bob","name":"Search","project":"APP"}` {
		t.Errorf("sent %s", got)
	}
	e.run("component", "create", "api", "-p", "APP").fails(t, exitError, "already exists")
}

func TestComponentDelete(t *testing.T) {
	site := planned(acme())
	e := newEnv(t, site).login("acme")
	e.run("component", "delete", "Web", "-p", "APP").fails(t, exitUsage, "--yes")
	has(t, e.ok("component", "delete", "web", "-p", "APP", "--move-to", "API", "--yes").err, "Deleted component Web; its 2 issues have API instead")
	if r := e.jira.Last("/component/601"); r.Method != "DELETE" || r.Query["moveIssuesTo"][0] != "600" {
		t.Errorf("sent %s %v", r.Method, r.Query)
	}
	e.run("component", "delete", "Nope", "-p", "APP", "--yes").fails(t, exitError, `APP has no component "Nope"`)
	e.run("component", "delete", "API", "-p", "APP", "--move-to", "API", "--yes").fails(t, exitUsage, "--move-to has to be another component")
}

func TestVersionsNeedProjectAdmin(t *testing.T) {
	site := planned(acme())
	site.Tokens[0].Scopes = []string{"read:jira-work", "read:jira-user", "write:jira-work"}
	e := newEnv(t, site).login("acme")
	e.ok("version", "list", "-p", "APP")
	e.run("version", "create", "2.0", "-p", "APP").fails(t, exitAuth, "missing the scope manage:jira-project")
}

func TestDeleteNeedsProjectAdmin(t *testing.T) {
	site := planned(acme())
	site.NotProjectAdmin = true
	e := newEnv(t, site).login("acme")
	e.run("version", "delete", "1.5", "-p", "APP", "--yes").fails(t, exitError, "This user does not have permission", "Deleting a version needs the Administer projects permission in APP")
	e.run("component", "delete", "Web", "-p", "APP", "--yes").fails(t, exitError, "Deleting a component needs the Administer projects permission in APP")
}

// Jira can refuse with a 401 and say why; that's no reason to blame the token.
func TestExplainKeepsJirasReason(t *testing.T) {
	err := explain(&jira.Error{Host: "acme.atlassian.net", Status: 401, Messages: []string{"The user does not have permission to complete this operation."}, Explained: true})
	if err.Error() != "The user does not have permission to complete this operation." {
		t.Errorf("got %v", err)
	}
	if err := explain(&jira.Error{Host: "acme.atlassian.net", Status: 401, Messages: []string{"Unauthorized"}}); !strings.Contains(err.Error(), "no longer accepts your token") {
		t.Errorf("got %v", err)
	}
}
