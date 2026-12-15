package cli

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/jira"
	"github.com/adegoodyer/jira/internal/term"
)

// sprintLength is how long a sprint runs when nothing says otherwise, as in Jira.
const sprintLength = 14 * 24 * time.Hour

// dateFlags are when a sprint starts and ends.
type dateFlags struct{ start, end, length string }

func (d *dateFlags) add(cmd *cobra.Command, length bool) {
	cmd.Flags().StringVar(&d.start, "start", "", "start `date`, such as 2026-12-31 or 2026-12-31 09:00")
	cmd.Flags().StringVar(&d.end, "end", "", "end `date`")
	if length {
		cmd.Flags().StringVar(&d.length, "length", "", "how long it runs, such as 2w or 10d, in place of --end")
	}
}

// parse reads the flags. length is 0 when it isn't given.
func (d *dateFlags) parse(a *App) (start, end *time.Time, length time.Duration, err error) {
	if d.end != "" && d.length != "" {
		return nil, nil, 0, usagef("give --end or --length, not both")
	}
	if d.start != "" {
		t, err := a.parseDate("--start", d.start)
		if err != nil {
			return nil, nil, 0, err
		}
		start = &t
	}
	if d.end != "" {
		t, err := a.parseDate("--end", d.end)
		if err != nil {
			return nil, nil, 0, err
		}
		end = &t
	}
	if d.length != "" {
		if length, err = parseLength(d.length); err != nil {
			return nil, nil, 0, err
		}
	}
	return start, end, length, checkDates(start, end)
}

func checkDates(start, end *time.Time) error {
	if start != nil && end != nil && !end.After(*start) {
		return usagef("the sprint has to end after it starts")
	}
	return nil
}

// parseDate reads a date, or a date and time. A date alone keeps the time of day it
// is now, as Jira's own sprint dates do.
func (a *App) parseDate(flag, v string) (time.Time, error) {
	now := a.Now()
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t, nil
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04", v, now.Location()); err == nil {
		return t, nil
	}
	d, err := time.ParseInLocation(time.DateOnly, v, now.Location())
	if err != nil {
		return time.Time{}, usagef("%s has to be a date such as 2026-12-31, not %q", flag, v)
	}
	h, m, _ := now.Clock()
	return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, now.Location()), nil
}

var lengthPattern = regexp.MustCompile(`^([1-9][0-9]*)([dw])$`)

func parseLength(v string) (time.Duration, error) {
	m := lengthPattern.FindStringSubmatch(v)
	if m == nil {
		return 0, usagef("--length has to be days or weeks, such as 10d or 2w, not %q", v)
	}
	n, _ := strconv.Atoi(m[1])
	if m[2] == "w" {
		n *= 7
	}
	return time.Duration(n) * 24 * time.Hour, nil
}

// confirm asks before a change that can't be undone. Without anyone to ask, it
// needs --yes.
func (a *App) confirm(yes bool, what, question string) error {
	if yes {
		return nil
	}
	if a.Prompt == nil {
		return usagef("%s can't be undone, so with nobody to ask it needs --yes", what)
	}
	answer, err := a.Prompt.Ask(question + " (y/N)")
	if err != nil {
		return err
	}
	if a := strings.ToLower(strings.TrimSpace(answer)); a == "y" || a == "yes" {
		return nil
	}
	a.notef("Nothing changed")
	return errReported
}

func (a *App) sprintCreateCmd() *cobra.Command {
	var board, name, goal string
	var dates dateFlags
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Make a future sprint on a board",
		Long: `Make a future sprint on a board: --board, the one set with jira config set board,
or the current project's board.

Without --name it's named after the board's latest numbered sprint, as Jira does:
after ABC Sprint 7 comes ABC Sprint 8. Its ID is printed, for scripts.`,
		Example: `  jira sprint create
  jira sprint create --name "Hardening" --start 2027-01-04 --length 2w --goal "Fix what we shipped"`,
		Args: args(0, 0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := j.check(); err != nil {
				return err
			}
			start, end, length, err := dates.parse(a)
			if err != nil {
				return err
			}
			if length > 0 {
				if start == nil {
					return usagef("--length needs --start")
				}
				e := start.Add(length)
				end = &e
			}
			ch := jira.SprintChange{Start: start, End: end}
			if cmd.Flags().Changed("goal") {
				ch.Goal = &goal
			}
			return explain(a.sprintCreate(cmd.Context(), board, name, ch, &j))
		},
	}
	boardFlag(cmd, &board)
	cmd.Flags().StringVar(&name, "name", "", "its name")
	cmd.Flags().StringVar(&goal, "goal", "", "what it's for")
	dates.add(cmd, true)
	j.add(cmd)
	return cmd
}

