package cli

import (
	"context"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/jira"
	"github.com/adegoodyer/jira/internal/term"
)

func (a *App) statusListCmd() *cobra.Command {
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "statuses",
		Short: "List the site's statuses, or with -p the ones a project uses",
		Long: `List every status on the site, or with -p the ones a project's issues can have.
A team-managed project's own statuses show its key.

When the output isn't a terminal, it's tab-separated with no heading: ID, name,
category (todo, in-progress or done), project.`,
		Example: `  jira workflow statuses
  jira workflow statuses -p ABC`,
		Args: args(0, 0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := j.check(); err != nil {
				return err
			}
			return explain(a.statusList(cmd.Context(), &j))
		},
	}
	j.add(cmd)
	return cmd
}

func (a *App) statusList(ctx context.Context, j *jsonFlags) error {
	s, err := a.session(ctx)
	if err != nil {
		return err
	}
	project := strings.ToUpper(a.projectFlag)
	c, err := s.forProject(ctx, project)
	if err != nil {
		return err
	}
	var statuses []jira.Status
	if project != "" {
		statuses, err = c.ProjectStatuses(ctx, project)
	} else {
		statuses, err = c.Statuses(ctx)
	}
	if err != nil {
		return err
	}
	if j.on() {
		return a.printJSON(ctx, j, statuses)
	}
	if !a.OutTTY {
		for _, st := range statuses {
			a.printf("%s\n", strings.Join([]string{st.ID, term.Line(st.Name), st.Category, st.Project}, "\t"))
		}
		return nil
	}
	ui := a.style()
	var rows [][]term.Cell
	for _, st := range statuses {
		rows = append(rows, []term.Cell{{Text: st.Name, Style: statusStyle(ui, st.Category)}, {Text: st.Category}, {Text: st.Project}, {Text: st.ID, Style: ui.Dim}})
	}
	term.Table(a.Out, ui, a.Width, []string{"NAME", "CATEGORY", "PROJECT", "ID"}, rows)
	return nil
}

func (a *App) workflowCmd() *cobra.Command {
	cmd := group("workflow", "See workflows, and change them as files", a.workflowListCmd(), a.workflowViewCmd(), a.statusListCmd())
	cmd.AddCommand(a.workflowFileCmds()...)
	return cmd
}

func (a *App) workflowListCmd() *cobra.Command {
	var search string
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the site's workflows",
		Long: `List the site's workflows, and team-managed projects' own. Needs the
manage:jira-configuration scope, as a Jira admin.

When the output isn't a terminal, it's tab-separated with no heading: ID, name,
project (for a team-managed project's own), statuses, transitions.`,
		Example: `  jira workflow list
  jira workflow list --search bug`,
		Args: args(0, 0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := j.check(); err != nil {
				return err
			}
			_, c, err := a.site(cmd.Context())
			if err != nil {
				return explain(err)
			}
			flows, err := c.Workflows(cmd.Context(), search)
			if err != nil {
				return explain(err)
			}
			if j.on() {
				return a.printJSON(cmd.Context(), &j, flows)
			}
			if !a.OutTTY {
				for _, w := range flows {
					a.printf("%s\n", strings.Join([]string{w.ID, term.Line(w.Name), w.Project, strconv.Itoa(len(w.Statuses)), strconv.Itoa(len(w.Transitions))}, "\t"))
				}
				return nil
			}
			st := a.style()
			var rows [][]term.Cell
			for _, w := range flows {
				rows = append(rows, []term.Cell{{Text: w.Name, Style: st.Bold}, {Text: w.Project}, {Text: strconv.Itoa(len(w.Statuses))}, {Text: strconv.Itoa(len(w.Transitions))}})
			}
			term.Table(a.Out, st, a.Width, []string{"NAME", "PROJECT", "STATUSES", "TRANSITIONS"}, rows)
			return nil
		},
	}
	cmd.Flags().StringVar(&search, "search", "", "only those with these `words` in their name")
	j.add(cmd)
	return cmd
}

// findWorkflow finds a workflow by its name or ID.
func findWorkflow(ctx context.Context, c *jira.Client, arg string) (jira.Workflow, error) {
	flows, err := c.Workflows(ctx, "")
	if err != nil {
		return jira.Workflow{}, err
	}
	for _, w := range flows {
		if strings.EqualFold(w.Name, arg) || w.ID == arg {
			return w, nil
		}
	}
	return jira.Workflow{}, errorf("there's no workflow %q on %s\nSee them with: jira workflow list", arg, c.Host)
}

func (a *App) workflowViewCmd() *cobra.Command {
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "view <workflow>",
		Short: "Show a workflow's statuses and transitions, and who uses it",
		Long: `Show a workflow, by name or ID: its statuses, the transitions between them, and
the projects that use it.`,
		Example: `  jira workflow view "Software Simplified Workflow for Project ABC"
  jira workflow view "Bug flow" --jq '.transitions[] | select(.from == []) | .name'`,
		Args: args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := j.check(); err != nil {
				return err
			}
			ctx := cmd.Context()
			_, c, err := a.site(ctx)
			if err != nil {
				return explain(err)
			}
			w, err := findWorkflow(ctx, c, args[0])
			if err != nil {
				return explain(err)
			}
			if w.UsedBy, err = c.WorkflowUsers(ctx, w.ID); err != nil {
				return explain(err)
			}
			if j.on() {
				return a.printJSON(ctx, &j, w)
			}
			a.printWorkflow(w)
			return nil
		},
	}
	j.add(cmd)
	return cmd
}

func (a *App) printWorkflow(w jira.Workflow) {
	st := a.style()
	a.printf("%s\n%s\n\n", st.Bold(term.Line(w.Name)), st.Dim(w.ID))
	used := strings.Join(w.UsedBy, ", ")
	if used == "" {
		used = "nothing"
	}
	rows := [][]term.Cell{{{Text: "Used by", Style: st.Dim}, {Text: used}}}
	if w.Project != "" {
		rows = append(rows, []term.Cell{{Text: "Project", Style: st.Dim}, {Text: w.Project + ", team-managed"}})
	}
	term.Rows(a.Out, st, a.Width, "", rows)
	if d := plain(w.Description); d != "" {
		a.printf("\n%s\n", d)
	}
	rows = nil
	for _, s := range w.Statuses {
		rows = append(rows, []term.Cell{{Text: s.Name, Style: statusStyle(st, s.Category)}, {Text: s.Category, Style: st.Dim}})
	}
	a.printf("\n%s\n", st.Bold("Statuses"))
	term.Rows(a.Out, st, a.Width, "  ", rows)
	rows = nil
	for _, t := range w.Transitions {
		from := strings.Join(t.From, ", ")
		if from == "" {
			from = "any"
		}
		rows = append(rows, []term.Cell{{Text: t.Name, Style: st.Bold}, {Text: from + " → " + t.To}})
	}
	if len(rows) > 0 {
		a.printf("\n%s\n", st.Bold("Transitions"))
		term.Rows(a.Out, st, a.Width, "  ", rows)
	}
}
