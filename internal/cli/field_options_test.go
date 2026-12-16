package cli

import (
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jiratest"
)

// optioned is fielded, with a team-managed project's own issue type too.
func optioned() *jiratest.Site {
	site := fielded(acme())
	site.ProjectInfo = map[string]string{"OPS": `{"id":"10001","key":"OPS","name":"Operations","style":"next-gen"}`}
	site.Types = append(site.Types, jiratest.Type{ID: "9", Name: "Task", Project: "OPS"})
	return site
}

func values(site *jiratest.Site, field, context string) string {
	for _, f := range site.Fields {
		for _, c := range f.Contexts {
			if f.Name == field && c.Name == context {
				var out []string
				for _, o := range c.Options {
					v := o.Value
					if o.Disabled {
						v += "(off)"
					}
					out = append(out, v)
				}
				return strings.Join(out, ",")
			}
		}
	}
	return "?"
}

func TestOptionList(t *testing.T) {
	e := newEnv(t, optioned()).login("acme")
	r := e.ok("field", "option", "list", "Change type")
	if r.out != "5001\tStandard\tenabled\n5002\tNormal\tenabled\n5003\tEmergency\tenabled\n" {
		t.Errorf("got %q", r.out)
	}
	e.run("field", "option", "list", "Area").fails(t, exitUsage, "Area has 2 contexts; pick one with --context, or a project with -p: Shop, Everywhere else")
	has(t, e.ok("field", "option", "list", "Area", "-p", "APP").out, "Checkout")
	has(t, e.ok("field", "option", "list", "Area", "-p", "OPS").out, "General") // the global one
	has(t, e.ok("field", "option", "list", "Area", "--context", "shop").out, "Search")
	e.run("field", "option", "list", "Area", "--context", "Nope").fails(t, exitError, `Area has no context "Nope"`)
	e.run("field", "option", "list", "Story Points").fails(t, exitUsage, "Story Points is a number field, which has no options")
}

func TestOptionAdd(t *testing.T) {
	site := optioned()
	e := newEnv(t, site).login("acme")
	has(t, e.ok("field", "option", "add", "Change type", "Major", "Minor").err, "Added Major and Minor to Change type")
	if got := values(site, "Change type", "Default"); got != "Standard,Normal,Emergency,Major,Minor" {
		t.Errorf("options %s", got)
	}
	e.run("field", "option", "add", "Change type", "normal").fails(t, exitError, "already exists")
}

func TestOptionRenameDisableEnable(t *testing.T) {
	site := optioned()
	e := newEnv(t, site).login("acme")
	has(t, e.ok("field", "option", "rename", "Change type", "Normal", "Routine").err, "Renamed Normal to Routine in Change type")
	has(t, e.ok("field", "option", "disable", "Change type", "Emergency", "routine").err, "Disabled Emergency and Routine in Change type")
	if got := values(site, "Change type", "Default"); got != "Standard,Routine(off),Emergency(off)" {
		t.Errorf("options %s", got)
	}
	has(t, e.ok("field", "option", "enable", "Change type", "Emergency").err, "Enabled Emergency in Change type")
	if got := values(site, "Change type", "Default"); got != "Standard,Routine(off),Emergency" {
		t.Errorf("options %s", got)
	}
	e.run("field", "option", "rename", "Change type", "Nope", "x").fails(t, exitError, `Change type has no option "Nope"`)
}

func TestOptionMove(t *testing.T) {
	site := optioned()
	e := newEnv(t, site).login("acme")
	e.ok("field", "option", "move", "Change type", "Emergency", "--first")
	if got := values(site, "Change type", "Default"); got != "Emergency,Standard,Normal" {
		t.Errorf("options %s", got)
	}
	e.ok("field", "option", "move", "Change type", "Emergency", "--after", "Normal")
	if got := values(site, "Change type", "Default"); got != "Standard,Normal,Emergency" {
		t.Errorf("options %s", got)
	}
	e.ok("field", "option", "move", "Change type", "Standard", "--last")
	if got := values(site, "Change type", "Default"); got != "Normal,Emergency,Standard" {
		t.Errorf("options %s", got)
	}
	e.run("field", "option", "move", "Change type", "Standard").fails(t, exitUsage, "--first, --last or --after")
}

