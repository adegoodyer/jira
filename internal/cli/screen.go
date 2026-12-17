package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/jira"
	"github.com/adegoodyer/jira/internal/term"
)

func (a *App) screenCmd() *cobra.Command {
	field := group("field", "Add, remove and move a screen's fields", a.screenFieldAddCmd(), a.screenFieldRemoveCmd(), a.screenFieldMoveCmd())
	tab := group("tab", "Add, rename, move and delete a screen's tabs", a.screenTabAddCmd(), a.screenTabRenameCmd(), a.screenTabMoveCmd(), a.screenTabDeleteCmd())
	return group("screen", "See and arrange screens: the fields an issue shows, on tabs", a.screenListCmd(), a.screenViewCmd(), field, tab)
}

func findScreen(ctx context.Context, c *jira.Client, arg string) (jira.Screen, error) {
	screens, err := c.Screens(ctx, "")
	if err != nil {
		return jira.Screen{}, err
	}
	for _, s := range screens {
		if strings.EqualFold(s.Name, arg) || s.ID == arg {
			return s, nil
		}
	}
	return jira.Screen{}, errorf("there's no screen %q on %s\nSee them with: jira screen list", arg, c.Host)
}

// onScreen starts a command about a screen: the client, the screen and its tabs.
func (a *App) onScreen(ctx context.Context, arg string) (*jira.Client, jira.Screen, error) {
	_, c, err := a.site(ctx)
	if err != nil {
		return nil, jira.Screen{}, err
	}
	s, err := findScreen(ctx, c, arg)
	if err == nil {
		s.Tabs, err = c.ScreenTabs(ctx, s.ID)
	}
	return c, s, err
}

func findTab(s jira.Screen, arg string) (jira.ScreenTab, int, error) {
	for i, t := range s.Tabs {
		if strings.EqualFold(t.Name, arg) || t.ID == arg {
			return t, i, nil
		}
	}
	return jira.ScreenTab{}, 0, errorf("%s has no tab %q", s.Name, arg)
}

// pickTab is --tab, or the screen's only tab.
func pickTab(s jira.Screen, flag string) (jira.ScreenTab, error) {
	if flag != "" {
		t, _, err := findTab(s, flag)
		return t, err
	}
	if len(s.Tabs) == 1 {
		return s.Tabs[0], nil
	}
	names := make([]string, len(s.Tabs))
	for i, t := range s.Tabs {
		names[i] = t.Name
	}
	return jira.ScreenTab{}, usagef("%s has %d tabs; pick one with --tab: %s", s.Name, len(s.Tabs), strings.Join(names, ", "))
}

func (a *App) screenListCmd() *cobra.Command {
	var search string
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the site's screens",
		Long: `List the site's screens, and team-managed projects' own. Needs the
manage:jira-project scope.

When the output isn't a terminal, it's tab-separated with no heading: ID, name,
project (for a team-managed project's own).`,
		Example: `  jira screen list --search bug`,
		Args:    args(0, 0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := j.check(); err != nil {
				return err
			}
			_, c, err := a.site(cmd.Context())
			if err != nil {
				return explain(err)
			}
			screens, err := c.Screens(cmd.Context(), search)
			if err != nil {
				return explain(err)
			}
			if j.on() {
				return a.printJSON(cmd.Context(), &j, screens)
			}
			if !a.OutTTY {
				for _, s := range screens {
					a.printf("%s\t%s\t%s\n", s.ID, term.Line(s.Name), s.Project)
				}
				return nil
			}
			st := a.style()
			var rows [][]term.Cell
			for _, s := range screens {
				rows = append(rows, []term.Cell{{Text: s.Name, Style: st.Bold}, {Text: s.Project}, {Text: s.ID, Style: st.Dim}})
			}
			term.Table(a.Out, st, a.Width, []string{"NAME", "PROJECT", "ID"}, rows)
			return nil
		},
	}
	cmd.Flags().StringVar(&search, "search", "", "only those with these `words` in their name")
	j.add(cmd)
	return cmd
}

func (a *App) screenViewCmd() *cobra.Command {
	var j jsonFlags
	cmd := &cobra.Command{
		Use:     "view <screen>",
		Short:   "Show a screen's tabs and fields, and the screen schemes that use it",
		Example: `  jira screen view "ABC: Scrum Bug Screen"`,
		Args:    args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := j.check(); err != nil {
				return err
			}
			ctx := cmd.Context()
			c, s, err := a.onScreen(ctx, args[0])
			if err == nil {
				s.UsedIn, err = c.ScreenUses(ctx, s.ID)
			}
			if err != nil {
				return explain(err)
			}
			if j.on() {
				return a.printJSON(ctx, &j, s)
			}
			a.printScreen(s)
			return nil
		},
	}
	j.add(cmd)
	return cmd
}

