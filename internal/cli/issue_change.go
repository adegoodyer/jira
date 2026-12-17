package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/adf"
	"github.com/adegoodyer/jira/internal/jira"
)

const whichIssue = `
<issue> is a key such as ABC-123, a number in the current project, or the issue's
address. Without one, it's the issue named in the current git branch.`

// splitArgs reads [<issue>] <value>, where either can be left out.
func splitArgs(args []string) (issue, value string, hasValue bool) {
	switch len(args) {
	case 0:
		return "", "", false
	case 2:
		return args[0], args[1], true
	}
	a := args[0]
	_, path, isURL := strings.Cut(a, "/browse/")
	if keyPattern.MatchString(strings.ToUpper(a)) || numberPattern.MatchString(a) || isURL && strings.Contains(a, "://") && path != "" {
		return a, "", false
	}
	return "", a, true
}

// open starts a command that changes one issue.
func (a *App) open(ctx context.Context, arg string) (*session, *jira.Client, string, error) {
	s, err := a.session(ctx)
	if err != nil {
		return nil, nil, "", err
	}
	c, key, err := s.issue(ctx, arg)
	return s, c, key, err
}

func missing(err error, c *jira.Client, key string) error {
	if jira.IsStatus(err, http.StatusNotFound) {
		return errorf("there's no %s on %s, or you aren't allowed to see it", key, c.Host)
	}
	return err
}

func (a *App) issueEditCmd() *cobra.Command {
	var o commonFlags
	var add, remove []string
	var force bool
	cmd := &cobra.Command{
		Use:   "edit [<issue>]",
		Short: "Change an issue's fields, or its text in your editor",
		Long: `Change an issue's fields. With no flags, it opens the summary and description in
your editor, which is $VISUAL or $EDITOR. Save the file and close it to carry on.

An empty value clears a field: --due "" or -f points=
` + whichIssue + `

Parts of a description you don't touch stay exactly as they are. If a change would
lose something Markdown can't show, such as a mention or an attachment, it stops and
says what, unless you add --force.`,
		Example: `  jira issue edit ABC-123
  jira issue edit ABC-123 --priority High --add-label urgent
  jira issue edit --due 2026-12-31 -f points=5`,
		Args: args(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			arg := ""
			if len(args) > 0 {
				arg = args[0]
			}
			return explain(a.issueEdit(cmd, arg, &o, add, remove, force))
		},
	}
	o.add(cmd)
	cmd.Flags().StringArrayVar(&add, "add-label", nil, "add a label; repeat for more")
	cmd.Flags().StringArrayVar(&remove, "remove-label", nil, "remove a label; repeat for more")
	cmd.Flags().BoolVar(&force, "force", false, "change the description even if something in it is lost")
	return cmd
}

func (a *App) issueEdit(cmd *cobra.Command, arg string, o *commonFlags, add, remove []string, force bool) error {
	ctx := cmd.Context()
	description, hasDescription, err := o.text(a, cmd)
	if err != nil {
		return err
	}
	changed := hasDescription || len(add)+len(remove)+len(o.fields) > 0
	for _, f := range []string{"summary", "type", "priority", "assignee", "parent", "due"} {
		changed = changed || cmd.Flags().Changed(f)
	}
	if !changed && a.Prompt == nil {
		return usagef("what should change? Use flags such as --summary and --field; see %s --help", cmd.CommandPath())
	}
	s, c, key, err := a.open(ctx, arg)
	if err != nil {
		return err
	}
	if !changed {
		return a.editText(ctx, s, c, key, force)
	}
	meta, err := c.EditFields(ctx, key)
	if err != nil {
		return missing(err, c, key)
	}
	fields := s.fieldSet(c, meta, key, key)
	if err := o.set(ctx, cmd, fields); err != nil {
		return err
	}
	if cmd.Flags().Changed("type") {
		if err := fields.setSystem(ctx, "issuetype", "Issue Type", o.kind); err != nil {
			return err
		}
	}
	if hasDescription {
		old, err := c.Source(ctx, key)
		if err != nil {
			return missing(err, c, key)
		}
		if err := fields.describe(old.Description, description, force); err != nil {
			return err
		}
	}
	change := jira.Change{Fields: fields.out}
	for _, l := range add {
		change.Update = appendLabel(change.Update, "add", l)
	}
	for _, l := range remove {
		change.Update = appendLabel(change.Update, "remove", l)
	}
	if err := c.Edit(ctx, key, change); err != nil {
		return fields.named(err)
	}
	a.done("Changed %s", key)
	return nil
}

