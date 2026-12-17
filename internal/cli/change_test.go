package cli

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jiratest"
)

// The fields are as a team-managed project really describes them.
var taskFields = map[string]string{
	"summary":     `{"name":"Summary","required":true,"operations":["set"],"schema":{"type":"string","system":"summary"}}`,
	"description": `{"name":"Description","operations":["set"],"schema":{"type":"string","system":"description"}}`,
	"project":     `{"name":"Project","required":true,"schema":{"type":"project","system":"project"}}`,
	"issuetype":   `{"name":"Issue Type","required":true,"schema":{"type":"issuetype","system":"issuetype"},"allowedValues":[{"id":"1","name":"Task"},{"id":"2","name":"Bug"}]}`,
	"reporter":    `{"name":"Reporter","required":true,"hasDefaultValue":true,"schema":{"type":"user","system":"reporter"}}`,
	"assignee":    `{"name":"Assignee","schema":{"type":"user","system":"assignee"}}`,
	"labels":      `{"name":"Labels","operations":["add","set","remove"],"schema":{"type":"array","items":"string","system":"labels"}}`,
	"parent":      `{"name":"Parent","schema":{"type":"issuelink","system":"parent"}}`,
	"duedate":     `{"name":"Due date","schema":{"type":"date","system":"duedate"}}`,
	"priority":    `{"name":"Priority","hasDefaultValue":true,"schema":{"type":"priority","system":"priority"},"allowedValues":[{"id":"2","name":"High"},{"id":"3","name":"Medium"}]}`,
	"components":  `{"name":"Components","schema":{"type":"array","items":"component","system":"components"},"allowedValues":[{"id":"31","name":"API"},{"id":"32","name":"Web"}]}`,

	"customfield_16": `{"name":"Story point estimate","schema":{"type":"number","custom":"com.pyxis.greenhopper.jira:jsw-story-points"}}`,
	"customfield_17": `{"name":"Area","schema":{"type":"option","custom":"x:select"},"allowedValues":[{"id":"41","value":"Platform"},{"id":"42","value":"Shop"}]}`,
	"customfield_18": `{"name":"Notes","schema":{"type":"string","custom":"com.atlassian.jira.plugin.system.customfieldtypes:textarea"}}`,
	"customfield_19": `{"name":"Reviewer","schema":{"type":"user","custom":"x:userpicker"}}`,
	"customfield_20": `{"name":"Starts","schema":{"type":"datetime","custom":"x:datetime"}}`,
	"customfield_21": `{"name":"Twin","schema":{"type":"string","custom":"x:textfield"}}`,
	"customfield_22": `{"name":"Twin","schema":{"type":"string","custom":"x:textfield"}}`,
	"customfield_23": `{"name":"Odd","schema":{"type":"any","custom":"x:odd"}}`,
}

func editable() *jiratest.Site {
	site := detailed(acme())
	severity := maps.Clone(taskFields)
	severity["customfield_30"] = `{"name":"Severity","required":true,"schema":{"type":"option","custom":"x:select"},"allowedValues":[{"id":"51","value":"Minor"},{"id":"52","value":"Major"}]}`
	site.Types = []jiratest.Type{{ID: "1", Name: "Task", Fields: taskFields}, {ID: "2", Name: "Bug", Fields: severity}, {ID: "3", Name: "Subtask", Subtask: true, Fields: taskFields}}
	site.EditFields = maps.Clone(taskFields)
	delete(site.EditFields, "project")
	site.Issues["APP-9"] = fields("Sign-in", "To Do", "new", `,"issuetype":{"name":"Epic","hierarchyLevel":1}`)
	site.Users = []jiratest.User{{ID: "id-ada", Name: "Ada Lovelace", Email: "ada@example.com"}, {ID: "id-bob", Name: "Bob Stone"}}
	site.Transitions = []jiratest.Transition{{ID: "11", Name: "Reopen", To: "To Do", Category: "new"}, {ID: "21", Name: "Start", To: "In Progress", Category: "indeterminate"},
		{ID: "31", Name: "Review", To: "In Review", Category: "indeterminate"}, {ID: "41", Name: "Finish", To: "Done", Category: "done", Fields: map[string]string{"resolution": `{"name":"Resolution","required":true,"schema":{"type":"resolution","system":"resolution"},"allowedValues":[{"id":"61","name":"Fixed"},{"id":"62","name":"Won't Do"}]}`}}}
	return site
}

func ready(t *testing.T) (*env, *jiratest.Site) {
	site := editable()
	return newEnv(t, site).login("acme"), site
}

