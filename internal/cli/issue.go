package cli

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/jira"
	"github.com/adegoodyer/jira/internal/term"
)

func (a *App) issueCmd() *cobra.Command {
	return group("issue", "Work with issues", a.issueListCmd(), a.issueViewCmd(), a.issueCreateCmd(),
		a.issueEditCmd(), a.issueAssignCmd(), a.issueMoveCmd(), a.issueCommentCmd(), a.issueBranchNameCmd(), a.issueStartCmd(),
		a.issueLinkCmd(), a.issueUnlinkCmd(), a.issueWatchCmd(), a.issueUnwatchCmd(), a.issueLogCmd(),
		a.issueAttachCmd(), a.issueDownloadCmd(), a.issueDetachCmd(), a.issueCloneCmd(), a.issueDeleteCmd())
}

type listOptions struct {
	assignee, search, jql   string
	parent                  string
	statuses, types, labels []string
	all, web                bool
	limit                   int
	json                    jsonFlags
}

func (a *App) issueListCmd() *cobra.Command {
	var o listOptions
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List issues: yours that aren't finished, unless you ask for others",
		Long: `List issues in the current project, most recently updated first. With no flags,
that's the ones assigned to you that aren't finished.

The current project is --project, or the one set with jira config set project.
Without one, every project on the site is searched.

When the output isn't a terminal, it's tab-separated with no heading: key, type,
status, priority, assignee, updated, summary.`,
		Example: `  jira issue list
  jira issue list --assignee none --type Bug
  jira issue list --status "In Review" --assignee any
  jira issue list --parent ABC-40
  jira issue list --jql "sprint in openSprints() ORDER BY rank"
  jira issue list --jq ".[].key"`,
		Args: args(0, 0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if o.limit < 1 {
				return usagef("--limit has to be 1 or more")
			}
			if cmd.Flags().Changed("jql") {
				for _, f := range []string{"assignee", "status", "type", "label", "search", "all", "project", "parent"} {
					if cmd.Flags().Changed(f) {
						return usagef("--jql replaces the other filters, so it can't be used with --%s", f)
					}
				}
			}
			if err := o.json.check(); err != nil {
				return err
			}
			if o.parent != "" {
				if o.parent = strings.ToUpper(o.parent); !keyPattern.MatchString(o.parent) {
					return usagef("--parent has to be an issue's key, such as ABC-123")
				}
				// Asking for a parent's issues is enough to say whose.
				if !cmd.Flags().Changed("assignee") {
					o.assignee = "any"
				}
			}
			return explain(a.issueList(cmd.Context(), &o))
		},
	}
	f := cmd.Flags()
	f.StringVarP(&o.assignee, "assignee", "a", "me", "me, none, any, or part of a `person`'s name or email")
	f.StringArrayVarP(&o.statuses, "status", "s", nil, "only this status; repeat for more")
	f.StringArrayVarP(&o.types, "type", "t", nil, "only this type, such as Bug; repeat for more")
	f.StringArrayVarP(&o.labels, "label", "l", nil, "only with this label; repeat to need them all")
	f.StringVar(&o.search, "search", "", "only with these words in the summary, description or comments")
	f.StringVar(&o.parent, "parent", "", "only in this epic, or sub-tasks of this `issue`; anyone's, unless --assignee says")
	f.BoolVar(&o.all, "all", false, "include finished issues")
	f.StringVarP(&o.jql, "jql", "q", "", "search with your own JQL in place of the other filters")
	f.IntVarP(&o.limit, "limit", "L", 50, "most issues to list")
	f.BoolVarP(&o.web, "web", "w", false, "open the search in the browser")
	o.json.add(cmd)
	return cmd
}

