package cli

import (
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jiratest"
)

// linked has APP-1 blocking APP-2, watched by two people including you, with time
// logged against an estimate.
func linked(site *jiratest.Site) *jiratest.Site {
	withIssues(site)
	site.Issues["APP-1"] = fields("Login times out", "In Progress", "indeterminate", `,
		"issuelinks":[{"id":"500","type":{"name":"Blocks","inward":"is blocked by","outward":"blocks"},
			"outwardIssue":{"key":"APP-2","fields":{"summary":"Tidy the footer","status":{"name":"To Do","statusCategory":{"key":"new"}}}}}],
		"watches":{"watchCount":2,"isWatching":true},
		"timetracking":{"originalEstimate":"4h","remainingEstimate":"2h 30m","timeSpent":"1h 30m"}`)
	site.Issues["APP-3"] = fields("Old work", "Done", "done", "")
	site.Issues["APP-2"] = fields("Tidy the footer", "To Do", "new", `,"issuelinks":[{"id":"500","type":{"name":"Blocks","inward":"is blocked by","outward":"blocks"},
		"inwardIssue":{"key":"APP-1","fields":{"summary":"Login times out","status":{"name":"In Progress","statusCategory":{"key":"indeterminate"}}}}}]`)
	site.Users = []jiratest.User{{ID: "id-bob", Name: "Bob Stone", Email: "bob@example.com"}}
	return site
}

func TestLink(t *testing.T) {
	e := newEnv(t, linked(acme())).login("acme")
	for args, want := range map[string]string{
		"APP-2 blocks APP-3":           `{"inwardIssue":{"key":"APP-2"},"outwardIssue":{"key":"APP-3"},"type":{"name":"Blocks"}}`,
		"APP-2 is|blocked|by APP-3":    `{"inwardIssue":{"key":"APP-3"},"outwardIssue":{"key":"APP-2"},"type":{"name":"Blocks"}}`,
		"APP-2 relates APP-3":          `{"inwardIssue":{"key":"APP-2"},"outwardIssue":{"key":"APP-3"},"type":{"name":"Relates"}}`,
		"app-2 Duplicate app-3":        `{"inwardIssue":{"key":"APP-2"},"outwardIssue":{"key":"APP-3"},"type":{"name":"Duplicate"}}`,
		"APP-2 is|duplicated|by APP-3": `{"inwardIssue":{"key":"APP-3"},"outwardIssue":{"key":"APP-2"},"type":{"name":"Duplicate"}}`,
	} {
		a := strings.Fields(args)
		for i := range a {
			a[i] = strings.ReplaceAll(a[i], "|", " ")
		}
		r := e.ok(append([]string{"issue", "link"}, a...)...)
		if got := e.sent("POST", "/issueLink"); got != want {
			t.Errorf("%s: sent %s", args, got)
		}
		has(t, r.err, strings.ToUpper(a[0])+" ", " APP-3")
	}
	has(t, e.ok("issue", "link", "APP-2", "is blocked by", "APP-3").err, "APP-2 is blocked by APP-3")
}

func TestLinkTheBranchIssue(t *testing.T) {
	e := newEnv(t, linked(acme())).login("acme").branch("feat/APP-2-footer")
	has(t, e.ok("issue", "link", "clones", "APP-3").err, "APP-2 clones APP-3")
}

func TestLinkRefused(t *testing.T) {
	e := newEnv(t, linked(acme())).login("acme")
	e.run("issue", "link", "APP-2", "is", "APP-3").fails(t, exitUsage, `"is" could be is blocked by, is cloned by or is duplicated by`)
	e.run("issue", "link", "APP-2", "fixes", "APP-3").fails(t, exitUsage, `there's no link "fixes"; there's blocks, is blocked by, clones`)
	e.run("issue", "link", "APP-2", "blocks", "APP-2").fails(t, exitUsage, "can't link APP-2 to itself")
	e.run("issue", "link", "APP-2", "blocks", "APP-99").fails(t, exitError, "Issue Does Not Exist")
	has(t, e.ok("issue", "link", "APP-1", "blocks", "APP-2").err, "APP-1 already blocks APP-2")
	if n := e.changes(); n != 1 { // only the one that was tried, for APP-99
		t.Errorf("%d changes", n)
	}
}

func TestUnlink(t *testing.T) {
	e := newEnv(t, linked(acme())).login("acme")
	has(t, e.ok("issue", "unlink", "APP-1", "APP-2").err, "APP-1 no longer blocks APP-2")
	if r := e.jira.Last("/issueLink/"); r.Method != "DELETE" || !strings.HasSuffix(r.Path, "/issueLink/500") {
		t.Errorf("sent %s %s", r.Method, r.Path)
	}
	e.run("issue", "unlink", "APP-1", "APP-3").fails(t, exitError, "APP-1 isn't linked to APP-3")
	has(t, e.ok("issue", "unlink", "APP-2", "APP-1").err, "APP-2 is no longer blocked by APP-1")
}

