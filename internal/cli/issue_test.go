package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jiratest"
)

func fields(summary, status, category, extra string) string {
	return fmt.Sprintf(`{"summary":%q,"status":{"name":%q,"statusCategory":{"key":%q}},"issuetype":{"name":"Bug"},"priority":{"name":"High"},
		"project":{"key":"APP"},"assignee":{"accountId":"id-ada","displayName":"Ada Lovelace","emailAddress":"ada@example.com"},
		"reporter":{"accountId":"id-bob","displayName":"Bob"},"labels":["web"],"created":"2026-12-01T09:00:00.000+0000","updated":"2026-12-14T10:00:00.000+0100"%s}`,
		summary, status, category, extra)
}

func withIssues(site *jiratest.Site) *jiratest.Site {
	site.Issues["APP-1"] = fields("Login times out", "In Progress", "indeterminate", "")
	site.Issues["APP-2"] = fields("Tidy the footer", "To Do", "new", `,"priority":null,"assignee":null`)
	site.Results = []string{"APP-1", "APP-2"}
	return site
}

func jql(e *env) string { return e.jira.Last("search/jql").Query["jql"][0] }

func TestListDefaultsToMyUnfinishedIssues(t *testing.T) {
	e := newEnv(t, withIssues(acme())).login("acme")
	e.ok("config", "set", "project", "app", "--global")
	e.ok("issue", "list")
	want := `project = "APP" AND assignee = currentUser() AND statusCategory != Done ORDER BY updated DESC`
	if got := jql(e); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestListInATerminal(t *testing.T) {
	e := newEnv(t, withIssues(acme())).login("acme").tty()
	r := e.ok("issue", "list")
	lines := strings.Split(strings.TrimSpace(r.out), "\n")
	if len(lines) != 3 {
		t.Fatalf("got:\n%s", r.out)
	}
	has(t, lines[0], "KEY", "TYPE", "STATUS", "PRIORITY", "UPDATED", "SUMMARY")
	has(t, lines[1], "APP-1", "Bug", "In Progress", "High", "3h ago", "Login times out")
	has(t, r.err, "every project", "jira config set project")
}

func TestListPipedIsTabSeparated(t *testing.T) {
	e := newEnv(t, withIssues(acme())).login("acme")
	r := e.ok("issue", "list")
	want := "APP-1\tBug\tIn Progress\tHigh\tAda Lovelace\t2026-12-14T09:00:00Z\tLogin times out\n" +
		"APP-2\tBug\tTo Do\t\t\t2026-12-14T09:00:00Z\tTidy the footer\n"
	if r.out != want {
		t.Errorf("got:\n%q\nwant:\n%q", r.out, want)
	}
	if r.err != "" {
		t.Errorf("stderr: %s", r.err)
	}
}

func TestListFilters(t *testing.T) {
	site := withIssues(acme())
	site.Users = []jiratest.User{{ID: "id-bob", Name: "Bob Stone", Email: "bob@example.com"}, {ID: "id-bo", Name: "Bobby Tables"}, {ID: "id-cy", Name: "Cy"}}
	e := newEnv(t, site).login("acme")
	for _, tc := range []struct{ args, want string }{
		{`-p OPS`, `project = "OPS" AND assignee = currentUser() AND statusCategory != Done`},
		{`--assignee any`, `statusCategory != Done`},
		{`--assignee none --all`, `assignee IS EMPTY`},
		{`--assignee Cy`, `assignee = "id-cy" AND statusCategory != Done`},
		{`--assignee bob@example.com`, `assignee = "id-bob" AND statusCategory != Done`},
		{`--status Done --status To|Do`, `assignee = currentUser() AND status IN ("Done", "To Do")`},
		{`--type Bug --label a --label b`, `assignee = currentUser() AND statusCategory != Done AND issuetype IN ("Bug") AND labels = "a" AND labels = "b"`},
		{`--search say|"hi"`, `assignee = currentUser() AND statusCategory != Done AND text ~ "say \"hi\""`},
	} {
		args := strings.Fields(tc.args)
		for i := range args {
			args[i] = strings.ReplaceAll(args[i], "|", " ")
		}
		e.ok(append([]string{"issue", "list"}, args...)...)
		if got, want := jql(e), tc.want+" ORDER BY updated DESC"; got != want {
			t.Errorf("%s\ngot  %s\nwant %s", tc.args, got, want)
		}
	}
	e.run("issue", "list", "--assignee", "bob").fails(t, exitError, "Bob Stone", "Bobby Tables")
	e.run("issue", "list", "--assignee", "zed").fails(t, exitError, `nobody matches "zed"`)
	e.run("issue", "list", "--assignee", "any", "--all").fails(t, exitUsage, "every issue")
}

func TestListJQLReplacesTheFilters(t *testing.T) {
	e := newEnv(t, withIssues(acme())).login("acme")
	e.ok("config", "set", "project", "APP", "--global")
	e.ok("issue", "list", "--jql", "sprint in openSprints()")
	if got := jql(e); got != "sprint in openSprints()" {
		t.Errorf("got %s", got)
	}
	e.run("issue", "list", "--jql", "x", "--status", "Done").fails(t, exitUsage, "--jql", "--status")
	e.run("issue", "list", "--jql", "x", "-p", "APP").fails(t, exitUsage, "--jql", "--project")
}

func TestListShowsJirasReasonForRejectingJQL(t *testing.T) {
	site := withIssues(acme())
	site.SyntaxError = "Error in JQL Query: Expecting either a value, list or function before the end of the query."
	newEnv(t, site).login("acme").run("issue", "list", "--jql", "project =").fails(t, exitError, site.SyntaxError)
}

// Jira answers a search for a field or status that doesn't exist with no issues and no error.
func TestListReportsMistakesThatJiraOnlyAnswersWithNothing(t *testing.T) {
	site := withIssues(acme())
	site.QueryErrors = []string{"The value 'Dnoe' does not exist for the field 'status'.", "The value 'Bgu' does not exist for the field 'issuetype'."}
	e := newEnv(t, site).login("acme")
	for _, args := range [][]string{{"--status", "Dnoe", "--type", "Bgu"}, {"--json", "--status", "Dnoe"}} {
		r := e.run(append([]string{"issue", "list"}, args...)...)
		r.fails(t, exitError, site.QueryErrors[0], site.QueryErrors[1])
		if r.out != "" {
			t.Errorf("stdout: %q", r.out)
		}
	}
	site.QueryErrors = nil
	e.ok("issue", "list")
	if n := e.jira.Count("jql/parse"); n != 2 {
		t.Errorf("checked %d times; a search that finds issues needs no check", n)
	}
}

func TestListReadsEveryPageUpToTheLimit(t *testing.T) {
	site := withIssues(acme())
	site.Results, site.PageSize = nil, 2
	for i := range 5 {
		key := fmt.Sprintf("APP-%d", i+1)
		site.Issues[key] = fields("x", "To Do", "new", "")
		site.Results = append(site.Results, key)
	}
	e := newEnv(t, site).login("acme").tty()
	if r := e.ok("issue", "list"); strings.Count(r.out, "APP-") != 5 {
		t.Errorf("got:\n%s", r.out)
	}
	r := e.ok("issue", "list", "--limit", "3")
	if strings.Count(r.out, "APP-") != 3 {
		t.Errorf("got:\n%s", r.out)
	}
	has(t, r.err, "first 3", "--limit")
	e.run("issue", "list", "--limit", "0").fails(t, exitUsage, "--limit")
}

func TestListEmpty(t *testing.T) {
	e := newEnv(t, acme()).login("acme").tty()
	r := e.ok("issue", "list")
	has(t, r.err, "No issues match")
	if r.out != "" {
		t.Errorf("stdout: %q", r.out)
	}
	if r := e.ok("issue", "list", "--json"); strings.TrimSpace(r.out) != "[]" {
		t.Errorf("json: %q", r.out)
	}
}

func TestListJSON(t *testing.T) {
	e := newEnv(t, withIssues(acme())).login("acme")
	var got []map[string]any
	if err := json.Unmarshal([]byte(e.ok("issue", "list", "--json").out), &got); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]any{"key": "APP-1", "url": "https://acme.atlassian.net/browse/APP-1", "project": "APP", "type": "Bug",
		"status": "In Progress", "statusCategory": "in-progress", "priority": "High", "updated": "2026-12-14T09:00:00Z"} {
		if got[0][k] != want {
			t.Errorf("%s: got %v, want %v", k, got[0][k], want)
		}
	}
	if v, ok := got[1]["assignee"]; !ok || v != nil {
		t.Errorf("unassigned: got %v, want null", v)
	}
	if r := e.ok("issue", "list", "--jq", ".[] | .key"); r.out != "APP-1\nAPP-2\n" {
		t.Errorf("jq: %q", r.out)
	}
	e.run("issue", "list", "--jq", ".[").fails(t, exitUsage, "--jq")
}

