package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jiratest"
)

// schemed has APP, company-managed, using a scheme of each kind but field
// configuration, and OPS, team-managed, with its own; and spare schemes nothing uses.
func schemed() *jiratest.Site {
	site := flowing(acme())
	site.ProjectInfo["APP"] = `{"id":"10000","key":"APP","name":"Shop","style":"classic","issueTypes":[{"id":"1","name":"Task","hierarchyLevel":0}]}`
	site.Schemes = []jiratest.Scheme{
		{Kind: "workflow", ID: "101", Name: "APP workflows", Projects: []string{"APP"}},
		{Kind: "workflow", ID: "102", Name: "Spare workflows", Moves: []string{"5"}},
		{Kind: "workflow", ID: "103", Name: "Plain workflows"},
		{Kind: "issue-type", ID: "201", Name: "APP types", Projects: []string{"APP"}},
		{Kind: "issue-type", ID: "202", Name: "Spare types"},
		{Kind: "issue-type-screen", ID: "301", Name: "APP screens", Projects: []string{"APP"}, Uses: []string{"401"}},
		{Kind: "screen", ID: "401", Name: "APP screen scheme"},
		{Kind: "screen", ID: "402", Name: "Spare screen scheme"},
		{Kind: "permission", ID: "501", Name: "Default software scheme", Projects: []string{"APP"}},
		{Kind: "permission", ID: "502", Name: "Locked down"},
		{Kind: "permission", ID: "503", Name: "OPS: Simplified Permission Scheme", Projects: []string{"OPS"}},
		{Kind: "notification", ID: "601", Name: "Default Notification Scheme", Projects: []string{"APP", "OPS"}},
		{Kind: "notification", ID: "602", Name: "Quiet"},
		{Kind: "issue-security", ID: "701", Name: "OPS: Simplified Issue Security Scheme", Projects: []string{"OPS"}},
	}
	return site
}

func TestProjectSchemes(t *testing.T) {
	e := newEnv(t, schemed()).login("acme").tty()
	r := e.ok("project", "schemes", "APP")
	has(t, r.out, "Workflow             APP workflows", "Issue type           APP types", "Issue type screen    APP screens",
		"Field configuration  Jira's default", "Permission           Default software scheme", "Notification         Default Notification Scheme",
		"Issue security       none")
	r = e.ok("project", "schemes", "OPS")
	has(t, r.out, "Workflow        its own, as it's team-managed", "Permission      OPS: Simplified Permission Scheme", "Issue security  OPS: Simplified Issue Security Scheme")
	e.app.OutTTY = false
	r = e.ok("project", "schemes", "APP")
	if !strings.HasPrefix(r.out, "workflow\t101\tAPP workflows\nissue-type\t201\tAPP types\n") || !strings.Contains(r.out, "field-configuration\t\t\n") {
		t.Errorf("got %q", r.out)
	}
}

func TestSchemeList(t *testing.T) {
	e := newEnv(t, schemed()).login("acme")
	if r := e.ok("scheme", "list", "workflow"); r.out != "101\tAPP workflows\tAPP\n102\tSpare workflows\t\n103\tPlain workflows\t\n" {
		t.Errorf("got %q", r.out)
	}
	if r := e.ok("scheme", "list", "screen"); r.out != "401\tAPP screen scheme\tAPP screens\n402\tSpare screen scheme\t\n" {
		t.Errorf("got %q", r.out)
	}
	if r := e.ok("scheme", "list", "notification"); r.out != "601\tDefault Notification Scheme\tAPP, OPS\n602\tQuiet\t\n" {
		t.Errorf("got %q", r.out)
	}
	e.run("scheme", "list", "colour").fails(t, exitUsage, `there's no kind of scheme "colour"`, "workflow, issue-type")
	has(t, e.tty().ok("scheme", "list", "permission").out, "NAME", "USED BY", "Locked down", "OPS: Simplified Permission Scheme  OPS")
}

