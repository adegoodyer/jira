package cli

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/jira"
	"github.com/adegoodyer/jira/internal/term"
)

func (a *App) fieldCmd() *cobra.Command {
	return group("field", "See and manage custom fields", a.fieldListCmd(), a.fieldViewCmd(), a.fieldCreateCmd(),
		a.fieldEditCmd(), a.fieldDeleteCmd(), a.fieldRestoreCmd(), a.fieldOptionCmd(), a.fieldContextCmd())
}

// site is the client for something that belongs to a whole site: --site, this
// repository's, or the default one.
func (a *App) site(ctx context.Context) (*session, *jira.Client, error) {
	s, err := a.session(ctx)
	if err != nil {
		return nil, nil, err
	}
	c, err := s.forProject(ctx, "")
	return s, c, err
}

var cfPattern = regexp.MustCompile(`^(?i:cf)\[([0-9]+)\]$`)

// fieldID is the ID meant by cf[123] or 123, or arg as it is.
func fieldID(arg string) string {
	if m := cfPattern.FindStringSubmatch(arg); m != nil {
		return "customfield_" + m[1]
	}
	if numberPattern.MatchString(arg) {
		return "customfield_" + arg
	}
	return arg
}

// findField finds a field by its ID, or by its name when that's only one field's.
func findField(ctx context.Context, c *jira.Client, arg string, system bool) (jira.FieldInfo, error) {
	all, err := c.CustomFields(ctx, "")
	if err != nil {
		return jira.FieldInfo{}, err
	}
	if system {
		sys, err := c.SystemFields(ctx)
		if err != nil {
			return jira.FieldInfo{}, err
		}
		all = append(all, sys...)
	}
	id := fieldID(arg)
	for _, f := range all {
		if f.ID == id {
			return f, nil
		}
	}
	var found []jira.FieldInfo
	var ids []string
	for _, f := range all {
		if strings.EqualFold(f.Name, arg) {
			found, ids = append(found, f), append(ids, f.ID)
		}
	}
	switch len(found) {
	case 0:
		return jira.FieldInfo{}, errorf("there's no field %q on %s\nSee them with: jira field list --all", arg, c.Host)
	case 1:
		return found[0], nil
	}
	return jira.FieldInfo{}, usagef("%d fields are called %q; use an ID: %s", len(found), arg, strings.Join(ids, ", "))
}

func (a *App) fieldListCmd() *cobra.Command {
	var all bool
	var search string
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the site's custom fields, or every field with --all",
		Long: `List the site's custom fields by name, or every field with --all. Locked ones
belong to Jira or an app, and can't be changed.

When the output isn't a terminal, it's tab-separated with no heading: ID, name,
type, screens, contexts, locked.`,
		Example: `  jira field list
  jira field list --search points
  jira field list --all --jq '.[] | select(.type == "select") | .name'`,
		Args: args(0, 0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := j.check(); err != nil {
				return err
			}
			return explain(a.fieldList(cmd.Context(), all, search, &j))
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "include Jira's own fields")
	cmd.Flags().StringVar(&search, "search", "", "only those with these `words` in their name or description")
	j.add(cmd)
	return cmd
}