func TestOptionDelete(t *testing.T) {
	site := optioned()
	e := newEnv(t, site).login("acme")
	e.run("field", "option", "delete", "Change type", "Emergency").fails(t, exitUsage, "--yes")
	has(t, e.ok("field", "option", "delete", "Change type", "Emergency", "--yes").err, "Deleted Emergency from Change type")
	if got := values(site, "Change type", "Default"); got != "Standard,Normal" {
		t.Errorf("options %s", got)
	}
	e.tty("y")
	e.ok("field", "option", "delete", "Change type", "Normal")
	has(t, e.asked[0], "Delete Normal from Change type?", "disable")
}

func TestContextList(t *testing.T) {
	e := newEnv(t, optioned()).login("acme")
	r := e.ok("field", "context", "list", "Area")
	if r.out != "1\tShop\tAPP\tBug\t2\n2\tEverywhere else\t\t\t1\n" {
		t.Errorf("got %q", r.out)
	}
	r = e.tty().ok("field", "context", "list", "Area")
	has(t, r.out, "NAME", "PROJECTS", "ISSUE TYPES", "OPTIONS", "Everywhere else  every project  every issue type  1")
}

func TestContextCreate(t *testing.T) {
	site := optioned()
	e := newEnv(t, site).login("acme")
	site.Projects = append(site.Projects, "WEB")
	r := e.ok("field", "context", "create", "Area", "Web", "--project", "web", "--type", "task", "--description", "For the web")
	has(t, r.err, "Created context Web for Area")
	if got := e.made("field/customfield_10010/context"); got != `{"description":"For the web","issueTypeIds":["1"],"name":"Web","projectIds":["10002"]}` {
		t.Errorf("sent %s", got)
	}
	// A project can have several contexts, but not two for the same issue type.
	e.ok("field", "context", "create", "Area", "Shop tasks", "--project", "APP", "--type", "Task")
	e.run("field", "context", "create", "Area", "X", "--project", "APP", "--type", "Bug").fails(t, exitError, "both cover projects [10000] for issue types [2]")
	e.run("field", "context", "create", "Area", "X").fails(t, exitError, "both cover all projects for all issue types")
	e.run("field", "context", "create", "Area", "X", "--project", "OPS").fails(t, exitUsage, "OPS is team-managed, so it has fields of its own")
	e.run("field", "context", "create", "Area", "X", "--project", "APP", "--type", "Epic").fails(t, exitUsage,
		`there's no issue type "Epic" that company-managed projects share; there's Task, Bug`)
}

func TestContextEdit(t *testing.T) {
	site := optioned()
	site.Projects = append(site.Projects, "WEB")
	e := newEnv(t, site).login("acme")
	has(t, e.ok("field", "context", "edit", "Area", "Shop", "--name", "Shop app", "--add-project", "WEB", "--remove-type", "Bug", "--add-type", "Task").err, "Changed Shop app")
	r := e.ok("field", "context", "list", "Area")
	if !strings.HasPrefix(r.out, "1\tShop app\tAPP, WEB\tTask\t2\n") {
		t.Errorf("got %q", r.out)
	}
	has(t, e.ok("field", "context", "edit", "Area", "Shop app", "--remove-project", "APP").err, "Changed Shop app")
	e.run("field", "context", "edit", "Area", "Shop app").fails(t, exitUsage, "nothing to change")
}

func TestContextDelete(t *testing.T) {
	site := optioned()
	e := newEnv(t, site).login("acme")
	e.run("field", "context", "delete", "Area", "Shop").fails(t, exitUsage, "--yes")
	e.tty("y")
	e.ok("field", "context", "delete", "Area", "Shop")
	has(t, e.asked[0], "Delete context Shop from Area? Its 2 options go with it")
	has(t, e.ok("field", "view", "Area").out, "Everywhere else")
	hasNot(t, e.ok("field", "view", "Area").out, "Shop")
}
