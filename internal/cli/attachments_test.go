package cli

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jiratest"
)

func attachment(id, name string, size int) string {
	return `{"id":"` + id + `","filename":"` + name + `","size":` + strconv.Itoa(size) + `,"mimeType":"application/octet-stream",
		"created":"2026-12-14T10:00:00.000+0000","author":{"accountId":"id-bob","displayName":"Bob"}}`
}

// attached has APP-1 with a picture and two logs of the same name, and APP-2 with
// one file.
func attached(site *jiratest.Site) *jiratest.Site {
	withIssues(site)
	site.Issues["APP-1"] = fields("Login times out", "In Progress", "indeterminate", `,"attachment":[`+
		attachment("901", "screen.png", 2048)+","+attachment("902", "app.log", 1500000)+","+attachment("903", "app.log", 7)+"]")
	site.Issues["APP-2"] = fields("Tidy the footer", "To Do", "new", `,"attachment":[`+attachment("904", "../../evil.txt", 4)+"]")
	site.Issues["APP-3"] = fields("Nothing attached", "To Do", "new", "")
	site.Files = map[string]string{"901": "PNGDATA", "902": "log one", "903": "log two", "904": "evil"}
	return site
}

func (e *env) file(name, content string) {
	e.t.Helper()
	if err := os.WriteFile(filepath.Join(e.dir, name), []byte(content), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) read(name string) string {
	e.t.Helper()
	b, err := os.ReadFile(filepath.Join(e.dir, name))
	if err != nil {
		e.t.Fatal(err)
	}
	return string(b)
}

// uploaded is what's been attached, when the site started with no files.
func uploaded(site *jiratest.Site) []string {
	out := slices.Collect(maps.Values(site.Files))
	slices.Sort(out)
	return out
}

func TestAttach(t *testing.T) {
	site := attached(acme())
	site.Files = nil
	e := newEnv(t, site).login("acme")
	e.file("a.txt", "hello")
	e.file("b.log", "lines")
	r := e.ok("issue", "attach", "APP-1", "a.txt", "b.log")
	has(t, r.err, "Attached a.txt to APP-1 (5 B)", "Attached b.log to APP-1")
	if got := uploaded(site); !slices.Equal(got, []string{"hello", "lines"}) {
		t.Errorf("uploaded %v", got)
	}
	if r := e.jira.Last("/attachments"); !strings.HasSuffix(r.Path, "/issue/APP-1/attachments") {
		t.Errorf("sent to %s", r.Path)
	}
}

func TestAttachToTheBranchIssue(t *testing.T) {
	site := attached(acme())
	site.Files = nil
	e := newEnv(t, site).login("acme").branch("feat/APP-2-footer")
	e.file("a.txt", "hello")
	has(t, e.ok("issue", "attach", "a.txt").err, "Attached a.txt to APP-2")
}

func TestAttachFromStandardInput(t *testing.T) {
	site := attached(acme())
	site.Files = nil
	e := newEnv(t, site).login("acme")
	r := e.runIn("piped text", "issue", "attach", "APP-1", "-", "--name", "notes.txt")
	if r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.err)
	}
	has(t, r.err, "Attached notes.txt to APP-1 (10 B)")
	if got := uploaded(site); !slices.Equal(got, []string{"piped text"}) {
		t.Errorf("uploaded %v", got)
	}
}

func TestAttachRefused(t *testing.T) {
	site := attached(acme())
	e := newEnv(t, site).login("acme")
	e.file("a.txt", "hello")
	e.run("issue", "attach", "APP-1", "nope.txt").fails(t, exitUsage, "there's no file nope.txt")
	e.run("issue", "attach", "APP-1", ".").fails(t, exitUsage, ". is a folder")
	e.run("issue", "attach", "APP-1", "-").fails(t, exitUsage, "--name")
	e.run("issue", "attach", "APP-1", "a.txt", "--name", "x").fails(t, exitUsage, "--name is for -")
	site.UploadLimit = 4
	e.run("issue", "attach", "APP-1", "a.txt").fails(t, exitError, "a.txt is 5 B, more than the 4 B acme.atlassian.net takes")
	site.UploadLimit = -1
	e.run("issue", "attach", "APP-1", "a.txt").fails(t, exitError, "acme.atlassian.net doesn't take attachments")
	if n := e.changes(); n != 0 {
		t.Errorf("%d changes", n)
	}
}

func TestViewShowsAttachments(t *testing.T) {
	e := newEnv(t, attached(acme())).login("acme").tty()
	r := e.ok("issue", "view", "APP-1")
	has(t, r.out, "Attachments", "screen.png  2.0 KB  Bob  2h ago", "app.log     1.4 MB")
	r = e.ok("issue", "view", "APP-1", "--jq", "[.attachments[] | .name]")
	if got := strings.Join(strings.Fields(r.out), ""); got != `["screen.png","app.log","app.log"]` {
		t.Errorf("got %s", got)
	}
}

func TestDownload(t *testing.T) {
	e := newEnv(t, attached(acme())).login("acme")
	r := e.ok("issue", "download", "APP-1", "screen.png")
	if r.out != filepath.Join(e.dir, "screen.png")+"\n" || e.read("screen.png") != "PNGDATA" {
		t.Errorf("printed %q", r.out)
	}
	e.run("issue", "download", "APP-1", "screen.png").fails(t, exitError, "screen.png is already there; --clobber replaces it")
	e.ok("issue", "download", "APP-1", "screen.png", "--clobber")
	// By ID, when names are shared, and into a folder that's made for it.
	r = e.ok("issue", "download", "APP-1", "903", "--dir", "logs")
	if e.read("logs/app.log") != "log two" {
		t.Errorf("printed %q", r.out)
	}
	// Only the name is used, never a path in it.
	e.ok("issue", "download", "APP-2")
	if e.read("evil.txt") != "evil" {
		t.Error("not saved by its name")
	}
}

func TestDownloadRefused(t *testing.T) {
	e := newEnv(t, attached(acme())).login("acme")
	e.run("issue", "download", "APP-1").fails(t, exitUsage, "APP-1 has 3 attachments; name the ones you want, or use --all", "903  app.log")
	e.run("issue", "download", "APP-1", "app.log").fails(t, exitUsage, `2 attachments are called "app.log"; use an ID: 902, 903`)
	e.run("issue", "download", "APP-1", "nope").fails(t, exitError, `APP-1 has no attachment "nope"`)
	e.run("issue", "download", "APP-3").fails(t, exitError, "APP-3 has no attachments")
}

func TestDownloadAll(t *testing.T) {
	site := attached(acme())
	site.Issues["APP-1"] = fields("x", "To Do", "new", `,"attachment":[`+attachment("901", "screen.png", 7)+","+attachment("903", "app.log", 7)+"]")
	e := newEnv(t, site).login("acme")
	e.ok("issue", "download", "APP-1", "--all")
	if e.read("screen.png") != "PNGDATA" || e.read("app.log") != "log two" {
		t.Error("not all downloaded")
	}
}

func TestDetach(t *testing.T) {
	site := attached(acme())
	e := newEnv(t, site).login("acme")
	e.run("issue", "detach", "APP-1", "screen.png").fails(t, exitUsage, "--yes")
	has(t, e.ok("issue", "detach", "APP-1", "screen.png", "--yes").err, "Deleted screen.png from APP-1")
	if _, ok := site.Files["901"]; ok {
		t.Error("not deleted")
	}
	e.tty("y")
	e.ok("issue", "detach", "APP-1", "902")
	has(t, e.asked[0], "Delete app.log from APP-1?")
}
