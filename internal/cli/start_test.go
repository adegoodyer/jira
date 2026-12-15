package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jiratest"
)

func TestBranchName(t *testing.T) {
	e, site := ready(t)
	site.Issues["APP-3"] = strings.Replace(fields(`Café: "Login" times out — after 30s, on   Safari/iOS!`, "To Do", "new", ""), `"name":"Bug"`, `"name":"Story"`, 1)
	for key, want := range map[string]string{
		"APP-1": "fix/APP-1-login-times-out",                           // a bug
		"APP-3": "feat/APP-3-cafe-login-times-out-after-30s-on-safari", // shortened at a word
	} {
		if r := e.ok("issue", "branch-name", key); r.out != want+"\n" {
			t.Errorf("%s: got %q, want %q", key, r.out, want)
		}
	}
	e.ok("config", "set", "branch", "{key}/{summary}", "--global")
	if r := e.ok("issue", "branch-name", "APP-1"); r.out != "APP-1/login-times-out\n" {
		t.Errorf("template: got %q", r.out)
	}
	e.run("config", "set", "branch", "{summary}", "--global").fails(t, exitUsage, "{key}")
	e.run("config", "set", "branch", "{key}/{nope}", "--global").fails(t, exitUsage, "{nope}", "{type}")
}

func TestBranchNameOfASummaryWithNoWordsInIt(t *testing.T) {
	e, site := ready(t)
	site.Issues["APP-1"] = fields("!!!", "To Do", "new", "")
	if r := e.ok("issue", "branch-name", "APP-1"); r.out != "fix/APP-1\n" {
		t.Errorf("got %q", r.out)
	}
}

// needShell skips a test whose branch command is shell, which Windows doesn't run them with.
func needShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("branch commands aren't run through a shell on Windows")
	}
}

// startable has APP-2 unassigned and to do, in a git repository on main.
func startable(t *testing.T) (*env, *jiratest.Site) {
	e, site := ready(t)
	e.branch("main")
	e.git("commit", "-q", "--allow-empty", "-m", "first")
	return e, site
}

func TestStart(t *testing.T) {
	e, _ := startable(t)
	r := e.ok("issue", "start", "APP-2")
	has(t, r.err, "APP-2 is assigned to Ada Lovelace", "APP-2 moved from To Do to In Progress", "On a new branch: fix/APP-2-tidy-the-footer")
	if r.out != "fix/APP-2-tidy-the-footer\n" {
		t.Errorf("stdout %q", r.out)
	}
	has(t, e.sent("PUT", "/issue/APP-2/assignee"), "id-ada")
	has(t, e.sent("POST", "/issue/APP-2/transitions"), `"id":"21"`)
	if b := e.git("branch", "--show-current"); b != "fix/APP-2-tidy-the-footer" {
		t.Errorf("on %q", b)
	}
	// Starting it again from main finds the branch that's there.
	e.git("switch", "-q", "main")
	has(t, e.ok("issue", "start", "APP-2").err, "Back on fix/APP-2-tidy-the-footer")
	if b := e.git("branch", "--show-current"); b != "fix/APP-2-tidy-the-footer" {
		t.Errorf("on %q", b)
	}
}

func TestStartChangesOnlyWhatIsNeeded(t *testing.T) {
	e, _ := startable(t)
	r := e.ok("issue", "start", "APP-1") // Ada's already, and in progress
	has(t, r.err, "APP-1 is already assigned to you", "APP-1 is already In Progress")
	if n := e.changes(); n != 0 {
		t.Errorf("made %d changes", n)
	}
}

// Most workflows have more than one status that counts as in progress, such as In Review.
func TestStartPrefersInProgress(t *testing.T) {
	e, _ := startable(t)
	e.ok("issue", "start", "APP-2", "--no-branch")
	has(t, e.sent("POST", "/transitions"), `"id":"21"`)
}

func TestStartWithSeveralInProgressStatusesAndNoneCalledThat(t *testing.T) {
	e, site := startable(t)
	site.Transitions[1].To = "Doing"
	e.run("issue", "start", "APP-2").fails(t, exitUsage, "Doing, In Review", "--status")
	if n := e.changes(); n != 0 {
		t.Errorf("made %d changes first", n)
	}
	if b := e.git("branch", "--show-current"); b != "main" {
		t.Errorf("made a branch anyway: %s", b)
	}
	e.ok("issue", "start", "APP-2", "--status", "doing")
	has(t, e.sent("POST", "/transitions"), `"id":"21"`)
	e.git("switch", "-q", "main")
	e.tty("In Review").ok("issue", "start", "APP-2")
	has(t, e.sent("POST", "/transitions"), `"id":"31"`)
}

