package cli

import (
	"context"
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/jira"
	"github.com/adegoodyer/jira/internal/term"
)

func (a *App) projectCmd() *cobra.Command {
	return group("project", "See and manage projects", a.projectListCmd(), a.projectViewCmd(), a.projectCreateCmd(),
		a.projectEditCmd(), a.projectDeleteCmd(), a.projectRestoreCmd(), a.projectSchemesCmd())
}

func (a *App) projectListCmd() *cobra.Command {
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the projects you can see, on every site",
		Long: `List the projects you can see on every site you're logged in to, or on one with
--site. It also remembers them, so their keys pick the right site.

When the output isn't a terminal, it's tab-separated with no heading: key, name,
team or company managed, type, lead, number of issues, site.`,
		Example: `  jira project list
  jira project list --site example --jq ".[].key"`,
		Args: args(0, 0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := j.check(); err != nil {
				return err
			}
			return explain(a.projectList(cmd.Context(), &j))
		},
	}
	j.add(cmd)
	return cmd
}

func (a *App) projectList(ctx context.Context, j *jsonFlags) error {
	s, err := a.session(ctx)
	if err != nil {
		return err
	}
	clients, err := s.everySite(ctx, "")
	if err != nil {
		return err
	}
	all := []jira.Project{}
	failed := false
	for _, c := range clients {
		found, err := c.Projects(ctx, "")
		if err != nil {
			a.notef("Couldn't check %s: %v", c.Host, explain(err))
			failed = true
			continue
		}
		all = append(all, found...)
		if site := s.cfg.Site(c.Host); site != nil && s.env == nil {
			site.Projects = site.Projects[:0]
			for _, p := range found {
				site.Projects = append(site.Projects, p.Key)
			}
		}
	}
	if s.env == nil {
		if err := s.cfg.Save(); err != nil {
			return err
		}
	}
	switch {
	case j.on():
		err = a.printJSON(ctx, j, all)
	case !a.OutTTY:
		for _, p := range all {
			cells := []string{p.Key, p.Name, p.Managed, p.Type, name(p.Lead), strconv.Itoa(p.Issues), p.Site}
			for i := range cells {
				cells[i] = term.Line(cells[i])
			}
			a.printf("%s\n", strings.Join(cells, "\t"))
		}
	case len(all) == 0:
		a.notef("There are no projects you can see")
	default:
		a.projectTable(all, len(clients) > 1)
	}
	if err == nil && failed {
		err = errReported
	}
	return err
}

func (a *App) projectTable(projects []jira.Project, sites bool) {
	st := a.style()
	header := []string{"KEY", "NAME", "MANAGED", "TYPE", "LEAD", "ISSUES", "UPDATED"}
	if sites {
		header = append(header, "SITE")
	}
	var rows [][]term.Cell
	for _, p := range projects {
		updated := ""
		if p.LastUpdate != nil {
			updated = term.Age(a.Now(), *p.LastUpdate)
		}
		row := []term.Cell{{Text: p.Key, Style: st.Bold}, {Text: p.Name}, {Text: p.Managed}, {Text: p.Type}, {Text: name(p.Lead)},
			{Text: strconv.Itoa(p.Issues)}, {Text: updated, Style: st.Dim}}
		if sites {
			row = append(row, term.Cell{Text: shortHost(p.Site), Style: st.Dim})
		}
		rows = append(rows, row)
	}
	term.Table(a.Out, st, a.Width, header, rows)
}

func (a *App) projectViewCmd() *cobra.Command {
	var web bool
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "view [<project>]",
		Short: "Show a project: its lead, issue types, components and versions",
		Long: `Show a project: who leads it, how it's managed, and its issue types, components
and versions. Without a key, it's the current project.`,
		Example: `  jira project view ABC
  jira project view --jq ".versions[] | select(.released | not) | .name"`,
		Args: args(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := j.check(); err != nil {
				return err
			}
			arg := ""
			if len(args) > 0 {
				arg = args[0]
			}
			return explain(a.projectView(cmd.Context(), arg, web, &j))
		},
	}
	cmd.Flags().BoolVarP(&web, "web", "w", false, "open it in the browser")
	j.add(cmd)
	return cmd
}

