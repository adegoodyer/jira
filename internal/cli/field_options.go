package cli

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/jira"
	"github.com/adegoodyer/jira/internal/term"
)

const contextHelp = `A field can have several contexts, each with its own options: --context picks one
by name or ID, -p picks the one for a project, and a field with one needs neither.`

func (a *App) fieldOptionCmd() *cobra.Command {
	return group("option", "Manage a select field's options", a.optionListCmd(), a.optionAddCmd(), a.optionRenameCmd(),
		a.optionSwitchCmd(false), a.optionSwitchCmd(true), a.optionMoveCmd(), a.optionDeleteCmd())
}

func (a *App) fieldContextCmd() *cobra.Command {
	return group("context", "Manage which projects and issue types a field is for", a.contextListCmd(), a.contextCreateCmd(),
		a.contextEditCmd(), a.contextDeleteCmd())
}

// customField finds a custom field to work on; change means it has to be one that
// can be changed, and options one that has options.
func (a *App) customField(ctx context.Context, arg string, change, options bool) (*jira.Client, jira.FieldInfo, error) {
	_, c, err := a.site(ctx)
	if err != nil {
		return nil, jira.FieldInfo{}, err
	}
	var f jira.FieldInfo
	if change {
		f, err = changeable(ctx, c, arg)
	} else if f, err = findField(ctx, c, arg, true); err == nil && !f.Custom {
		err = usagef("%s is one of Jira's own fields, which has no contexts", f.Name)
	}
	if err == nil && options && !jira.HasOptions(f.Type) {
		err = usagef("%s is a %s field, which has no options", f.Name, f.Type)
	}
	return c, f, err
}

// pickContext finds the context meant: by --context, by -p, or the only one.
func (a *App) pickContext(contexts []jira.Context, f jira.FieldInfo, flag string) (jira.Context, error) {
	if flag != "" {
		for _, cx := range contexts {
			if strings.EqualFold(cx.Name, flag) || cx.ID == flag {
				return cx, nil
			}
		}
		return jira.Context{}, errorf("%s has no context %q\nSee them with: jira field context list %q", f.Name, flag, f.Name)
	}
	if p := strings.ToUpper(a.projectFlag); p != "" {
		var global *jira.Context
		for i, cx := range contexts {
			for _, key := range cx.Projects {
				if key == p {
					return cx, nil
				}
			}
			if len(cx.Projects) == 0 {
				global = &contexts[i]
			}
		}
		if global != nil {
			return *global, nil
		}
		return jira.Context{}, errorf("%s has no context for %s", f.Name, p)
	}
	switch len(contexts) {
	case 0:
		return jira.Context{}, errorf("%s has no contexts", f.Name)
	case 1:
		return contexts[0], nil
	}
	names := make([]string, len(contexts))
	for i, cx := range contexts {
		names[i] = cx.Name
	}
	return jira.Context{}, usagef("%s has %d contexts; pick one with --context, or a project with -p: %s", f.Name, len(contexts), strings.Join(names, ", "))
}

// optionContext works out the field and context an option command is about.
func (a *App) optionContext(ctx context.Context, field, flag string, change bool) (*jira.Client, jira.FieldInfo, jira.Context, error) {
	c, f, err := a.customField(ctx, field, change, true)
	if err != nil {
		return nil, f, jira.Context{}, err
	}
	contexts, err := c.Contexts(ctx, f.ID, true)
	if err != nil {
		return nil, f, jira.Context{}, err
	}
	cx, err := a.pickContext(contexts, f, flag)
	return c, f, cx, err
}

func findOption(f jira.FieldInfo, cx jira.Context, value string) (jira.FieldOption, error) {
	for _, o := range cx.Options {
		if strings.EqualFold(o.Value, value) || o.ID == value {
			return o, nil
		}
	}
	return jira.FieldOption{}, errorf("%s has no option %q", f.Name, value)
}

func contextFlag(cmd *cobra.Command, v *string) {
	cmd.Flags().StringVar(v, "context", "", "the context, by `name` or ID, when the field has several")
}

