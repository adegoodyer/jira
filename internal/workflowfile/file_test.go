package workflowfile

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jira"
)

// shop is a workflow as Jira gives it: a create, a transition from any status with
// Jira's own title, and one from two statuses.
const shop = `{"id":"wf-1","name":"Shop flow","description":"How the shop works, which is a description long enough that a YAML writer might wrap it over lines","version":{"id":"v-1","versionNumber":4},
"scope":{"type":"GLOBAL"},"startPointLayout":{"x":1,"y":2},
"statuses":[{"statusReference":"1","layout":{"x":10,"y":20},"properties":{}},{"statusReference":"3","properties":{"k":"v"}},{"statusReference":"6"}],
"transitions":[
 {"id":"1","name":"Create","type":"INITIAL","toStatusReference":"1","links":[],"properties":{"jira.i18n.title":"common.forms.create"},
  "validators":[{"id":"r-1","ruleKey":"system:check-permission-validator","parameters":{"permissionKey":"CREATE_ISSUES"}}]},
 {"id":"11","name":"Done","type":"GLOBAL","toStatusReference":"6","links":[],"properties":{"jira.i18n.title":"gh.workflow.preset.done"},
  "actions":[{"id":"r-2","ruleKey":"system:update-field","parameters":{"field":"resolution","mode":"","value":""}}]},
 {"id":"21","name":"Start","type":"DIRECTED","toStatusReference":"3","links":[{"fromStatusReference":"1"},{"fromStatusReference":"6"}],
  "conditions":{"operation":"ALL","conditions":[],"conditionGroups":[]}}]}`

var statuses = []jira.RawStatus{
	{ID: "1", Name: "To Do", StatusCategory: "TODO", StatusReference: "1"},
	{ID: "3", Name: "In Progress", StatusCategory: "IN_PROGRESS", StatusReference: "3"},
	{ID: "6", Name: "Done", StatusCategory: "DONE", StatusReference: "6"},
	{ID: "8", Name: "Blocked", StatusCategory: "IN_PROGRESS"},
}

func current(t *testing.T) *jira.RawWorkflow {
	var w jira.RawWorkflow
	if err := json.Unmarshal([]byte(shop), &w); err != nil {
		t.Fatal(err)
	}
	return &w
}

func exported(t *testing.T) string {
	b, err := Export(current(t), statuses, "")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestExport(t *testing.T) {
	out := exported(t)
	for _, want := range []string{"# A Jira workflow", "workflow: Shop flow\nid: wf-1\nversion: 4\n",
		"description: How the shop works, which is a description long enough that a YAML writer might wrap it over lines\n", "statuses:\n  - To Do\n  - In Progress\n  - Done\n",
		"name: Create\n    from: create\n    to: To Do\n", "from: any\n", "from:\n      - To Do\n      - Done\n", "ruleKey: system:update-field"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func update(t *testing.T, file string) map[string]any {
	t.Helper()
	f, err := Parse([]byte(file))
	if err != nil {
		t.Fatal(err)
	}
	payload, err := f.Update(Scope{Statuses: statuses}, current(t))
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

func asJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// An export applied as it is asks for nothing to change.
func TestRoundTrip(t *testing.T) {
	payload := update(t, exported(t))
	wf := payload["workflows"].([]any)[0].(map[string]any)
	got := asJSON(wf)
	for _, want := range []string{`"id":"wf-1"`, `"version":{"id":"v-1","versionNumber":4}`, `"startPointLayout":{"x":1,"y":2}`,
		`{"layout":{"x":10,"y":20},"properties":{},"statusReference":"1"}`, `{"properties":{"k":"v"},"statusReference":"3"}`,
		`"type":"DIRECTED"`, `"links":[{"fromStatusReference":"1"},{"fromStatusReference":"6"}]`, `"jira.i18n.title":"gh.workflow.preset.done"`,
		`"ruleKey":"system:check-permission-validator"`, `"conditions":{"conditionGroups":[],"conditions":[],"operation":"ALL"}`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in:\n%s", want, got)
		}
	}
	if s := asJSON(payload["statuses"]); s != `[{"id":"1","name":"To Do","statusCategory":"TODO","statusReference":"1"},{"id":"3","name":"In Progress","statusCategory":"IN_PROGRESS","statusReference":"3"},{"id":"6","name":"Done","statusCategory":"DONE","statusReference":"6"}]` {
		t.Errorf("statuses %s", s)
	}
}

func TestChanges(t *testing.T) {
	file := strings.Replace(exported(t), "  - Done\n", "  - Done\n  - Blocked\n  - {name: Waiting, category: todo}\n", 1)
	file = strings.Replace(file, "name: Done\n", "name: Finish\n", 1) // the transition, not the status
	file += "  - name: Wait\n    from: [In Progress]\n    to: Waiting\n"
	payload := update(t, file)
	got := asJSON(payload)
	if !strings.Contains(got, `{"id":"8","name":"Blocked","statusCategory":"IN_PROGRESS","statusReference":"8"}`) {
		t.Errorf("Blocked: %s", got)
	}
	if !strings.Contains(got, `{"name":"Waiting","statusCategory":"TODO","statusReference":"`) {
		t.Errorf("Waiting: %s", got)
	}
	if strings.Contains(got, "gh.workflow.preset.done") {
		t.Error("the renamed transition kept Jira's title, which would beat its new name")
	}
	if !strings.Contains(got, `"id":"31","links":[{"fromStatusReference":"3"}],"name":"Wait"`) {
		t.Errorf("the new transition: %s", got)
	}
}

func TestRefused(t *testing.T) {
	for name, tc := range map[string]struct{ from, to, want string }{
		"unknown status":   {"  - Done\n", "  - Done\n  - Nope\n", "there's no status Nope"},
		"version moved on": {"version: 4", "version: 3", "has changed since this file was exported (version 3, now 4)"},
		"renamed":          {"workflow: Shop flow", "workflow: Shop", "can't be renamed this way"},
	} {
		f, err := Parse([]byte(strings.Replace(exported(t), tc.from, tc.to, 1)))
		if err == nil {
			_, err = f.Update(Scope{Statuses: statuses}, current(t))
		}
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, tc := range map[string]struct{ from, to, want string }{
		"bad category":    {"  - Done\n", "  - Done\n  - {name: X, category: soon}\n", "category is todo, in-progress or done"},
		"unlisted status": {"to: In Progress", "to: Blocked", "Blocked isn't one of the statuses"},
		"two creates":     {"from: any", "from: create", "exactly one transition from create"},
		"listed twice":    {"  - Done\n", "  - Done\n  - done\n", "listed twice"},
		"unknown key":     {"workflow:", "wrkflow: x\nworkflow:", "field wrkflow not found"},
		"any and others":  {"from: any", "from: [any, To Do]", "from is any on its own"},
	} {
		if _, err := Parse([]byte(strings.Replace(exported(t), tc.from, tc.to, 1))); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCreate(t *testing.T) {
	f, err := Parse([]byte(strings.Replace(exported(t), "workflow: Shop flow", "workflow: Shop copy", 1)))
	if err != nil {
		t.Fatal(err)
	}
	payload, err := f.Create(Scope{ProjectID: "", Statuses: statuses})
	if err != nil {
		t.Fatal(err)
	}
	got := asJSON(payload)
	if !strings.Contains(got, `"scope":{"type":"GLOBAL"}`) || !strings.Contains(got, `"name":"Shop copy"`) || strings.Contains(got, `"version"`) {
		t.Errorf("got %s", got)
	}
}
