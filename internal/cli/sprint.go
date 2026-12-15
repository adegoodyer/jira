package cli

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/jira"
	"github.com/adegoodyer/jira/internal/term"
)

func (a *App) sprintCmd() *cobra.Command {
	return group("sprint", "Plan sprints, and move issues into and out of them",
		a.sprintListCmd(), a.sprintViewCmd(), a.sprintAddCmd(), a.sprintRemoveCmd(),
		a.sprintCreateCmd(), a.sprintStartCmd(), a.sprintCloseCmd(), a.sprintEditCmd())
}

const sprintArg = `<sprint> is its ID, its name or part of it, active, or next for the first future
one. Its name, active and next are looked up on the board: --board, the one set
with jira config set board, or the current project's board.`

func boardFlag(cmd *cobra.Command, board *string) {
	cmd.Flags().StringVarP(board, "board", "b", "", "the `board`'s ID or name")
}

func (a *App) sprintListCmd() *cobra.Command {
	var board string
	var all bool
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List a board's active and future sprints",
		Long: `List a board's active and future sprints, in the order they run. The board is
--board, the one set with jira config set board, or the current project's board.

When the output isn't a terminal, it's tab-separated with no heading: ID, state,
start date, end date, name.`,
		Example: `  jira sprint list
  jira sprint list --board 12 --all`,
		Args: args(0, 0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := j.check(); err != nil {
				return err
			}
			return explain(a.sprintList(cmd.Context(), board, all, &j))
		},
	}
	boardFlag(cmd, &board)
	cmd.Flags().BoolVar(&all, "all", false, "include closed sprints")
	j.add(cmd)
	return cmd
}

func (a *App) sprintList(ctx context.Context, arg string, all bool, j *jsonFlags) error {
	c, b, err := a.sprintBoard(ctx, arg)
	if err != nil {
		return err
	}
	states := []string{"active", "future"}
	if all {
		states = nil
	}
	sprints, err := c.Sprints(ctx, b.ID, states...)
	if err != nil {
		return err
	}
	if j.on() {
		return a.printJSON(ctx, j, sprints)
	}
	if !a.OutTTY {
		for _, sp := range sprints {
			a.printf("%d\t%s\t%s\t%s\t%s\n", sp.ID, sp.State, a.date(sp.Start), a.date(sp.End), term.Line(sp.Name))
		}
		return nil
	}
	if len(sprints) == 0 {
		if all {
			a.notef("%s has no sprints", b.Name)
		} else {
			a.notef("%s has no active or future sprints; see closed ones with --all", b.Name)
		}
		return nil
	}
	st := a.style()
	var rows [][]term.Cell
	for _, sp := range sprints {
		rows = append(rows, []term.Cell{{Text: strconv.Itoa(sp.ID), Style: st.Bold}, {Text: sp.Name}, {Text: sp.State, Style: sprintStyle(st, sp.State)},
			{Text: a.date(sp.Start)}, {Text: a.date(sp.End)}, {Text: sp.Goal, Style: st.Dim}})
	}
	term.Table(a.Out, st, a.Width, []string{"ID", "NAME", "STATE", "START", "END", "GOAL"}, rows)
	return nil
}

// sprintBoard is the board for a command about a board's sprints.
func (a *App) sprintBoard(ctx context.Context, arg string) (*jira.Client, jira.Board, error) {
	s, err := a.session(ctx)
	if err != nil {
		return nil, jira.Board{}, err
	}
	project := s.project(ctx)
	c, err := s.forProject(ctx, project)
	if err != nil {
		return nil, jira.Board{}, err
	}
	b, err := a.boardWithSprints(ctx, s, c, project, arg)
	return c, b, err
}

func (a *App) boardWithSprints(ctx context.Context, s *session, c *jira.Client, project, arg string) (jira.Board, error) {
	b, err := a.pickBoard(ctx, s, c, project, arg, true)
	if err == nil && b.Type == "kanban" {
		err = errorf("%s is a kanban board, which has no sprints", b.Name)
	}
	return b, err
}

func (a *App) sprintViewCmd() *cobra.Command {
	var board string
	var web bool
	var limit int
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "view [<sprint>]",
		Short: "Show a sprint and its issues: the active one, unless you name another",
		Long: `Show a sprint and its issues, in the board's order. Without <sprint>, it's the
active one.

` + sprintArg + `

When the output isn't a terminal, it's the issues as jira issue list prints them.`,
		Example: `  jira sprint view
  jira sprint view next
  jira sprint view 42 --jq ".issues[].key"`,
		Args: args(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if limit < 1 {
				return usagef("--limit has to be 1 or more")
			}
			if err := j.check(); err != nil {
				return err
			}
			arg := "active"
			if len(args) > 0 {
				arg = args[0]
			}
			return explain(a.sprintView(cmd.Context(), arg, board, web, limit, &j))
		},
	}
	boardFlag(cmd, &board)
	cmd.Flags().BoolVarP(&web, "web", "w", false, "open its board in the browser")
	cmd.Flags().IntVarP(&limit, "limit", "L", 200, "most issues to show")
	j.add(cmd)
	return cmd
}