func (a *App) optionListCmd() *cobra.Command {
	var context string
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "list <field>",
		Short: "List a select field's options",
		Long: `List a select field's options, in order.

` + contextHelp + `

When the output isn't a terminal, it's tab-separated with no heading: ID, value,
enabled or disabled.`,
		Example: `  jira field option list "Change type"
  jira field option list Area -p ABC`,
		Args: args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := j.check(); err != nil {
				return err
			}
			_, _, cx, err := a.optionContext(cmd.Context(), args[0], context, false)
			if err != nil {
				return explain(err)
			}
			if j.on() {
				return a.printJSON(cmd.Context(), &j, cx.Options)
			}
			st := a.style()
			for _, o := range cx.Options {
				state := "enabled"
				if o.Disabled {
					state = "disabled"
				}
				if a.OutTTY {
					if o.Disabled {
						a.printf("%s  %s\n", term.Line(o.Value), st.Dim("disabled"))
					} else {
						a.printf("%s\n", st.Bold(term.Line(o.Value)))
					}
					continue
				}
				a.printf("%s\t%s\t%s\n", o.ID, term.Line(o.Value), state)
			}
			return nil
		},
	}
	contextFlag(cmd, &context)
	j.add(cmd)
	return cmd
}

func (a *App) optionAddCmd() *cobra.Command {
	var context string
	cmd := &cobra.Command{
		Use:   "add <field> <value>...",
		Short: "Add options to a select field, at the end",
		Long:  "Add options to a select field, at the end.\n\n" + contextHelp,
		Example: `  jira field option add Risk Medium
  jira field option add Area Payments Refunds --context Shop`,
		Args: args(2, 1<<20),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, f, cx, err := a.optionContext(ctx, args[0], context, true)
			if err == nil {
				err = c.AddOptions(ctx, f.ID, cx.ID, args[1:])
			}
			if err != nil {
				return explain(err)
			}
			a.done("Added %s to %s", listOf(args[1:], "option"), term.Line(f.Name))
			return nil
		},
	}
	contextFlag(cmd, &context)
	return cmd
}

func (a *App) optionRenameCmd() *cobra.Command {
	var context string
	cmd := &cobra.Command{
		Use:     "rename <field> <value> <new value>",
		Short:   "Rename one of a select field's options, on every issue that has it",
		Long:    "Rename one of a select field's options. Issues that have it keep it, under its new name.\n\n" + contextHelp,
		Example: `  jira field option rename "Change type" Normal Routine`,
		Args:    args(3, 3),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			if strings.TrimSpace(args[2]) == "" {
				return usagef("an option needs a value")
			}
			c, f, cx, err := a.optionContext(ctx, args[0], context, true)
			if err != nil {
				return explain(err)
			}
			o, err := findOption(f, cx, args[1])
			if err != nil {
				return err
			}
			old := o.Value
			o.Value = args[2]
			if err := c.UpdateOptions(ctx, f.ID, cx.ID, []jira.FieldOption{o}); err != nil {
				return explain(err)
			}
			a.done("Renamed %s to %s in %s", term.Line(old), term.Line(o.Value), term.Line(f.Name))
			return nil
		},
	}
	contextFlag(cmd, &context)
	return cmd
}

// optionSwitchCmd is enable, or disable when off is set.
func (a *App) optionSwitchCmd(off bool) *cobra.Command {
	var context string
	use, short, done := "enable", "Let a disabled option be chosen again", "Enabled"
	long := "Let disabled options be chosen again."
	if off {
		use, short, done = "disable", "Stop an option being chosen, but keep it on issues that have it", "Disabled"
		long = "Stop options being chosen, but keep them on the issues that have them, as a gentler\nway than deleting them."
	}
	cmd := &cobra.Command{
		Use:     use + " <field> <value>...",
		Short:   short,
		Long:    long + "\n\n" + contextHelp,
		Example: "  jira field option " + use + ` "Change type" Emergency`,
		Args:    args(2, 1<<20),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, f, cx, err := a.optionContext(ctx, args[0], context, true)
			if err != nil {
				return explain(err)
			}
			var opts []jira.FieldOption
			var names []string
			for _, v := range args[1:] {
				o, err := findOption(f, cx, v)
				if err != nil {
					return err
				}
				o.Disabled = off
				opts, names = append(opts, o), append(names, term.Line(o.Value))
			}
			if err := c.UpdateOptions(ctx, f.ID, cx.ID, opts); err != nil {
				return explain(err)
			}
			a.done("%s %s in %s", done, listOf(names, "option"), term.Line(f.Name))
			return nil
		},
	}
	contextFlag(cmd, &context)
	return cmd
}