func (a *App) issueList(ctx context.Context, o *listOptions) error {
	s, err := a.session(ctx)
	if err != nil {
		return err
	}
	project := ""
	switch {
	case o.parent != "":
		project = projectOf(o.parent) // for the site
	case o.jql == "":
		project = s.project(ctx)
	}
	c, err := s.forProject(ctx, project)
	if err != nil {
		return err
	}
	jql := o.jql
	if jql == "" {
		if jql, err = o.build(ctx, c, project); err != nil {
			return err
		}
	}
	if o.web {
		return a.OpenURL(c.SearchURL(jql))
	}
	issues, more, err := c.Search(ctx, jql, o.limit)
	if err != nil {
		return err
	}
	if o.json.on() {
		return a.printJSON(ctx, &o.json, issues)
	}
	if !a.OutTTY {
		a.issueLines(issues)
		return nil
	}
	if len(issues) == 0 {
		a.notef("No issues match: %s", jql)
	} else {
		a.issueTable(issues, o.assignee != "me" || o.jql != "")
	}
	if more {
		a.notef("\nThese are the first %d; see more with --limit", len(issues))
	}
	if o.jql == "" && project == "" {
		a.notef("\nThis covers every project on %s; pick one with --project, or: jira config set project <key>", c.Host)
	}
	return nil
}

// issueLines prints issues for a script: one a line, tab-separated.
func (a *App) issueLines(issues []jira.Issue) {
	for _, i := range issues {
		cells := []string{i.Key, i.Type, i.Status, value(i.Priority), name(i.Assignee), i.Updated.Format(time.RFC3339), i.Summary}
		for j := range cells {
			cells[j] = term.Line(cells[j])
		}
		a.printf("%s\n", strings.Join(cells, "\t"))
	}
}

func (a *App) issueTable(issues []jira.Issue, people bool) {
	st := a.style()
	header := []string{"KEY", "TYPE", "STATUS", "PRIORITY", "UPDATED", "SUMMARY"}
	if people {
		header = slices.Insert(header, 4, "ASSIGNEE")
	}
	var rows [][]term.Cell
	for _, i := range issues {
		row := []term.Cell{{Text: i.Key, Style: st.Bold}, {Text: i.Type}, {Text: i.Status, Style: statusStyle(st, i.StatusCategory)},
			{Text: value(i.Priority)}, {Text: term.Age(a.Now(), i.Updated), Style: st.Dim}, {Text: i.Summary}}
		if people {
			row = slices.Insert(row, 4, term.Cell{Text: name(i.Assignee)})
		}
		rows = append(rows, row)
	}
	term.Table(a.Out, st, a.Width, header, rows)
}

func statusStyle(st term.Style, category string) func(string) string {
	switch category {
	case "in-progress":
		return st.Yellow
	case "done":
		return st.Green
	}
	return st.Cyan
}

func (o *listOptions) build(ctx context.Context, c *jira.Client, project string) (string, error) {
	var parts []string
	add := func(format string, args ...any) { parts = append(parts, fmt.Sprintf(format, args...)) }
	if o.parent != "" {
		add("parent = %s", quote(o.parent))
	} else if project != "" { // a parent's issues can be in other projects
		add("project = %s", quote(project))
	}
	switch o.assignee {
	case "me":
		add("assignee = currentUser()")
	case "none":
		add("assignee IS EMPTY")
	case "any":
	default:
		u, err := findUser(ctx, c, o.assignee)
		if err != nil {
			return "", err
		}
		add("assignee = %s", quote(u.ID))
	}
	// Asking for a status is enough to say whether finished issues are wanted.
	if !o.all && len(o.statuses) == 0 {
		add("statusCategory != Done")
	}
	if len(o.statuses) > 0 {
		add("status IN (%s)", quoteAll(o.statuses))
	}
	if len(o.types) > 0 {
		add("issuetype IN (%s)", quoteAll(o.types))
	}
	for _, l := range o.labels {
		add("labels = %s", quote(l))
	}
	if o.search != "" {
		add("text ~ %s", quote(o.search))
	}
	if len(parts) == 0 { // Jira refuses this
		return "", usagef("that would list every issue on %s; narrow it down with --project or another filter", c.Host)
	}
	return strings.Join(parts, " AND ") + " ORDER BY updated DESC", nil
}