func (a *App) fieldList(ctx context.Context, all bool, search string, j *jsonFlags) error {
	_, c, err := a.site(ctx)
	if err != nil {
		return err
	}
	fields, err := c.CustomFields(ctx, search)
	if err != nil {
		return err
	}
	if all {
		sys, err := c.SystemFields(ctx)
		if err != nil {
			return err
		}
		for _, f := range sys {
			if strings.Contains(strings.ToLower(f.Name+" "+f.ID), strings.ToLower(search)) {
				fields = append(fields, f)
			}
		}
		slices.SortStableFunc(fields, func(x, y jira.FieldInfo) int {
			return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
		})
	}
	if j.on() {
		return a.printJSON(ctx, j, fields)
	}
	if !a.OutTTY {
		for _, f := range fields {
			locked := "no"
			if f.Locked {
				locked = "yes"
			}
			a.printf("%s\n", strings.Join([]string{f.ID, term.Line(f.Name), f.Type, counted(f, f.Screens), counted(f, f.Contexts), locked}, "\t"))
		}
		return nil
	}
	if len(fields) == 0 {
		a.notef("No fields match")
		return nil
	}
	st := a.style()
	var rows [][]term.Cell
	for _, f := range fields {
		locked := ""
		if f.Locked {
			locked = "locked"
		}
		rows = append(rows, []term.Cell{{Text: f.ID, Style: st.Dim}, {Text: f.Name, Style: st.Bold}, {Text: f.Type},
			{Text: counted(f, f.Screens)}, {Text: counted(f, f.Contexts)}, {Text: locked, Style: st.Dim}})
	}
	term.Table(a.Out, st, a.Width, []string{"ID", "NAME", "TYPE", "SCREENS", "CONTEXTS", ""}, rows)
	return nil
}

// counted is a custom field's count of something, which Jira doesn't give for its own.
func counted(f jira.FieldInfo, n int) string {
	if !f.Custom {
		return ""
	}
	return strconv.Itoa(n)
}

func (a *App) fieldViewCmd() *cobra.Command {
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "view <field>",
		Short: "Show a field, and where and how it's set up",
		Long: `Show a field: its type, how JQL names it, and for a custom field, each context:
the projects and issue types it's for, and its options. <field> is its ID, such as
customfield_10005, 10005 or cf[10005], or its name.

Contexts and options need the manage:jira-configuration scope, as a Jira admin.`,
		Example: `  jira field view "Story Points"
  jira field view cf[10005] --jq ".contexts[].options[].value"`,
		Args: args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := j.check(); err != nil {
				return err
			}
			return explain(a.fieldView(cmd.Context(), args[0], &j))
		},
	}
	j.add(cmd)
	return cmd
}

// cantSee says whether an error means only that the token or person isn't allowed.
func cantSee(err error) bool {
	e, ok := errors.AsType[*jira.Error](err)
	return ok && (e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden)
}

func (a *App) fieldView(ctx context.Context, arg string, j *jsonFlags) error {
	_, c, err := a.site(ctx)
	if err != nil {
		return err
	}
	f, err := findField(ctx, c, arg, true)
	if err != nil {
		return err
	}
	contexts := []jira.Context{}
	hidden := false
	if f.Custom {
		contexts, err = c.Contexts(ctx, f.ID, true)
		if cantSee(err) {
			contexts, hidden, err = []jira.Context{}, true, nil
		}
		if err != nil {
			return err
		}
	}
	if hidden {
		a.notef("Its contexts and options need the manage:jira-configuration scope, as a Jira admin")
	}
	if j.on() {
		return a.printJSON(ctx, j, struct {
			jira.FieldInfo
			Contexts []jira.Context `json:"contexts"`
		}{f, contexts})
	}
	st := a.style()
	a.printf("%s\n%s\n\n", st.Bold(term.Line(f.Name)), st.Dim(f.ID))
	var rows [][]term.Cell
	row := func(k, v string) { rows = append(rows, []term.Cell{{Text: k, Style: st.Dim}, {Text: v}}) }
	row("Type", f.Type)
	row("JQL", f.JQL)
	switch {
	case !f.Custom:
		row("Locked", "yes, it's one of Jira's own fields")
	case f.Locked:
		row("Screens", strconv.Itoa(f.Screens))
		row("Locked", "yes, it belongs to Jira or an app")
	default:
		row("Screens", strconv.Itoa(f.Screens))
	}
	term.Rows(a.Out, st, a.Width, "", rows)
	if d := plain(f.Description); d != "" {
		a.printf("\n%s\n", d)
	}
	if len(contexts) > 0 {
		a.printf("\n%s\n", st.Bold("Contexts"))
	}
	for _, cx := range contexts {
		a.printf("  %s  %s\n", st.Bold(term.Line(cx.Name)), where(cx))
		var opts []string
		for _, o := range cx.Options {
			v := term.Line(o.Value)
			if o.Disabled {
				v += " (disabled)"
			}
			opts = append(opts, v)
		}
		if len(opts) > 0 {
			a.printf("    %s\n", st.Dim(strings.Join(opts, ", ")))
		}
	}
	return nil
}

