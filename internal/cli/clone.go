package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/jira"
	"github.com/adegoodyer/jira/internal/term"
)

func (a *App) issueCloneCmd() *cobra.Command {
	var summary string
	var subtasks, web bool
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "clone [<issue>]",
		Short: "Copy an issue, linked to the original",
		Long: `Copy an issue in its own project, and link the copy to it as Jira's Clone does.
It copies every field a new issue of its type can have, but not its sprint,
reporter, comments, attachments or links, nor time already spent. The copy's
summary starts with CLONE - unless --summary gives another. Without an issue, it's
the one named in the current git branch.`,
		Example: `  jira issue clone ABC-123
  jira issue clone ABC-123 --summary "Login times out on mobile" --subtasks`,
		Args: args(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := j.check(); err != nil {
				return err
			}
			arg := ""
			if len(args) > 0 {
				arg = args[0]
			}
			return explain(a.issueClone(cmd.Context(), arg, summary, subtasks, web, &j))
		},
	}
	cmd.Flags().StringVar(&summary, "summary", "", "the copy's summary")
	cmd.Flags().BoolVar(&subtasks, "subtasks", false, "copy its sub-tasks too")
	cmd.Flags().BoolVarP(&web, "web", "w", false, "open the copy in the browser")
	j.add(cmd)
	return cmd
}

func (a *App) issueClone(ctx context.Context, arg, summary string, subtasks, web bool, j *jsonFlags) error {
	_, c, key, err := a.open(ctx, arg)
	if err != nil {
		return err
	}
	o, err := c.ReadOriginal(ctx, key)
	if err != nil {
		return missing(err, c, key)
	}
	if summary == "" {
		summary = "CLONE - " + o.Summary
	}
	copied, err := a.cloneOne(ctx, c, o, summary, "")
	if err != nil {
		return err
	}
	switch n := len(o.Subtasks); {
	case subtasks:
		for _, sub := range o.Subtasks {
			so, err := c.ReadOriginal(ctx, sub)
			if err != nil {
				return err
			}
			if _, err := a.cloneOne(ctx, c, so, so.Summary, copied); err != nil {
				return err
			}
		}
	case n == 1:
		a.notef("%s has a sub-task; --subtasks clones it too", key)
	case n > 1:
		a.notef("%s has %d sub-tasks; --subtasks clones them too", key, n)
	}
	url := c.BrowseURL(copied)
	if j.on() {
		err = a.printJSON(ctx, j, map[string]string{"key": copied, "url": url, "site": c.Host})
	} else {
		a.printf("%s\n", url)
	}
	if err == nil && web {
		err = a.OpenURL(url)
	}
	return err
}

// cloneOne copies an issue and links the copy to it. A link that fails is reported,
// as the copy is made by then.
func (a *App) cloneOne(ctx context.Context, c *jira.Client, o *jira.Original, summary, parent string) (string, error) {
	copied, skipped, err := c.Clone(ctx, o, summary, parent)
	if err != nil {
		return "", err
	}
	a.done("Created %s, a clone of %s", copied, o.Key)
	if len(skipped) > 0 {
		a.notef("Not copied, as they can't be set this way: %s", strings.Join(skipped, ", "))
	}
	types, err := c.LinkTypes(ctx)
	if err == nil {
		for _, t := range types {
			if t.Outward == "clones" || t.Name == "Cloners" {
				err = c.Link(ctx, t, copied, o.Key)
				break
			}
		}
	}
	if err != nil {
		a.notef("Couldn't link %s to %s: %v", copied, o.Key, explain(err))
	}
	return copied, nil
}

func (a *App) issueDeleteCmd() *cobra.Command {
	var yes, subtasks bool
	cmd := &cobra.Command{
		Use:   "delete <issue>...",
		Short: "Delete issues",
		Long: `Delete issues. It asks first, as they can't be brought back. One with sub-tasks
is only deleted with --with-subtasks, which deletes them too; an epic's issues
stay, in no epic.`,
		Example: `  jira issue delete ABC-123
  jira issue delete ABC-123 ABC-124 --yes`,
		Args: args(1, 1<<20),
		RunE: func(cmd *cobra.Command, args []string) error {
			return explain(a.issueDelete(cmd.Context(), args, subtasks, yes))
		},
	}
	cmd.Flags().BoolVar(&subtasks, "with-subtasks", false, "delete their sub-tasks too")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "don't ask first")
	return cmd
}

func (a *App) issueDelete(ctx context.Context, args []string, withSubtasks, yes bool) error {
	s, err := a.session(ctx)
	if err != nil {
		return err
	}
	c, keys, err := s.issues(ctx, args)
	if err != nil {
		return err
	}
	var issues []jira.Issue
	subtasks := 0
	for _, key := range keys {
		i, err := c.Brief(ctx, key)
		if err != nil {
			return missing(err, c, key)
		}
		switch {
		case i.Subtasks == 1 && !withSubtasks:
			return usagef("%s has a sub-task; --with-subtasks deletes it too", key)
		case i.Subtasks > 1 && !withSubtasks:
			return usagef("%s has %d sub-tasks; --with-subtasks deletes them too", key, i.Subtasks)
		case i.Level >= 1:
			children, _, err := c.Children(ctx, key, 1000)
			if err != nil {
				return err
			}
			if len(children) > 0 {
				a.notef("%s is an epic; its %s will stay, in no epic", key, plural(len(children), "issue"))
			}
		}
		subtasks += i.Subtasks
		issues = append(issues, i)
	}
	question := "Delete " + keyList(keys)
	if len(issues) == 1 {
		question = fmt.Sprintf("Delete %s, %s", keys[0], term.Line(issues[0].Summary))
	}
	switch {
	case subtasks == 1:
		question += ", and its sub-task"
	case subtasks > 1 && len(issues) == 1:
		question += fmt.Sprintf(", and its %d sub-tasks", subtasks)
	case subtasks > 1:
		question += fmt.Sprintf(", and their %d sub-tasks", subtasks)
	}
	if err := a.confirm(yes, "Deleting an issue", question+"?"); err != nil {
		return err
	}
	for n, i := range issues {
		if err := c.Delete(ctx, i.Key, i.Subtasks > 0); err != nil {
			if n > 0 {
				return fmt.Errorf("%s: %w\n%s deleted before that", i.Key, err, keyList(keys[:n]))
			}
			return err
		}
	}
	a.done("Deleted %s", keyList(keys))
	return nil
}