func TestSchemeAssign(t *testing.T) {
	site := schemed()
	e := newEnv(t, site).login("acme")
	e.run("scheme", "assign", "permission", "Locked down", "-p", "APP").fails(t, exitUsage, "--yes")
	has(t, e.ok("scheme", "assign", "permission", "locked down", "-p", "APP", "--yes").err, "APP now uses Locked down as its permission scheme")
	if got := e.sent("PUT", "/project/APP/permissionscheme"); got != `{"id":502}` {
		t.Errorf("sent %s", got)
	}
	has(t, e.ok("scheme", "assign", "permission", "502", "-p", "APP", "--yes").err, "APP already uses Locked down")
	e.ok("scheme", "assign", "issue-type", "Spare types", "-p", "APP", "--yes")
	if got := e.sent("PUT", "/issuetypescheme/project"); got != `{"issueTypeSchemeId":"202","projectId":"10000"}` {
		t.Errorf("sent %s", got)
	}
	e.tty("y")
	e.ok("scheme", "assign", "notification", "Quiet", "-p", "APP")
	has(t, e.asked[0], "Make APP use Quiet as its notification scheme?")
	if got := e.sent("PUT", "/project/APP"); got != `{"notificationScheme":602}` {
		t.Errorf("sent %s", got)
	}
}

func TestSchemeAssignWorkflow(t *testing.T) {
	site := schemed()
	site.Statuses = append(site.Statuses, jiratest.Status{ID: "7", Name: "Open", Category: "new", Unused: true})
	e := newEnv(t, site).login("acme")
	// Issues in In Review have nowhere to go in the spare scheme's workflows.
	e.run("scheme", "assign", "workflow", "Spare workflows", "-p", "APP", "--yes").fails(t, exitError,
		"Status mappings are required", `say where issues in each go with --map, such as --map "In Review=In Progress"`,
		"APP's statuses now: To Do, In Progress, In Review, Done")
	e.run("scheme", "assign", "workflow", "Spare workflows", "-p", "APP", "--yes", "--map", "Nope=Done").fails(t, exitUsage, `there's no status "Nope"`)
	e.run("scheme", "assign", "workflow", "Spare workflows", "-p", "APP", "--yes", "--map", "In Review").fails(t, exitUsage, "--map is old=new")
	has(t, e.ok("scheme", "assign", "workflow", "Spare workflows", "-p", "APP", "--yes", "--map", "In Review=In Progress").err,
		"APP now uses Spare workflows as its workflow scheme")
	b, _ := json.Marshal(e.jira.Last("/workflowscheme/project/switch").Body)
	if got := string(b); got != `{"mappingsByIssueTypeOverride":[{"issueTypeId":"1","statusMappings":[{"newStatusId":"3","oldStatusId":"5"}]}],"projectId":"10000","targetSchemeId":"102"}` {
		t.Errorf("sent %s", got)
	}
	if e.jira.Count("/task/9001") < 1 {
		t.Error("didn't wait for the task")
	}
	e.ok("scheme", "assign", "workflow", "Plain workflows", "-p", "APP", "--yes")
	// A status no project uses yet is found too.
	e.ok("scheme", "assign", "workflow", "Spare workflows", "-p", "APP", "--yes", "--map", "In Review=Open")
}

func TestSchemeAssignRefused(t *testing.T) {
	e := newEnv(t, schemed()).login("acme")
	e.run("scheme", "assign", "workflow", "Plain workflows", "-p", "OPS", "--yes").fails(t, exitUsage, "OPS is team-managed, so it sets itself up")
	e.run("scheme", "assign", "screen", "Spare screen scheme", "-p", "APP", "--yes").fails(t, exitUsage, "issue-type-screen")
	e.run("scheme", "assign", "workflow", "Nope", "-p", "APP", "--yes").fails(t, exitError, `there's no workflow scheme "Nope"`)
	e.run("scheme", "assign", "workflow", "Plain workflows", "--yes").fails(t, exitUsage, "which project?")
}

func TestSchemesNeedJiraAdmin(t *testing.T) {
	site := schemed()
	site.Tokens[0].Scopes = []string{"read:jira-work", "read:jira-user", "write:jira-work", "manage:jira-project"}
	e := newEnv(t, site).login("acme")
	e.ok("scheme", "list", "permission")
	e.run("scheme", "list", "workflow").fails(t, exitAuth, "missing the scope manage:jira-configuration")
}