func appendLabel(update map[string][]map[string]any, what, label string) map[string][]map[string]any {
	if update == nil {
		update = map[string][]map[string]any{}
	}
	update["labels"] = append(update["labels"], map[string]any{what: label})
	return update
}

// describe sets the description, keeping the parts of the old one that are still there.
func (s *fieldSet) describe(old []byte, md string, force bool) error {
	if !slices.ContainsFunc(s.fields, func(f jira.Field) bool { return f.ID == "description" }) {
		return errorf("%s doesn't have the field Description, or it can't be set there", s.of)
	}
	if len(old) == 0 {
		old = []byte("null")
	}
	doc, lost, err := adf.Edit(old, md)
	if err != nil {
		return err
	}
	if len(lost) > 0 && !force {
		return errorf("that would lose %s from the description, which Markdown can't hold\nTo change it anyway, add --force", strings.Join(lost, ", "))
	}
	s.out["description"] = doc
	if strings.TrimSpace(md) == "" {
		s.out["description"] = nil
	}
	return nil
}

// editText changes the summary and description in the editor.
func (a *App) editText(ctx context.Context, s *session, c *jira.Client, key string, force bool) error {
	old, err := c.Source(ctx, key)
	if err != nil {
		return missing(err, c, key)
	}
	body := ""
	if len(old.Description) > 0 {
		if body, err = adf.Markdown(old.Description); err != nil {
			return err
		}
	}
	shown := old.Summary + "\n\n" + body + "\n"
	text, err := a.Edit(ctx, shown)
	if err != nil {
		return err
	}
	summary, rest, _ := strings.Cut(strings.TrimLeft(strings.ReplaceAll(text, "\r\n", "\n"), "\n"), "\n")
	summary, rest = strings.TrimSpace(summary), strings.TrimSpace(rest)
	if summary == strings.TrimSpace(old.Summary) && rest == body {
		a.notef("Nothing changed")
		return nil
	}
	err = func() error {
		if summary == "" {
			return errorf("the first line is the summary, and it can't be empty")
		}
		meta, err := c.EditFields(ctx, key)
		if err != nil {
			return err
		}
		fields := s.fieldSet(c, meta, key, key)
		if summary != strings.TrimSpace(old.Summary) {
			if err := fields.setSystem(ctx, "summary", "Summary", summary); err != nil {
				return err
			}
		}
		if rest != body {
			current, err := c.Source(ctx, key)
			if err != nil {
				return err
			}
			if !bytes.Equal(current.Description, old.Description) {
				return errorf("the description of %s was changed while you were editing it", key)
			}
			if err := fields.describe(old.Description, rest, force); err != nil {
				return err
			}
		}
		return fields.named(c.Edit(ctx, key, jira.Change{Fields: fields.out}))
	}()
	if err != nil {
		return a.keep(text, key, err)
	}
	a.done("Changed %s", key)
	return nil
}

func (a *App) issueAssignCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "assign [<issue>] <person>",
		Short: "Assign an issue",
		Long: `Assign an issue. <person> is me, none, or part of a name or email.
` + whichIssue,
		Example: `  jira issue assign ABC-123 me
  jira issue assign ABC-123 "Ada Lovelace"
  jira issue assign none`,
		Args: args(0, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return explain(a.issueAssign(cmd.Context(), args))
		},
	}
}

