package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBoardListForTheProject(t *testing.T) {
	e := newEnv(t, acme()).login("acme")
	r := e.ok("board", "list", "-p", "app")
	if r.out != "1\tAPP board\tscrum\tAPP\n2\tAPP triage\tkanban\tAPP\n" {
		t.Errorf("got:\n%q", r.out)
	}
	if got := e.jira.Last("/board").Query["projectKeyOrId"]; len(got) != 1 || got[0] != "APP" {
		t.Errorf("asked for %v", got)
	}
}

func TestBoardListEveryProject(t *testing.T) {
	site := acme()
	site.PageSize = 2
	e := newEnv(t, site).login("acme").tty()
	r := e.ok("board", "list")
	lines := strings.Split(strings.TrimSpace(r.out), "\n")
	if len(lines) != 4 {
		t.Fatalf("got:\n%s", r.out)
	}
	has(t, lines[0], "ID", "NAME", "TYPE", "PROJECT")
	has(t, lines[3], "3", "OPS board", "simple", "OPS")
	has(t, r.err, "every project on acme.atlassian.net")
}

func TestBoardListJSON(t *testing.T) {
	e := newEnv(t, acme()).login("acme")
	r := e.ok("board", "list", "-p", "OPS", "--json")
	var got []map[string]any
	if err := json.Unmarshal([]byte(r.out), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"id": "3", "name": "OPS board", "type": "simple", "project": "OPS", "site": "acme.atlassian.net",
		"url": "https://acme.atlassian.net/secure/RapidBoard.jspa?rapidView=3"}
	if len(got) != 1 || !jsonEqual(got[0], want) {
		t.Errorf("got %v", got)
	}
}

func TestBoardListNoProject(t *testing.T) {
	e := newEnv(t, acme()).login("acme")
	e.run("board", "list", "-p", "NOPE").fails(t, exitError, "No project could be found with key 'NOPE'")
}

func TestBoardViewShowsItsSprints(t *testing.T) {
	e := newEnv(t, acme()).login("acme").tty()
	r := e.ok("board", "view", "1")
	has(t, r.out, "APP board", "RapidBoard.jspa?rapidView=1", "scrum", "APP",
		"APP Sprint 2", "active", "ends 2026-12-21", "APP Sprint 3", "future", "Hardening")
	hasNot(t, r.out, "APP Sprint 1") // closed
	if got := e.jira.Last("/sprint").Query["state"]; len(got) != 1 || got[0] != "active,future" {
		t.Errorf("asked for %v", got)
	}
}

func TestBoardViewByName(t *testing.T) {
	e := newEnv(t, acme()).login("acme").tty()
	has(t, e.ok("board", "view", "ops board").out, "OPS board", "OPS Sprint 1")
	has(t, e.ok("board", "view", "triage").out, "APP triage", "kanban")
	e.run("board", "view", "APP").fails(t, exitUsage, `"APP" matches several boards`, "APP board", "APP triage")
	e.run("board", "view", "nope").fails(t, exitError, `no board on acme.atlassian.net is called "nope"`)
}

// A kanban board has no sprints, so none are asked for.
func TestBoardViewKanban(t *testing.T) {
	e := newEnv(t, acme()).login("acme").tty()
	r := e.ok("board", "view", "2")
	has(t, r.out, "APP triage", "kanban")
	hasNot(t, r.out, "Sprint")
	if n := e.jira.Count("/sprint"); n != 0 {
		t.Errorf("asked for sprints %d times", n)
	}
}

func TestBoardViewMissing(t *testing.T) {
	e := newEnv(t, acme()).login("acme")
	e.run("board", "view", "99").fails(t, exitError, "there's no board 99 on acme.atlassian.net, or you can't see it")
}

func TestBoardViewWeb(t *testing.T) {
	e := newEnv(t, acme()).login("acme")
	e.ok("board", "view", "3", "--web")
	if len(e.opened) != 1 || e.opened[0] != "https://acme.atlassian.net/secure/RapidBoard.jspa?rapidView=3" {
		t.Errorf("opened %v", e.opened)
	}
}

func TestBoardViewJSON(t *testing.T) {
	e := newEnv(t, acme()).login("acme")
	r := e.ok("board", "view", "1", "--jq", "[.name, (.sprints | map(.id))]")
	if strings.TrimSpace(r.out) != `["APP board",["2","3","4"]]` {
		t.Errorf("got %s", r.out)
	}
}

func TestBoardFromTheProject(t *testing.T) {
	e := newEnv(t, acme()).login("acme")
	has(t, e.ok("board", "view", "-p", "OPS").out, "OPS board")
	// APP has two, and there's nobody to ask.
	e.run("board", "view", "-p", "APP").fails(t, exitUsage, "APP has several boards", "1  APP board", "2  APP triage",
		"--board", "jira config set board")
	e.tty("APP triage")
	has(t, e.ok("board", "view", "-p", "APP").out, "APP triage")
	if len(e.asked) != 1 || !strings.Contains(e.asked[0], "Which one") {
		t.Errorf("asked %v", e.asked)
	}
	e.run("board", "view").fails(t, exitUsage, "which board?")
}

func TestBoardSetting(t *testing.T) {
	e := newEnv(t, acme()).login("acme").branch("main")
	e.ok("config", "set", "board", "ops board")
	if got := e.git("config", "jira.board"); got != "3" {
		t.Errorf("saved %q", got)
	}
	has(t, e.ok("board", "view").out, "OPS board")
	// A project given on the command line beats the setting.
	e.run("board", "view", "-p", "APP").fails(t, exitUsage, "APP has several boards")
	e.run("config", "set", "board", "99").fails(t, exitError, "no board 99")
}

func TestBoardNeedsItsScopes(t *testing.T) {
	site := acme()
	site.Tokens[0].Scopes = []string{"read:jira-work", "read:jira-user"}
	e := newEnv(t, site).login("acme")
	e.run("board", "list").fails(t, exitAuth, "missing one of the scopes read:board-scope:jira-software, read:project:jira", "jira auth login")
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
