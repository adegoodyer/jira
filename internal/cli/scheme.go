package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/jira"
	"github.com/adegoodyer/jira/internal/term"
)

// kindName is how a kind of scheme is written in a sentence: issue type screen.
func kindName(kind string) string { return strings.ReplaceAll(kind, "-", " ") }

// kindLabel is how it starts a line: Issue type screen.
func kindLabel(kind string) string {
	n := kindName(kind)
	return strings.ToUpper(n[:1]) + n[1:]
}

// ownSetUp are the kinds a team-managed project has of its own, not as shared schemes.
var ownSetUp = map[string]bool{"workflow": true, "issue-type": true, "issue-type-screen": true, "field-configuration": true}

func (a *App) schemeCmd() *cobra.Command {
	return group("scheme", "See schemes, and change the ones a project uses", a.schemeListCmd(), a.schemeAssignCmd())
}

func (a *App) projectSchemesCmd() *cobra.Command {
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "schemes [<project>]",
		Short: "Show the schemes a project uses",
		Long: `Show the schemes a project uses: workflow, issue type, issue type screen, field
configuration, permission, notification and issue security. Without a key, it's
the current project. A team-managed project has its own workflows, issue types,
screens and fields, rather than schemes.

When the output isn't a terminal, it's tab-separated with no heading: kind, ID, name.`,
		Example: `  jira project schemes ABC`,
		Args:    args(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := j.check(); err != nil {
				return err
			}
			key := ""
			if len(args) > 0 {
				key = args[0]
			}
			return explain(a.projectSchemes(cmd.Context(), key, &j))
		},
	}
	j.add(cmd)
	return cmd
}

// projectInfo finds a project, for its ID and how it's managed.
func projectInfo(ctx context.Context, c *jira.Client, key string) (jira.Project, error) {
	found, err := c.Projects(ctx, key)
	if err != nil {
		return jira.Project{}, err
	}
	if len(found) == 0 {
		return jira.Project{}, jira.ErrNoProject{Key: key, Host: c.Host}
	}
	return found[0], nil
}

func (a *App) projectSchemes(ctx context.Context, key string, j *jsonFlags) error {
	_, c, key, err := a.projectFor(ctx, key)
	if err != nil {
		return err
	}
	p, err := projectInfo(ctx, c, key)
	if err != nil {
		return err
	}
	team := p.Managed == "team"
	var schemes []jira.Scheme
	st := a.style()
	var rows [][]term.Cell
	for _, kind := range jira.SchemeKinds {
		if kind == "screen" || team && ownSetUp[kind] && kind != "workflow" {
			continue
		}
		text := ""
		var s *jira.Scheme
		switch {
		case team && kind == "workflow":
			text = "its own, as it's team-managed"
		default:
			if s, err = c.ProjectScheme(ctx, kind, p.ID); err != nil {
				return err
			}
		}
		switch {
		case s != nil:
			text = s.Name
		case text != "":
		case kind == "field-configuration":
			text = "Jira's default"
		default:
			text = "none"
		}
		if s == nil {
			s = &jira.Scheme{Kind: kind}
		}
		s.UsedBy = nil
		schemes = append(schemes, *s)
		rows = append(rows, []term.Cell{{Text: kindLabel(kind), Style: st.Dim}, {Text: text}, {Text: s.ID, Style: st.Dim}})
	}
	switch {
	case j.on():
		return a.printJSON(ctx, j, schemes)
	case !a.OutTTY:
		for _, s := range schemes {
			a.printf("%s\t%s\t%s\n", s.Kind, s.ID, term.Line(s.Name))
		}
	default:
		term.Rows(a.Out, st, a.Width, "", rows)
	}
	return nil
}

func checkKind(kind string) error {
	for _, k := range jira.SchemeKinds {
		if k == kind {
			return nil
		}
	}
	return usagef("there's no kind of scheme %q; there's %s", kind, strings.Join(jira.SchemeKinds, ", "))
}

func (a *App) schemeListCmd() *cobra.Command {
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "list <kind>",
		Short: "List the schemes of a kind, and the projects that use each",
		Long: `List the schemes of a kind, and the projects that use each, or for a screen
scheme the issue type screen schemes. <kind> is one of: ` + strings.Join(jira.SchemeKinds, ", ") + `.

When the output isn't a terminal, it's tab-separated with no heading: ID, name,
what uses it.`,
		Example: `  jira scheme list workflow
  jira scheme list permission --jq '.[] | select(.usedBy == []) | .name'`,
		Args: args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := j.check(); err != nil {
				return err
			}
			if err := checkKind(args[0]); err != nil {
				return err
			}
			ctx := cmd.Context()
			_, c, err := a.site(ctx)
			if err != nil {
				return explain(err)
			}
			projects, err := c.Projects(ctx, "")
			if err != nil {
				return explain(err)
			}
			keys := map[string]string{}
			for _, p := range projects {
				keys[p.ID] = p.Key
			}
			schemes, err := c.Schemes(ctx, args[0], keys)
			if err != nil {
				return explain(err)
			}
			if j.on() {
				return a.printJSON(ctx, &j, schemes)
			}
			if !a.OutTTY {
				for _, s := range schemes {
					a.printf("%s\t%s\t%s\n", s.ID, term.Line(s.Name), strings.Join(s.UsedBy, ", "))
				}
				return nil
			}
			st := a.style()
			var rows [][]term.Cell
			for _, s := range schemes {
				rows = append(rows, []term.Cell{{Text: s.Name, Style: st.Bold}, {Text: strings.Join(s.UsedBy, ", ")}, {Text: s.ID, Style: st.Dim}})
			}
			term.Table(a.Out, st, a.Width, []string{"NAME", "USED BY", "ID"}, rows)
			return nil
		},
	}
	j.add(cmd)
	return cmd
}

