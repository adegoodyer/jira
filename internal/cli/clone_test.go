package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jiratest"
)

// cloneable has APP-50, a task with a bit of everything, and its sub-task APP-51.
func cloneable() *jiratest.Site {
	site := editable()
	for _, i := range []int{0, 2} {
		site.Types[i].Fields = map[string]string{}
		for id, f := range taskFields {
			site.Types[i].Fields[id] = f
		}
		site.Types[i].Fields["customfield_30"] = `{"name":"Sprint","schema":{"type":"array","items":"json","custom":"com.pyxis.greenhopper.jira:gh-sprint"}}`
		site.Types[i].Fields["timetracking"] = `{"name":"Time tracking","schema":{"type":"timetracking","system":"timetracking"}}`
		site.Types[i].Fields["issuerestriction"] = `{"name":"Restrict to","schema":{"type":"issuerestriction","system":"issuerestriction"}}`
		site.Types[i].Fields["customfield_31"] = `{"name":"Team","schema":{"type":"team","custom":"x:atlassian-team"}}`
	}
	site.Issues["APP-50"] = fields("Login times out", "In Progress", "indeterminate", `,"issuetype":{"id":"1","name":"Task","hierarchyLevel":0},
		"project":{"key":"APP"},"priority":{"id":"2","name":"High","self":"https://x/priority/2"},
		"assignee":{"accountId":"id-bob","displayName":"Bob"},"reporter":{"accountId":"id-cy","displayName":"Cy"},
		"description":{"type":"doc","version":1,"content":[{"type":"paragraph","content":[{"type":"text","text":"Steps"}]}]},
		"customfield_16":5,"customfield_17":{"id":"41","value":"Platform","self":"https://x/41"},"customfield_18":null,
		"customfield_30":[{"id":7,"name":"Sprint 4"}],"customfield_99":"not on the screen",
		"timetracking":{"originalEstimate":"4h","remainingEstimate":"1h","timeSpent":"3h","originalEstimateSeconds":14400},
		"issuerestriction":{"issuerestrictions":{},"shouldDisplay":true},"customfield_31":{"id":"t-1","name":"Platform team"},
		"subtasks":[{"key":"APP-51"}]`)
	site.Issues["APP-51"] = fields("Write tests", "To Do", "new", `,"issuetype":{"id":"3","name":"Subtask","hierarchyLevel":-1},
		"project":{"key":"APP"},"parent":{"key":"APP-50","fields":{"summary":"Login times out","issuetype":{"hierarchyLevel":0}}}`)
	return site
}

// created is the fields of each new issue, in the order they were made.
func (e *env) created() []map[string]any {
	var out []map[string]any
	for _, r := range e.jira.Requests {
		if r.Method == "POST" && strings.HasSuffix(r.Path, "/rest/api/3/issue") {
			f, _ := r.Body["fields"].(map[string]any)
			out = append(out, f)
		}
	}
	return out
}

func TestClone(t *testing.T) {
	e := newEnv(t, cloneable()).login("acme")
	r := e.ok("issue", "clone", "APP-50")
	has(t, r.err, "Created APP-10, a clone of APP-50", "APP-50 has a sub-task; --subtasks clones it too", "Not copied, as they can't be set this way: Team\n")
	if r.out != "https://acme.atlassian.net/browse/APP-10\n" {
		t.Errorf("printed %q", r.out)
	}
	made := e.created()
	if len(made) != 1 {
		t.Fatalf("made %d", len(made))
	}
	b, _ := json.Marshal(made[0])
	has(t, string(b), `"summary":"CLONE - Login times out"`, `"project":{"key":"APP"}`, `"issuetype":{"id":"1"}`,
		`"priority":{"id":"2"}`, `"assignee":{"accountId":"id-bob"}`, `"labels":["web"]`, `"customfield_16":5`, `"customfield_17":{"id":"41"}`,
		`"text":"Steps"`, `"timetracking":{"originalEstimate":"4h","remainingEstimate":"4h"}`)
	hasNot(t, string(b), "reporter", "customfield_30", "customfield_31", "customfield_99", "customfield_18", "status", "subtasks", "issuerestriction", "self")
	if got := e.sent("POST", "/issueLink"); got != `{"inwardIssue":{"key":"APP-10"},"outwardIssue":{"key":"APP-50"},"type":{"name":"Cloners"}}` {
		t.Errorf("linked %s", got)
	}
}

