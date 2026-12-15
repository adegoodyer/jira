package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/jira"
	"github.com/adegoodyer/jira/internal/term"
)

// inProject starts a command about the current project's set-up.
func (a *App) inProject(ctx context.Context) (*jira.Client, string, error) {
	s, err := a.session(ctx)
	if err != nil {
		return nil, "", err
	}
	project := s.project(ctx)
	if project == "" {
		return nil, "", usagef("which project? Use --project, or set one with: jira config set project <key>")
	}
	c, err := s.forProject(ctx, project)
	return c, project, err
}

func versionState(v jira.Version) string {
	switch {
	case v.Archived:
		return "archived"
	case v.Released:
		return "released"
	case v.Overdue:
		return "overdue"
	}
	return "unreleased"
}

func findVersion(versions []jira.Version, project, arg string) (jira.Version, error) {
	for _, v := range versions {
		if strings.EqualFold(v.Name, arg) {
			return v, nil
		}
	}
	for _, v := range versions {
		if v.ID == arg {
			return v, nil
		}
	}
	return jira.Version{}, errorf("%s has no version %q\nSee them with: jira version list --all", project, arg)
}

// dateFlag checks a date given with a flag; "" is none.
func dateFlag(flag, v string) (*string, error) {
	if v == "" {
		return nil, nil
	}
	if _, err := time.Parse(time.DateOnly, v); err != nil {
		return nil, usagef("%s has to be a date such as 2026-12-31, not %q", flag, v)
	}
	return &v, nil
}

func (a *App) versionCmd() *cobra.Command {
	return group("version", "Plan and release a project's versions",
		a.versionListCmd(), a.versionViewCmd(), a.versionCreateCmd(), a.versionReleaseCmd(), a.versionDeleteCmd())
}

func (a *App) versionListCmd() *cobra.Command {
	var all bool
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the current project's versions: unreleased first, then released",
		Long: `List the current project's versions: those to be released in the order they're
planned, then those released, newest first. --all adds archived ones.

When the output isn't a terminal, it's tab-separated with no heading: ID, name,
state, start date, release date, issues done, issues.`,
		Example: `  jira version list
  jira version list --jq ".[] | select(.released | not) | .name"`,
		Args: args(0, 0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := j.check(); err != nil {
				return err
			}
			return explain(a.versionList(cmd.Context(), all, &j))
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "include archived versions")
	j.add(cmd)
	return cmd
}

// ordered puts versions as they're shown: to be released in Jira's order, released
// newest first, then archived.
func ordered(versions []jira.Version, all bool) []jira.Version {
	var coming, released, archived []jira.Version
	for _, v := range versions {
		switch {
		case v.Archived:
			archived = append(archived, v)
		case v.Released:
			released = append(released, v)
		default:
			coming = append(coming, v)
		}
	}
	slices.Reverse(released)
	out := append(coming, released...)
	if all {
		out = append(out, archived...)
	}
	return append([]jira.Version{}, out...)
}

func (a *App) versionList(ctx context.Context, all bool, j *jsonFlags) error {
	c, project, err := a.inProject(ctx)
	if err != nil {
		return err
	}
	found, err := c.Versions(ctx, project)
	if err != nil {
		return err
	}
	versions := ordered(found, all)
	if j.on() {
		return a.printJSON(ctx, j, versions)
	}
	if !a.OutTTY {
		for _, v := range versions {
			done, total := "", ""
			if p := v.Progress; p != nil {
				done, total = strconv.Itoa(p.Done), strconv.Itoa(p.ToDo+p.InProgress+p.Done)
			}
			a.printf("%s\n", strings.Join([]string{v.ID, term.Line(v.Name), versionState(v), value(v.StartDate), value(v.ReleaseDate), done, total}, "\t"))
		}
		return nil
	}
	if len(versions) == 0 {
		a.notef("%s has no versions", project)
		return nil
	}
	st := a.style()
	var rows [][]term.Cell
	for _, v := range versions {
		rows = append(rows, []term.Cell{{Text: v.Name, Style: st.Bold}, {Text: versionState(v), Style: versionStyle(st, v)},
			{Text: value(v.StartDate)}, {Text: value(v.ReleaseDate)}, {Text: doneOf(v.Progress)}, {Text: plain(v.Description), Style: st.Dim}})
	}
	term.Table(a.Out, st, a.Width, []string{"NAME", "STATE", "START", "RELEASE", "DONE", "DESCRIPTION"}, rows)
	return nil
}