func TestListRetriesWhenJiraIsBusy(t *testing.T) {
	e := newEnv(t, withIssues(acme())).login("acme")
	e.jira.Busy = 2
	e.ok("issue", "list")
	e.jira.Busy = 100
	e.run("issue", "list").fails(t, exitError, "too many requests")
}

func TestListWeb(t *testing.T) {
	e := newEnv(t, withIssues(acme())).login("acme")
	e.ok("issue", "list", "--web")
	has(t, e.opened[0], "https://acme.atlassian.net/issues/?jql=assignee+%3D+currentUser%28%29")
	if e.jira.Count("search/jql") != 0 {
		t.Error("searched as well")
	}
}

const description = `{"type":"doc","version":1,"content":[{"type":"paragraph","content":[{"type":"text","text":"It "},{"type":"text","text":"hangs","marks":[{"type":"strong"}]}]}]}`

func comment(who, body string) string {
	return fmt.Sprintf(`{"id":"1","author":{"accountId":"x","displayName":%q},"created":"2026-12-13T12:00:00.000+0000","body":{"type":"doc","version":1,"content":[{"type":"paragraph","content":[{"type":"text","text":%q}]}]}}`, who, body)
}

func detailed(site *jiratest.Site) *jiratest.Site {
	withIssues(site)
	site.Issues["APP-1"] = fields("Login times out", "In Progress", "indeterminate", `,"description":`+description+`,"duedate":"2026-12-20",
		"parent":{"key":"APP-9","fields":{"summary":"Sign-in"}},"customfield_1":5,"customfield_2":"0|i0001:","customfield_3":[{"id":7,"name":"Sprint 4"}],"customfield_4":null,
		"customfield_5":{"value":"Platform"},"customfield_6":"{}","customfield_7":"dark_purple","customfield_8":[]`)
	site.Names = map[string]string{"customfield_1": "Story Points", "customfield_2": "Rank", "customfield_3": "Sprint", "customfield_4": "Team", "customfield_5": "Area", "customfield_6": "Development", "customfield_7": "Issue colour", "customfield_8": "Organizations"}
	site.Schema = map[string]string{"customfield_2": "com.pyxis.greenhopper.jira:gh-lexo-rank", "customfield_7": "com.pyxis.greenhopper.jira:jsw-issue-color",
		"customfield_6": "com.atlassian.jira.plugins.jira-development-integration-plugin:devsummarycf"}
	for i := range 7 {
		site.Comments = map[string][]string{"APP-1": append(site.Comments["APP-1"], comment("Bob", fmt.Sprintf("comment %d", i+1)))}
	}
	return site
}

