// Package workflowfile turns a Jira workflow into a file a person can edit, and the
// file back into the request that makes it so.
package workflowfile

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/adegoodyer/jira/internal/jira"
)

// File is a workflow as it's written for people.
type File struct {
	Workflow    string `yaml:"workflow"`
	ID          string `yaml:"id,omitempty"`
	Version     *int   `yaml:"version,omitempty"`
	Project     string `yaml:"project,omitempty"`
	Description string `yaml:"description,omitempty"`
	Statuses    []Status
	Transitions []Transition
}

// Status is one the workflow uses: its name, or for a new one its category too.
type Status struct {
	Name     string `yaml:"name"`
	Category string `yaml:"category,omitempty"`
}

func (s Status) MarshalYAML() (any, error) {
	if s.Category == "" {
		return s.Name, nil
	}
	type plain Status
	return plain(s), nil
}

func (s *Status) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		s.Name = n.Value
		return nil
	}
	type plain Status
	return n.Decode((*plain)(s))
}

// From is where a transition starts: any, create, or some statuses.
type From []string

func (f From) MarshalYAML() (any, error) {
	if len(f) == 1 {
		return f[0], nil
	}
	return []string(f), nil
}

func (f *From) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		*f = From{n.Value}
		return nil
	}
	return n.Decode((*[]string)(f))
}

type Transition struct {
	ID          string            `yaml:"id,omitempty"`
	Name        string            `yaml:"name"`
	From        From              `yaml:"from"`
	To          string            `yaml:"to"`
	Description string            `yaml:"description,omitempty"`
	Screen      any               `yaml:"screen,omitempty"`
	Conditions  any               `yaml:"conditions,omitempty"`
	Validators  []any             `yaml:"validators,omitempty"`
	Actions     []any             `yaml:"actions,omitempty"`
	Triggers    []any             `yaml:"triggers,omitempty"`
	Properties  map[string]string `yaml:"properties,omitempty"`
}

// i18nTitle is a property that names a transition in Jira's own words, and beats its name.
const i18nTitle = "jira.i18n.title"

var categories = map[string]string{"TODO": "todo", "IN_PROGRESS": "in-progress", "DONE": "done"}

func category(c string) string {
	for api, ours := range categories {
		if strings.EqualFold(c, ours) || strings.EqualFold(c, api) {
			return api
		}
	}
	return ""
}

// value turns raw JSON into a value YAML can write, or nil for none.
func value(raw json.RawMessage) any {
	if len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil
	}
	var v any
	_ = json.Unmarshal(raw, &v)
	return v
}

func values(list []json.RawMessage) []any {
	var out []any
	for _, raw := range list {
		if v := value(raw); v != nil {
			out = append(out, v)
		}
	}
	return out
}

const header = `# A Jira workflow. Change it, then see what would change with: jira workflow diff <file>
# and make it so with: jira workflow apply <file>
#
# statuses are by name; a new one needs a category: {name: Blocked, category: in-progress}
# from is any, create, or a list of statuses. Rules are Jira's own, as it gave them.
# Leave id and version as they are: they say which workflow this is, and when.
`

// Export writes a workflow as a file. project is the key of the team-managed project
// it belongs to, or "".
func Export(w *jira.RawWorkflow, statuses []jira.RawStatus, project string) ([]byte, error) {
	names := map[string]jira.RawStatus{}
	for _, s := range statuses {
		names[s.StatusReference] = s
	}
	name := func(ref string) string {
		if s, ok := names[ref]; ok {
			return s.Name
		}
		return ref
	}
	v := w.Version.VersionNumber
	f := File{Workflow: w.Name, ID: w.ID, Version: &v, Project: project, Description: w.Description}
	for _, s := range w.Statuses {
		f.Statuses = append(f.Statuses, Status{Name: name(s.StatusReference)})
	}
	for _, t := range w.Transitions {
		out := Transition{ID: t.ID, Name: t.Name, To: name(t.ToStatusReference), Description: t.Description,
			Screen: value(t.TransitionScreen), Conditions: value(t.Conditions), Validators: values(t.Validators),
			Actions: values(t.Actions), Triggers: values(t.Triggers), Properties: t.Properties}
		switch t.Type {
		case "INITIAL":
			out.From = From{"create"}
		case "GLOBAL":
			out.From = From{"any"}
		default:
			for _, l := range t.Links {
				out.From = append(out.From, name(l.FromStatusReference))
			}
		}
		if len(out.Properties) == 0 {
			out.Properties = nil
		}
		f.Transitions = append(f.Transitions, out)
	}
	var b bytes.Buffer
	b.WriteString(header)
	// v3's layout, with no line wrapping, so a file exported before keeps diffing clean.
	out, err := yaml.Dump(f, yaml.WithV3Defaults(), yaml.WithIndent(2), yaml.WithLineWidth(-1))
	if err != nil {
		return nil, err
	}
	b.Write(out)
	return b.Bytes(), nil
}