func doneOf(p *jira.Progress) string {
	if p == nil {
		return ""
	}
	return fmt.Sprintf("%d of %d", p.Done, p.ToDo+p.InProgress+p.Done)
}

func versionStyle(st term.Style, v jira.Version) func(string) string {
	switch versionState(v) {
	case "released":
		return st.Green
	case "overdue":
		return st.Red
	case "archived":
		return st.Dim
	}
	return st.Cyan
}

func (a *App) versionViewCmd() *cobra.Command {
	var limit int
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "view <version>",
		Short: "Show a version and the issues it's the fix version of",
		Long: `Show a version, by name or ID, and the issues it's the fix version of.

When the output isn't a terminal, it's the issues as jira issue list prints them.`,
		Example: `  jira version view 1.4
  jira version view 1.4 --jq ".issues[].key"`,
		Args: args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := j.check(); err != nil {
				return err
			}
			return explain(a.versionView(cmd.Context(), args[0], limit, &j))
		},
	}
	cmd.Flags().IntVarP(&limit, "limit", "L", 200, "most issues to show")
	j.add(cmd)
	return cmd
}

func (a *App) versionView(ctx context.Context, arg string, limit int, j *jsonFlags) error {
	c, project, err := a.inProject(ctx)
	if err != nil {
		return err
	}
	found, err := c.Versions(ctx, project)
	if err != nil {
		return err
	}
	v, err := findVersion(found, project, arg)
	if err != nil {
		return err
	}
	issues, more, err := c.Search(ctx, "fixVersion = "+v.ID+" ORDER BY Rank ASC", limit)
	if err != nil {
		return err
	}
	if j.on() {
		return a.printJSON(ctx, j, struct {
			jira.Version
			Issues []jira.Issue `json:"issues"`
		}{v, issues})
	}
	if !a.OutTTY {
		a.issueLines(issues)
		return nil
	}
	st := a.style()
	a.printf("%s  %s\n", st.Bold(term.Line(v.Name)), versionStyle(st, v)(versionState(v)))
	var rows [][]term.Cell
	for _, r := range [][2]string{{"Start", value(v.StartDate)}, {"Release", value(v.ReleaseDate)}} {
		if r[1] != "" {
			rows = append(rows, []term.Cell{{Text: r[0], Style: st.Dim}, {Text: r[1]}})
		}
	}
	term.Rows(a.Out, st, a.Width, "", rows)
	if d := plain(v.Description); d != "" {
		a.printf("\n%s\n", d)
	}
	a.printf("\n")
	if len(issues) == 0 {
		a.notef("No issues have it as their fix version")
		return nil
	}
	a.issueTable(issues, true)
	a.printf("\n%s\n", st.Dim(doneOf(v.Progress)+" done"))
	if more {
		a.notef("\nThese are the first %d; see more with --limit", len(issues))
	}
	return nil
}

func (a *App) versionCreateCmd() *cobra.Command {
	var description, start, release string
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Add a version to the current project",
		Long:  `Add a version to the current project, and print its ID.`,
		Example: `  jira version create 1.6 --release-date 2027-01-31
  jira version create 2.0 --start 2027-01-04 --description "The new checkout"`,
		Args: args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ch := jira.VersionChange{Name: &args[0]}
			var err error
			if ch.StartDate, err = dateFlag("--start", start); err != nil {
				return err
			}
			if ch.ReleaseDate, err = dateFlag("--release-date", release); err != nil {
				return err
			}
			if description != "" {
				ch.Description = &description
			}
			return explain(a.versionCreate(cmd.Context(), ch))
		},
	}
	cmd.Flags().StringVar(&description, "description", "", "what it's for")
	cmd.Flags().StringVar(&start, "start", "", "start `date`, such as 2026-12-31")
	cmd.Flags().StringVar(&release, "release-date", "", "planned release `date`")
	return cmd
}