func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

func quoteAll(list []string) string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = quote(s)
	}
	return strings.Join(out, ", ")
}

func findUser(ctx context.Context, c *jira.Client, query string) (jira.User, error) {
	found, err := c.FindUsers(ctx, query)
	if err != nil {
		return jira.User{}, err
	}
	return pickUser(found, query, c.Host)
}

// pickUser needs exactly one match, or one whose name or email is exactly what was asked for.
func pickUser(found []jira.User, query, host string) (jira.User, error) {
	var exact []jira.User
	for _, u := range found {
		if strings.EqualFold(u.Name, query) || strings.EqualFold(u.Email, query) {
			exact = append(exact, u)
		}
	}
	if len(exact) == 1 {
		return exact[0], nil
	}
	switch len(found) {
	case 0:
		return jira.User{}, errorf("nobody matches %q on %s", query, host)
	case 1:
		return found[0], nil
	}
	names := make([]string, len(found))
	for i, u := range found {
		names[i] = u.Name
		if u.Email != "" {
			names[i] += " (" + u.Email + ")"
		}
	}
	return jira.User{}, errorf("%q matches several people; use a full name or email:\n  %s", query, strings.Join(names, "\n  "))
}

func (a *App) issueViewCmd() *cobra.Command {
	var web, allComments bool
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "view [<issue>]",
		Short: "Show an issue and its comments",
		Long: `Show an issue and its comments.

<issue> is a key such as ABC-123, a number in the current project, or the issue's
address. Without one, it's the issue named in the current git branch, such as
feat/ABC-123-new-login.`,
		Example: `  jira issue view ABC-123
  jira issue view
  jira issue view ABC-123 --jq ".fields"`,
		Args: args(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := j.check(); err != nil {
				return err
			}
			arg := ""
			if len(args) > 0 {
				arg = args[0]
			}
			return explain(a.issueView(cmd.Context(), arg, web, allComments, &j))
		},
	}
	cmd.Flags().BoolVarP(&web, "web", "w", false, "open it in the browser")
	cmd.Flags().BoolVar(&allComments, "all-comments", false, "show every comment, not just the newest 5")
	j.add(cmd)
	return cmd
}

func (a *App) issueView(ctx context.Context, arg string, web, allComments bool, j *jsonFlags) error {
	s, err := a.session(ctx)
	if err != nil {
		return err
	}
	c, key, err := s.issue(ctx, arg)
	if err != nil {
		return err
	}
	if web {
		return a.OpenURL(c.BrowseURL(key))
	}
	comments := 5
	if allComments || j.on() {
		comments = -1
	}
	d, err := c.Issue(ctx, key, comments)
	if err != nil {
		return missing(err, c, key)
	}
	if d.Level >= 1 || d.Subtasks > 0 {
		if d.Children, _, err = c.Children(ctx, key, 100); err != nil {
			return err
		}
	}
	if j.on() {
		return a.printJSON(ctx, j, d)
	}
	a.printIssue(d)
	return nil
}

