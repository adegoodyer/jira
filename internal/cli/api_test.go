package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAPIGet(t *testing.T) {
	e, _ := ready(t)
	r := e.ok("api", "myself")
	if !strings.HasPrefix(r.out, `{"accountId":"id-ada",`) {
		t.Errorf("not Jira's own output: %q", r.out)
	}
	has(t, e.jira.Last("myself").Path, "/ex/jira/cloud-acme/rest/api/3/myself")
	e.ok("api", "-X", "GET", "user/search", "-f", "query=bob")
	if q := e.jira.Last("user/search").Query["query"]; len(q) != 1 || q[0] != "bob" {
		t.Errorf("query %v", q)
	}
	e.ok("api", "/rest/api/3/myself?expand=groups")
	if q := e.jira.Last("myself").Query["expand"]; len(q) != 1 || q[0] != "groups" {
		t.Errorf("query %v", q)
	}
}

func TestAPIInATerminalIsIndented(t *testing.T) {
	e, _ := ready(t)
	has(t, e.tty().ok("api", "myself").out, "{\n  \"accountId\": \"id-ada\"")
}

func TestAPIChanges(t *testing.T) {
	e, _ := ready(t)
	r := e.ok("api", "issue/APP-1/comment", "-F", "body.type=doc", "-F", "body.version=1", "-f", "body.content=x")
	if r.out != "{\"id\":\"77\"}\n" {
		t.Errorf("stdout %q", r.out)
	}
	if got := e.sent("POST", "/issue/APP-1/comment"); got != `{"body":{"content":"x","type":"doc","version":1}}` {
		t.Errorf("sent %s", got)
	}
	e.ok("api", "-X", "PUT", "issue/APP-1", "-F", "fields.summary=null", "-F", "notifyUsers=false", "-f", "fields.labels=5")
	if got := e.sent("PUT", "/issue/APP-1"); got != `{"fields":{"labels":"5","summary":null},"notifyUsers":false}` {
		t.Errorf("sent %s", got)
	}
	if r := e.runIn(`{"body":{"type":"doc","version":1,"content":[]}}`, "api", "issue/APP-1/comment", "--input", "-"); r.code != 0 {
		t.Fatal(r.err)
	}
	has(t, e.sent("POST", "/issue/APP-1/comment"), `"version":1`)
	e.run("api", "issue/APP-1", "-X", "PUT", "--input", "-", "-f", "a=b").fails(t, exitUsage, "--input")
	e.run("api", "issue/APP-1", "-X", "FETCH").fails(t, exitUsage, "FETCH")
	e.run("api", "issue/APP-1", "-f", "nope").fails(t, exitUsage, "name=value")
}

func TestAPIFailures(t *testing.T) {
	e, _ := ready(t)
	r := e.run("api", "issue/APP-99")
	r.fails(t, exitError, "404")
	has(t, r.out, "Issue does not exist") // Jira's answer, for scripts
	e.run("api", "issue/APP-1/comment", "-f", "x=y").fails(t, exitError, "400")
}

// The gateway says the same for an endpoint that doesn't exist as for a missing scope.
func TestAPIScopeOrNoSuchEndpoint(t *testing.T) {
	e, site := ready(t)
	site.Tokens[0].Scopes = []string{"read:jira-work"}
	e.run("api", "myself").fails(t, exitAuth, "scope", "or there's no such endpoint", "Check the path")
}

func TestAPIBoardsAndSprints(t *testing.T) {
	e, _ := ready(t)
	e.ok("api", "/rest/agile/1.0/board")
	has(t, e.jira.Last("board").Path, "/ex/jira/cloud-acme/rest/agile/1.0/board")
}

func TestAPIPaginate(t *testing.T) {
	e, site := ready(t)
	site.PageSize = 2
	for args, want := range map[string]string{
		"project/search":        `["APP","OPS"]`, // startAt and isLast
		"/rest/agile/1.0/board": `["APP board","APP triage","OPS board"]`,
		"search/jql -f jql=x":   `["APP-1","APP-2"]`, // nextPageToken
	} {
		site.Results = []string{"APP-1", "APP-2"}
		site.PageSize = 1
		if strings.Contains(args, "project") || strings.Contains(args, "board") {
			site.PageSize = 2
		}
		r := e.ok(append(append([]string{"api"}, strings.Fields(args)...), "--paginate", "--jq", "[.[] | .key // .name]")...)
		var got []string
		_ = json.Unmarshal([]byte(r.out), &got)
		if b, _ := json.Marshal(got); string(b) != want {
			t.Errorf("%s: got %s, want %s", args, b, want)
		}
	}
	// A list with no pages is printed as it is.
	if r := e.ok("api", "user/search", "-f", "query=a", "--paginate", "--jq", "length"); r.out != "1\n" { // --paginate means GET
		t.Errorf("got %q", r.out)
	}
	e.run("api", "issue/APP-1", "-X", "PUT", "-f", "a=b", "--paginate").fails(t, exitUsage, "--paginate")
}

func TestAPIPlaceholders(t *testing.T) {
	e, _ := ready(t)
	e.branch("feat/APP-2-x")
	e.ok("config", "set", "project", "OPS")
	e.ok("api", "issue/{issue}/comment")
	has(t, e.jira.Last("/comment").Path, "issue/APP-2/comment")
	e.ok("api", "issue/createmeta/{project}/issuetypes")
	has(t, e.jira.Last("createmeta").Path, "createmeta/OPS/issuetypes")
}

func TestAPIAddresses(t *testing.T) {
	e, _ := newEnv(t, editable(), detailedWeb()), 0
	e.login("acme", "globex")
	e.ok("api", "https://globex.atlassian.net/rest/api/3/myself")
	has(t, e.jira.Last("myself").Path, "cloud-globex")
	e.ok("api", "myself", "--site", "globex")
	has(t, e.jira.Last("myself").Path, "cloud-globex")
	e.run("api", "https://other.example.com/rest/api/3/myself").fails(t, exitAuth, "other.example.com")
}

func TestAPINoContent(t *testing.T) {
	e, _ := ready(t)
	if r := e.ok("api", "-X", "PUT", "issue/APP-1/assignee", "-F", "accountId=null"); r.out != "" {
		t.Errorf("stdout %q", r.out)
	}
}

func TestAPIRepeatsOnlyWhatIsSafe(t *testing.T) {
	e, _ := ready(t)
	before := e.jira.Count("myself")
	e.jira.Down = 1
	e.ok("api", "myself") // reading is safe to repeat
	if n := e.jira.Count("myself") - before; n != 2 {
		t.Errorf("%d tries", n)
	}
	e.jira.Down = 1
	e.run("api", "issue/APP-1/comment", "-f", "body.type=doc").fails(t, exitError, "503")
	if n := e.jira.Count("/comment"); n != 1 {
		t.Errorf("%d tries; the first may have worked", n)
	}
}