func (a *App) issueAssign(ctx context.Context, args []string) error {
	arg, who, ok := splitArgs(args)
	if !ok && a.Prompt == nil {
		return usagef("assign it to whom? Use me, none, or part of a name or email")
	}
	_, c, key, err := a.open(ctx, arg)
	if err != nil {
		return err
	}
	if !ok {
		if who, err = a.Prompt.Ask("Assign " + key + " to (me, none, or a name)"); err != nil {
			return err
		}
	}
	if strings.TrimSpace(who) == "" {
		return usagef("assign it to whom? For nobody, use none")
	}
	u, err := assignee(ctx, c, key, who)
	if err != nil {
		return missing(err, c, key)
	}
	if err := c.Assign(ctx, key, u.ID); err != nil {
		return missing(err, c, key)
	}
	a.done("%s is assigned to %s", key, u.Name)
	return nil
}

func (a *App) issueMoveCmd() *cobra.Command {
	var comment string
	var fields []string
	cmd := &cobra.Command{
		Use:   "move [<issue>] <status>",
		Short: "Change an issue's status",
		Long: `Change an issue's status. Jira only allows some changes from each status; if yours
isn't one of them, it says what is. It never goes through other statuses to get there.
` + whichIssue,
		Example: `  jira issue move ABC-123 "In Review"
  jira issue move Done --field resolution=Fixed --comment "Shipped in 1.4"`,
		Args: args(0, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return explain(a.issueMove(cmd.Context(), args, comment, fields))
		},
	}
	cmd.Flags().StringVarP(&comment, "comment", "c", "", "add a comment, in Markdown")
	cmd.Flags().StringArrayVarP(&fields, "field", "f", nil, "a field the change needs, as `name=value`; repeat for more")
	return cmd
}

func (a *App) issueMove(ctx context.Context, args []string, comment string, given []string) error {
	arg, status, hasStatus := splitArgs(args)
	s, c, key, err := a.open(ctx, arg)
	if err != nil {
		return err
	}
	now, err := c.Source(ctx, key)
	if err != nil {
		return missing(err, c, key)
	}
	all, err := c.Transitions(ctx, key)
	if err != nil {
		return missing(err, c, key)
	}
	var statuses []string
	for _, t := range all {
		if t.To != now.Status && !slices.Contains(statuses, t.To) {
			statuses = append(statuses, t.To)
		}
	}
	if !hasStatus {
		if a.Prompt == nil || len(statuses) == 0 {
			return usagef("%s is %s; move it to which status? It can go to %s", key, now.Status, strings.Join(statuses, ", "))
		}
		i, err := a.Prompt.Choose("Move "+key+" from "+now.Status+" to", statuses)
		if err != nil {
			return err
		}
		status = statuses[i]
	}
	t, err := a.pickTransition(all, key, now.Status, status, statuses)
	if err != nil || t == nil {
		return err
	}

	return a.moveTo(ctx, s, c, key, now.Status, t, given, comment)
}

// moveTo makes a transition, asking for or checking the fields it needs.
func (a *App) moveTo(ctx context.Context, s *session, c *jira.Client, key, from string, t *jira.Transition, given []string, comment string) error {
	var err error
	needsComment := slices.ContainsFunc(t.Fields, func(f jira.Field) bool { return f.ID == "comment" })
	if comment == "" && slices.ContainsFunc(t.Fields, func(f jira.Field) bool { return f.ID == "comment" && f.Required }) {
		if a.Prompt == nil {
			return usagef("moving %s to %s needs a --comment", key, t.To)
		}
		if comment, err = a.Prompt.Ask("Comment"); err != nil {
			return err
		}
	}
	var change jira.Change
	var body json.RawMessage
	if strings.TrimSpace(comment) != "" {
		if body, err = adf.FromMarkdown(comment); err != nil {
			return err
		}
	}
	fields := s.fieldSet(c, t.Fields, "moving "+key+" to "+t.To, key)
	if err := fields.setAll(ctx, given); err != nil {
		return err
	}
	if err := fields.complete(ctx, "comment"); err != nil {
		return err
	}
	change.Fields = fields.out
	if needsComment && body != nil {
		change.Update = map[string][]map[string]any{"comment": {{"add": map[string]any{"body": body}}}}
	}
	if err := c.Move(ctx, key, t.ID, change); err != nil {
		return fields.named(err)
	}
	a.done("%s moved from %s to %s", key, from, t.To)
	if body != nil && !needsComment {
		if _, err := c.Comment(ctx, key, body); err != nil {
			return errorf("it moved, but the comment wasn't added: %w", explain(err))
		}
	}
	return nil
}

