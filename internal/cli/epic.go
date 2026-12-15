package cli

import (
	"context"
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/jira"
	"github.com/adegoodyer/jira/internal/term"
)

func (a *App) epicCmd() *cobra.Command {
	return group("epic", "See epics, and move issues into and out of them",
		a.epicListCmd(), a.epicViewCmd(), a.epicAddCmd(), a.epicRemoveCmd())
}

// epics are found by their place in the hierarchy, as each project names them its own way.
const epicJQL = "hierarchyLevel = 1"

func (a *App) epicListCmd() *cobra.Command {
	var all bool
	var limit int
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the epics that aren't finished, in the board's order",
		Long: `List the epics in the current project that aren't finished, in the board's order.
Without a current project, it's every epic on the site.

When the output isn't a terminal, it's tab-separated as jira issue list prints it.`,
		Example: `  jira epic list
  jira epic list --all --jq ".[].key"`,
		Args: args(0, 0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if limit < 1 {
				return usagef("--limit has to be 1 or more")
			}
			if err := j.check(); err != nil {
				return err
			}
			return explain(a.epicList(cmd.Context(), all, limit, &j))
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "include finished epics")
	cmd.Flags().IntVarP(&limit, "limit", "L", 50, "most epics to list")
	j.add(cmd)
	return cmd
}

func (a *App) epicList(ctx context.Context, all bool, limit int, j *jsonFlags) error {
	s, err := a.session(ctx)
	if err != nil {
		return err
	}
	project := s.project(ctx)
	c, err := s.forProject(ctx, project)
	if err != nil {
		return err
	}
	jql := epicJQL
	if project != "" {
		jql = fmt.Sprintf("project = %s AND %s", quote(project), jql)
	}
	if !all {
		jql += " AND statusCategory != Done"
	}
	epics, more, err := c.Search(ctx, jql+" ORDER BY Rank ASC", limit)
	if err != nil {
		return err
	}
	if j.on() {
		return a.printJSON(ctx, j, epics)
	}
	if !a.OutTTY {
		a.issueLines(epics)
		return nil
	}
	if len(epics) == 0 {
		a.notef("There are no epics that aren't finished; see the rest with --all")
	} else {
		a.issueTable(epics, true)
	}
	if more {
		a.notef("\nThese are the first %d; see more with --limit", len(epics))
	}
	if project == "" {
		a.notef("\nThis covers every project on %s; pick one with --project, or: jira config set project <key>", c.Host)
	}
	return nil
}

func (a *App) epicViewCmd() *cobra.Command {
	var web bool
	var limit int
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "view [<epic>]",
		Short: "Show an epic and its issues",
		Long: `Show an epic and its issues, in the board's order.

<epic> is a key such as ABC-123, a number in the current project, or the epic's
address. Without one, it's the epic of the issue named in the current git branch.

When the output isn't a terminal, it's the issues as jira issue list prints them.`,
		Example: `  jira epic view ABC-40
  jira epic view
  jira epic view ABC-40 --jq ".children[].key"`,
		Args: args(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if limit < 1 {
				return usagef("--limit has to be 1 or more")
			}
			if err := j.check(); err != nil {
				return err
			}
			arg := ""
			if len(args) > 0 {
				arg = args[0]
			}
			return explain(a.epicView(cmd.Context(), arg, web, limit, &j))
		},
	}
	cmd.Flags().BoolVarP(&web, "web", "w", false, "open it in the browser")
	cmd.Flags().IntVarP(&limit, "limit", "L", 200, "most issues to show")
	j.add(cmd)
	return cmd
}

func (a *App) epicView(ctx context.Context, arg string, web bool, limit int, j *jsonFlags) error {
	s, err := a.session(ctx)
	if err != nil {
		return err
	}
	c, epic, err := a.findEpic(ctx, s, arg)
	if err != nil {
		return err
	}
	if web {
		return a.OpenURL(epic.URL)
	}
	children, more, err := c.Children(ctx, epic.Key, limit)
	if err != nil {
		return err
	}
	if j.on() {
		return a.printJSON(ctx, j, struct {
			jira.Issue
			Children []jira.Issue `json:"children"`
		}{epic, children})
	}
	if !a.OutTTY {
		a.issueLines(children)
		return nil
	}
	st := a.style()
	a.printf("%s  %s\n", st.Bold(epic.Key), st.Bold(term.Line(epic.Summary)))
	a.printf("%s\n%s\n\n", statusStyle(st, epic.StatusCategory)(term.Line(epic.Status)), st.Dim(epic.URL))
	if len(children) == 0 {
		a.notef("There are no issues in this epic")
		return nil
	}
	a.issueTable(children, true)
	a.printf("\n%s\n", st.Dim(progress(children)))
	if more {
		a.notef("\nThese are the first %d; see more with --limit", len(children))
	}
	return nil
}

// progress counts issues by how far along they are.
func progress(issues []jira.Issue) string {
	n := map[string]int{}
	for _, i := range issues {
		n[i.StatusCategory]++
	}
	return fmt.Sprintf("%d to do, %d in progress, %d done", n["todo"], n["in-progress"], n["done"])
}