func TestView(t *testing.T) {
	e := newEnv(t, detailed(acme())).login("acme").tty()
	r := e.ok("issue", "view", "app-1")
	has(t, r.out, "APP-1", "Login times out", "In Progress", "Bug", "High", "Ada Lovelace", "Bob", "web", "2026-12-20", "APP-9 Sign-in",
		"Story Points", "5", "Sprint 4", "Platform", "It **hangs**", "comment 7", "comment 3", "2 earlier comments", "https://acme.atlassian.net/browse/APP-1")
	hasNot(t, r.out, "Rank", "Team", "Development", "Issue colour", "Organizations", "comment 2")
	if strings.Index(r.out, "comment 3") > strings.Index(r.out, "comment 7") {
		t.Error("comments aren't oldest first")
	}
	has(t, e.ok("issue", "view", "APP-1", "--all-comments").out, "comment 1", "comment 7")
}

func TestViewJSON(t *testing.T) {
	site := detailed(acme())
	site.PageSize = 3
	e := newEnv(t, site).login("acme")
	var got struct {
		Key, Description string
		Parent           struct{ Key, Summary string }
		Fields           map[string]any
		Comments         []struct {
			Author struct{ Name string }
			Body   string
		}
	}
	if err := json.Unmarshal([]byte(e.ok("issue", "view", "APP-1", "--json").out), &got); err != nil {
		t.Fatal(err)
	}
	if got.Description != "It **hangs**" || got.Parent.Key != "APP-9" || len(got.Comments) != 7 || got.Comments[0].Body != "comment 1" {
		t.Errorf("got %+v", got)
	}
	if fmt.Sprint(got.Fields) != "map[Area:Platform Sprint:[Sprint 4] Story Points:5]" {
		t.Errorf("fields: %v", got.Fields)
	}
}