func (a *App) versionCreate(ctx context.Context, ch jira.VersionChange) error {
	c, project, err := a.inProject(ctx)
	if err != nil {
		return err
	}
	id, err := c.ProjectID(ctx, project)
	if err != nil {
		return err
	}
	v, err := c.CreateVersion(ctx, id, ch)
	if err != nil {
		return err
	}
	a.done("Created version %s in %s", term.Line(v.Name), project)
	a.printf("%s\n", v.ID)
	return nil
}

func (a *App) versionReleaseCmd() *cobra.Command {
	var date, unfinished string
	cmd := &cobra.Command{
		Use:   "release <version>",
		Short: "Mark a version released",
		Long: `Mark a version released, on --date, or its planned release date, or today.

Its unfinished issues can move to another version with --unfinished, as Jira's
Release does; none leaves them in it. In a terminal, it asks.`,
		Example: `  jira version release 1.4
  jira version release 1.4 --unfinished 1.5`,
		Args: args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			d, err := dateFlag("--date", date)
			if err != nil {
				return err
			}
			return explain(a.versionRelease(cmd.Context(), args[0], d, unfinished))
		},
	}
	cmd.Flags().StringVar(&date, "date", "", "the release `date`")
	cmd.Flags().StringVar(&unfinished, "unfinished", "", "the `version` unfinished issues move to, or none")
	return cmd
}

func (a *App) versionRelease(ctx context.Context, arg string, date *string, unfinished string) error {
	c, project, err := a.inProject(ctx)
	if err != nil {
		return err
	}
	versions, err := c.Versions(ctx, project)
	if err != nil {
		return err
	}
	v, err := findVersion(versions, project, arg)
	if err != nil {
		return err
	}
	if v.Released {
		return errorf("%s is already released", v.Name)
	}
	open := 0
	if v.Progress != nil {
		open = v.Progress.ToDo + v.Progress.InProgress
	}
	var to *jira.Version
	switch {
	case strings.EqualFold(unfinished, "none"):
	case unfinished != "":
		t, err := findVersion(versions, project, unfinished)
		switch {
		case err != nil:
			return err
		case t.ID == v.ID:
			return usagef("--unfinished has to be another version")
		case t.Released:
			return errorf("%s is released, so unfinished issues can't move to it", t.Name)
		}
		to = &t
	case open > 0 && a.Prompt != nil:
		var others []jira.Version
		var names []string
		for _, o := range ordered(versions, false) {
			if !o.Released && o.ID != v.ID {
				others, names = append(others, o), append(names, o.Name)
			}
		}
		i, err := a.Prompt.Choose(fmt.Sprintf("%s has %s. Move them to", v.Name, plural(open, "unfinished issue")),
			append(names, "nowhere: leave them in "+v.Name))
		if err != nil {
			return err
		}
		if i < len(others) {
			to = &others[i]
		}
	}
	if date == nil {
		date = v.ReleaseDate
	}
	if date == nil {
		today := a.Now().Format(time.DateOnly)
		date = &today
	}
	released := true
	ch := jira.VersionChange{Released: &released, ReleaseDate: date}
	if to != nil {
		ch.MoveUnfinishedTo = to.ID
	}
	if _, err := c.UpdateVersion(ctx, v.ID, ch); err != nil {
		return err
	}
	its := fmt.Sprintf("its %d unfinished issues", open)
	if open == 1 {
		its = "its unfinished issue"
	}
	switch {
	case open == 0:
		a.done("Released %s on %s", v.Name, *date)
	case to != nil:
		a.done("Released %s on %s; moved %s to %s", v.Name, *date, its, to.Name)
	case open == 1:
		a.done("Released %s on %s; %s is still in it", v.Name, *date, its)
	default:
		a.done("Released %s on %s; %s are still in it", v.Name, *date, its)
	}
	return nil
}