// where says which projects and issue types a context is for.
func where(cx jira.Context) string {
	if len(cx.Projects) == 0 && len(cx.IssueTypes) == 0 {
		return "every project and issue type"
	}
	projects, types := strings.Join(cx.Projects, ", "), strings.Join(cx.IssueTypes, ", ")
	if projects == "" {
		projects = "every project"
	}
	if types == "" {
		types = "every issue type"
	}
	return projects + "; " + types
}

func (a *App) fieldCreateCmd() *cobra.Command {
	var kind, description string
	var options []string
	types := strings.Join(slices.Sorted(maps.Keys(jira.FieldTypes)), ", ")
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Make a custom field",
		Long: `Make a custom field, searchable in JQL, and print its ID. It's for every project
and issue type until its context says otherwise, but it isn't on any screen.

--type is one of: ` + types + `.`,
		Example: `  jira field create Risk --type select --option Low --option High
  jira field create "Due by" --type date --description "When the customer needs it"`,
		Args: args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := strings.TrimSpace(args[0])
			switch _, known := jira.FieldTypes[kind]; {
			case name == "":
				return usagef("a field needs a name")
			case kind == "":
				return usagef("a field needs a --type: %s", types)
			case !known:
				return usagef("there's no type %q; there's %s", kind, types)
			case len(options) > 0 && !jira.HasOptions(kind):
				return usagef("--option is for select, multiselect, checkboxes and radio fields")
			}
			return explain(a.fieldCreate(cmd.Context(), name, kind, description, options))
		},
	}
	cmd.Flags().StringVarP(&kind, "type", "t", "", "the kind of field, such as select or number")
	cmd.Flags().StringVar(&description, "description", "", "what it's for")
	cmd.Flags().StringArrayVar(&options, "option", nil, "a choice for a select or similar field; repeat for more")
	return cmd
}

func (a *App) fieldCreate(ctx context.Context, name, kind, description string, options []string) error {
	_, c, err := a.site(ctx)
	if err != nil {
		return err
	}
	id, err := c.CreateField(ctx, name, description, kind)
	if err != nil {
		return err
	}
	a.done("Created field %s, %s", term.Line(name), id)
	if len(options) > 0 {
		contexts, err := c.Contexts(ctx, id, false)
		if err == nil && len(contexts) == 0 {
			err = errors.New("it has no context to add options to")
		}
		if err == nil {
			err = c.AddOptions(ctx, id, contexts[0].ID, options)
		}
		if err != nil {
			return fmt.Errorf("the field was made, but its options weren't added: %w", explain(err))
		}
	}
	a.notef("It isn't on any screen yet, so it can't be set on issues, and searches may not find it at first: add it to a screen in Jira's settings")
	a.printf("%s\n", id)
	return nil
}

// changeable finds a custom field that can be changed.
func changeable(ctx context.Context, c *jira.Client, arg string) (jira.FieldInfo, error) {
	f, err := findField(ctx, c, arg, true)
	switch {
	case err != nil:
		return f, err
	case !f.Custom:
		return f, usagef("%s is one of Jira's own fields, so it can't be changed", f.Name)
	case f.Locked:
		return f, usagef("%s is locked: it belongs to Jira or an app, so it can't be changed", f.Name)
	}
	return f, nil
}