func TestViewShowsLinksWatchersAndTime(t *testing.T) {
	e := newEnv(t, linked(acme())).login("acme").tty()
	r := e.ok("issue", "view", "APP-1")
	has(t, r.out, "Watchers  2, you too", "Time      1h 30m logged, 2h 30m left of 4h", "Links", "blocks  APP-2  To Do  Tidy the footer")
	r = e.ok("issue", "view", "APP-1", "--jq", "[.watchers, .watching, .time.spent, .links[0].relation, .links[0].key]")
	if got := strings.Join(strings.Fields(r.out), ""); got != `[2,true,"1h30m","blocks","APP-2"]` {
		t.Errorf("got %s", got)
	}
	// An issue with none of them says nothing about them.
	r = e.ok("issue", "view", "APP-3")
	hasNot(t, r.out, "Watchers", "Time", "Links")
}

func TestWatch(t *testing.T) {
	e := newEnv(t, linked(acme())).login("acme")
	has(t, e.ok("issue", "watch", "APP-1", "APP-2").err, "Watching APP-1 and APP-2")
	if r := e.jira.Last("/APP-2/watchers"); r.Method != "POST" || r.Body != nil {
		t.Errorf("sent %s %v", r.Method, r.Body)
	}
	has(t, e.ok("issue", "watch", "APP-1", "--user", "bob").err, "Bob Stone is watching APP-1")
	if got := e.sent("POST", "/APP-1/watchers"); got != `{"value":"id-bob"}` {
		t.Errorf("sent %s", got)
	}
}

func TestUnwatch(t *testing.T) {
	e := newEnv(t, linked(acme())).login("acme")
	has(t, e.ok("issue", "unwatch", "APP-1").err, "Stopped watching APP-1")
	if r := e.jira.Last("/watchers"); r.Method != "DELETE" || r.Query["accountId"][0] != "id-ada" {
		t.Errorf("sent %s %v", r.Method, r.Query)
	}
	has(t, e.ok("issue", "unwatch", "APP-1", "--user", "Bob Stone").err, "Bob Stone isn't watching APP-1 any more")
	if r := e.jira.Last("/watchers"); r.Query["accountId"][0] != "id-bob" {
		t.Errorf("sent %v", r.Query)
	}
}

func TestLog(t *testing.T) {
	e := newEnv(t, linked(acme())).login("acme")
	has(t, e.ok("issue", "log", "APP-1", "1h30m", "--comment", "Fixed **it**", "--started", "2026-12-14 09:00").err, "Logged 1h 30m on APP-1")
	r := e.jira.Last("/worklog")
	if r.Body["timeSpent"] != "1h 30m" || r.Body["started"] != "2026-12-14T09:00:00.000+0000" || r.Query["adjustEstimate"][0] != "auto" {
		t.Errorf("sent %v %v", r.Body, r.Query)
	}
	has(t, e.sent("POST", "/worklog"), `"text":"it"`, `"marks":[{"type":"strong"}]`)
}

func TestLogTheBranchIssue(t *testing.T) {
	e := newEnv(t, linked(acme())).login("acme").branch("feat/APP-2-footer")
	e.ok("issue", "log", "2.5h", "--remaining", "1d")
	r := e.jira.Last("/worklog")
	if !strings.Contains(r.Path, "/APP-2/") || r.Body["timeSpent"] != "2.5h" || r.Query["newEstimate"][0] != "1d" || r.Query["adjustEstimate"][0] != "new" {
		t.Errorf("sent %s %v %v", r.Path, r.Body, r.Query)
	}
	if r.Body["started"] != "2026-12-14T12:00:00.000+0000" {
		t.Errorf("started %v", r.Body["started"])
	}
}

func TestLogRefused(t *testing.T) {
	e := newEnv(t, linked(acme())).login("acme")
	e.run("issue", "log", "APP-1", "90 minutes").fails(t, exitUsage, `"90 minutes" isn't a time; use one such as 1h 30m, 2d or 45m`)
	e.run("issue", "log", "APP-1", "0m").fails(t, exitUsage, "log more than no time")
	e.run("issue", "log", "APP-1").fails(t, exitUsage, "how long?")
	e.run("issue", "log", "APP-1", "1h", "--remaining", "lots").fails(t, exitUsage, "--remaining")
	if n := e.changes(); n != 0 {
		t.Errorf("%d changes", n)
	}
}
