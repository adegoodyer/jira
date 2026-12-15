package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jiratest"
)

// busy is a site where each part of the status finds something. The JQL each part
// sends decides what it gets, as it would from Jira.
func busy(site *jiratest.Site, prefix string) *jiratest.Site {
	add := func(key, summary, status, category, extra string) {
		site.Issues[prefix+key] = fields(summary, status, category, extra)
	}
	add("-1", "Being done", "In Progress", "indeterminate", "")
	add("-2", "Next in the sprint", "To Do", "new", "")
	add("-3", "Next by priority", "To Do", "new", "")
	add("-4", "Overdue", "To Do", "new", `,"duedate":"2026-12-10"`)
	add("-5", "Due tomorrow", "In Progress", "indeterminate", `,"duedate":"2026-12-15"`)
	add("-6", "Flagged", "To Do", "new", "")
	add("-7", "Bob changed it", "In Review", "indeterminate", `,"assignee":{"accountId":"id-bob","displayName":"Bob Stone"}`)
	site.Find = func(jql string) ([]string, string) {
		keys := func(n ...string) []string {
			for i := range n {
				n[i] = prefix + n[i]
			}
			return n
		}
		switch {
		case strings.HasPrefix(jql, "key = "):
			key := strings.Trim(strings.TrimPrefix(jql, "key = "), `"`)
			if _, ok := site.Issues[key]; ok {
				return []string{key}, ""
			}
			return nil, ""
		case strings.Contains(jql, `statusCategory = "In Progress"`):
			return keys("-1", "-5"), ""
		case strings.Contains(jql, "openSprints()"):
			return keys("-2"), ""
		case strings.Contains(jql, `statusCategory = "To Do"`):
			return keys("-3", "-2"), ""
		case strings.Contains(jql, "duedate"):
			return keys("-4", "-5", "-6"), ""
		case strings.Contains(jql, "watcher"):
			return keys("-7", "-1"), ""
		}
		return nil, ""
	}
	return site
}

func sections(out string) map[string][]string {
	got := map[string][]string{}
	title := ""
	for _, l := range strings.Split(out, "\n") {
		switch {
		case l == "":
		case !strings.HasPrefix(l, " "):
			title = l
		default:
			got[title] = append(got[title], strings.Fields(l)[0])
		}
	}
	return got
}

func TestStatus(t *testing.T) {
	e := newEnv(t, busy(acme(), "APP")).login("acme").tty()
	r := e.ok("status")
	want := map[string][]string{
		"In progress":             {"APP-1"}, // APP-5 is overdue as well, so it's under Needs attention
		"Up next, in the sprint":  {"APP-2"},
		"Needs attention":         {"APP-4", "APP-5", "APP-6"},
		"Changed in the last day": {"APP-7"},
	}
	if got := sections(r.out); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got  %v\nwant %v\n%s", got, want, r.out)
	}
	has(t, r.out, "overdue by 4 days", "due tomorrow", "flagged", "Bob Stone")
	has(t, allJQL(e), `NOT issue in updatedBy("id-ada", "-1d")`)
	if strings.Index(r.out, "In progress") > strings.Index(r.out, "Changed in the last day") {
		t.Error("sections out of order")
	}
}

func TestStatusUpNextWithoutASprint(t *testing.T) {
	site := busy(acme(), "APP")
	find := site.Find
	site.Find = func(jql string) ([]string, string) {
		if strings.Contains(jql, "openSprints()") {
			return nil, ""
		}
		return find(jql)
	}
	e := newEnv(t, site).login("acme").tty()
	if got := sections(e.ok("status").out)["Up next, by priority"]; fmt.Sprint(got) != "[APP-3 APP-2]" {
		t.Errorf("got %v", got)
	}
	has(t, allJQL(e), `statusCategory = "To Do" ORDER BY priority DESC`)
}

func TestStatusOnASiteWithoutSprintsOrFlags(t *testing.T) {
	site := busy(acme(), "APP")
	find := site.Find
	site.Find = func(jql string) ([]string, string) {
		if strings.Contains(jql, "openSprints()") {
			return nil, "Field 'sprint' does not exist or you do not have permission to view it."
		}
		if strings.Contains(jql, "Flagged") {
			return nil, "Field 'Flagged' does not exist or you do not have permission to view it."
		}
		return find(jql)
	}
	e := newEnv(t, site).login("acme").tty()
	r := e.ok("status")
	got := sections(r.out)
	if fmt.Sprint(got["Up next, by priority"]) != "[APP-3 APP-2]" || len(got["Needs attention"]) != 3 {
		t.Errorf("got %v", got)
	}
	if r.err != "" {
		t.Errorf("stderr: %s", r.err)
	}
}

