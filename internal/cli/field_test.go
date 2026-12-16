package cli

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jiratest"
)

// fielded has a global select, one set up per project, two locked fields with the
// same name, and a number field.
func fielded(site *jiratest.Site) *jiratest.Site {
	site.Types = []jiratest.Type{{ID: "1", Name: "Task"}, {ID: "2", Name: "Bug"}}
	site.Fields = []jiratest.Field{
		{ID: "customfield_10005", Name: "Change type", Description: "How <b>risky</b>", Type: "select", Screens: 2,
			Contexts: []jiratest.FieldContext{{ID: "10105", Name: "Default", Options: jiratest.Options("Standard", "Normal", "Emergency")}}},
		{ID: "customfield_10010", Name: "Area", Type: "select", Screens: 1, Contexts: []jiratest.FieldContext{
			{ID: "1", Name: "Shop", Projects: []string{"APP"}, IssueTypes: []string{"2"}, Options: jiratest.Options("Checkout", "Search")},
			{ID: "2", Name: "Everywhere else", Options: jiratest.Options("General")}}},
		{ID: "customfield_10020", Name: "Sprint", Type: "gh-sprint", Locked: true, Screens: 3, Contexts: []jiratest.FieldContext{{ID: "3", Name: "Default"}}},
		{ID: "customfield_10036", Name: "Design", Type: "designcf", Locked: true, Contexts: []jiratest.FieldContext{{ID: "4", Name: "Default"}}},
		{ID: "customfield_10042", Name: "Design", Type: "designcf", Locked: true, Contexts: []jiratest.FieldContext{{ID: "5", Name: "Default"}}},
		{ID: "customfield_10038", Name: "Story Points", Type: "float", Contexts: []jiratest.FieldContext{{ID: "6", Name: "Default"}}},
	}
	return site
}

func TestFieldList(t *testing.T) {
	e := newEnv(t, fielded(acme())).login("acme").tty()
	r := e.ok("field", "list")
	lines := strings.Split(strings.TrimSpace(r.out), "\n")
	if len(lines) != 7 {
		t.Fatalf("got:\n%s", r.out)
	}
	has(t, lines[0], "ID", "NAME", "TYPE", "SCREENS", "CONTEXTS")
	has(t, lines[1], "customfield_10010", "Area", "select", "1", "2")
	has(t, lines[5], "customfield_10020", "Sprint", "gh-sprint", "locked")
	has(t, lines[6], "Story Points", "number")
	hasNot(t, r.out, "Summary")
	has(t, e.ok("field", "list", "--all").out, "summary", "Summary")
}

func TestFieldListPiped(t *testing.T) {
	e := newEnv(t, fielded(acme())).login("acme")
	r := e.ok("field", "list", "--search", "change")
	if r.out != "customfield_10005\tChange type\tselect\t2\t1\tno\n" {
		t.Errorf("got %q", r.out)
	}
	if got := e.jira.Last("field/search").Query["query"]; len(got) != 1 || got[0] != "change" {
		t.Errorf("searched %v", got)
	}
}

func TestFieldView(t *testing.T) {
	e := newEnv(t, fielded(acme())).login("acme").tty()
	r := e.ok("field", "view", "area")
	has(t, r.out, "Area\ncustomfield_10010\n\nType     select\nJQL      cf[10010]\nScreens  1",
		"Contexts", "Shop  APP; Bug", "Checkout, Search", "Everywhere else  every project and issue type", "General")
	r = e.ok("field", "view", "cf[10005]")
	has(t, r.out, "Change type", "How risky", "Standard, Normal, Emergency")
	for _, arg := range []string{"customfield_10005", "10005"} {
		has(t, e.ok("field", "view", arg).out, "Change type")
	}
	has(t, e.ok("field", "view", "Sprint").out, "Locked   yes, it belongs to Jira or an app")
	e.run("field", "view", "Design").fails(t, exitUsage, `2 fields are called "Design"; use an ID: customfield_10036, customfield_10042`)
	e.run("field", "view", "Nope").fails(t, exitError, `there's no field "Nope" on acme.atlassian.net`)
	r = e.ok("field", "view", "Summary")
	has(t, r.out, "Summary\nsummary", "JQL     summary", "Locked  yes, it's one of Jira's own fields")
	hasNot(t, r.out, "Contexts")
}

func TestFieldViewJSON(t *testing.T) {
	e := newEnv(t, fielded(acme())).login("acme")
	r := e.ok("field", "view", "Area", "--jq", "[.id, .type, (.contexts | map([.name, .projects, .issueTypes, (.options | map(.value))]))]")
	want := `["customfield_10010","select",[["Shop",["APP"],["Bug"],["Checkout","Search"]],["Everywhere else",[],[],["General"]]]]`
	if strings.TrimSpace(r.out) != want {
		t.Errorf("got  %s\nwant %s", r.out, want)
	}
}