func (a *App) sprintView(ctx context.Context, arg, board string, web bool, limit int, j *jsonFlags) error {
	s, err := a.session(ctx)
	if err != nil {
		return err
	}
	project := s.project(ctx)
	c, err := s.forProject(ctx, project)
	if err != nil {
		return err
	}
	sp, err := a.findSprint(ctx, s, c, project, board, arg)
	if err != nil {
		return err
	}
	if web {
		return a.OpenURL(c.BoardURL(sp.Board))
	}
	issues, more, err := c.Search(ctx, fmt.Sprintf("sprint = %d ORDER BY Rank ASC", sp.ID), limit)
	if err != nil {
		return err
	}
	if j.on() {
		return a.printJSON(ctx, j, jira.SprintDetail{Sprint: sp, Issues: issues})
	}
	if !a.OutTTY {
		a.issueLines(issues)
		return nil
	}
	st := a.style()
	a.printf("%s  %s\n", st.Bold(term.Line(sp.Name)), sprintStyle(st, sp.State)(sp.State))
	if d := a.dates(sp); d != "" {
		a.printf("%s\n", st.Dim(d))
	}
	if sp.Goal != "" {
		a.printf("Goal: %s\n", term.Line(sp.Goal))
	}
	a.printf("%s\n\n", st.Dim(c.BoardURL(sp.Board)))
	if len(issues) == 0 {
		a.notef("There are no issues in this sprint")
		return nil
	}
	a.issueTable(issues, true)
	counts := map[string]int{}
	for _, i := range issues {
		counts[i.StatusCategory]++
	}
	a.printf("\n%s\n", st.Dim(fmt.Sprintf("%d to do, %d in progress, %d done", counts["todo"], counts["in-progress"], counts["done"])))
	if more {
		a.notef("\nThese are the first %d; see more with --limit", len(issues))
	}
	return nil
}

// dates says when a sprint runs, and how long it has left.
func (a *App) dates(sp jira.Sprint) string {
	if sp.Start == nil || sp.End == nil {
		return ""
	}
	out := a.date(sp.Start) + " to " + a.date(sp.End)
	switch sp.State {
	case "active":
		if left := sp.End.Sub(a.Now()); left < 0 {
			out += ", ended " + term.Age(a.Now(), *sp.End)
		} else {
			out += ", " + plural(int(math.Ceil(left.Hours()/24)), "day") + " left" // as Jira counts them
		}
	case "closed":
		if sp.Completed != nil {
			out += ", completed " + a.date(sp.Completed)
		}
	}
	return out
}

// findSprint works out which sprint is meant. An ID needs no board; the rest are
// looked up on one.
func (a *App) findSprint(ctx context.Context, s *session, c *jira.Client, project, board, arg string) (jira.Sprint, error) {
	if id, err := strconv.Atoi(arg); err == nil {
		sp, err := c.Sprint(ctx, id)
		if jira.IsStatus(err, http.StatusNotFound) {
			return sp, errorf("there's no sprint %d on %s, or you can't see it", id, c.Host)
		}
		return sp, err
	}
	b, err := a.boardWithSprints(ctx, s, c, project, board)
	if err != nil {
		return jira.Sprint{}, err
	}
	switch strings.ToLower(arg) {
	case "active":
		active, err := c.Sprints(ctx, b.ID, "active")
		if err != nil {
			return jira.Sprint{}, err
		}
		if len(active) == 0 {
			return jira.Sprint{}, errorf("%s has no active sprint\nName one, or see them with: jira sprint list", b.Name)
		}
		return a.pickSprint(active, b.Name+" has several active sprints")
	case "next":
		future, err := c.Sprints(ctx, b.ID, "future")
		if err != nil {
			return jira.Sprint{}, err
		}
		if len(future) == 0 {
			return jira.Sprint{}, errorf("%s has no future sprint", b.Name)
		}
		return future[0], nil
	}
	all, err := c.Sprints(ctx, b.ID)
	if err != nil {
		return jira.Sprint{}, err
	}
	var exact, found []jira.Sprint
	for _, sp := range all {
		if strings.EqualFold(sp.Name, arg) {
			exact = append(exact, sp)
		}
		if strings.Contains(strings.ToLower(sp.Name), strings.ToLower(arg)) {
			found = append(found, sp)
		}
	}
	if len(exact) == 1 {
		return exact[0], nil
	}
	if len(found) == 0 {
		return jira.Sprint{}, errorf("%s has no sprint called %q\nSee them with: jira sprint list --all", b.Name, arg)
	}
	return a.pickSprint(found, fmt.Sprintf("%q matches several sprints", arg))
}