func TestStatusOnASiteWithoutUpdatedBy(t *testing.T) {
	site := busy(acme(), "APP")
	find := site.Find
	site.Find = func(jql string) ([]string, string) {
		if strings.Contains(jql, "updatedBy") {
			return nil, "Unable to find JQL function 'updatedBy()'."
		}
		return find(jql)
	}
	e := newEnv(t, site).login("acme").tty()
	if got := sections(e.ok("status").out)["Changed in the last day"]; fmt.Sprint(got) != "[APP-7]" {
		t.Errorf("got %v", got)
	}
}

// Only a query Jira can't understand moves on to the next one. Any other failure is
// reported, rather than quietly leaving something out.
func TestStatusReportsAFailureRatherThanFallingBack(t *testing.T) {
	e := newEnv(t, busy(acme(), "APP")).login("acme").tty()
	e.jira.Broken = 1
	e.run("status").fails(t, exitError, "couldn't check acme.atlassian.net", "Internal server error")
}

func TestStatusShowsTheBranchsIssue(t *testing.T) {
	e := newEnv(t, busy(acme(), "APP")).login("acme").tty().branch("feat/APP-7-review")
	r := e.ok("status")
	if got := sections(r.out)["On this branch"]; fmt.Sprint(got) != "[APP-7]" {
		t.Errorf("got %v\n%s", got, r.out)
	}
	has(t, r.out, "In Review")
	if got := sections(r.out)["Changed in the last day"]; len(got) != 0 {
		t.Errorf("APP-7 twice: %v", got)
	}
}

func TestStatusWithNothingToDo(t *testing.T) {
	e := newEnv(t, acme()).login("acme").tty()
	r := e.ok("status")
	has(t, r.err, "Nothing needs you")
	if r.out != "" {
		t.Errorf("stdout %q", r.out)
	}
}

func TestStatusCoversEverySite(t *testing.T) {
	other := busy(globex(), "WEB")
	e := newEnv(t, busy(acme(), "APP"), other).login("acme", "globex").tty()
	r := e.ok("status")
	got := sections(r.out)
	if fmt.Sprint(got["In progress"]) != "[APP-1 WEB-1]" {
		t.Errorf("got %v", got)
	}
	has(t, r.out, "acme", "globex") // which site each is on
	if got := sections(e.ok("status", "--site", "globex").out); fmt.Sprint(got["In progress"]) != "[WEB-1]" {
		t.Errorf("--site: %v", got)
	}
	before := len(e.jira.Requests)
	e.ok("status", "-p", "web")
	for _, r := range e.jira.Requests[before:] {
		if q := r.Query["jql"]; len(q) > 0 && !strings.HasPrefix(q[0], `project = "WEB" AND `) {
			t.Errorf("not just WEB: %s", q[0])
		}
	}
	if n := e.jira.Count("cloud-acme/rest/api/3/search"); n != 4 { // only the first run's
		t.Errorf("searched acme %d times", n)
	}
}

func TestStatusWhenASiteFails(t *testing.T) {
	other := busy(globex(), "WEB")
	e := newEnv(t, busy(acme(), "APP"), other).login("acme", "globex").tty()
	other.Tokens = nil
	r := e.run("status")
	r.fails(t, exitError, "globex.atlassian.net", "jira auth login --site globex")
	if got := sections(r.out); fmt.Sprint(got["In progress"]) != "[APP-1]" {
		t.Errorf("the other site is missing: %v", got)
	}
}

func TestStatusPiped(t *testing.T) {
	e := newEnv(t, busy(acme(), "APP")).login("acme")
	lines := strings.Split(strings.TrimSpace(e.ok("status").out), "\n")
	if lines[0] != "in-progress\tAPP-1\tIn Progress\tBeing done" || lines[2] != "attention\tAPP-4\toverdue by 4 days\tOverdue" {
		t.Errorf("got:\n%s", strings.Join(lines, "\n"))
	}
}

func TestStatusJSON(t *testing.T) {
	e := newEnv(t, busy(acme(), "APP")).login("acme").branch("feat/APP-7-x")
	var got struct {
		Branch     *struct{ Key string }
		InProgress []struct{ Key string }
		UpNext     struct {
			By     string
			Issues []struct{ Key string }
		}
		Attention []struct {
			Key, Reason string
		}
		Changed []struct{ Key string }
	}
	if err := json.Unmarshal([]byte(e.ok("status", "--json").out), &got); err != nil {
		t.Fatal(err)
	}
	if got.Branch == nil || got.Branch.Key != "APP-7" || len(got.InProgress) != 1 || got.UpNext.By != "sprint" || got.Attention[0].Reason != "overdue by 4 days" || len(got.Changed) != 0 {
		t.Errorf("got %+v", got)
	}
}

// allJQL is every search made, one to a line.
func allJQL(e *env) string {
	var all []string
	for _, r := range e.jira.Requests {
		if q := r.Query["jql"]; len(q) > 0 {
			all = append(all, q[0])
		}
	}
	return strings.Join(all, "\n")
}