// Seeing contexts takes Jira admin; without it, the rest is shown.
func TestFieldViewWithoutAdmin(t *testing.T) {
	site := fielded(acme())
	site.Tokens[0].Scopes = []string{"read:jira-work", "read:jira-user", "write:jira-work"}
	e := newEnv(t, site).login("acme").tty()
	r := e.ok("field", "view", "Area")
	has(t, r.out, "Area", "Type     select")
	has(t, r.err, "Its contexts and options need the manage:jira-configuration scope")
}

func TestFieldCreate(t *testing.T) {
	site := fielded(acme())
	e := newEnv(t, site).login("acme")
	r := e.ok("field", "create", "Risk", "--type", "select", "--option", "Low", "--option", "High", "--description", "How bad")
	has(t, r.err, "Created field Risk, customfield_10106", "It isn't on any screen yet")
	if r.out != "customfield_10106\n" {
		t.Errorf("printed %q", r.out)
	}
	if got := e.made("field"); got != `{"description":"How bad","name":"Risk","searcherKey":"com.atlassian.jira.plugin.system.customfieldtypes:multiselectsearcher","type":"com.atlassian.jira.plugin.system.customfieldtypes:select"}` {
		t.Errorf("sent %s", got)
	}
	if got := site.Fields[len(site.Fields)-1].Contexts[0].Options; len(got) != 2 || got[0].Value != "Low" || got[1].Value != "High" {
		t.Errorf("options %v", got)
	}
	e.ok("field", "create", "Due by", "--type", "date")
	if got := e.made("field"); !strings.Contains(got, "datepicker") || !strings.Contains(got, "daterange") {
		t.Errorf("sent %s", got)
	}
}

func TestFieldCreateRefused(t *testing.T) {
	e := newEnv(t, fielded(acme())).login("acme")
	e.run("field", "create", "X").fails(t, exitUsage, "--type", "checkboxes, date, datetime")
	e.run("field", "create", "X", "--type", "colour").fails(t, exitUsage, `there's no type "colour"`)
	e.run("field", "create", "X", "--type", "number", "--option", "1").fails(t, exitUsage, "--option is for select, multiselect, checkboxes and radio fields")
	e.run("field", "create", "", "--type", "text").fails(t, exitUsage, "a field needs a name")
	if n := e.changes(); n != 0 {
		t.Errorf("%d changes", n)
	}
}

func TestFieldEdit(t *testing.T) {
	site := fielded(acme())
	e := newEnv(t, site).login("acme")
	has(t, e.ok("field", "edit", "Change type", "--name", "Change kind", "--description", "").err, "Changed Change kind")
	if got := e.sent("PUT", "/field/customfield_10005"); got != `{"description":"","name":"Change kind"}` {
		t.Errorf("sent %s", got)
	}
	e.run("field", "edit", "Sprint", "--name", "x").fails(t, exitUsage, "Sprint is locked: it belongs to Jira or an app, so it can't be changed")
	e.run("field", "edit", "Area").fails(t, exitUsage, "nothing to change")
	e.run("field", "edit", "Summary", "--name", "x").fails(t, exitUsage, "Summary is one of Jira's own fields")
}

func TestFieldDelete(t *testing.T) {
	site := fielded(acme())
	e := newEnv(t, site).login("acme")
	e.run("field", "delete", "Story Points").fails(t, exitUsage, `--confirm "Story Points"`)
	r := e.ok("field", "delete", "story points", "--confirm", "Story Points")
	has(t, r.err, "Moved Story Points to the trash, with its values. Restore it within 60 days with: jira field restore customfield_10038")
	if !site.Fields[5].Trashed {
		t.Error("not trashed")
	}
	hasNot(t, e.ok("field", "list").out, "Story Points")
	has(t, e.ok("field", "restore", "customfield_10038").err, "Restored customfield_10038")
	e.run("field", "delete", "Sprint", "--confirm", "Sprint").fails(t, exitUsage, "Sprint is locked")
	e.tty("Area")
	e.ok("field", "delete", "Area")
	has(t, e.asked[0], "Delete Area, which is on 1 screen and 2 contexts, and all its values? To go ahead, type its name")
}

func TestFieldsNeedJiraAdmin(t *testing.T) {
	site := fielded(acme())
	site.Tokens[0].Scopes = []string{"read:jira-work", "read:jira-user", "write:jira-work", "manage:jira-project"}
	e := newEnv(t, site).login("acme")
	e.ok("field", "list")
	e.run("field", "create", "X", "--type", "text").fails(t, exitAuth, "missing the scope manage:jira-configuration")
}

// made is the body of the last request that made something at path, as JSON.
func (e *env) made(path string) string {
	e.t.Helper()
	for _, r := range slices.Backward(e.jira.Requests) {
		if r.Method == "POST" && strings.HasSuffix(r.Path, "/rest/api/3/"+path) {
			b, _ := json.Marshal(r.Body)
			return string(b)
		}
	}
	e.t.Fatalf("nothing made at %s", path)
	return ""
}