func (a *App) printScreen(s jira.Screen) {
	st := a.style()
	a.printf("%s\n%s\n\n", st.Bold(term.Line(s.Name)), st.Dim(s.ID))
	var uses []string
	var kinds []string
	for i, u := range s.UsedIn {
		kinds = append(kinds, u.For)
		if i == len(s.UsedIn)-1 || s.UsedIn[i+1].Scheme != u.Scheme {
			uses = append(uses, term.Line(u.Scheme)+", for "+andList(kinds))
			kinds = nil
		}
	}
	used := strings.Join(uses, "; ")
	if used == "" {
		used = "nothing"
	}
	rows := [][]term.Cell{{{Text: "Used in", Style: st.Dim}, {Text: used}}}
	if s.Project != "" {
		rows = append(rows, []term.Cell{{Text: "Project", Style: st.Dim}, {Text: s.Project + ", team-managed"}})
	}
	term.Rows(a.Out, st, a.Width, "", rows)
	for _, t := range s.Tabs {
		a.printf("\n%s\n", st.Bold(term.Line(t.Name)))
		var rows [][]term.Cell
		for _, f := range t.Fields {
			rows = append(rows, []term.Cell{{Text: f.Name}, {Text: f.ID, Style: st.Dim}})
		}
		term.Rows(a.Out, st, a.Width, "  ", rows)
	}
}

// andList joins words as "a, b and c".
func andList(words []string) string {
	if n := len(words); n > 1 {
		return strings.Join(words[:n-1], ", ") + " and " + words[n-1]
	}
	return strings.Join(words, "")
}

func (a *App) screenFieldAddCmd() *cobra.Command {
	var tab string
	cmd := &cobra.Command{
		Use:   "add <screen> <field>...",
		Short: "Put fields on a screen, at the end of a tab",
		Long: `Put fields on a screen, at the end of a tab: --tab, or the screen's only one. A
field is its name or ID, as in jira field view.`,
		Example: `  jira screen field add "ABC: Scrum Bug Screen" Risk "Story Points"`,
		Args:    args(2, 1<<20),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, s, err := a.onScreen(ctx, args[0])
			if err != nil {
				return explain(err)
			}
			t, err := pickTab(s, tab)
			if err != nil {
				return err
			}
			var added []string
			for _, arg := range args[1:] {
				f, err := findField(ctx, c, arg, true)
				if err != nil {
					return explain(err)
				}
				if on, ok := jira.TabOf(s.Tabs, f.ID); ok {
					a.notef("%s is already on %s, in %s", f.Name, s.Name, on.Name)
					continue
				}
				if err := c.AddScreenField(ctx, s.ID, t.ID, f.ID); err != nil {
					return explain(err)
				}
				added = append(added, f.Name)
			}
			if len(added) > 0 {
				a.done("Added %s to %s", listOf(added, "field"), s.Name)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&tab, "tab", "", "the `tab`, by name or ID, when the screen has several")
	return cmd
}

// fieldOn finds a field that's on a screen, and its tab.
func fieldOn(ctx context.Context, c *jira.Client, s jira.Screen, arg string) (jira.FieldInfo, jira.ScreenTab, error) {
	f, err := findField(ctx, c, arg, true)
	if err != nil {
		return f, jira.ScreenTab{}, err
	}
	t, ok := jira.TabOf(s.Tabs, f.ID)
	if !ok {
		return f, t, errorf("%s isn't on %s", f.Name, s.Name)
	}
	return f, t, nil
}

func (a *App) screenFieldRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "remove <screen> <field>...",
		Short:   "Take fields off a screen",
		Long:    `Take fields off a screen. Issues keep their values; the screen stops showing them.`,
		Example: `  jira screen field remove "ABC: Scrum Bug Screen" Environment`,
		Args:    args(2, 1<<20),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, s, err := a.onScreen(ctx, args[0])
			if err != nil {
				return explain(err)
			}
			var removed []string
			for _, arg := range args[1:] {
				f, t, err := fieldOn(ctx, c, s, arg)
				if err == nil {
					err = c.RemoveScreenField(ctx, s.ID, t.ID, f.ID)
				}
				if err != nil {
					return explain(err)
				}
				removed = append(removed, f.Name)
			}
			a.done("Removed %s from %s", listOf(removed, "field"), s.Name)
			return nil
		},
	}
}

