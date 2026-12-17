package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jiratest"
)

// screened has a one-tab default screen, a two-tab bug screen, and a team-managed
// project's own, used by two screen schemes.
func screened() *jiratest.Site {
	site := fielded(acme())
	site.ProjectInfo = map[string]string{"OPS": `{"id":"10001","key":"OPS","name":"Operations","style":"next-gen"}`}
	site.Screens = []jiratest.Screen{
		{ID: "1", Name: "Default Screen", Tabs: []jiratest.Tab{{ID: "11", Name: "Field Tab", Fields: []string{"summary", "customfield_10010"}}}},
		{ID: "2", Name: "Bug Screen", Tabs: []jiratest.Tab{{ID: "21", Name: "Details", Fields: []string{"summary", "priority"}},
			{ID: "22", Name: "More", Fields: []string{"customfield_10038"}}}},
		{ID: "3", Name: "OPS screen", Project: "OPS", Tabs: []jiratest.Tab{{ID: "31", Name: "Fields"}}},
	}
	site.ScreenSchemes = []jiratest.ScreenScheme{{Name: "Default scheme", Screens: map[string]string{"default": "1"}},
		{Name: "Bug scheme", Screens: map[string]string{"default": "1", "edit": "2", "view": "2"}}}
	return site
}

func tabFields(site *jiratest.Site, screen, tab string) string {
	for _, sc := range site.Screens {
		for _, t := range sc.Tabs {
			if sc.Name == screen && t.Name == tab {
				return strings.Join(t.Fields, ",")
			}
		}
	}
	return "?"
}

func TestScreenList(t *testing.T) {
	e := newEnv(t, screened()).login("acme")
	if r := e.ok("screen", "list"); r.out != "1\tDefault Screen\t\n2\tBug Screen\t\n3\tOPS screen\tOPS\n" {
		t.Errorf("got %q", r.out)
	}
	if r := e.ok("screen", "list", "--search", "bug"); r.out != "2\tBug Screen\t\n" {
		t.Errorf("got %q", r.out)
	}
	has(t, e.tty().ok("screen", "list").out, "NAME", "PROJECT", "OPS screen      OPS")
}

func TestScreenView(t *testing.T) {
	e := newEnv(t, screened()).login("acme").tty()
	r := e.ok("screen", "view", "bug screen")
	has(t, r.out, "Bug Screen\n2\n\nUsed in  Bug scheme, for edit and view\n", "Details\n  Summary   summary\n  Priority  priority\n",
		"More\n  Story Points  customfield_10038\n")
	has(t, e.ok("screen", "view", "1").out, "Used in  Default scheme, for default; Bug scheme, for default")
	has(t, e.ok("screen", "view", "OPS screen").out, "Used in  nothing\nProject  OPS, team-managed")
	e.run("screen", "view", "Nope").fails(t, exitError, `there's no screen "Nope" on acme.atlassian.net`)
	e.app.OutTTY = false
	r = e.ok("screen", "view", "Bug Screen", "--jq", "[.usedBy[0].for, (.tabs | map([.name, (.fields | map(.id))]))]")
	if strings.TrimSpace(r.out) != `["edit",[["Details",["summary","priority"]],["More",["customfield_10038"]]]]` {
		t.Errorf("got %s", r.out)
	}
}

func TestScreenFieldAdd(t *testing.T) {
	site := screened()
	e := newEnv(t, site).login("acme")
	has(t, e.ok("screen", "field", "add", "Default Screen", "Story Points", "summary").err,
		"Summary is already on Default Screen, in Field Tab", "Added Story Points to Default Screen")
	if got := tabFields(site, "Default Screen", "Field Tab"); got != "summary,customfield_10010,customfield_10038" {
		t.Errorf("fields %s", got)
	}
	e.run("screen", "field", "add", "Bug Screen", "Area").fails(t, exitUsage, "Bug Screen has 2 tabs; pick one with --tab: Details, More")
	e.ok("screen", "field", "add", "Bug Screen", "Area", "--tab", "more")
	if got := tabFields(site, "Bug Screen", "More"); got != "customfield_10038,customfield_10010" {
		t.Errorf("fields %s", got)
	}
	e.run("screen", "field", "add", "Bug Screen", "Area", "--tab", "Nope").fails(t, exitError, `Bug Screen has no tab "Nope"`)
}

func TestScreenFieldRemoveAndMove(t *testing.T) {
	site := screened()
	e := newEnv(t, site).login("acme")
	has(t, e.ok("screen", "field", "remove", "Bug Screen", "Story Points").err, "Removed Story Points from Bug Screen")
	if got := tabFields(site, "Bug Screen", "More"); got != "" {
		t.Errorf("fields %s", got)
	}
	e.run("screen", "field", "remove", "Bug Screen", "Area").fails(t, exitError, "Area isn't on Bug Screen")
	e.ok("screen", "field", "move", "Bug Screen", "Priority", "--first")
	if got := tabFields(site, "Bug Screen", "Details"); got != "priority,summary" {
		t.Errorf("fields %s", got)
	}
	e.ok("screen", "field", "move", "Bug Screen", "Priority", "--after", "Summary")
	if got := tabFields(site, "Bug Screen", "Details"); got != "summary,priority" {
		t.Errorf("fields %s", got)
	}
	e.run("screen", "field", "move", "Bug Screen", "Priority").fails(t, exitUsage, "--first, --last or --after")
	e.run("screen", "field", "move", "Default Screen", "Area", "--after", "Priority").fails(t, exitError, "Priority isn't on Field Tab")
}

func TestScreenTabs(t *testing.T) {
	site := screened()
	e := newEnv(t, site).login("acme")
	r := e.ok("screen", "tab", "add", "Bug Screen", "Extra")
	has(t, r.err, "Added tab Extra to Bug Screen")
	if r.out != site.Screens[1].Tabs[2].ID+"\n" {
		t.Errorf("printed %q", r.out)
	}
	e.run("screen", "tab", "add", "Bug Screen", "extra").fails(t, exitError, "already exists")
	has(t, e.ok("screen", "tab", "rename", "Bug Screen", "More", "Estimates").err, "Renamed More to Estimates on Bug Screen")
	e.ok("screen", "tab", "move", "Bug Screen", "Estimates", "--to", "1")
	var names []string
	for _, tab := range site.Screens[1].Tabs {
		names = append(names, tab.Name)
	}
	if !slices.Equal(names, []string{"Estimates", "Details", "Extra"}) {
		t.Errorf("tabs %v", names)
	}
	e.run("screen", "tab", "move", "Bug Screen", "Extra", "--to", "4").fails(t, exitUsage, "--to is 1 to 3")
	e.run("screen", "tab", "delete", "Bug Screen", "Estimates").fails(t, exitUsage, "--yes")
	e.tty("y")
	e.ok("screen", "tab", "delete", "Bug Screen", "Estimates")
	has(t, e.asked[0], "Delete tab Estimates from Bug Screen, and take its 1 field off the screen?")
	if len(site.Screens[1].Tabs) != 2 {
		t.Errorf("tabs %v", site.Screens[1].Tabs)
	}
}

func TestScreensNeedTheScope(t *testing.T) {
	site := screened()
	site.Tokens[0].Scopes = []string{"read:jira-work", "read:jira-user", "write:jira-work"}
	e := newEnv(t, site).login("acme")
	e.run("screen", "list").fails(t, exitAuth, "missing the scope manage:jira-project")
}