// Parse reads a file, and checks what can be checked without Jira.
func Parse(b []byte) (*File, error) {
	var f File
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("the file isn't a workflow: %w", err)
	}
	if strings.TrimSpace(f.Workflow) == "" {
		return nil, fmt.Errorf("the file needs the workflow's name, after workflow")
	}
	listed := map[string]bool{}
	for _, s := range f.Statuses {
		if strings.TrimSpace(s.Name) == "" {
			return nil, fmt.Errorf("a status needs a name")
		}
		if s.Category != "" && category(s.Category) == "" {
			return nil, fmt.Errorf("status %s: category is todo, in-progress or done, not %q", s.Name, s.Category)
		}
		if listed[strings.ToLower(s.Name)] {
			return nil, fmt.Errorf("status %s is listed twice", s.Name)
		}
		listed[strings.ToLower(s.Name)] = true
	}
	creates := 0
	for _, t := range f.Transitions {
		if strings.TrimSpace(t.Name) == "" {
			return nil, fmt.Errorf("a transition needs a name")
		}
		if len(t.From) == 0 {
			return nil, fmt.Errorf("transition %s needs a from: any, create, or statuses", t.Name)
		}
		for _, s := range append(slices.Clone(t.From), t.To) {
			if s != "any" && s != "create" && !listed[strings.ToLower(s)] {
				return nil, fmt.Errorf("transition %s: %s isn't one of the statuses", t.Name, s)
			}
		}
		if (t.From[0] == "any" || t.From[0] == "create") && len(t.From) > 1 {
			return nil, fmt.Errorf("transition %s: from is %s on its own, or a list of statuses", t.Name, t.From[0])
		}
		if t.From[0] == "create" {
			creates++
		}
	}
	if creates != 1 {
		return nil, fmt.Errorf("a workflow needs exactly one transition from create, the one new issues take; this has %d", creates)
	}
	return &f, nil
}

// Scope is what a workflow's statuses come from: the site's, or a team-managed
// project's own.
type Scope struct {
	// ProjectID is the team-managed project's, or "" for the site.
	ProjectID string
	Statuses  []jira.RawStatus
}

func (sc Scope) find(name string) (jira.RawStatus, bool) {
	for _, s := range sc.Statuses {
		in := s.Scope.Project == nil && sc.ProjectID == "" || s.Scope.Project != nil && s.Scope.Project.ID == sc.ProjectID
		if in && strings.EqualFold(s.Name, name) {
			return s, true
		}
	}
	return jira.RawStatus{}, false
}