func (a *App) screenFieldMoveCmd() *cobra.Command {
	var after string
	var first, last bool
	cmd := &cobra.Command{
		Use:   "move <screen> <field> {--first | --last | --after <field>}",
		Short: "Move a field within its tab",
		Example: `  jira screen field move "ABC: Scrum Bug Screen" Priority --first
  jira screen field move "ABC: Scrum Bug Screen" Risk --after Priority`,
		Args: args(2, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			n := 0
			for _, b := range []bool{first, last, after != ""} {
				if b {
					n++
				}
			}
			if n != 1 {
				return usagef("say where: --first, --last or --after <field>")
			}
			ctx := cmd.Context()
			c, s, err := a.onScreen(ctx, args[0])
			if err != nil {
				return explain(err)
			}
			f, t, err := fieldOn(ctx, c, s, args[1])
			if err != nil {
				return explain(err)
			}
			position, afterID := "Last", ""
			switch {
			case first:
				position = "First"
			case after != "":
				other, err := findField(ctx, c, after, true)
				if err != nil {
					return explain(err)
				}
				if on, ok := jira.TabOf(s.Tabs, other.ID); !ok || on.ID != t.ID {
					return errorf("%s isn't on %s, where %s is", other.Name, t.Name, f.Name)
				}
				afterID = other.ID
			}
			if err := c.MoveScreenField(ctx, s.ID, t.ID, f.ID, position, afterID); err != nil {
				return explain(err)
			}
			a.done("Moved %s on %s", f.Name, s.Name)
			return nil
		},
	}
	cmd.Flags().BoolVar(&first, "first", false, "to the top of its tab")
	cmd.Flags().BoolVar(&last, "last", false, "to the bottom of its tab")
	cmd.Flags().StringVar(&after, "after", "", "after this `field`, on the same tab")
	return cmd
}

func (a *App) screenTabAddCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "add <screen> <name>",
		Short:   "Add a tab to a screen, at the end, and print its ID",
		Example: `  jira screen tab add "ABC: Scrum Bug Screen" Estimates`,
		Args:    args(2, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(args[1]) == "" {
				return usagef("a tab needs a name")
			}
			c, s, err := a.onScreen(cmd.Context(), args[0])
			id := ""
			if err == nil {
				id, err = c.AddScreenTab(cmd.Context(), s.ID, args[1])
			}
			if err != nil {
				return explain(err)
			}
			a.done("Added tab %s to %s", term.Line(args[1]), s.Name)
			a.printf("%s\n", id)
			return nil
		},
	}
}

func (a *App) screenTabRenameCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "rename <screen> <tab> <new name>",
		Short:   "Rename one of a screen's tabs",
		Example: `  jira screen tab rename "ABC: Scrum Bug Screen" "Field Tab" Details`,
		Args:    args(3, 3),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(args[2]) == "" {
				return usagef("a tab needs a name")
			}
			c, s, err := a.onScreen(cmd.Context(), args[0])
			if err != nil {
				return explain(err)
			}
			t, _, err := findTab(s, args[1])
			if err != nil {
				return err
			}
			if err := c.RenameScreenTab(cmd.Context(), s.ID, t.ID, args[2]); err != nil {
				return explain(err)
			}
			a.done("Renamed %s to %s on %s", t.Name, term.Line(args[2]), s.Name)
			return nil
		},
	}
}

func (a *App) screenTabMoveCmd() *cobra.Command {
	var to int
	cmd := &cobra.Command{
		Use:     "move <screen> <tab> --to <position>",
		Short:   "Change the order of a screen's tabs",
		Example: `  jira screen tab move "ABC: Scrum Bug Screen" Estimates --to 1`,
		Args:    args(2, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, s, err := a.onScreen(cmd.Context(), args[0])
			if err != nil {
				return explain(err)
			}
			t, _, err := findTab(s, args[1])
			if err != nil {
				return err
			}
			if to < 1 || to > len(s.Tabs) {
				return usagef("--to is 1 to %d, where 1 is the first tab", len(s.Tabs))
			}
			if err := c.MoveScreenTab(cmd.Context(), s.ID, t.ID, to-1); err != nil {
				return explain(err)
			}
			a.done("Moved %s to position %d on %s", t.Name, to, s.Name)
			return nil
		},
	}
	cmd.Flags().IntVar(&to, "to", 0, "its new `position`, where 1 is the first tab")
	return cmd
}

func (a *App) screenTabDeleteCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:     "delete <screen> <tab>",
		Short:   "Delete one of a screen's tabs, taking its fields off the screen",
		Long:    `Delete one of a screen's tabs, and take the fields on it off the screen. It asks first.`,
		Example: `  jira screen tab delete "ABC: Scrum Bug Screen" Extra`,
		Args:    args(2, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, s, err := a.onScreen(cmd.Context(), args[0])
			if err != nil {
				return explain(err)
			}
			t, _, err := findTab(s, args[1])
			if err != nil {
				return err
			}
			question := fmt.Sprintf("Delete tab %s from %s?", t.Name, s.Name)
			if n := len(t.Fields); n > 0 {
				question = fmt.Sprintf("Delete tab %s from %s, and take its %s off the screen?", t.Name, s.Name, plural(n, "field"))
			}
			if err := a.confirm(yes, "Deleting a tab", question); err != nil {
				return err
			}
			if err := c.RemoveScreenTab(cmd.Context(), s.ID, t.ID); err != nil {
				return explain(err)
			}
			a.done("Deleted tab %s from %s", t.Name, s.Name)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "don't ask first")
	return cmd
}