// sent is the latest change made, as JSON.
func (e *env) sent(method, path string) string {
	e.t.Helper()
	r := e.jira.Last(path)
	if r.Method != method {
		e.t.Fatalf("last request for %s was a %s", path, r.Method)
	}
	b, _ := json.Marshal(r.Body)
	return string(b)
}

func (e *env) changes() int {
	n := 0
	for _, r := range e.jira.Requests {
		if r.Method != "GET" && !strings.HasSuffix(r.Path, "/jql/parse") {
			n++
		}
	}
	return n
}

func TestCreate(t *testing.T) {
	e, _ := ready(t)
	r := e.ok("issue", "create", "-p", "app", "--type", "task", "--summary", "Tidy up", "--description", "Do **it**", "--priority", "high",
		"--assignee", "me", "--label", "web", "--label", "ui", "--parent", "APP-9", "--due", "2026-12-31", "--field", "points=5", "--field", "Area=platform",
		"--field", "components=API", "--field", "components=web", "--field", "notes=*hi*", "--field", "reviewer=bob", "--field", "starts=2026-12-20 09:30")
	if r.out != "https://acme.atlassian.net/browse/APP-10\n" {
		t.Errorf("stdout %q", r.out)
	}
	has(t, r.err, "Created APP-10")
	has(t, e.sent("POST", "/issue"), `"project":{"key":"APP"}`, `"issuetype":{"id":"1"}`, `"summary":"Tidy up"`, `"text":"it"`, `"priority":{"id":"2"}`,
		`"assignee":{"accountId":"id-ada"}`, `"labels":["web","ui"]`, `"parent":{"key":"APP-9"}`, `"duedate":"2026-12-31"`, `"customfield_16":5`,
		`"customfield_17":{"id":"41"}`, `"components":[{"id":"31"},{"id":"32"}]`, `"marks":[{"type":"em"}]`, `"customfield_19":{"accountId":"id-bob"}`,
		`"customfield_20":"2026-12-20T09:30:00.000+0000"`)
}

func TestCreateJSON(t *testing.T) {
	e, _ := ready(t)
	if r := e.ok("issue", "create", "-p", "APP", "-t", "Task", "--summary", "x", "--jq", ".key"); r.out != "APP-10\n" {
		t.Errorf("got %q", r.out)
	}
}

func TestCreateSaysWhatIsMissing(t *testing.T) {
	e, _ := ready(t)
	e.run("issue", "create", "--summary", "x").fails(t, exitUsage, "--project")
	e.run("issue", "create", "-p", "APP", "--summary", "x").fails(t, exitUsage, "--type", "Task, Bug")
	e.run("issue", "create", "-p", "APP", "-t", "Task").fails(t, exitUsage, "--summary")
	e.run("issue", "create", "-p", "APP", "-t", "Bug", "--summary", "x").fails(t, exitUsage, `--field "Severity=..."`, "Minor, Major")
	e.run("issue", "create", "-p", "APP", "-t", "Subtask", "--summary", "x").fails(t, exitUsage, "--parent")
	e.run("issue", "create", "-p", "APP", "-t", "Story", "--summary", "x").fails(t, exitError, `"Story"`, "Task, Bug, Subtask")
	if n := e.changes(); n != 0 {
		t.Errorf("made %d changes", n)
	}
}

func TestCreateChecksFieldsFirst(t *testing.T) {
	e, _ := ready(t)
	for field, want := range map[string]string{
		"Nope=1":          `no field "Nope"`,
		"points=lots":     "number",
		"Area=Moon":       "Platform, Shop",
		"twin=x":          "customfield_21, customfield_22",
		"odd=x":           "can't be set",
		"starts=tomorrow": "2026-12-31 09:00",
		"Due date=31/12":  "2026-12-31",
		"Reviewer=zed":    "zed",
	} {
		e.run("issue", "create", "-p", "APP", "-t", "Task", "--summary", "x", "--field", field).fails(t, exitError, want)
	}
	e.run("issue", "create", "-p", "APP", "-t", "Task", "--summary", "x", "--field", "points").fails(t, exitUsage, "name=value")
	e.run("issue", "create", "-p", "APP", "-t", "Task", "--summary", "x", "-f", "points=1", "-f", "Story point estimate=2").fails(t, exitUsage, "twice")
	e.run("issue", "create", "-p", "APP", "-t", "Task", "--summary", "x", "-f", "Summary=y").fails(t, exitUsage, "twice")
	e.ok("issue", "create", "-p", "APP", "-t", "Task", "--summary", "x", "--field", "customfield_21=x")
	if n := e.changes(); n != 1 {
		t.Errorf("made %d changes", n)
	}
}

