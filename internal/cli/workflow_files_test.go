package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

func (e *env) export(name string) string {
	e.t.Helper()
	return e.ok("workflow", "export", name).out
}

func TestWorkflowExport(t *testing.T) {
	e := newEnv(t, flowing(acme())).login("acme")
	out := e.export("Shop flow")
	has(t, out, "# A Jira workflow", "workflow: Shop flow\nid: w-1\nversion: 0\n", "statuses:\n  - To Do\n  - In Progress\n  - In Review\n  - Done\n",
		"from: create", "from: any", "ruleKey: system:update-field")
	e.ok("workflow", "export", "Shop flow", "-o", "shop.yaml")
	if e.read("shop.yaml") != out {
		t.Error("the file isn't what was printed")
	}
	e.run("workflow", "export", "Shop flow", "-o", "shop.yaml").fails(t, exitError, "shop.yaml is already there; --clobber replaces it")
	has(t, e.export("Ops flow"), "project: OPS")
}

func TestWorkflowDiffAndValidate(t *testing.T) {
	e := newEnv(t, flowing(acme())).login("acme")
	file := e.export("Shop flow")
	e.file("same.yaml", file)
	has(t, e.ok("workflow", "diff", "same.yaml").err, "No changes")
	e.file("changed.yaml", strings.Replace(file, "name: Start\n", "name: Begin\n", 1))
	has(t, e.ok("workflow", "diff", "changed.yaml").out, "- ", "name: Start", "+ ", "name: Begin")
	has(t, e.ok("workflow", "validate", "changed.yaml").err, "Jira finds nothing wrong with it")
	e.file("broken.yaml", strings.Replace(file, "  - Done\n", "  - Done\n  - Nope\n", 1))
	e.run("workflow", "validate", "broken.yaml").fails(t, exitError, "there's no status Nope")
}

func TestWorkflowValidateReportsJira(t *testing.T) {
	site := flowing(acme())
	site.WorkflowProblems = []string{"WARNING: The transition has no screen.", "ERROR: The status is in use."}
	e := newEnv(t, site).login("acme")
	e.file("f.yaml", e.export("Shop flow"))
	e.run("workflow", "validate", "f.yaml").fails(t, exitError, "warning: transition Start: The transition has no screen.",
		"error: transition Start: The status is in use.")
}

func TestWorkflowApply(t *testing.T) {
	site := flowing(acme())
	e := newEnv(t, site).login("acme")
	file := e.export("Shop flow")
	changed := strings.Replace(file, "name: Finish\n", "name: Close\n", 1)
	changed = strings.Replace(changed, "  - Done\n", "  - Done\n  - {name: Blocked, category: in-progress}\n", 1)
	e.file("f.yaml", changed)
	e.run("workflow", "apply", "f.yaml").fails(t, exitUsage, "--yes")
	r := e.ok("workflow", "apply", "f.yaml", "--yes")
	has(t, r.out, "- ", "name: Finish", "+ ", "name: Close", "Blocked")
	has(t, r.err, "Updated Shop flow, now version 1")
	if len(site.Saved) != 1 {
		t.Fatalf("saved %d", len(site.Saved))
	}
	b, _ := json.Marshal(site.Saved[0])
	has(t, string(b), `"name":"Close"`, `"statusCategory":"IN_PROGRESS"`, `"layout":{"x":1,"y":2}`)
	hasNot(t, string(b), "preset.finish")
	// The file is now behind, so it's refused; an export has the change.
	e.run("workflow", "apply", "f.yaml", "--yes").fails(t, exitError, "has changed since this file was exported (version 0, now 1)")
	has(t, e.export("Shop flow"), "version: 1", "name: Close", "  - Blocked\n")
}

func TestWorkflowApplyAsks(t *testing.T) {
	site := flowing(acme())
	e := newEnv(t, site).login("acme")
	file := e.export("Shop flow")
	e.file("f.yaml", file)
	has(t, e.ok("workflow", "apply", "f.yaml").err, "Nothing to change")
	e.file("f.yaml", strings.Replace(file, "name: Start\n", "name: Begin\n", 1))
	e.tty("n")
	e.run("workflow", "apply", "f.yaml").fails(t, exitError, "Nothing changed")
	has(t, e.asked[0], "Apply these changes to Shop flow? APP uses it, so they apply to its issues at once")
	if len(site.Saved) != 0 {
		t.Error("saved")
	}
}

func TestWorkflowApplyStopsOnJirasErrors(t *testing.T) {
	site := flowing(acme())
	site.WorkflowProblems = []string{"ERROR: The status is in use."}
	e := newEnv(t, site).login("acme")
	file := e.export("Shop flow")
	e.file("f.yaml", strings.Replace(file, "name: Start\n", "name: Begin\n", 1))
	e.run("workflow", "apply", "f.yaml", "--yes").fails(t, exitError, "error: transition Begin: The status is in use.", "Jira won't take it")
	if len(site.Saved) != 0 {
		t.Error("saved")
	}
}

func TestWorkflowCreate(t *testing.T) {
	site := flowing(acme())
	e := newEnv(t, site).login("acme")
	file := e.export("Shop flow")
	e.file("f.yaml", file)
	e.run("workflow", "create", "f.yaml").fails(t, exitError, "A workflow with this name already exists")
	r := e.ok("workflow", "create", "f.yaml", "--name", "Shop copy")
	has(t, r.err, "Created workflow Shop copy")
	if r.out != "w-new-3\n" {
		t.Errorf("printed %q", r.out)
	}
	b, _ := json.Marshal(site.Saved[len(site.Saved)-1])
	has(t, string(b), `"name":"Shop copy"`, `"scope":{"type":"GLOBAL"}`)
	hasNot(t, string(b), `"version"`)
	has(t, e.ok("workflow", "list").out, "Shop copy")
}

// Jira gives its own read-only workflows' rules new IDs on every read; that's no change.
func TestWorkflowDiffIgnoresJirasRuleIDs(t *testing.T) {
	site := flowing(acme())
	site.Workflows[0].FreshRuleIDs = true
	e := newEnv(t, site).login("acme")
	file := e.export("Shop flow")
	if file == e.export("Shop flow") {
		t.Fatal("the fake didn't give new rule IDs")
	}
	e.file("f.yaml", file)
	has(t, e.ok("workflow", "diff", "f.yaml").err, "No changes")
	e.file("f.yaml", strings.Replace(file, "name: Start\n", "name: Begin\n", 1))
	r := e.ok("workflow", "diff", "f.yaml")
	has(t, r.out, "name: Begin")
	hasNot(t, r.out, "00000000-")
}