func (a *App) optionMoveCmd() *cobra.Command {
	var context, after string
	var first, last bool
	cmd := &cobra.Command{
		Use:   "move <field> <value>... {--first | --last | --after <value>}",
		Short: "Change the order of a select field's options",
		Long:  "Move options to the start or end of the list, or after another.\n\n" + contextHelp,
		Example: `  jira field option move "Change type" Emergency --first
  jira field option move Risk Medium --after Low`,
		Args: args(2, 1<<20),
		RunE: func(cmd *cobra.Command, args []string) error {
			n := 0
			for _, b := range []bool{first, last, after != ""} {
				if b {
					n++
				}
			}
			if n != 1 {
				return usagef("say where: --first, --last or --after <value>")
			}
			ctx := cmd.Context()
			c, f, cx, err := a.optionContext(ctx, args[0], context, true)
			if err != nil {
				return explain(err)
			}
			var ids []string
			for _, v := range args[1:] {
				o, err := findOption(f, cx, v)
				if err != nil {
					return err
				}
				ids = append(ids, o.ID)
			}
			position, afterID := "Last", ""
			switch {
			case first:
				position = "First"
			case after != "":
				o, err := findOption(f, cx, after)
				if err != nil {
					return err
				}
				afterID = o.ID
			}
			if err := c.MoveOptions(ctx, f.ID, cx.ID, ids, position, afterID); err != nil {
				return explain(err)
			}
			a.done("Moved %s in %s", listOf(args[1:], "option"), term.Line(f.Name))
			return nil
		},
	}
	contextFlag(cmd, &context)
	cmd.Flags().BoolVar(&first, "first", false, "to the start")
	cmd.Flags().BoolVar(&last, "last", false, "to the end")
	cmd.Flags().StringVar(&after, "after", "", "after this `value`")
	return cmd
}

func (a *App) optionDeleteCmd() *cobra.Command {
	var context string
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete <field> <value>...",
		Short: "Delete a select field's options",
		Long: `Delete options from a select field. It asks first. To keep an option on the issues
that have it, disable it instead.

` + contextHelp,
		Example: `  jira field option delete Risk Unknown`,
		Args:    args(2, 1<<20),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, f, cx, err := a.optionContext(ctx, args[0], context, true)
			if err != nil {
				return explain(err)
			}
			var opts []jira.FieldOption
			var names []string
			for _, v := range args[1:] {
				o, err := findOption(f, cx, v)
				if err != nil {
					return err
				}
				opts, names = append(opts, o), append(names, term.Line(o.Value))
			}
			what := listOf(names, "option")
			question := fmt.Sprintf("Delete %s from %s? To keep it on issues that have it, disable it instead", what, term.Line(f.Name))
			if err := a.confirm(yes, "Deleting an option", question); err != nil {
				return err
			}
			for _, o := range opts {
				if err := c.DeleteOption(ctx, f.ID, cx.ID, o.ID); err != nil {
					return explain(err)
				}
			}
			a.done("Deleted %s from %s", what, term.Line(f.Name))
			return nil
		},
	}
	contextFlag(cmd, &context)
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "don't ask first")
	return cmd
}

