package cli

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/jira"
)

// commonFlags are the ones create and edit share.
type commonFlags struct {
	summary, description, file, kind, priority, assignee, parent, due string
	fields                                                            []string
}

func (o *commonFlags) add(cmd *cobra.Command) {
	f := cmd.Flags()
	f.StringVar(&o.summary, "summary", "", "one-line summary")
	f.StringVarP(&o.description, "description", "d", "", "description, in Markdown")
	f.StringVar(&o.file, "description-file", "", "read the description from a `file`, or - for standard input")
	f.StringVarP(&o.kind, "type", "t", "", "type, such as Bug")
	f.StringVar(&o.priority, "priority", "", "priority, such as High")
	f.StringVarP(&o.assignee, "assignee", "a", "", "me, none, or part of a `person`'s name or email")
	f.StringVar(&o.parent, "parent", "", "the epic or issue it belongs to")
	f.StringVar(&o.due, "due", "", "due `date`, such as 2026-12-31")
	f.StringArrayVarP(&o.fields, "field", "f", nil, "any other field, as `name=value`; repeat for more, or for a list's values")
}

// text returns the description, and whether one was given.
func (o *commonFlags) text(a *App, cmd *cobra.Command) (string, bool, error) {
	if !cmd.Flags().Changed("description-file") {
		return o.description, cmd.Flags().Changed("description"), nil
	}
	if cmd.Flags().Changed("description") {
		return "", false, usagef("use --description or --description-file, not both")
	}
	s, err := a.readText(o.file)
	return s, true, err
}

// set sets the fields that were given, apart from the type and description.
func (o *commonFlags) set(ctx context.Context, cmd *cobra.Command, s *fieldSet) error {
	for _, f := range []struct{ flag, id, name, value string }{
		{"summary", "summary", "Summary", o.summary}, {"priority", "priority", "Priority", o.priority},
		{"assignee", "assignee", "Assignee", o.assignee}, {"parent", "parent", "Parent", o.parent}, {"due", "duedate", "Due date", o.due},
	} {
		if cmd.Flags().Changed(f.flag) {
			if err := s.setSystem(ctx, f.id, f.name, f.value); err != nil {
				return err
			}
		}
	}
	return s.setAll(ctx, o.fields)
}

func (a *App) issueCreateCmd() *cobra.Command {
	var o commonFlags
	var labels []string
	var web, start bool
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create an issue",
		Long: `Create an issue, and print its address.

In a terminal, it asks for what you leave out. Elsewhere, it says what's missing.

--field takes any other field by the name Jira shows, and "points" for story points,
whatever the project calls them. Add short names of your own with jira config set.`,
		Example: `  jira issue create
  jira issue create -t Bug --summary "Login times out" --assignee me
  jira issue create -t Story --summary "Dark mode" -f points=3 --parent ABC-40
  jira issue create -t Task --summary "Upgrade" --description-file notes.md
  jira issue create -t Task --summary "Upgrade" --start`,
		Args: args(0, 0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := j.check(); err != nil {
				return err
			}
			return explain(a.issueCreate(cmd, &o, labels, web, start, &j))
		},
	}
	o.add(cmd)
	cmd.Flags().StringArrayVarP(&labels, "label", "l", nil, "label; repeat for more")
	cmd.Flags().BoolVarP(&web, "web", "w", false, "open it in the browser afterwards")
	cmd.Flags().BoolVar(&start, "start", false, "then start it, as jira issue start does")
	j.add(cmd)
	return cmd
}