func (a *App) schemeAssignCmd() *cobra.Command {
	var maps []string
	var yes bool
	cmd := &cobra.Command{
		Use:   "assign <kind> <scheme> [--project <key>]",
		Short: "Make a project use a scheme",
		Long: `Make a project use a scheme, by name or ID: --project, or the current project. It
asks first. <kind> is workflow, issue-type, issue-type-screen, field-configuration,
permission or notification.

When a new workflow scheme hasn't a status some of the project's issues are in,
--map says where they go, by status name; repeat it for more.`,
		Example: `  jira scheme assign permission "Locked down" -p ABC
  jira scheme assign workflow "Bug flows" -p ABC --map "In Review=In Progress"`,
		Args: args(2, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			kind := args[0]
			if err := checkKind(kind); err != nil {
				return err
			}
			switch {
			case kind == "screen":
				return usagef("a project gets its screen schemes from its issue type screen scheme; assign one of those with: jira scheme assign issue-type-screen <scheme>")
			case kind == "issue-security":
				return usagef("an issue security scheme can't be changed here")
			case len(maps) > 0 && kind != "workflow":
				return usagef("--map is for workflow schemes")
			}
			return explain(a.schemeAssign(cmd.Context(), kind, args[1], maps, yes))
		},
	}
	cmd.Flags().StringArrayVar(&maps, "map", nil, `where issues in a status go: "old status=new status"`)
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "don't ask first")
	return cmd
}

const mapExample = `--map "In Review=In Progress"`

// statusMoves reads --map, by status name, into status IDs.
func statusMoves(ctx context.Context, c *jira.Client, maps []string) ([]jira.StatusMove, error) {
	if len(maps) == 0 {
		return nil, nil
	}
	// Every status: the plain list leaves out those no project uses yet, such as a
	// new workflow's.
	statuses, err := c.AllStatuses(ctx)
	if err != nil {
		return nil, err
	}
	id := func(name string) (string, error) {
		for _, s := range statuses {
			if s.Scope.Project == nil && strings.EqualFold(s.Name, strings.TrimSpace(name)) {
				return s.ID, nil
			}
		}
		return "", usagef("there's no status %q that company-managed projects share", strings.TrimSpace(name))
	}
	var out []jira.StatusMove
	for _, m := range maps {
		from, to, ok := strings.Cut(m, "=")
		if !ok {
			return nil, usagef("--map is old=new, such as %s", mapExample)
		}
		f, err := id(from)
		if err != nil {
			return nil, err
		}
		t, err := id(to)
		if err != nil {
			return nil, err
		}
		out = append(out, jira.StatusMove{From: f, To: t})
	}
	return out, nil
}

func (a *App) schemeAssign(ctx context.Context, kind, arg string, maps []string, yes bool) error {
	_, c, key, err := a.projectFor(ctx, "")
	if err != nil {
		return err
	}
	p, err := projectInfo(ctx, c, key)
	if err != nil {
		return err
	}
	if p.Managed == "team" {
		return usagef("%s is team-managed, so it sets itself up, and doesn't use shared schemes", key)
	}
	schemes, err := c.Schemes(ctx, kind, nil)
	if err != nil {
		return err
	}
	var target *jira.Scheme
	for i, s := range schemes {
		if strings.EqualFold(s.Name, arg) || s.ID == arg {
			target = &schemes[i]
			break
		}
	}
	if target == nil {
		return errorf("there's no %s scheme %q\nSee them with: jira scheme list %s", kindName(kind), arg, kind)
	}
	current, err := c.ProjectScheme(ctx, kind, p.ID)
	if err != nil {
		return err
	}
	if current != nil && current.ID == target.ID {
		a.notef("%s already uses %s", key, term.Line(target.Name))
		return nil
	}
	moves, err := statusMoves(ctx, c, maps)
	if err != nil {
		return err
	}
	var types []string
	if len(moves) > 0 {
		d, err := c.Project(ctx, key)
		if err != nil {
			return err
		}
		for _, t := range d.IssueTypes {
			types = append(types, t.ID)
		}
	}
	question := fmt.Sprintf("Make %s use %s as its %s scheme?", key, term.Line(target.Name), kindName(kind))
	switch kind {
	case "workflow":
		question += " Its issues take on the new workflows straight away"
	case "permission":
		question += " It decides who can do what in " + key
	}
	if err := a.confirm(yes, "Changing a project's scheme", question); err != nil {
		return err
	}
	if err := c.AssignScheme(ctx, kind, key, p.ID, target.ID, moves, types); err != nil {
		if kind == "workflow" && strings.Contains(err.Error(), "mapping") {
			names := ""
			if now, serr := c.ProjectStatuses(ctx, key); serr == nil {
				var list []string
				for _, s := range now {
					list = append(list, s.Name)
				}
				names = "\n" + key + "'s statuses now: " + strings.Join(list, ", ")
			}
			return fmt.Errorf("%w\nThe new workflows haven't all of %s's statuses: say where issues in each go with --map, such as %s%s", err, key, mapExample, names)
		}
		return err
	}
	a.done("%s now uses %s as its %s scheme", key, term.Line(target.Name), kindName(kind))
	return nil
}