func (a *App) projectView(ctx context.Context, key string, web bool, j *jsonFlags) error {
	s, err := a.session(ctx)
	if err != nil {
		return err
	}
	if key = strings.ToUpper(key); key == "" {
		if key = s.project(ctx); key == "" {
			return usagef("which project? Give its key, or set one with: jira config set project <key>")
		}
	}
	c, err := s.forProject(ctx, key)
	if err != nil {
		return err
	}
	d, err := c.Project(ctx, key)
	if err != nil {
		return err
	}
	if web {
		return a.OpenURL(d.URL)
	}
	if j.on() {
		return a.printJSON(ctx, j, d)
	}
	a.printProject(d)
	return nil
}

func (a *App) printProject(d *jira.ProjectDetail) {
	st := a.style()
	a.printf("%s\n%s\n\n", st.Bold(d.Key+"  "+term.Line(d.Name)), st.Dim(d.URL))
	issues := "none"
	if d.Issues > 0 {
		issues = strconv.Itoa(d.Issues)
		if d.LastUpdate != nil {
			issues += ", the latest updated " + term.Age(a.Now(), *d.LastUpdate)
		}
	}
	types := make([]string, len(d.IssueTypes))
	for i, t := range d.IssueTypes {
		types[i] = t.Name
	}
	var rows [][]term.Cell
	for _, r := range [][2]string{{"Managed", d.Managed}, {"Type", d.Type}, {"Lead", name(d.Lead)}, {"Issues", issues},
		{"Issue types", strings.Join(types, ", ")}} {
		if r[1] != "" {
			rows = append(rows, []term.Cell{{Text: r[0], Style: st.Dim}, {Text: r[1]}})
		}
	}
	term.Rows(a.Out, st, a.Width, "", rows)
	if desc := plain(d.Description); desc != "" {
		a.printf("\n%s\n", desc)
	}
	if len(d.Components) > 0 {
		var rows [][]term.Cell
		for _, comp := range d.Components {
			rows = append(rows, []term.Cell{{Text: comp.Name, Style: st.Bold}, {Text: name(comp.Lead)}, {Text: plain(comp.Description), Style: st.Dim}})
		}
		a.printf("\n%s\n", st.Bold("Components"))
		term.Rows(a.Out, st, a.Width, "  ", rows)
	}
	a.printVersions(d.Versions)
}

// printVersions shows what's to be released, in Jira's order, then what's been
// released, newest first. Archived ones are only counted.
func (a *App) printVersions(versions []jira.Version) {
	st := a.style()
	var coming, released [][]term.Cell
	archived := 0
	for _, v := range versions {
		date := value(v.ReleaseDate)
		switch {
		case v.Archived:
			archived++
		case v.Released:
			released = append(released, []term.Cell{{Text: v.Name, Style: st.Bold}, {Text: "released", Style: st.Green}, {Text: date, Style: st.Dim}})
		case v.Overdue:
			coming = append(coming, []term.Cell{{Text: v.Name, Style: st.Bold}, {Text: "overdue", Style: st.Red}, {Text: date}})
		default:
			coming = append(coming, []term.Cell{{Text: v.Name, Style: st.Bold}, {Text: "unreleased", Style: st.Cyan}, {Text: date}})
		}
	}
	slices.Reverse(released)
	if rows := append(coming, released...); len(rows) > 0 {
		a.printf("\n%s\n", st.Bold("Versions"))
		term.Rows(a.Out, st, a.Width, "  ", rows)
	}
	if archived > 0 {
		a.printf("%s\n", st.Dim("  and "+strconv.Itoa(archived)+" archived"))
	}
}

var tags = regexp.MustCompile(`<[^>]*>`)

// plain is text that may have HTML in it, as a project's description can, without it.
func plain(s string) string {
	return strings.TrimSpace(term.Clean(html.UnescapeString(tags.ReplaceAllString(s, ""))))
}