// findEpic works out which epic is meant. Without arg, it's the epic of the issue
// the git branch names, or of its parent for a sub-task.
func (a *App) findEpic(ctx context.Context, s *session, arg string) (*jira.Client, jira.Issue, error) {
	c, key, err := s.issue(ctx, arg)
	if err != nil {
		return nil, jira.Issue{}, err
	}
	i, err := c.Brief(ctx, key)
	if err != nil {
		return nil, i, missing(err, c, key)
	}
	for arg == "" && i.Level < 1 {
		if i.Parent == nil {
			return nil, i, errorf("%s isn't in an epic", key)
		}
		if i, err = c.Brief(ctx, i.Parent.Key); err != nil {
			return nil, i, err
		}
	}
	if i.Level < 1 {
		return nil, i, errorf("%s is a %s, not an epic", key, i.Type)
	}
	return c, i, nil
}

func (a *App) epicAddCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "add <epic> [<issue>...]",
		Short: "Put issues in an epic",
		Long: `Put issues in an epic, taking them out of any other. A sub-task stays with the
issue it's part of.

<issue> is a key such as ABC-123, a number in the current project, or the issue's
address. Without one, it's the issue named in the current git branch.`,
		Example: `  jira epic add ABC-40 ABC-123 ABC-124
  jira epic add ABC-40`,
		Args: args(1, 1<<20),
		RunE: func(cmd *cobra.Command, args []string) error {
			return explain(a.epicAdd(cmd.Context(), args[0], args[1:]))
		},
	}
}

func (a *App) epicAdd(ctx context.Context, arg string, args []string) error {
	s, err := a.session(ctx)
	if err != nil {
		return err
	}
	c, epic, err := a.findEpic(ctx, s, arg)
	if err != nil {
		return err
	}
	_, issues, err := a.briefs(ctx, s, args, c.Host)
	if err != nil {
		return err
	}
	var keys []string
	for _, i := range issues {
		switch {
		case i.Level >= 1:
			return usagef("%s is an epic itself", i.Key)
		case i.Parent != nil && i.Parent.Key == epic.Key:
			a.notef("%s is already in %s", i.Key, epic.Key)
		default:
			keys = append(keys, i.Key)
		}
	}
	return a.setParents(ctx, c, keys, epic.Key, "Added %s to "+epic.Key)
}

func (a *App) epicRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "remove [<issue>...]",
		Short: "Take issues out of their epic",
		Long: `Take issues out of their epic. A sub-task stays with the issue it's part of.

<issue> is a key such as ABC-123, a number in the current project, or the issue's
address. Without one, it's the issue named in the current git branch.`,
		Example: `  jira epic remove ABC-123 ABC-124`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return explain(a.epicRemove(cmd.Context(), args))
		},
	}
}

func (a *App) epicRemove(ctx context.Context, args []string) error {
	s, err := a.session(ctx)
	if err != nil {
		return err
	}
	c, issues, err := a.briefs(ctx, s, args, "")
	if err != nil {
		return err
	}
	var keys, from []string
	for _, i := range issues {
		if i.Parent == nil {
			a.notef("%s isn't in an epic", i.Key)
			continue
		}
		keys = append(keys, i.Key)
		if !slices.Contains(from, i.Parent.Key) {
			from = append(from, i.Parent.Key)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	where := "their epics"
	if len(from) == 1 {
		where = from[0]
	}
	return a.setParents(ctx, c, keys, "", "Took %s out of "+where)
}

// briefs reads the issues an epic command is about, which have to be on host when
// it's given. A sub-task is refused, as it can't leave its parent.
func (a *App) briefs(ctx context.Context, s *session, args []string, host string) (*jira.Client, []jira.Issue, error) {
	c, keys, err := s.issues(ctx, args)
	if err != nil {
		return nil, nil, err
	}
	if host != "" && c.Host != host {
		return nil, nil, usagef("%s is on %s, and the epic on %s", keys[0], c.Host, host)
	}
	var out []jira.Issue
	for _, key := range keys {
		i, err := c.Brief(ctx, key)
		if err != nil {
			return nil, nil, missing(err, c, key)
		}
		if i.Level < 0 && i.Parent != nil {
			return nil, nil, usagef("%s is a sub-task, so it stays with %s", key, i.Parent.Key)
		}
		out = append(out, i)
	}
	return c, out, nil
}

// setParents changes each issue's parent, saying which were changed if one fails.
func (a *App) setParents(ctx context.Context, c *jira.Client, keys []string, parent, done string) error {
	for n, key := range keys {
		if err := c.SetParent(ctx, key, parent); err != nil {
			if n > 0 {
				return fmt.Errorf("%s: %w\n%s changed before that", key, explain(err), keyList(keys[:n]))
			}
			return err
		}
	}
	if len(keys) > 0 {
		a.done(done, keyList(keys))
	}
	return nil
}