func (a *App) sprintCreate(ctx context.Context, board, name string, ch jira.SprintChange, j *jsonFlags) error {
	c, b, err := a.sprintBoard(ctx, board)
	if err != nil {
		return err
	}
	if name == "" {
		all, err := c.Sprints(ctx, b.ID)
		if err != nil {
			return err
		}
		name = nextSprintName(all, b.Project)
	}
	ch.Name = &name
	sp, err := c.CreateSprint(ctx, b.ID, ch)
	if err != nil {
		return err
	}
	a.done("Created %s on %s", term.Line(sp.Name), term.Line(b.Name))
	if j.on() {
		return a.printJSON(ctx, j, sp)
	}
	a.printf("%d\n", sp.ID)
	return nil
}

var numbered = regexp.MustCompile(`^(.*?)([0-9]+)$`)

// nextSprintName follows the latest sprint whose name ends in a number.
func nextSprintName(sprints []jira.Sprint, project string) string {
	latest := -1
	name := project + " Sprint 1"
	for _, sp := range sprints {
		if m := numbered.FindStringSubmatch(sp.Name); m != nil && sp.ID > latest {
			n, _ := strconv.Atoi(m[2])
			latest, name = sp.ID, m[1]+strconv.Itoa(n+1)
		}
	}
	return name
}

func (a *App) sprintStartCmd() *cobra.Command {
	var board, goal string
	var yes bool
	var dates dateFlags
	cmd := &cobra.Command{
		Use:   "start [<sprint>]",
		Short: "Start a future sprint: the next one, unless you name another",
		Long: `Start a future sprint: the next one, unless you name another. It asks first, as a
sprint can't go back to future once it's started.

It runs from --start, or the sprint's own start, or now; until --end, or for
--length, or until the sprint's own end, or for 2 weeks.

` + sprintArg,
		Example: `  jira sprint start
  jira sprint start "ABC Sprint 8" --length 1w --goal "Ship the login"`,
		Args: args(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			start, end, length, err := dates.parse(a)
			if err != nil {
				return err
			}
			ch := jira.SprintChange{State: "active", Start: start, End: end}
			if cmd.Flags().Changed("goal") {
				ch.Goal = &goal
			}
			arg := "next"
			if len(args) > 0 {
				arg = args[0]
			}
			return explain(a.sprintStart(cmd.Context(), arg, board, ch, length, yes))
		},
	}
	boardFlag(cmd, &board)
	cmd.Flags().StringVar(&goal, "goal", "", "what it's for")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "don't ask first")
	dates.add(cmd, true)
	return cmd
}

func (a *App) sprintStart(ctx context.Context, arg, board string, ch jira.SprintChange, length time.Duration, yes bool) error {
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
	if sp.State != "future" {
		return errorf("%s is %s; only a future sprint can start", sp.Name, sp.State)
	}
	start := sp.Start
	if ch.Start != nil || start == nil {
		if ch.Start == nil {
			now := a.Now()
			ch.Start = &now
		}
		start = ch.Start
	}
	switch {
	case ch.End != nil:
	case length > 0:
		e := start.Add(length)
		ch.End = &e
	case sp.End != nil && sp.End.After(*start):
	default:
		e := start.Add(sprintLength)
		ch.End = &e
	}
	end := ch.End
	if end == nil {
		end = sp.End
	}
	if err := checkDates(start, end); err != nil {
		return err
	}
	when := a.date(start) + " to " + a.date(end)
	if err := a.confirm(yes, "Starting a sprint", fmt.Sprintf("Start %s, %s?", term.Line(sp.Name), when)); err != nil {
		return err
	}
	if _, err := c.UpdateSprint(ctx, sp.ID, ch); err != nil {
		return err
	}
	a.done("Started %s: %s", term.Line(sp.Name), when)
	return nil
}

func (a *App) sprintCloseCmd() *cobra.Command {
	var board, unfinished string
	var yes bool
	cmd := &cobra.Command{
		Use:   "close [<sprint>]",
		Short: "Close the active sprint, or another you name",
		Long: `Close an active sprint: the board's active one, unless you name another. It asks
first, as a closed sprint can't be opened again.

Its unfinished issues, the ones whose status isn't done, can go to another sprint
with --unfinished, as Jira's Complete sprint does. Otherwise they're in the
backlog. In a terminal, it asks where they go.

` + sprintArg,
		Example: `  jira sprint close
  jira sprint close --unfinished next --yes`,
		Args: args(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			arg := "active"
			if len(args) > 0 {
				arg = args[0]
			}
			return explain(a.sprintClose(cmd.Context(), arg, board, unfinished, yes))
		},
	}
	boardFlag(cmd, &board)
	cmd.Flags().StringVar(&unfinished, "unfinished", "", "the `sprint` unfinished issues go to, or backlog")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "don't ask first")
	return cmd
}