func (a *App) issueCreate(cmd *cobra.Command, o *commonFlags, labels []string, web, start bool, j *jsonFlags) error {
	ctx := cmd.Context()
	description, _, err := o.text(a, cmd)
	if err != nil {
		return err
	}
	s, err := a.session(ctx)
	if err != nil {
		return err
	}
	project := s.project(ctx)
	if project == "" {
		if project, err = s.askProject(); err != nil {
			return err
		}
	}
	c, err := s.forProject(ctx, project)
	if err != nil {
		return err
	}
	types, err := c.IssueTypes(ctx, project)
	if jira.IsStatus(err, http.StatusNotFound) {
		return errorf("there's no project %s on %s, or you aren't allowed to create issues in it", project, c.Host)
	}
	if err != nil {
		return err
	}
	var parent *jira.Issue
	if o.parent != "" {
		key := strings.ToUpper(o.parent)
		if numberPattern.MatchString(key) {
			key = project + "-" + key
		}
		p, err := c.Brief(ctx, key)
		if err != nil {
			return missing(err, c, key)
		}
		if p.Level < 0 {
			return usagef("%s is a sub-task, so nothing can go under it", key)
		}
		parent = &p
	}
	kind, err := a.pickType(types, project, o.kind, parent)
	if err != nil {
		return err
	}
	asked := false
	if o.summary == "" {
		if a.Prompt == nil {
			return usagef("the issue needs a --summary")
		}
		asked = true
		if o.summary, err = a.Prompt.Ask("Summary"); err != nil {
			return err
		}
		if o.summary == "" {
			return usagef("the issue needs a summary")
		}
		_ = cmd.Flags().Set("summary", o.summary)
	}
	meta, err := c.CreateFields(ctx, project, kind.ID)
	if err != nil {
		return err
	}
	fields := s.fieldSet(c, meta, "a "+kind.Name+" in "+project, project)
	if err := o.set(ctx, cmd, fields); err != nil {
		return err
	}
	if len(labels) > 0 {
		if err := fields.setSystem(ctx, "labels", "Labels", labels...); err != nil {
			return err
		}
	}
	typed := ""
	if asked && description == "" {
		answer, err := a.Prompt.Ask("Description (e for your editor, Enter for none)")
		if err != nil {
			return err
		}
		if description = answer; answer == "e" {
			if description, err = a.Edit(ctx, ""); err != nil {
				return err
			}
			typed = description
		}
	}
	key, err := func() (string, error) {
		if strings.TrimSpace(description) != "" {
			if err := fields.setSystem(ctx, "description", "Description", description); err != nil {
				return "", err
			}
		}
		if err := fields.complete(ctx, "project", "issuetype"); err != nil {
			return "", err
		}
		fields.out["project"] = map[string]string{"key": project}
		fields.out["issuetype"] = map[string]string{"id": kind.ID}
		key, err := c.Create(ctx, fields.out)
		return key, fields.named(err)
	}()
	if err != nil {
		if typed != "" {
			return a.keep(typed, "new", err)
		}
		return err
	}
	a.done("Created %s", key)
	url := c.BrowseURL(key)
	if j.on() {
		err = a.printJSON(ctx, j, map[string]string{"key": key, "url": url, "site": c.Host})
	} else {
		a.printf("%s\n", url)
	}
	if err == nil && web {
		err = a.OpenURL(url)
	}
	if err == nil && start {
		err = a.start(ctx, s, c, key, "", false)
	}
	return err
}

func (a *App) done(format string, args ...any) {
	a.notef(a.errStyle().Green("✓")+" "+format, args...)
}

func (s *session) askProject() (string, error) {
	var keys []string
	for _, site := range s.cfg.Sites {
		keys = append(keys, site.Projects...)
	}
	slices.Sort(keys)
	if keys = slices.Compact(keys); s.app.Prompt == nil || s.env != nil || len(keys) == 0 {
		return "", usagef("which project? Use --project, or set one: jira config set project <key>")
	}
	if len(keys) > 20 {
		p, err := s.app.Prompt.Ask("Project key")
		return strings.ToUpper(p), err
	}
	i, err := s.app.Prompt.Choose("Project", keys)
	if err != nil {
		return "", err
	}
	return keys[i], nil
}

// pickType works out the type of a new issue. Under an epic it can be anything but
// an epic or sub-task; under any other issue, only a sub-task.
func (a *App) pickType(types []jira.IssueType, project, name string, parent *jira.Issue) (jira.IssueType, error) {
	fits := func(t jira.IssueType) bool {
		switch {
		case parent == nil:
			return !t.Subtask
		case parent.Level >= 1:
			return !t.Subtask && t.Level < parent.Level
		}
		return t.Subtask
	}
	var all, usable []string
	var choices []jira.IssueType
	for _, t := range types {
		all = append(all, t.Name)
		if fits(t) {
			usable, choices = append(usable, t.Name), append(choices, t)
		}
	}
	if name == "" {
		if len(choices) == 1 && parent != nil {
			return choices[0], nil
		}
		if a.Prompt == nil || len(choices) == 0 {
			return jira.IssueType{}, usagef("which --type? %s has %s", project, strings.Join(usable, ", "))
		}
		i, err := a.Prompt.Choose("Type", usable)
		if err != nil {
			return jira.IssueType{}, err
		}
		return choices[i], nil
	}
	for _, t := range types {
		if strings.EqualFold(t.Name, name) {
			switch {
			case fits(t):
				return t, nil
			case parent == nil:
				return t, usagef("a %s needs a --parent", t.Name)
			}
			return t, usagef("a %s can't go under %s; there can be a %s", t.Name, parent.Key, orList(usable))
		}
	}
	return jira.IssueType{}, errorf("%s has no type %q; there's %s", project, name, strings.Join(all, ", "))
}

// orList names a few things as a choice: "a, b or c".
func orList(names []string) string {
	if n := len(names); n > 1 {
		return strings.Join(names[:n-1], ", ") + " or " + names[n-1]
	}
	return strings.Join(names, "")
}