func (a *App) fieldEditCmd() *cobra.Command {
	var name, description string
	cmd := &cobra.Command{
		Use:   "edit <field>",
		Short: "Change a custom field's name or description",
		Example: `  jira field edit "Story Points" --name Points
  jira field edit cf[10005] --description ""`,
		Args: args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var n, d *string
			if cmd.Flags().Changed("name") {
				if strings.TrimSpace(name) == "" {
					return usagef("a field needs a name")
				}
				n = &name
			}
			if cmd.Flags().Changed("description") {
				d = &description
			}
			if n == nil && d == nil {
				return usagef("nothing to change; give --name or --description")
			}
			return explain(a.fieldEdit(cmd.Context(), args[0], n, d))
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "its new name")
	cmd.Flags().StringVar(&description, "description", "", `what it's for; "" for nothing`)
	return cmd
}

func (a *App) fieldEdit(ctx context.Context, arg string, name, description *string) error {
	_, c, err := a.site(ctx)
	if err != nil {
		return err
	}
	f, err := changeable(ctx, c, arg)
	if err != nil {
		return err
	}
	if err := c.EditField(ctx, f.ID, name, description); err != nil {
		return err
	}
	if name != nil {
		f.Name = *name
	}
	a.done("Changed %s", term.Line(f.Name))
	return nil
}

func (a *App) fieldDeleteCmd() *cobra.Command {
	var confirm string
	cmd := &cobra.Command{
		Use:   "delete <field>",
		Short: "Move a custom field to the trash",
		Long: `Move a custom field to the trash, with all its values, from which it can be
restored for 60 days. As that's a lot to lose, it needs the field's name typed;
with nobody to ask, give it with --confirm.`,
		Example: `  jira field delete "Old estimate"
  jira field delete cf[10050] --confirm "Old estimate"`,
		Args: args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return explain(a.fieldDelete(cmd.Context(), args[0], confirm, cmd.Flags().Changed("confirm")))
		},
	}
	cmd.Flags().StringVar(&confirm, "confirm", "", "the field's `name`, to show it's the one meant")
	return cmd
}

func (a *App) fieldDelete(ctx context.Context, arg, confirm string, confirmed bool) error {
	_, c, err := a.site(ctx)
	if err != nil {
		return err
	}
	f, err := changeable(ctx, c, arg)
	if err != nil {
		return err
	}
	question := fmt.Sprintf("Delete %s, which is on %s and %s, and all its values? To go ahead, type its name",
		term.Line(f.Name), plural(f.Screens, "screen"), plural(f.Contexts, "context"))
	if err := a.typeName(f.Name, confirm, confirmed, question); err != nil {
		return err
	}
	if err := c.TrashField(ctx, f.ID); err != nil {
		return err
	}
	a.done("Moved %s to the trash, with its values. Restore it within 60 days with: jira field restore %s", term.Line(f.Name), f.ID)
	return nil
}

// typeName has someone type a name to show they mean to delete it, or give it with
// --confirm.
func (a *App) typeName(name, confirm string, confirmed bool, question string) error {
	switch {
	case confirmed:
		if strings.TrimSpace(confirm) != name {
			return usagef("--confirm has to be its name, %q", name)
		}
		return nil
	case a.Prompt == nil:
		return usagef("this needs you to type its name\nWith nobody to ask, give it with: --confirm %q", name)
	}
	answer, err := a.Prompt.Ask(question)
	if err != nil {
		return err
	}
	if strings.TrimSpace(answer) != name {
		a.notef("Nothing changed")
		return errReported
	}
	return nil
}

func (a *App) fieldRestoreCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "restore <field>",
		Short:   "Bring a custom field back from the trash, with its values",
		Long:    `Bring a custom field back from the trash, with its values. <field> is its ID, as jira field delete gave it.`,
		Example: `  jira field restore customfield_10050`,
		Args:    args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return explain(a.fieldRestore(cmd.Context(), fieldID(args[0])))
		},
	}
}

func (a *App) fieldRestore(ctx context.Context, id string) error {
	_, c, err := a.site(ctx)
	if err != nil {
		return err
	}
	if err := c.RestoreField(ctx, id); err != nil {
		return err
	}
	a.done("Restored %s", id)
	return nil
}