func TestStartWhereNoStatusIsInProgress(t *testing.T) {
	e, site := startable(t)
	site.Transitions = site.Transitions[:1]
	r := e.ok("issue", "start", "APP-2")
	has(t, r.err, "no status that means in progress", "On a new branch")
}

func TestStartWithYourOwnBranchCommand(t *testing.T) {
	needShell(t)
	e, _ := startable(t)
	e.ok("config", "set", "branch-command", `printf '%s %s' {branch} {key} > made`)
	e.ok("issue", "start", "APP-2")
	b, _ := os.ReadFile(filepath.Join(e.dir, "made"))
	if string(b) != "fix/APP-2-tidy-the-footer APP-2" {
		t.Errorf("got %q", b)
	}
	if cur := e.git("branch", "--show-current"); cur != "main" {
		t.Errorf("made a git branch as well: %s", cur)
	}
}

func TestStartWhenTheBranchCannotBeMade(t *testing.T) {
	needShell(t)
	e, _ := startable(t)
	e.ok("config", "set", "branch-command", "exit 3")
	r := e.run("issue", "start", "APP-2")
	r.fails(t, exitError, "APP-2 is started, but the branch wasn't made", "exit 3", "jira issue start APP-2")
	has(t, r.err, "moved from To Do to In Progress")
}

func TestStartOutsideAGitRepository(t *testing.T) {
	e, _ := ready(t)
	r := e.ok("issue", "start", "APP-2")
	has(t, r.err, "not a git repository", "fix/APP-2-tidy-the-footer")
	if r.out != "" {
		t.Errorf("stdout %q", r.out)
	}
}

func TestStartWithoutABranch(t *testing.T) {
	e, _ := startable(t)
	r := e.ok("issue", "start", "APP-2", "--no-branch")
	hasNot(t, r.err, "branch")
	if cur := e.git("branch", "--show-current"); cur != "main" {
		t.Errorf("on %s", cur)
	}
}

func TestCreateAndStart(t *testing.T) {
	e, site := startable(t)
	site.Issues["APP-10"] = fields("Dark mode", "To Do", "new", `,"assignee":null`)
	r := e.ok("issue", "create", "-p", "APP", "-t", "Task", "--summary", "Dark mode", "--start")
	has(t, r.err, "Created APP-10", "APP-10 moved from To Do to In Progress", "On a new branch: fix/APP-10-dark-mode")
	if cur := e.git("branch", "--show-current"); cur != "fix/APP-10-dark-mode" {
		t.Errorf("on %s", cur)
	}
}

func TestBranchSettingsPerRepository(t *testing.T) {
	needShell(t)
	e, _ := startable(t)
	e.ok("config", "set", "branch-command", "echo global > made", "--global")
	e.ok("config", "set", "branch-command", "echo repo > made")
	has(t, e.ok("config", "list").out, "branch-command\techo repo > made\tthis repository", "branch-command\techo global > made\tglobal")
	e.ok("issue", "start", "APP-2")
	b, _ := os.ReadFile(filepath.Join(e.dir, "made"))
	if strings.TrimSpace(string(b)) != "repo" {
		t.Errorf("ran %q", b)
	}
	e.ok("config", "unset", "branch-command")
	e.ok("issue", "start", "APP-1")
	b, _ = os.ReadFile(filepath.Join(e.dir, "made"))
	if strings.TrimSpace(string(b)) != "global" {
		t.Errorf("ran %q", b)
	}
}

func TestLongSummariesAreShortenedAtAWord(t *testing.T) {
	for in, want := range map[string]string{"abcdef ghijkl": "abcdef", "abcdefghijklmno": "abcdefghij", "ab cd ef": "ab-cd-ef"} {
		if got := slug(in, 10); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestBranchCommandGetsTheNameSafelyQuoted(t *testing.T) {
	needShell(t)
	e, _ := startable(t)
	e.ok("config", "set", "branch", "{key}-a;b$(echo_c)")
	e.ok("config", "set", "branch-command", "printf %s {branch} > made")
	e.ok("issue", "start", "APP-2")
	b, _ := os.ReadFile(filepath.Join(e.dir, "made"))
	if string(b) != "APP-2-a;b$(echo_c)" {
		t.Errorf("got %q", b)
	}
}

func TestABranchNameGitRefusesStopsBeforeAnythingChanges(t *testing.T) {
	e, _ := startable(t)
	e.ok("config", "set", "branch", "{key} {summary}")
	e.run("issue", "start", "APP-2").fails(t, exitError, `git won't accept "APP-2 tidy-the-footer"`, "jira config set branch")
	if n := e.changes(); n != 0 {
		t.Errorf("made %d changes first", n)
	}
}