func TestCreateNamesAFieldTheTypeDoesNotHave(t *testing.T) {
	e, site := ready(t)
	less := maps.Clone(taskFields)
	delete(less, "priority")
	site.Types[0].Fields = less
	e.run("issue", "create", "-p", "APP", "-t", "Task", "--summary", "x", "--priority", "High").fails(t, exitError, "Priority", "Task", "APP")
}

func TestCreateAsks(t *testing.T) {
	e, _ := ready(t)
	e.edit = func(s string) string { return "From the editor" }
	e.tty("APP", "Bug", "Broken", "e", "Major")
	e.ok("issue", "create")
	has(t, e.sent("POST", "/issue"), `"summary":"Broken"`, `"issuetype":{"id":"2"}`, `"customfield_30":{"id":"52"}`, "From the editor")
	e.tty()
	e.ok("issue", "create", "-p", "APP", "-t", "Task", "--summary", "asks nothing")
}

func TestCreateReadsTheDescriptionFromAFile(t *testing.T) {
	e, _ := ready(t)
	if r := e.runIn("# From a pipe\n", "issue", "create", "-p", "APP", "-t", "Task", "--summary", "x", "--description-file", "-"); r.code != 0 {
		t.Fatal(r.err)
	}
	has(t, e.sent("POST", "/issue"), `"type":"heading"`, "From a pipe")
	e.run("issue", "create", "-p", "APP", "-t", "Task", "--summary", "x", "--description", "a", "--description-file", "-").fails(t, exitUsage, "--description-file")
}

func TestJirasErrorsUseFieldNames(t *testing.T) {
	e, site := ready(t)
	site.WriteError = `{"errorMessages":[],"errors":{"customfield_16":"Too many points."}}`
	e.run("issue", "create", "-p", "APP", "-t", "Task", "--summary", "x").fails(t, exitError, "Story point estimate: Too many points.")
}

func TestAMissingWriteScopeIsNamed(t *testing.T) {
	e, site := ready(t)
	site.Tokens[0].Scopes = []string{"read:jira-work", "read:jira-user"}
	e.run("issue", "comment", "APP-1", "hello").fails(t, exitAuth, "write:jira-work")
}

func TestEdit(t *testing.T) {
	e, _ := ready(t)
	r := e.ok("issue", "edit", "APP-1", "--summary", "New", "--type", "Bug", "--assignee", "none", "--due", "", "--field", "points=", "--add-label", "x", "--remove-label", "web")
	has(t, r.err, "Changed APP-1")
	has(t, e.sent("PUT", "/issue/APP-1"), `"summary":"New"`, `"issuetype":{"id":"2"}`, `"assignee":null`, `"duedate":null`, `"customfield_16":null`,
		`"update":{"labels":[{"add":"x"},{"remove":"web"}]}`)
}

func TestEditNeedsSomethingToChange(t *testing.T) {
	e, _ := ready(t)
	e.run("issue", "edit", "APP-1").fails(t, exitUsage, "--summary")
	e.run("issue", "edit", "APP-99", "--summary", "x").fails(t, exitError, "there's no APP-99")
}

const mentioned = `{"type":"doc","version":1,"content":[{"type":"paragraph","content":[{"type":"mention","attrs":{"id":"1","text":"@Bob"}}]},{"type":"paragraph","content":[{"type":"text","text":"old"}]}]}`

func withMention(site *jiratest.Site) {
	site.Issues["APP-1"] = fields("Login times out", "In Progress", "indeterminate", `,"description":`+mentioned)
}

func TestEditInTheEditor(t *testing.T) {
	e, site := ready(t)
	withMention(site)
	var shown string
	e.edit = func(s string) string {
		shown = s
		return strings.Replace(strings.Replace(s, "Login times out", "Login hangs", 1), "old", "new", 1)
	}
	e.tty().ok("issue", "edit", "APP-1")
	if shown != "Login times out\n\n@Bob\n\nold\n" {
		t.Errorf("shown %q", shown)
	}
	has(t, e.sent("PUT", "/issue/APP-1"), `"summary":"Login hangs"`, `"type":"mention"`, `"text":"new"`)

	before := e.changes()
	e.edit = func(s string) string { return s }
	has(t, e.ok("issue", "edit", "APP-1").err, "Nothing changed")
	e.edit = func(s string) string { return "\n\n" }
	e.run("issue", "edit", "APP-1").fails(t, exitError, "summary")
	if e.changes() != before {
		t.Error("changed it anyway")
	}
}