func (a *App) contextListCmd() *cobra.Command {
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "list <field>",
		Short: "List a field's contexts: the projects and issue types each is for",
		Long: `List a field's contexts: the projects and issue types each is for, and how many
options it has.

When the output isn't a terminal, it's tab-separated with no heading: ID, name,
projects, issue types, options. No projects or issue types means every one.`,
		Example: `  jira field context list Area`,
		Args:    args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := j.check(); err != nil {
				return err
			}
			ctx := cmd.Context()
			c, f, err := a.customField(ctx, args[0], false, false)
			if err != nil {
				return explain(err)
			}
			contexts, err := c.Contexts(ctx, f.ID, true)
			if err != nil {
				return explain(err)
			}
			if j.on() {
				return a.printJSON(ctx, &j, contexts)
			}
			if !a.OutTTY {
				for _, cx := range contexts {
					a.printf("%s\n", strings.Join([]string{cx.ID, term.Line(cx.Name), strings.Join(cx.Projects, ", "),
						strings.Join(cx.IssueTypes, ", "), strconv.Itoa(len(cx.Options))}, "\t"))
				}
				return nil
			}
			st := a.style()
			var rows [][]term.Cell
			for _, cx := range contexts {
				projects, types := strings.Join(cx.Projects, ", "), strings.Join(cx.IssueTypes, ", ")
				if projects == "" {
					projects = "every project"
				}
				if types == "" {
					types = "every issue type"
				}
				rows = append(rows, []term.Cell{{Text: cx.Name, Style: st.Bold}, {Text: projects}, {Text: types}, {Text: strconv.Itoa(len(cx.Options))}})
			}
			term.Table(a.Out, st, a.Width, []string{"NAME", "PROJECTS", "ISSUE TYPES", "OPTIONS"}, rows)
			return nil
		},
	}
	j.add(cmd)
	return cmd
}

// projectIDs turns project keys into the IDs contexts take. A team-managed project
// has fields of its own, so it can't be in a context.
func projectIDs(ctx context.Context, c *jira.Client, keys []string) ([]string, error) {
	var out []string
	for _, k := range keys {
		key := strings.ToUpper(k)
		found, err := c.Projects(ctx, key)
		switch {
		case err != nil:
			return nil, err
		case len(found) == 0:
			return nil, errorf("there's no project %s on %s", key, c.Host)
		case found[0].Managed == "team":
			return nil, usagef("%s is team-managed, so it has fields of its own, and a site's field can't be set up for it", key)
		}
		out = append(out, found[0].ID)
	}
	return out, nil
}

// typeIDs turns issue type names into the IDs contexts take. Only the types every
// company-managed project can use are named; a team-managed project's own aren't.
func typeIDs(ctx context.Context, c *jira.Client, names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, nil
	}
	types, err := c.SiteIssueTypes(ctx)
	if err != nil {
		return nil, err
	}
	var out, all []string
	for _, t := range types {
		all = append(all, t.Name)
	}
	for _, n := range names {
		found := ""
		for _, t := range types {
			if strings.EqualFold(t.Name, n) || t.ID == n {
				found = t.ID
			}
		}
		if found == "" {
			return nil, usagef("there's no issue type %q that company-managed projects share; there's %s", n, strings.Join(all, ", "))
		}
		out = append(out, found)
	}
	return out, nil
}