func newReference() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// request is what both an update and a new workflow send: the statuses, and the
// workflow's own statuses and transitions.
func (f *File) request(sc Scope, current *jira.RawWorkflow) (statuses []map[string]any, wf map[string]any, err error) {
	refs := map[string]string{}
	var wfStatuses []map[string]any
	for _, s := range f.Statuses {
		existing, ok := sc.find(s.Name)
		ref := existing.ID
		entry := map[string]any{"name": s.Name}
		switch {
		case ok:
			entry["id"], entry["statusReference"], entry["statusCategory"] = existing.ID, existing.ID, existing.StatusCategory
			if existing.StatusReference != "" {
				ref = existing.StatusReference
				entry["statusReference"] = ref
			}
		case s.Category == "":
			return nil, nil, fmt.Errorf("there's no status %s; to make one, give it a category: {name: %s, category: todo}", s.Name, s.Name)
		default:
			ref = newReference()
			entry["statusReference"], entry["statusCategory"] = ref, category(s.Category)
		}
		refs[strings.ToLower(s.Name)] = ref
		statuses = append(statuses, entry)
		st := map[string]any{"statusReference": ref, "properties": map[string]string{}}
		if current != nil {
			for _, c := range current.Statuses {
				if c.StatusReference == ref {
					if p := value(c.Properties); p != nil {
						st["properties"] = p
					}
					if l := value(c.Layout); l != nil {
						st["layout"] = l
					}
				}
			}
		}
		wfStatuses = append(wfStatuses, st)
	}
	used := map[string]bool{}
	for _, t := range f.Transitions {
		used[t.ID] = true
	}
	next := 1
	var transitions []map[string]any
	for _, t := range f.Transitions {
		id := t.ID
		for id == "" {
			if !used[strconv.Itoa(next)] {
				id = strconv.Itoa(next)
				used[id] = true
			}
			next += 10
		}
		props := map[string]string{}
		for k, v := range t.Properties {
			props[k] = v
		}
		if current != nil {
			for _, c := range current.Transitions {
				if c.ID == id && c.Name != t.Name {
					delete(props, i18nTitle) // it would beat the new name
				}
			}
		}
		out := map[string]any{"id": id, "name": t.Name, "description": t.Description, "toStatusReference": refs[strings.ToLower(t.To)],
			"links": []jira.RawLink{}, "properties": props, "actions": orEmpty(t.Actions), "validators": orEmpty(t.Validators),
			"triggers": orEmpty(t.Triggers)}
		switch t.From[0] {
		case "create":
			out["type"] = "INITIAL"
		case "any":
			out["type"] = "GLOBAL"
		default:
			out["type"] = "DIRECTED"
			var links []jira.RawLink
			for _, from := range t.From {
				links = append(links, jira.RawLink{FromStatusReference: refs[strings.ToLower(from)]})
			}
			out["links"] = links
		}
		if t.Conditions != nil {
			out["conditions"] = t.Conditions
		}
		if t.Screen != nil {
			out["transitionScreen"] = t.Screen
		}
		transitions = append(transitions, out)
	}
	wf = map[string]any{"description": f.Description, "statuses": wfStatuses, "transitions": transitions}
	return statuses, wf, nil
}

func orEmpty(list []any) []any {
	if list == nil {
		return []any{}
	}
	return list
}

// Update is the request that makes a workflow what the file says. The file has to
// be of current's version, as an update on top of someone else's would undo theirs.
func (f *File) Update(sc Scope, current *jira.RawWorkflow) (map[string]any, error) {
	if f.Version == nil || f.ID == "" {
		return nil, fmt.Errorf("the file has no id and version, so it isn't of a workflow on the site; make one from it with: jira workflow create <file>")
	}
	if *f.Version != current.Version.VersionNumber {
		return nil, fmt.Errorf("%s has changed since this file was exported (version %d, now %d); export it again, and make the changes there",
			current.Name, *f.Version, current.Version.VersionNumber)
	}
	if f.Workflow != current.Name {
		return nil, fmt.Errorf("a workflow can't be renamed this way; leave workflow: as %q", current.Name)
	}
	statuses, wf, err := f.request(sc, current)
	if err != nil {
		return nil, err
	}
	wf["id"] = current.ID
	wf["version"] = current.Version
	if l := value(current.StartPointLayout); l != nil {
		wf["startPointLayout"] = l
	}
	if l := value(current.LoopedTransitionContainerLayout); l != nil {
		wf["loopedTransitionContainerLayout"] = l
	}
	return map[string]any{"statuses": statuses, "workflows": []any{wf}}, nil
}

// Create is the request that makes a new workflow of the file.
func (f *File) Create(sc Scope) (map[string]any, error) {
	statuses, wf, err := f.request(sc, nil)
	if err != nil {
		return nil, err
	}
	wf["name"] = f.Workflow
	scope := map[string]any{"type": "GLOBAL"}
	if sc.ProjectID != "" {
		scope = map[string]any{"type": "PROJECT", "project": map[string]string{"id": sc.ProjectID}}
	}
	return map[string]any{"scope": scope, "statuses": statuses, "workflows": []any{wf}}, nil
}