// pickTransition finds the way to a status. It returns nil when the issue is there already.
func (a *App) pickTransition(all []jira.Transition, key, from, to string, statuses []string) (*jira.Transition, error) {
	var found []jira.Transition
	for _, t := range all {
		if strings.EqualFold(t.To, to) {
			found = append(found, t)
		}
	}
	if strings.EqualFold(from, to) {
		a.notef("%s is already %s", key, from)
		return nil, nil
	}
	if len(found) == 0 { // or the name of the transition itself
		for _, t := range all {
			if strings.EqualFold(t.Name, to) {
				found = append(found, t)
			}
		}
	}
	if len(found) == 0 {
		if len(statuses) == 0 {
			return nil, errorf("%s is %s, and you can't move it anywhere from there", key, from)
		}
		return nil, errorf("%s can't go to %q from %s; it can go to %s", key, to, from, strings.Join(statuses, ", "))
	}
	if len(found) == 1 {
		return &found[0], nil
	}
	names := make([]string, len(found))
	for i, t := range found {
		names[i] = t.Name
	}
	if a.Prompt == nil {
		return nil, usagef("there are several ways to %s; use one of their names instead: %s", found[0].To, strings.Join(names, ", "))
	}
	i, err := a.Prompt.Choose("There are several ways to "+found[0].To, names)
	if err != nil {
		return nil, err
	}
	return &found[i], nil
}

func (a *App) issueCommentCmd() *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use:   "comment [<issue>] [<text>]",
		Short: "Add a comment",
		Long: `Add a comment, written in Markdown, and print its address. In a terminal, it opens
your editor if you don't give any text.
` + whichIssue,
		Example: `  jira issue comment ABC-123 "Deployed to **staging**"
  jira issue comment "Ready for review"
  git log -5 --oneline | jira issue comment ABC-123 --body-file -`,
		Args: args(0, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return explain(a.issueComment(cmd.Context(), args, file))
		},
	}
	cmd.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return usagef("%v\nIf that's the start of your comment, put -- before it: jira issue comment -- \"- a list\"\nSee %s --help", err, cmd.CommandPath())
	})
	cmd.Flags().StringVarP(&file, "body-file", "F", "", "read the comment from a `file`, or - for standard input")
	return cmd
}

func (a *App) issueComment(ctx context.Context, args []string, file string) error {
	arg, text, hasText := splitArgs(args)
	if hasText && file != "" {
		return usagef("give the comment as text or with --body-file, not both")
	}
	if !hasText && file == "" && a.Prompt == nil {
		return usagef("what's the comment? Give it as text, or with --body-file")
	}
	_, c, key, err := a.open(ctx, arg)
	if err != nil {
		return err
	}
	typed := false
	switch {
	case file != "":
		text, err = a.readText(file)
	case !hasText:
		typed = true
		text, err = a.Edit(ctx, "")
	}
	if err != nil {
		return err
	}
	if strings.TrimSpace(text) == "" {
		return usagef("the comment is empty, so nothing was added")
	}
	url, err := func() (string, error) {
		body, err := adf.FromMarkdown(text)
		if err != nil {
			return "", err
		}
		url, err := c.Comment(ctx, key, body)
		return url, missing(err, c, key)
	}()
	if err != nil {
		if typed {
			return a.keep(text, key, err)
		}
		return err
	}
	a.done("Commented on %s", key)
	a.printf("%s\n", url)
	return nil
}