func TestViewFindsTheIssueFromTheBranch(t *testing.T) {
	e := newEnv(t, detailed(acme())).login("acme").branch("feat/APP-1-utf-8-names")
	has(t, e.ok("issue", "view").out, "Login times out")
}

func TestViewSkipsWordsInTheBranchThatOnlyLookLikeKeys(t *testing.T) {
	e := newEnv(t, detailed(acme())).login("acme").branch("fix/UTF-8-in-APP-1")
	has(t, e.ok("issue", "view").out, "Login times out")
}

func TestViewWithoutAKey(t *testing.T) {
	e := newEnv(t, detailed(acme())).login("acme")
	e.run("issue", "view").fails(t, exitUsage, "which issue")
	e.branch("main").run("issue", "view").fails(t, exitUsage, `branch "main"`)
}

func TestViewKeyForms(t *testing.T) {
	e := newEnv(t, detailed(acme()), globex()).login("globex", "acme")
	has(t, e.ok("issue", "view", "https://acme.atlassian.net/browse/APP-1?focusedId=1").out, "Login times out")
	has(t, e.ok("issue", "view", "1", "-p", "APP").out, "Login times out")
	e.run("issue", "view", "1").fails(t, exitUsage, "--project")
	e.run("issue", "view", "nope").fails(t, exitUsage, `"nope"`, "ABC-123")
	e.run("issue", "view", "https://other.atlassian.net/browse/APP-1").fails(t, exitAuth, "other.atlassian.net")
}

func TestViewMissingIssue(t *testing.T) {
	e := newEnv(t, detailed(acme())).login("acme")
	e.run("issue", "view", "APP-99").fails(t, exitError, "APP-99", "acme.atlassian.net")
}

func TestViewWeb(t *testing.T) {
	e := newEnv(t, detailed(acme())).login("acme")
	e.ok("issue", "view", "APP-1", "--web")
	if e.opened[0] != "https://acme.atlassian.net/browse/APP-1" {
		t.Errorf("opened %v", e.opened)
	}
}

func TestTextFromJiraCannotControlTheTerminal(t *testing.T) {
	site := acme()
	site.Issues["APP-1"] = fields("a\x1b[2Jb\u009b2J", "To Do", "new", "")
	site.Issues["APP-1"] = strings.NewReplacer(`\x1b`, `\u001b`, `\x9b`, `\u009b`).Replace(site.Issues["APP-1"])
	site.Results = []string{"APP-1"}
	e := newEnv(t, site).login("acme")
	for _, args := range [][]string{{"issue", "list"}, {"issue", "view", "APP-1"}, {"issue", "list", "--jq", ".[].summary"}, {"issue", "list", "--json"}} {
		hasNot(t, e.ok(args...).out, "\x1b")
		hasNot(t, e.tty().ok(args...).out, "\x1b", "\u009b")
		e.app.OutTTY = false
	}
}
