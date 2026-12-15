package cli

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/jira"
	"github.com/adegoodyer/jira/internal/term"
)

func (a *App) boardCmd() *cobra.Command {
	return group("board", "See boards and their sprints", a.boardListCmd(), a.boardViewCmd())
}

func (a *App) boardListCmd() *cobra.Command {
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the boards in the current project, or on the site",
		Long: `List the boards in the current project, or every board on the site when there's
no current project.

When the output isn't a terminal, it's tab-separated with no heading: ID, name,
type, project.`,
		Example: `  jira board list
  jira board list --project ABC --jq ".[].id"`,
		Args: args(0, 0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := j.check(); err != nil {
				return err
			}
			return explain(a.boardList(cmd.Context(), &j))
		},
	}
	j.add(cmd)
	return cmd
}

func (a *App) boardList(ctx context.Context, j *jsonFlags) error {
	s, err := a.session(ctx)
	if err != nil {
		return err
	}
	project := s.project(ctx)
	c, err := s.forProject(ctx, project)
	if err != nil {
		return err
	}
	boards, err := c.Boards(ctx, project, "")
	if err != nil {
		return err
	}
	if j.on() {
		return a.printJSON(ctx, j, boards)
	}
	if !a.OutTTY {
		for _, b := range boards {
			a.printf("%d\t%s\t%s\t%s\n", b.ID, term.Line(b.Name), b.Type, b.Project)
		}
		return nil
	}
	if len(boards) == 0 {
		a.notef("There are no boards")
	} else {
		st := a.style()
		var rows [][]term.Cell
		for _, b := range boards {
			rows = append(rows, []term.Cell{{Text: strconv.Itoa(b.ID), Style: st.Bold}, {Text: b.Name}, {Text: b.Type}, {Text: b.Project}})
		}
		term.Table(a.Out, st, a.Width, []string{"ID", "NAME", "TYPE", "PROJECT"}, rows)
	}
	if project == "" {
		a.notef("\nThis covers every project on %s; pick one with --project, or: jira config set project <key>", c.Host)
	}
	return nil
}

func (a *App) boardViewCmd() *cobra.Command {
	var web bool
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "view [<board>]",
		Short: "Show a board and its sprints",
		Long: `Show a board, and its active and future sprints.

<board> is its ID or name. Without one, it's the one set with jira config set
board, or the current project's board.`,
		Example: `  jira board view
  jira board view 12 --web
  jira board view "Mobile team"`,
		Args: args(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := j.check(); err != nil {
				return err
			}
			arg := ""
			if len(args) > 0 {
				arg = args[0]
			}
			return explain(a.boardView(cmd.Context(), arg, web, &j))
		},
	}
	cmd.Flags().BoolVarP(&web, "web", "w", false, "open it in the browser")
	j.add(cmd)
	return cmd
}

func (a *App) boardView(ctx context.Context, arg string, web bool, j *jsonFlags) error {
	s, err := a.session(ctx)
	if err != nil {
		return err
	}
	project := s.project(ctx)
	c, err := s.forProject(ctx, project)
	if err != nil {
		return err
	}
	b, err := a.pickBoard(ctx, s, c, project, arg, false)
	if err != nil {
		return err
	}
	if web {
		return a.OpenURL(b.URL)
	}
	out := struct {
		jira.Board
		Sprints []jira.Sprint `json:"sprints"`
	}{b, []jira.Sprint{}}
	if b.Type != "kanban" {
		out.Sprints, err = c.Sprints(ctx, b.ID, "active", "future")
		if jira.IsStatus(err, http.StatusBadRequest) { // a team-managed board with sprints turned off
			out.Sprints, err = []jira.Sprint{}, nil
		}
		if err != nil {
			return err
		}
	}
	if j.on() {
		return a.printJSON(ctx, j, out)
	}
	st := a.style()
	a.printf("%s\n%s\n\n", st.Bold(term.Line(b.Name)), st.Dim(b.URL))
	for _, r := range [][2]string{{"ID", strconv.Itoa(b.ID)}, {"Type", b.Type}, {"Project", b.Project}} {
		a.printf("%s  %s\n", st.Dim(r[0]+strings.Repeat(" ", 7-len(r[0]))), r[1])
	}
	if len(out.Sprints) > 0 {
		a.printf("\n%s\n", st.Bold("Sprints"))
		var rows [][]term.Cell
		for _, sp := range out.Sprints {
			rows = append(rows, []term.Cell{{Text: strconv.Itoa(sp.ID), Style: st.Dim}, {Text: sp.Name},
				{Text: sp.State, Style: sprintStyle(st, sp.State)}, {Text: a.when(sp), Style: st.Dim}})
		}
		term.Rows(a.Out, st, a.Width, "  ", rows)
	}
	return nil
}