func TestEditStopsBeforeLosingSomething(t *testing.T) {
	e, site := ready(t)
	withMention(site)
	e.run("issue", "edit", "APP-1", "--description", "all new").fails(t, exitError, "a mention", "--force")
	if e.changes() != 0 {
		t.Error("changed it anyway")
	}
	e.ok("issue", "edit", "APP-1", "--description", "all new", "--force")
	hasNot(t, e.sent("PUT", "/issue/APP-1"), "mention")
}

func TestEditorTextIsNotLostWhenTheEditFails(t *testing.T) {
	e, site := ready(t)
	withMention(site)
	e.edit = func(s string) string { return "Login times out\n\na lot of typing\n" }
	e.tty().run("issue", "edit", "APP-1").fails(t, exitError, "a mention", "is in "+e.app.TempDir)
	files, _ := filepath.Glob(filepath.Join(e.app.TempDir, "jira-*.md"))
	if len(files) != 1 {
		t.Fatalf("files %v", files)
	}
	b, _ := os.ReadFile(files[0])
	has(t, string(b), "a lot of typing")
}

func TestEditStopsWhenSomeoneElseChangedTheDescription(t *testing.T) {
	e, site := ready(t)
	withMention(site)
	e.edit = func(s string) string {
		site.Issues["APP-1"] = fields("Login times out", "In Progress", "indeterminate", `,"description":`+description)
		return strings.Replace(s, "old", "mine", 1)
	}
	e.tty().run("issue", "edit", "APP-1", "--force").fails(t, exitError, "changed while you were editing")
	if e.changes() != 0 {
		t.Error("changed it anyway")
	}
}

func TestAssign(t *testing.T) {
	e, _ := ready(t)
	has(t, e.ok("issue", "assign", "APP-1", "bob").err, "APP-1", "Bob Stone")
	has(t, e.sent("PUT", "/issue/APP-1/assignee"), `{"accountId":"id-bob"}`)
	e.ok("issue", "assign", "APP-1", "me")
	has(t, e.sent("PUT", "/assignee"), `{"accountId":"id-ada"}`)
	has(t, e.ok("issue", "assign", "APP-1", "none").err, "nobody")
	has(t, e.sent("PUT", "/assignee"), `{"accountId":null}`)
	e.run("issue", "assign", "APP-1").fails(t, exitUsage, "whom")
	e.run("issue", "assign", "APP-1", "zed").fails(t, exitError, "zed")
	e.branch("feat/APP-2-x").ok("issue", "assign", "me")
	has(t, e.jira.Last("/assignee").Path, "APP-2")
}

func TestOnlyPeopleWhoCanBeAssigned(t *testing.T) {
	e, site := ready(t)
	site.Unassignable = []string{"id-bob"}
	e.run("issue", "assign", "APP-1", "bob").fails(t, exitError, "bob")
	e.run("issue", "create", "-p", "APP", "-t", "Task", "--summary", "x", "--assignee", "bob").fails(t, exitError, "bob")
}

func TestAChangeIsOnlyRepeatedWhenJiraDidNothing(t *testing.T) {
	e, site := ready(t)
	site.BeforeWrite = func() {}
	e.jira.Busy = 2
	e.ok("issue", "comment", "APP-1", "hello") // too many requests: it wasn't looked at
	if n := e.jira.Count("/comment"); n != 3 {
		t.Errorf("%d tries", n)
	}
	e.jira.Down = 1
	e.run("issue", "comment", "APP-1", "hello").fails(t, exitError, "503")
	if n := e.jira.Count("/comment"); n != 4 {
		t.Errorf("%d tries in all; the last may have been done, so it can't be repeated", n)
	}
}

func TestMove(t *testing.T) {
	e, _ := ready(t)
	has(t, e.ok("issue", "move", "APP-1", "in review").err, "APP-1", "from In Progress to In Review")
	has(t, e.sent("POST", "/issue/APP-1/transitions"), `"transition":{"id":"31"}`)
	has(t, e.ok("issue", "move", "APP-2", "Start").err, "In Progress") // the transition's own name works too
	before := e.changes()
	has(t, e.ok("issue", "move", "APP-1", "In Progress").err, "already In Progress")
	e.run("issue", "move", "APP-1", "Shipped").fails(t, exitError, `"Shipped"`, "In Progress", "To Do, In Review, Done")
	e.run("issue", "move", "APP-1").fails(t, exitUsage, "To Do, In Review, Done")
	e.run("issue", "move", "APP-1", "Done").fails(t, exitUsage, `--field "Resolution=..."`, "Fixed, Won't Do")
	if e.changes() != before {
		t.Error("changed it anyway")
	}
	e.ok("issue", "move", "APP-1", "Done", "--field", "resolution=fixed")
	has(t, e.sent("POST", "/transitions"), `"resolution":{"id":"61"}`)
	e.tty("Done", "Won't Do").ok("issue", "move", "APP-1")
	has(t, e.sent("POST", "/transitions"), `"resolution":{"id":"62"}`)
}