func (a *App) contextCreateCmd() *cobra.Command {
	var projects, types []string
	var description string
	cmd := &cobra.Command{
		Use:   "create <field> <name>",
		Short: "Give a field a context for some projects or issue types",
		Long: `Give a field a context: the projects and issue types it's for, with options of its
own. With no --project it's for every project, which a field can only have one
context for; with no --type, every issue type. Print its ID.`,
		Example: `  jira field context create Area Ops --project OPS --type Task --type Bug`,
		Args:    args(2, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			if strings.TrimSpace(args[1]) == "" {
				return usagef("a context needs a name")
			}
			c, f, err := a.customField(ctx, args[0], true, false)
			if err != nil {
				return explain(err)
			}
			pids, err := projectIDs(ctx, c, projects)
			if err != nil {
				return explain(err)
			}
			tids, err := typeIDs(ctx, c, types)
			if err != nil {
				return explain(err)
			}
			id, err := c.CreateContext(ctx, f.ID, args[1], description, pids, tids)
			if err != nil {
				return explain(err)
			}
			a.done("Created context %s for %s", term.Line(args[1]), term.Line(f.Name))
			a.printf("%s\n", id)
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&projects, "project", nil, "a project it's for, by key; repeat for more")
	cmd.Flags().StringArrayVar(&types, "type", nil, "an issue type it's for, by name; repeat for more")
	cmd.Flags().StringVar(&description, "description", "", "what it's for")
	return cmd
}

func (a *App) contextEditCmd() *cobra.Command {
	var name, description string
	var addProjects, removeProjects, addTypes, removeTypes []string
	cmd := &cobra.Command{
		Use:   "edit <field> <context>",
		Short: "Change a context's name, description, projects or issue types",
		Example: `  jira field context edit Area Shop --add-project WEB --remove-type Bug
  jira field context edit Area Shop --name "Shop app"`,
		Args: args(2, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			var n, d *string
			if cmd.Flags().Changed("name") {
				if strings.TrimSpace(name) == "" {
					return usagef("a context needs a name")
				}
				n = &name
			}
			if cmd.Flags().Changed("description") {
				d = &description
			}
			if n == nil && d == nil && len(addProjects)+len(removeProjects)+len(addTypes)+len(removeTypes) == 0 {
				return usagef("nothing to change; give --name, --description, --add-project, --remove-project, --add-type or --remove-type")
			}
			c, f, err := a.customField(ctx, args[0], true, false)
			if err != nil {
				return explain(err)
			}
			contexts, err := c.Contexts(ctx, f.ID, false)
			if err != nil {
				return explain(err)
			}
			cx, err := a.pickContext(contexts, f, args[1])
			if err != nil {
				return err
			}
			if n != nil || d != nil {
				if err := c.EditContext(ctx, f.ID, cx.ID, n, d); err != nil {
					return explain(err)
				}
			}
			for _, step := range []struct {
				keys        []string
				add, isType bool
			}{{addProjects, true, false}, {removeProjects, false, false}, {addTypes, true, true}, {removeTypes, false, true}} {
				if len(step.keys) == 0 {
					continue
				}
				if step.isType {
					ids, err := typeIDs(ctx, c, step.keys)
					if err == nil {
						err = c.ContextTypes(ctx, f.ID, cx.ID, ids, step.add)
					}
					if err != nil {
						return explain(err)
					}
					continue
				}
				ids, err := projectIDs(ctx, c, step.keys)
				if err == nil {
					err = c.ContextProjects(ctx, f.ID, cx.ID, ids, step.add)
				}
				if err != nil {
					return explain(err)
				}
			}
			if n != nil {
				cx.Name = *n
			}
			a.done("Changed %s", term.Line(cx.Name))
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&name, "name", "", "its new name")
	f.StringVar(&description, "description", "", `what it's for; "" for nothing`)
	f.StringArrayVar(&addProjects, "add-project", nil, "make it for this project too, by key")
	f.StringArrayVar(&removeProjects, "remove-project", nil, "stop it being for this project")
	f.StringArrayVar(&addTypes, "add-type", nil, "make it for this issue type too, by name")
	f.StringArrayVar(&removeTypes, "remove-type", nil, "stop it being for this issue type")
	return cmd
}

func (a *App) contextDeleteCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:     "delete <field> <context>",
		Short:   "Delete one of a field's contexts, with its options",
		Long:    `Delete one of a field's contexts, with its options. It asks first.`,
		Example: `  jira field context delete Area Shop`,
		Args:    args(2, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, f, err := a.customField(ctx, args[0], true, false)
			if err != nil {
				return explain(err)
			}
			contexts, err := c.Contexts(ctx, f.ID, true)
			if err != nil {
				return explain(err)
			}
			cx, err := a.pickContext(contexts, f, args[1])
			if err != nil {
				return err
			}
			question := fmt.Sprintf("Delete context %s from %s?", term.Line(cx.Name), term.Line(f.Name))
			if len(cx.Options) > 0 {
				question += fmt.Sprintf(" Its %s go with it", plural(len(cx.Options), "option"))
			}
			if err := a.confirm(yes, "Deleting a context", question); err != nil {
				return err
			}
			if err := c.DeleteContext(ctx, f.ID, cx.ID); err != nil {
				return explain(err)
			}
			a.done("Deleted context %s from %s", term.Line(cx.Name), term.Line(f.Name))
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "don't ask first")
	return cmd
}