func (a *App) versionDeleteCmd() *cobra.Command {
	var moveTo string
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete <version>",
		Short: "Delete a version",
		Long: `Delete a version. The issues it's on lose it, or have --move-to in its place. It
asks first, as it can't be brought back.`,
		Example: `  jira version delete 1.5 --move-to 1.6`,
		Args:    args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return explain(a.versionDelete(cmd.Context(), args[0], moveTo, yes))
		},
	}
	cmd.Flags().StringVar(&moveTo, "move-to", "", "the `version` its issues have in its place")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "don't ask first")
	return cmd
}

func (a *App) versionDelete(ctx context.Context, arg, moveTo string, yes bool) error {
	c, project, err := a.inProject(ctx)
	if err != nil {
		return err
	}
	versions, err := c.Versions(ctx, project)
	if err != nil {
		return err
	}
	v, err := findVersion(versions, project, arg)
	if err != nil {
		return err
	}
	toName, toID := "", ""
	if moveTo != "" {
		t, err := findVersion(versions, project, moveTo)
		if err != nil {
			return err
		}
		if t.ID == v.ID {
			return usagef("--move-to has to be another version")
		}
		toName, toID = t.Name, t.ID
	}
	use, err := c.VersionUse(ctx, v.ID)
	if err != nil {
		return err
	}
	return a.deleteWithMove(deletion{
		what: "version", name: v.Name, project: project, issues: use.Fixed + use.Affected, to: toName, yes: yes,
		run: func() error { return c.DeleteVersion(ctx, v.ID, toID) },
	})
}

// deletion is a version or component to delete, whose issues may move to another.
type deletion struct {
	what, name, project string
	issues              int
	// to is what its issues have in its place, or "" for nothing.
	to  string
	yes bool
	run func() error
}

func (a *App) deleteWithMove(d deletion) error {
	question := fmt.Sprintf("Delete %s %s from %s?", d.what, term.Line(d.name), d.project)
	switch {
	case d.issues > 0 && d.to != "":
		question += fmt.Sprintf(" Its %s will have %s instead", plural(d.issues, "issue"), d.to)
	case d.issues > 0:
		question += fmt.Sprintf(" It's on %s, which will have no %s in its place", plural(d.issues, "issue"), d.what)
	}
	if err := a.confirm(d.yes, "Deleting a "+d.what, question); err != nil {
		return err
	}
	if err := d.run(); err != nil {
		// Jira says so with a 400, 401 or 403, depending on the request.
		if e, ok := errors.AsType[*jira.Error](err); ok && strings.Contains(strings.ToLower(e.Error()), "permission") {
			return errorf("%v\nDeleting a %s needs the Administer projects permission in %s", err, d.what, d.project)
		}
		return err
	}
	if d.issues > 0 && d.to != "" {
		a.done("Deleted %s %s; its %s have %s instead", d.what, term.Line(d.name), plural(d.issues, "issue"), d.to)
	} else {
		a.done("Deleted %s %s", d.what, term.Line(d.name))
	}
	return nil
}

func (a *App) componentCmd() *cobra.Command {
	return group("component", "Manage a project's components", a.componentListCmd(), a.componentCreateCmd(), a.componentDeleteCmd())
}

func (a *App) componentListCmd() *cobra.Command {
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the current project's components",
		Long: `List the current project's components, with who leads each and how many issues
it's on.

When the output isn't a terminal, it's tab-separated with no heading: ID, name,
lead, issues, description.`,
		Args: args(0, 0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := j.check(); err != nil {
				return err
			}
			return explain(a.componentList(cmd.Context(), &j))
		},
	}
	j.add(cmd)
	return cmd
}