// pickBoard works out which board is meant: arg as an ID or name; then, unless a
// project was given on the command line, the board setting; then the project's
// only board, or the only one with sprints when sprints are wanted.
func (a *App) pickBoard(ctx context.Context, s *session, c *jira.Client, project, arg string, sprints bool) (jira.Board, error) {
	if arg == "" && a.projectFlag == "" {
		arg = s.setting(ctx, "board")
	}
	if arg != "" {
		return findBoard(ctx, c, arg)
	}
	if project == "" {
		return jira.Board{}, usagef("which board? Give its ID or name, or a --project\nOr for this repository: jira config set board <board>")
	}
	boards, err := c.Boards(ctx, project, "")
	if err != nil {
		return jira.Board{}, err
	}
	if with := slices.DeleteFunc(slices.Clone(boards), func(b jira.Board) bool { return b.Type == "kanban" }); sprints && len(with) > 0 {
		boards = with
	}
	switch len(boards) {
	case 0:
		return jira.Board{}, errorf("%s has no boards", project)
	case 1:
		return boards[0], nil
	}
	names := make([]string, len(boards))
	for i, b := range boards {
		names[i] = b.Name
	}
	if a.Prompt == nil {
		return jira.Board{}, usagef("%s has several boards:\n%s\nPick one with --board, or for this repository: jira config set board <board>", project, boardLines(boards))
	}
	i, err := a.Prompt.Choose(project+" has several boards. Which one", names)
	if err != nil {
		return jira.Board{}, err
	}
	return boards[i], nil
}

// findBoard finds a board by its ID, or by its name or part of it.
func findBoard(ctx context.Context, c *jira.Client, arg string) (jira.Board, error) {
	if id, err := strconv.Atoi(arg); err == nil {
		b, err := c.Board(ctx, id)
		if jira.IsStatus(err, http.StatusNotFound) {
			return b, errorf("there's no board %d on %s, or you can't see it", id, c.Host)
		}
		return b, err
	}
	found, err := c.Boards(ctx, "", arg)
	if err != nil {
		return jira.Board{}, err
	}
	if exact := slices.DeleteFunc(slices.Clone(found), func(b jira.Board) bool { return !strings.EqualFold(b.Name, arg) }); len(exact) == 1 {
		return exact[0], nil
	}
	switch len(found) {
	case 0:
		return jira.Board{}, errorf("no board on %s is called %q", c.Host, arg)
	case 1:
		return found[0], nil
	}
	return jira.Board{}, usagef("%q matches several boards; use an ID:\n%s", arg, boardLines(found))
}

func boardLines(boards []jira.Board) string {
	lines := make([]string, len(boards))
	for i, b := range boards {
		lines[i] = "  " + strconv.Itoa(b.ID) + "  " + term.Line(b.Name)
	}
	return strings.Join(lines, "\n")
}

func sprintStyle(st term.Style, state string) func(string) string {
	switch state {
	case "active":
		return st.Yellow
	case "closed":
		return st.Green
	}
	return st.Cyan
}

// date is t's day where the person is.
func (a *App) date(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.In(a.Now().Location()).Format(time.DateOnly)
}

// when says when a sprint runs, briefly.
func (a *App) when(sp jira.Sprint) string {
	switch {
	case sp.State == "closed" && sp.Completed != nil:
		return "completed " + a.date(sp.Completed)
	case sp.State == "active" && sp.End != nil:
		return "ends " + a.date(sp.End)
	case sp.Start != nil:
		return "starts " + a.date(sp.Start)
	}
	return ""
}