func (a *App) sprintClose(ctx context.Context, arg, board, unfinished string, yes bool) error {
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
	if sp.State != "active" {
		return errorf("%s is %s; only an active sprint can close", sp.Name, sp.State)
	}
	open, _, err := c.Search(ctx, fmt.Sprintf("sprint = %d AND statusCategory != Done ORDER BY Rank ASC", sp.ID), 1000)
	if err != nil {
		return err
	}
	keys := make([]string, len(open))
	for i, issue := range open {
		keys[i] = issue.Key
	}
	to, err := a.unfinishedTo(ctx, s, c, project, sp, unfinished, len(keys))
	if err != nil {
		return err
	}
	name, its, are := term.Line(sp.Name), "its unfinished issue", "is"
	if len(keys) > 1 {
		its, are = fmt.Sprintf("its %d unfinished issues", len(keys)), "are"
	}
	question := "Close " + name + "?"
	if len(keys) > 0 {
		where := "the backlog"
		if to != nil {
			where = term.Line(to.Name)
		}
		question = fmt.Sprintf("Close %s, and move %s to %s?", name, its, where)
	}
	if err := a.confirm(yes, "Closing a sprint", question); err != nil {
		return err
	}
	if _, err := c.UpdateSprint(ctx, sp.ID, jira.SprintChange{State: "closed"}); err != nil {
		return err
	}
	switch {
	case len(keys) == 0:
		a.done("Closed %s", name)
	case to == nil:
		a.done("Closed %s; %s %s in the backlog", name, its, are)
	default:
		// Moved after closing, as Jira's Complete sprint does, so the closed sprint
		// still counts them as not done.
		if err := c.MoveToSprint(ctx, to.ID, keys); err != nil {
			return errorf("%s is closed, but its unfinished issues weren't moved: %v\nMove them with: jira sprint add %d %s",
				name, explain(err), to.ID, strings.Join(keys, " "))
		}
		a.done("Closed %s; moved %s to %s", name, its, term.Line(to.Name))
	}
	return nil
}

// unfinishedTo is the sprint a closing sprint's unfinished issues go to, or nil for
// the backlog.
func (a *App) unfinishedTo(ctx context.Context, s *session, c *jira.Client, project string, sp jira.Sprint, flag string, n int) (*jira.Sprint, error) {
	board := strconv.Itoa(sp.Board)
	if flag == "" {
		if n == 0 || a.Prompt == nil {
			return nil, nil
		}
		future, err := c.Sprints(ctx, sp.Board, "future")
		if err != nil {
			return nil, err
		}
		names := make([]string, 0, len(future)+1)
		for _, f := range future {
			names = append(names, f.Name)
		}
		i, err := a.Prompt.Choose(fmt.Sprintf("%s has %s. Move them to", term.Line(sp.Name), plural(n, "unfinished issue")), append(names, "the backlog"))
		if err != nil || i == len(future) {
			return nil, err
		}
		return &future[i], nil
	}
	if strings.EqualFold(flag, "backlog") {
		return nil, nil
	}
	to, err := a.findSprint(ctx, s, c, project, board, flag)
	switch {
	case err != nil:
		return nil, err
	case to.ID == sp.ID:
		return nil, usagef("--unfinished has to be somewhere other than the sprint that's closing")
	case to.State == "closed":
		return nil, errorf("%s is closed, so nothing can be added to it", to.Name)
	}
	return &to, nil
}

func (a *App) sprintEditCmd() *cobra.Command {
	var board, name, goal string
	var dates dateFlags
	cmd := &cobra.Command{
		Use:   "edit [<sprint>] [flags]",
		Short: "Change a sprint's name, goal or dates: the active one, unless you name another",
		Long: `Change a sprint's name, goal or dates: the board's active sprint, unless you name
another. A closed sprint's name and goal can change, but not its dates.

` + sprintArg,
		Example: `  jira sprint edit --goal "Ship the login"
  jira sprint edit next --start 2027-01-04 --end 2027-01-15
  jira sprint edit 42 --goal ""`,
		Args: args(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			start, end, _, err := dates.parse(a)
			if err != nil {
				return err
			}
			ch := jira.SprintChange{Start: start, End: end}
			if cmd.Flags().Changed("name") {
				if strings.TrimSpace(name) == "" {
					return usagef("a sprint needs a name")
				}
				ch.Name = &name
			}
			if cmd.Flags().Changed("goal") {
				ch.Goal = &goal
			}
			if ch == (jira.SprintChange{}) {
				return usagef("nothing to change; give --name, --goal, --start or --end")
			}
			arg := "active"
			if len(args) > 0 {
				arg = args[0]
			}
			return explain(a.sprintEdit(cmd.Context(), arg, board, ch))
		},
	}
	boardFlag(cmd, &board)
	cmd.Flags().StringVar(&name, "name", "", "new name")
	cmd.Flags().StringVar(&goal, "goal", "", `new goal; "" for none`)
	dates.add(cmd, false)
	return cmd
}

func (a *App) sprintEdit(ctx context.Context, arg, board string, ch jira.SprintChange) error {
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
	if sp.State == "closed" && (ch.Start != nil || ch.End != nil) {
		return usagef("a closed sprint's dates can't change")
	}
	start, end := ch.Start, ch.End
	if start == nil {
		start = sp.Start
	}
	if end == nil {
		end = sp.End
	}
	if err := checkDates(start, end); err != nil {
		return err
	}
	changed, err := c.UpdateSprint(ctx, sp.ID, ch)
	if err != nil {
		return err
	}
	a.done("Changed %s", term.Line(changed.Name))
	return nil
}
