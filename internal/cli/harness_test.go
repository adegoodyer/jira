package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adegoodyer/jira/internal/config"
	"github.com/adegoodyer/jira/internal/jiratest"
)

var now = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

// env runs commands end to end against a fake Jira, with its own config and git settings.
type env struct {
	t       *testing.T
	jira    *jiratest.Server
	app     *App
	keyring *config.MemoryKeyring
	vars    map[string]string
	answers []string
	asked   []string
	opened  []string
	// edit stands in for the editor: it gets the file's text and returns what's saved.
	edit func(string) string
	dir  string
}

type result struct {
	code     int
	out, err string
}

func acme() *jiratest.Site {
	return &jiratest.Site{
		Host: "acme.atlassian.net", CloudID: "cloud-acme",
		Tokens:   []jiratest.Token{{Email: "ada@example.com", Secret: "s3cret", Scopes: jiratest.AllScopes}},
		Me:       jiratest.User{ID: "id-ada", Name: "Ada Lovelace", Email: "ada@example.com"},
		Projects: []string{"APP", "OPS"},
		Issues:   map[string]string{},
		Boards: []jiratest.Board{{ID: 1, Name: "APP board", Type: "scrum", Project: "APP"},
			{ID: 2, Name: "APP triage", Type: "kanban", Project: "APP"}, {ID: 3, Name: "OPS board", Type: "simple", Project: "OPS"}},
		Sprints: []jiratest.Sprint{
			{ID: 1, Board: 1, Name: "APP Sprint 1", State: "closed", Start: "2026-11-16T09:00:00.000Z", End: "2026-11-30T09:00:00.000Z", Completed: "2026-11-30T16:00:00.000Z"},
			{ID: 2, Board: 1, Name: "APP Sprint 2", State: "active", Goal: "Ship login", Start: "2026-12-07T09:00:00.000Z", End: "2026-12-21T09:00:00.000Z"},
			{ID: 3, Board: 1, Name: "APP Sprint 3", State: "future"},
			{ID: 4, Board: 1, Name: "Hardening", State: "future"},
			{ID: 5, Board: 3, Name: "OPS Sprint 1", State: "active", Start: "2026-12-10T09:00:00.000Z", End: "2026-12-24T09:00:00.000Z"},
		},
	}
}

func globex() *jiratest.Site {
	s := acme()
	s.Host, s.CloudID, s.Projects = "globex.atlassian.net", "cloud-globex", []string{"WEB"}
	return s
}

func newEnv(t *testing.T, sites ...*jiratest.Site) *env {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(dir, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CEILING_DIRECTORIES", dir)
	work := filepath.Join(dir, "work")
	if err := os.Mkdir(work, 0o755); err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, jira: jiratest.New(t, sites...), keyring: &config.MemoryKeyring{}, dir: work,
		vars: map[string]string{"JIRA_CONFIG_DIR": filepath.Join(dir, "config")}}
	e.app = &App{
		Now: func() time.Time { return now }, Getenv: func(k string) string { return e.vars[k] },
		Dir: work, Transport: e.jira, Keyring: e.keyring, Width: 100, Version: "test", NoColor: true,
		OpenURL: func(u string) error { e.opened = append(e.opened, u); return nil },
		Edit: func(_ context.Context, s string) (string, error) {
			if e.edit == nil {
				return "", errors.New("unexpected editor")
			}
			return e.edit(s), nil
		},
		TempDir: dir,
	}
	return e
}

// tty makes output go to a terminal, where questions can be asked.
func (e *env) tty(answers ...string) *env {
	e.app.OutTTY, e.app.Prompt, e.answers = true, e, answers
	return e
}

func (e *env) next(question string) (string, error) {
	e.asked = append(e.asked, question)
	if len(e.answers) == 0 {
		return "", errors.New("unexpected question: " + question)
	}
	a := e.answers[0]
	e.answers = e.answers[1:]
	return a, nil
}

func (e *env) Ask(q string) (string, error)    { return e.next(q) }
func (e *env) Secret(q string) (string, error) { return e.next(q) }
func (e *env) Choose(q string, options []string) (int, error) {
	a, err := e.next(q)
	if err != nil {
		return 0, err
	}
	for i, o := range options {
		if o == a {
			return i, nil
		}
	}
	return 0, errors.New(a + " is not one of " + strings.Join(options, ", "))
}

func (e *env) runIn(stdin string, args ...string) result {
	e.t.Helper()
	var out, errOut bytes.Buffer
	e.app.In, e.app.Out, e.app.Err = strings.NewReader(stdin), &out, &errOut
	code := Run(context.Background(), e.app, args)
	for _, s := range []string{out.String(), errOut.String()} {
		if strings.Contains(s, "s3cret") {
			e.t.Errorf("token printed by %v", args)
		}
	}
	return result{code, out.String(), errOut.String()}
}

func (e *env) run(args ...string) result { e.t.Helper(); return e.runIn("", args...) }

// ok runs a command that has to work.
func (e *env) ok(args ...string) result {
	e.t.Helper()
	r := e.run(args...)
	if r.code != 0 {
		e.t.Fatalf("%v: exit %d\n%s%s", args, r.code, r.out, r.err)
	}
	return r
}

func (e *env) login(sites ...string) *env {
	e.t.Helper()
	for _, s := range sites {
		if r := e.runIn("s3cret\n", "auth", "login", "--site", s, "--email", "ada@example.com", "--with-token"); r.code != 0 {
			e.t.Fatalf("login to %s: exit %d: %s", s, r.code, r.err)
		}
	}
	return e
}

// branch puts the working directory on a branch of a new git repository.
func (e *env) branch(name string) *env {
	e.t.Helper()
	cmd := exec.Command("git", "init", "-q", "-b", name)
	cmd.Dir = e.dir
	if b, err := cmd.CombinedOutput(); err != nil {
		e.t.Fatalf("git init: %v: %s", err, b)
	}
	return e
}

// git runs git in the working directory and returns what it printed.
func (e *env) git(args ...string) string {
	e.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = e.dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	b, err := cmd.CombinedOutput()
	if err != nil {
		e.t.Fatalf("git %v: %v: %s", args, err, b)
	}
	return strings.TrimSpace(string(b))
}

func (r result) fails(t *testing.T, code int, parts ...string) {
	t.Helper()
	if r.code != code {
		t.Errorf("exit %d, want %d\n%s%s", r.code, code, r.out, r.err)
	}
	has(t, r.err, parts...)
}

func has(t *testing.T, s string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(s, p) {
			t.Errorf("missing %q in:\n%s", p, s)
		}
	}
}

func hasNot(t *testing.T, s string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if strings.Contains(s, p) {
			t.Errorf("unexpected %q in:\n%s", p, s)
		}
	}
}

func detailedWeb() *jiratest.Site {
	s := globex()
	s.Issues["WEB-1"] = fields("On globex", "To Do", "new", "")
	return s
}