func (a *App) printIssue(d *jira.Detail) {
	st := a.style()
	a.printf("%s  %s\n", st.Bold(d.Key), st.Bold(term.Line(d.Summary)))
	a.printf("%s\n\n", st.Dim(d.URL))

	rows := [][2]string{{"Status", statusStyle(st, d.StatusCategory)(term.Line(d.Status))}, {"Type", d.Type}, {"Priority", value(d.Priority)},
		{"Assignee", name(d.Assignee)}, {"Reporter", name(d.Reporter)}}
	if d.Assignee == nil {
		rows[3][1] = "nobody"
	}
	if d.Parent != nil {
		rows = append(rows, [2]string{"Parent", d.Parent.Key + " " + d.Parent.Summary})
	}
	rows = append(rows, [2]string{"Labels", strings.Join(d.Labels, ", ")}, [2]string{"Due", value(d.Due)}, [2]string{"Time", timeText(d.Time)},
		[2]string{"Watchers", watchText(d.Watchers, d.Watching)},
		[2]string{"Created", term.Age(a.Now(), d.Created)}, [2]string{"Updated", term.Age(a.Now(), d.Updated)})
	var long [][2]string
	for _, n := range slices.Sorted(maps.Keys(d.Fields)) {
		v := show(d.Fields[n])
		if strings.Contains(v, "\n") || len(v) > 100 {
			long = append(long, [2]string{n, v})
		} else {
			rows = append(rows, [2]string{n, v})
		}
	}
	width := 0
	for i, r := range rows {
		rows[i][0] = term.Line(r[0])
		if r[1] != "" {
			width = max(width, len([]rune(rows[i][0])))
		}
	}
	for i, r := range rows {
		if r[1] == "" {
			continue
		}
		v := r[1]
		if i > 0 { // the first is already clean, and coloured
			v = term.Line(v)
		}
		a.printf("%s%s  %s\n", st.Dim(r[0]), strings.Repeat(" ", width-len([]rune(r[0]))), v)
	}

	if d.Description != "" {
		a.printf("\n%s\n", term.Clean(d.Description))
	}
	for _, r := range long {
		a.printf("\n%s\n%s\n", st.Bold(term.Line(r[0])), term.Clean(r[1]))
	}
	if len(d.Children) > 0 {
		title := "Sub-tasks"
		if d.Level >= 1 {
			title = "Issues in this epic"
		}
		done := 0
		var rows [][]term.Cell
		for _, i := range d.Children {
			if i.StatusCategory == "done" {
				done++
			}
			rows = append(rows, []term.Cell{{Text: i.Key, Style: st.Bold}, {Text: i.Status, Style: statusStyle(st, i.StatusCategory)},
				{Text: name(i.Assignee)}, {Text: i.Summary}})
		}
		a.printf("\n%s\n", st.Bold(fmt.Sprintf("%s, %d of %d done", title, done, len(d.Children))))
		term.Rows(a.Out, st, a.Width, "  ", rows)
	}
	if len(d.Attachments) > 0 {
		var rows [][]term.Cell
		for _, at := range d.Attachments {
			rows = append(rows, []term.Cell{{Text: at.Name}, {Text: size(at.Size), Style: st.Dim}, {Text: name(at.Author)},
				{Text: term.Age(a.Now(), at.Created), Style: st.Dim}})
		}
		a.printf("\n%s\n", st.Bold("Attachments"))
		term.Rows(a.Out, st, a.Width, "  ", rows)
	}
	if len(d.Links) > 0 {
		var rows [][]term.Cell
		for _, l := range d.Links {
			rows = append(rows, []term.Cell{{Text: l.Relation, Style: st.Dim}, {Text: l.Key, Style: st.Bold},
				{Text: l.Status, Style: statusStyle(st, l.StatusCategory)}, {Text: l.Summary}})
		}
		a.printf("\n%s\n", st.Bold("Links"))
		term.Rows(a.Out, st, a.Width, "  ", rows)
	}
	if len(d.Comments) == 0 {
		return
	}
	a.printf("\n%s\n", st.Bold(plural(d.CommentCount, "comment")))
	if n := d.CommentCount - len(d.Comments); n > 0 {
		a.printf("%s\n", st.Dim(plural(n, "earlier comment")+"; see them with --all-comments"))
	}
	for _, c := range d.Comments {
		a.printf("\n%s %s\n%s\n", st.Bold(term.Line(c.Author.Name)), st.Dim(term.Age(a.Now(), c.Created)), term.Clean(c.Body))
	}
}

// show writes a custom field's value as text.
func show(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		if v {
			return "yes"
		}
		return "no"
	case []any:
		parts := make([]string, len(v))
		for i, e := range v {
			parts[i] = show(e)
		}
		return strings.Join(parts, ", ")
	}
	return fmt.Sprint(v)
}

func value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func name(u *jira.User) string {
	if u == nil {
		return ""
	}
	return u.Name
}