func (a *App) componentList(ctx context.Context, j *jsonFlags) error {
	c, project, err := a.inProject(ctx)
	if err != nil {
		return err
	}
	comps, err := c.Components(ctx, project)
	if err != nil {
		return err
	}
	if j.on() {
		return a.printJSON(ctx, j, comps)
	}
	if !a.OutTTY {
		for _, comp := range comps {
			a.printf("%s\n", strings.Join([]string{comp.ID, term.Line(comp.Name), term.Line(name(comp.Lead)), strconv.Itoa(comp.Issues),
				term.Line(plain(comp.Description))}, "\t"))
		}
		return nil
	}
	if len(comps) == 0 {
		a.notef("%s has no components", project)
		return nil
	}
	st := a.style()
	var rows [][]term.Cell
	for _, comp := range comps {
		rows = append(rows, []term.Cell{{Text: comp.Name, Style: st.Bold}, {Text: name(comp.Lead)}, {Text: strconv.Itoa(comp.Issues)},
			{Text: plain(comp.Description), Style: st.Dim}})
	}
	term.Table(a.Out, st, a.Width, []string{"NAME", "LEAD", "ISSUES", "DESCRIPTION"}, rows)
	return nil
}

func findComponent(comps []jira.Component, project, arg string) (jira.Component, error) {
	for _, comp := range comps {
		if strings.EqualFold(comp.Name, arg) || comp.ID == arg {
			return comp, nil
		}
	}
	return jira.Component{}, errorf("%s has no component %q", project, arg)
}

func (a *App) componentCreateCmd() *cobra.Command {
	var lead, description string
	cmd := &cobra.Command{
		Use:     "create <name>",
		Short:   "Add a component to the current project",
		Long:    `Add a component to the current project, and print its ID.`,
		Example: `  jira component create Search --lead "Bob Stone" --description "Finding things"`,
		Args:    args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return explain(a.componentCreate(cmd.Context(), args[0], lead, description))
		},
	}
	cmd.Flags().StringVar(&lead, "lead", "", "who leads it, by part of their `name` or email")
	cmd.Flags().StringVar(&description, "description", "", "what it is")
	return cmd
}

func (a *App) componentCreate(ctx context.Context, compName, lead, description string) error {
	c, project, err := a.inProject(ctx)
	if err != nil {
		return err
	}
	leadID := ""
	if lead != "" {
		u, err := findUser(ctx, c, lead)
		if err != nil {
			return err
		}
		leadID = u.ID
	}
	comp, err := c.CreateComponent(ctx, project, compName, description, leadID)
	if err != nil {
		return err
	}
	a.done("Created component %s in %s", term.Line(comp.Name), project)
	a.printf("%s\n", comp.ID)
	return nil
}

func (a *App) componentDeleteCmd() *cobra.Command {
	var moveTo string
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete <component>",
		Short: "Delete a component",
		Long: `Delete a component, by name or ID. Its issues lose it, or have --move-to in its
place. It asks first, as it can't be brought back.`,
		Example: `  jira component delete Web --move-to Frontend`,
		Args:    args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return explain(a.componentDelete(cmd.Context(), args[0], moveTo, yes))
		},
	}
	cmd.Flags().StringVar(&moveTo, "move-to", "", "the `component` its issues have in its place")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "don't ask first")
	return cmd
}

func (a *App) componentDelete(ctx context.Context, arg, moveTo string, yes bool) error {
	c, project, err := a.inProject(ctx)
	if err != nil {
		return err
	}
	comps, err := c.Components(ctx, project)
	if err != nil {
		return err
	}
	comp, err := findComponent(comps, project, arg)
	if err != nil {
		return err
	}
	toName, toID := "", ""
	if moveTo != "" {
		t, err := findComponent(comps, project, moveTo)
		if err != nil {
			return err
		}
		if t.ID == comp.ID {
			return usagef("--move-to has to be another component")
		}
		toName, toID = t.Name, t.ID
	}
	return a.deleteWithMove(deletion{
		what: "component", name: comp.Name, project: project, issues: comp.Issues, to: toName, yes: yes,
		run: func() error { return c.DeleteComponent(ctx, comp.ID, toID) },
	})
}