func TestMoveWithAComment(t *testing.T) {
	e, site := ready(t)
	e.ok("issue", "move", "APP-1", "In Review", "--comment", "ready")
	has(t, e.sent("POST", "/comment"), "ready")
	site.Transitions[2].Fields = map[string]string{"comment": `{"name":"Comment","required":true,"schema":{"type":"comments-page","system":"comment"}}`}
	n := e.jira.Count("/comment")
	e.ok("issue", "move", "APP-1", "In Review", "--comment", "needed")
	has(t, e.sent("POST", "/transitions"), `"update":{"comment":[{"add":{"body":`, "needed")
	if e.jira.Count("/comment") != n {
		t.Error("commented twice")
	}
	e.run("issue", "move", "APP-1", "In Review").fails(t, exitUsage, "--comment")
}

func TestMoveWithTwoWaysToTheSameStatus(t *testing.T) {
	e, site := ready(t)
	site.Transitions = append(site.Transitions, jiratest.Transition{ID: "32", Name: "Skip tests", To: "In Review"})
	e.run("issue", "move", "APP-1", "In Review").fails(t, exitUsage, "Review, Skip tests")
	e.ok("issue", "move", "APP-1", "Skip tests")
	has(t, e.sent("POST", "/transitions"), `"id":"32"`)
	e.tty("Review").ok("issue", "move", "APP-1", "In Review")
	has(t, e.sent("POST", "/transitions"), `"id":"31"`)
}

func TestComment(t *testing.T) {
	e, _ := ready(t)
	r := e.ok("issue", "comment", "APP-1", "Deployed to **staging**")
	if r.out != "https://acme.atlassian.net/browse/APP-1?focusedCommentId=77\n" {
		t.Errorf("stdout %q", r.out)
	}
	has(t, r.err, "Commented on APP-1")
	has(t, e.sent("POST", "/issue/APP-1/comment"), `"text":"staging"`)
	if r := e.runIn("from a pipe", "issue", "comment", "APP-1", "--body-file", "-"); r.code != 0 {
		t.Fatal(r.err)
	}
	has(t, e.sent("POST", "/comment"), "from a pipe")
	e.run("issue", "comment", "APP-1").fails(t, exitUsage, "--body-file")
	e.run("issue", "comment", "APP-1", " ").fails(t, exitUsage, "empty")
	e.edit = func(string) string { return "from the editor" }
	e.tty().ok("issue", "comment", "APP-1")
	has(t, e.sent("POST", "/comment"), "from the editor")
	e.branch("feat/APP-2-x").ok("issue", "comment", "on the branch")
	has(t, e.jira.Last("/comment").Path, "APP-2")
}

func TestMarkdownJiraCannotHold(t *testing.T) {
	e, _ := ready(t)
	e.run("issue", "comment", "APP-1", "- a list").fails(t, exitUsage, "put -- before it")
	e.ok("issue", "comment", "--", "APP-1", "- a list")
	e.run("issue", "comment", "--", "APP-1", "- a\n\n  | A |\n  | --- |\n  | 1 |").fails(t, exitError, "table inside a list")
}

func TestFieldShortNames(t *testing.T) {
	e, site := ready(t)
	delete(site.EditFields, "customfield_16")
	e.run("issue", "edit", "APP-1", "--field", "points=5").fails(t, exitError, `no field "points" (Story Points, Story point estimate) on APP-1`)
	e.ok("config", "set", "field.where", "Area")
	e.ok("issue", "edit", "APP-1", "--field", "where=Shop")
	has(t, e.sent("PUT", "/issue/APP-1"), `"customfield_17":{"id":"42"}`)
	has(t, e.ok("config", "list").out, "field.where\tArea")
	e.ok("config", "unset", "field.where")
	e.run("issue", "edit", "APP-1", "--field", "where=Shop").fails(t, exitError, `"where"`)
}