func TestCloneWithSubtasks(t *testing.T) {
	e := newEnv(t, cloneable()).login("acme")
	r := e.ok("issue", "clone", "APP-50", "--summary", "Login, again", "--subtasks")
	has(t, r.err, "Created APP-10, a clone of APP-50", "Created APP-11, a clone of APP-51")
	made := e.created()
	if len(made) != 2 || made[0]["summary"] != "Login, again" || made[1]["summary"] != "Write tests" {
		t.Fatalf("made %v", made)
	}
	if p, _ := made[1]["parent"].(map[string]any); p["key"] != "APP-10" {
		t.Errorf("sub-task under %v", made[1]["parent"])
	}
}

// A sub-task's clone stays with the same parent.
func TestCloneASubtask(t *testing.T) {
	e := newEnv(t, cloneable()).login("acme")
	e.ok("issue", "clone", "APP-51", "--json")
	if p, _ := e.created()[0]["parent"].(map[string]any); p["key"] != "APP-50" {
		t.Errorf("under %v", e.created()[0]["parent"])
	}
	e.run("issue", "clone", "APP-99").fails(t, exitError, "there's no APP-99")
}

func TestDelete(t *testing.T) {
	site := cloneable()
	e := newEnv(t, site).login("acme")
	e.run("issue", "delete", "APP-1").fails(t, exitUsage, "can't be undone", "--yes")
	has(t, e.ok("issue", "delete", "APP-1", "APP-2", "--yes").err, "Deleted APP-1 and APP-2")
	if r := e.jira.Last("/issue/APP-2"); r.Method != "DELETE" || r.Query["deleteSubtasks"][0] != "false" {
		t.Errorf("sent %s %v", r.Method, r.Query)
	}
	if _, ok := site.Issues["APP-1"]; ok {
		t.Error("not deleted")
	}
	e.run("issue", "delete").fails(t, exitUsage, "usage")
}

func TestDeleteAsks(t *testing.T) {
	e := newEnv(t, cloneable()).login("acme").tty("n")
	e.run("issue", "delete", "APP-1").fails(t, exitError, "Nothing changed")
	if e.asked[0] != "Delete APP-1, Login times out? (y/N)" {
		t.Errorf("asked %v", e.asked)
	}
}

func TestDeleteWithSubtasks(t *testing.T) {
	e := newEnv(t, cloneable()).login("acme")
	e.run("issue", "delete", "APP-50", "--yes").fails(t, exitUsage, "APP-50 has a sub-task; --with-subtasks deletes it too")
	e.tty("y")
	e.ok("issue", "delete", "APP-50", "--with-subtasks")
	has(t, e.asked[0], "Delete APP-50, Login times out, and its sub-task?")
	if r := e.jira.Last("/issue/APP-50"); r.Query["deleteSubtasks"][0] != "true" {
		t.Errorf("sent %v", r.Query)
	}
}

func TestDeleteAnEpic(t *testing.T) {
	e := newEnv(t, epics(acme())).login("acme")
	has(t, e.ok("issue", "delete", "APP-40", "--yes").err, "APP-40 is an epic; its 2 issues will stay, in no epic")
}

func TestDeleteRefused(t *testing.T) {
	site := cloneable()
	site.CantDelete = true
	e := newEnv(t, site).login("acme")
	e.run("issue", "delete", "APP-1", "--yes").fails(t, exitError, "You do not have permission to delete issues in this project.")
}