// pickSprint asks which of several sprints is meant, or says to use an ID.
func (a *App) pickSprint(sprints []jira.Sprint, why string) (jira.Sprint, error) {
	if len(sprints) == 1 {
		return sprints[0], nil
	}
	names := make([]string, len(sprints))
	lines := make([]string, len(sprints))
	for i, sp := range sprints {
		names[i] = sp.Name
		lines[i] = fmt.Sprintf("  %d  %s (%s)", sp.ID, term.Line(sp.Name), sp.State)
	}
	if a.Prompt == nil {
		return jira.Sprint{}, usagef("%s; use an ID:\n%s", why, strings.Join(lines, "\n"))
	}
	i, err := a.Prompt.Choose(why+". Which one", names)
	if err != nil {
		return jira.Sprint{}, err
	}
	return sprints[i], nil
}

func (a *App) sprintAddCmd() *cobra.Command {
	var board string
	cmd := &cobra.Command{
		Use:   "add <sprint> [<issue>...]",
		Short: "Move issues into a sprint",
		Long: `Move issues into a sprint that isn't closed, taking them out of any other.

` + sprintArg + `

<issue> is a key such as ABC-123, a number in the current project, or the issue's
address. Without one, it's the issue named in the current git branch.`,
		Example: `  jira sprint add next ABC-123 ABC-124
  jira sprint add active
  jira issue list --jq ".[].key" | xargs jira sprint add 42`,
		Args: args(1, 1<<20),
		RunE: func(cmd *cobra.Command, args []string) error {
			return explain(a.sprintAdd(cmd.Context(), args[0], args[1:], board))
		},
	}
	boardFlag(cmd, &board)
	return cmd
}

func (a *App) sprintAdd(ctx context.Context, arg string, issues []string, board string) error {
	s, err := a.session(ctx)
	if err != nil {
		return err
	}
	c, keys, err := s.issues(ctx, issues)
	if err != nil {
		return err
	}
	project := s.project(ctx)
	if project == "" {
		project = projectOf(keys[0])
	}
	sp, err := a.findSprint(ctx, s, c, project, board, arg)
	if err != nil {
		return err
	}
	if sp.State == "closed" {
		return errorf("%s is closed, so nothing can be added to it", sp.Name)
	}
	if err := c.MoveToSprint(ctx, sp.ID, keys); err != nil {
		return err
	}
	a.done("Added %s to %s", keyList(keys), term.Line(sp.Name))
	return nil
}

func (a *App) sprintRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "remove [<issue>...]",
		Short: "Move issues out of their sprint, to the backlog",
		Long: `Move issues out of their sprint, to the backlog.

<issue> is a key such as ABC-123, a number in the current project, or the issue's
address. Without one, it's the issue named in the current git branch.`,
		Example: `  jira sprint remove ABC-123 ABC-124`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return explain(a.sprintRemove(cmd.Context(), args))
		},
	}
}

func (a *App) sprintRemove(ctx context.Context, issues []string) error {
	s, err := a.session(ctx)
	if err != nil {
		return err
	}
	c, keys, err := s.issues(ctx, issues)
	if err != nil {
		return err
	}
	if err := c.MoveToBacklog(ctx, keys); err != nil {
		return err
	}
	a.done("Moved %s to the backlog", keyList(keys))
	return nil
}

// issues works out several issues, which have to be on one site. None means the one
// the git branch names.
func (s *session) issues(ctx context.Context, args []string) (*jira.Client, []string, error) {
	if len(args) == 0 {
		args = []string{""}
	}
	var c *jira.Client
	var keys []string
	for _, arg := range args {
		ic, key, err := s.issue(ctx, arg)
		if err != nil {
			return nil, nil, err
		}
		if c == nil {
			c = ic
		} else if ic.Host != c.Host {
			return nil, nil, usagef("%s and %s are on different sites", keys[0], key)
		}
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	return c, keys, nil
}

// keyList names a few issues, or counts more.
func keyList(keys []string) string { return listOf(keys, "issue") }

// listOf names a few things, or counts more of them.
func listOf(names []string, noun string) string {
	switch n := len(names); {
	case n > 3:
		return plural(n, noun)
	case n > 1:
		return strings.Join(names[:n-1], ", ") + " and " + names[n-1]
	}
	return names[0]
}
