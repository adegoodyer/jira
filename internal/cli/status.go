package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/jira"
	"github.com/adegoodyer/jira/internal/term"
)

// status is what --json prints, so its names have to stay the same between releases.
type status struct {
	Branch     *jira.Issue  `json:"branch"`
	InProgress []jira.Issue `json:"inProgress"`
	UpNext     struct {
		// By is sprint when they're the to-dos in an open sprint, and priority when there are none.
		By     string       `json:"by"`
		Issues []jira.Issue `json:"issues"`
	} `json:"upNext"`
	Attention []attention  `json:"attention"`
	Changed   []jira.Issue `json:"changed"`
}

type attention struct {
	jira.Issue
	Reason string `json:"reason"`
}

// siteStatus is one site's part of the status, before issues shown elsewhere are taken out.
type siteStatus struct {
	host                                 string
	inProgress, next, attention, changed []jira.Issue
	bySprint                             bool
	err                                  error
}

func (a *App) statusCmd() *cobra.Command {
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show what needs you, on every site",
		Long: `Show what needs you, on every site you're logged in to:

  On this branch           the issue the current git branch is named after
  In progress              yours that are under way
  Up next                  your to-dos in an open sprint, or your most important ones
  Needs attention          yours that are overdue, due within 3 days, or flagged
  Changed in the last day  ones you reported or watch, and someone else has, but you
                           haven't. One you both have isn't shown

Each issue is shown once, and parts with nothing in them aren't shown.

When the output isn't a terminal, each line is tab-separated: the part (branch,
in-progress, up-next, attention or changed), key, status or reason, and summary.`,
		Example: `  jira status
  jira status --site example
  jira status --jq '.attention[].key'`,
		Args: args(0, 0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := j.check(); err != nil {
				return err
			}
			return a.status(cmd.Context(), &j)
		},
	}
	j.add(cmd)
	return cmd
}

func (a *App) status(ctx context.Context, j *jsonFlags) error {
	s, err := a.session(ctx)
	if err != nil {
		return explain(err)
	}
	project := ""
	if a.projectFlag != "" {
		project = strings.ToUpper(a.projectFlag)
	}
	clients, err := s.everySite(ctx, project)
	if err != nil {
		return explain(err)
	}
	parts := make([]siteStatus, len(clients))
	var wg sync.WaitGroup
	for i, c := range clients {
		wg.Go(func() { parts[i] = siteStatusOf(ctx, c, project) })
	}
	var out status
	var branchSite string
	if key, err := s.branchIssue(ctx); err == nil {
		if c, err := s.forProject(ctx, projectOf(key)); err == nil {
			if found, _, err := c.Search(ctx, "key = "+quote(key), 1); err == nil && len(found) == 1 {
				out.Branch, branchSite = &found[0], c.Host
			}
		}
	}
	wg.Wait()

	// An issue goes under the first of these it's in.
	shown := map[string]bool{}
	if out.Branch != nil {
		shown[branchSite+" "+out.Branch.Key] = true
	}
	fresh := func(host string, issues []jira.Issue) []jira.Issue {
		out := []jira.Issue{}
		for _, i := range issues {
			if !shown[host+" "+i.Key] {
				shown[host+" "+i.Key] = true
				out = append(out, i)
			}
		}
		return out
	}
	out.InProgress, out.UpNext.Issues, out.Attention, out.Changed = []jira.Issue{}, []jira.Issue{}, []attention{}, []jira.Issue{}
	out.UpNext.By = "sprint"
	var failed []string
	for _, p := range parts {
		if p.err != nil {
			failed = append(failed, fmt.Sprintf("couldn't check %s: %v", p.host, explain(p.err)))
			continue
		}
		for _, i := range fresh(p.host, p.attention) {
			out.Attention = append(out.Attention, attention{i, reason(i, a.Now())})
		}
		out.InProgress = append(out.InProgress, fresh(p.host, p.inProgress)...)
		out.UpNext.Issues = append(out.UpNext.Issues, fresh(p.host, p.next)...)
		if !p.bySprint && len(p.next) > 0 {
			out.UpNext.By = "priority"
		}
		out.Changed = append(out.Changed, fresh(p.host, p.changed)...)
	}

	switch {
	case j.on():
		err = a.printJSON(ctx, j, out)
	case a.OutTTY:
		a.printStatus(out, len(clients) > 1)
	default:
		a.printStatusLines(out)
	}
	if err != nil {
		return err
	}
	if len(failed) > 0 {
		return errorf("%s", strings.Join(failed, "\n"))
	}
	return nil
}

// everySite returns a client for each site to look at: one, with --site, a project or
// JIRA_TOKEN, and otherwise all of them.
func (s *session) everySite(ctx context.Context, project string) ([]*jira.Client, error) {
	if s.env != nil || s.app.siteFlag != "" || project != "" {
		c, err := s.forProject(ctx, project)
		return []*jira.Client{c}, err
	}
	var out []*jira.Client
	for _, site := range s.cfg.Sites {
		c, err := s.client(site)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func siteStatusOf(ctx context.Context, c *jira.Client, project string) (out siteStatus) {
	out.host = c.Host
	mine := "assignee = currentUser()"
	if project != "" {
		mine = "project = " + quote(project) + " AND " + mine
	}
	// first returns what the first query that Jira understands finds. Not every site has
	// sprints or the Flagged field, and a query that uses them fails there.
	first := func(limit int, queries ...string) ([]jira.Issue, int, error) {
		var err error
		for i, q := range queries {
			var found []jira.Issue
			if found, _, err = c.Search(ctx, q, limit); err == nil {
				return found, i, nil
			}
			if !jira.IsQueryError(err) {
				return nil, 0, err // not the query's fault
			}
		}
		return nil, 0, err
	}
	var which int
	if out.attention, _, out.err = first(10,
		mine+` AND statusCategory != Done AND (duedate <= 3d OR Flagged is not EMPTY) ORDER BY duedate ASC`,
		mine+` AND statusCategory != Done AND duedate <= 3d ORDER BY duedate ASC`); out.err != nil {
		return out
	}
	if out.inProgress, _, out.err = first(10, mine+` AND statusCategory = "In Progress" ORDER BY updated DESC`); out.err != nil {
		return out
	}
	if out.next, which, out.err = first(5, mine+` AND statusCategory = "To Do" AND sprint in openSprints() ORDER BY Rank ASC`); out.err == nil && len(out.next) > 0 {
		out.bySprint = which == 0
	} else if out.next, _, out.err = first(5, mine+` AND statusCategory = "To Do" ORDER BY priority DESC, updated DESC`); out.err != nil {
		return out
	}
	in := ""
	if project != "" {
		in = "project = " + quote(project) + " AND "
	}
	me, err := c.Myself(ctx)
	if err != nil {
		out.err = err
		return out
	}
	recent := ` AND updated >= -1d AND (assignee != currentUser() OR assignee IS EMPTY)`
	notMine := ` AND NOT issue in updatedBy(` + quote(me.ID) + `, "-1d")` // updatedBy can't take currentUser()
	order := ` ORDER BY updated DESC`
	watched := in + `(reporter = currentUser() OR watcher = currentUser())`
	out.changed, _, out.err = first(10, watched+recent+notMine+order, watched+recent+order, in+`reporter = currentUser()`+recent+order)
	return out
}

// reason says why an issue needs attention.
func reason(i jira.Issue, now time.Time) string {
	if i.Due == nil {
		return "flagged"
	}
	due, err := time.ParseInLocation(time.DateOnly, *i.Due, now.Location())
	if err != nil {
		return "flagged"
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch days := int(due.Sub(today).Hours() / 24); {
	case days < 0:
		return "overdue by " + plural(-days, "day")
	case days == 0:
		return "due today"
	case days == 1:
		return "due tomorrow"
	case days <= 3:
		return "due in " + plural(days, "day")
	}
	return "flagged"
}

func (a *App) printStatus(out status, sites bool) {
	st := a.style()
	first := true
	part := func(title string, issues []jira.Issue, cells func(jira.Issue) []term.Cell) {
		if len(issues) == 0 {
			return
		}
		if !first {
			a.printf("\n")
		}
		first = false
		a.printf("%s\n", st.Bold(title))
		var rows [][]term.Cell
		for _, i := range issues {
			row := append([]term.Cell{{Text: i.Key, Style: st.Bold}}, cells(i)...)
			if sites {
				row = slices.Insert(row, 1, term.Cell{Text: shortHost(i.Site), Style: st.Dim})
			}
			rows = append(rows, row)
		}
		term.Rows(a.Out, st, a.Width, "  ", rows)
	}
	statusCell := func(i jira.Issue) term.Cell {
		return term.Cell{Text: i.Status, Style: statusStyle(st, i.StatusCategory)}
	}
	if out.Branch != nil {
		part("On this branch", []jira.Issue{*out.Branch}, func(i jira.Issue) []term.Cell {
			who := name(i.Assignee)
			if who == "" {
				who = "nobody"
			}
			return []term.Cell{statusCell(i), {Text: who}, {Text: i.Summary}}
		})
	}
	part("In progress", out.InProgress, func(i jira.Issue) []term.Cell {
		return []term.Cell{statusCell(i), {Text: term.Age(a.Now(), i.Updated), Style: st.Dim}, {Text: i.Summary}}
	})
	title := "Up next, in the sprint"
	if out.UpNext.By == "priority" {
		title = "Up next, by priority"
	}
	part(title, out.UpNext.Issues, func(i jira.Issue) []term.Cell { return []term.Cell{{Text: value(i.Priority)}, {Text: i.Summary}} })
	reasons := map[string]string{}
	var attn []jira.Issue
	for _, i := range out.Attention {
		reasons[i.Site+" "+i.Key] = i.Reason
		attn = append(attn, i.Issue)
	}
	part("Needs attention", attn, func(i jira.Issue) []term.Cell {
		return []term.Cell{{Text: reasons[i.Site+" "+i.Key], Style: st.Red}, {Text: i.Summary}}
	})
	part("Changed in the last day", out.Changed, func(i jira.Issue) []term.Cell {
		who := name(i.Assignee)
		if who == "" {
			who = "nobody"
		}
		return []term.Cell{{Text: who}, {Text: term.Age(a.Now(), i.Updated), Style: st.Dim}, {Text: i.Summary}}
	})
	if first {
		a.notef("Nothing needs you right now")
	}
}

func (a *App) printStatusLines(out status) {
	line := func(part string, i jira.Issue, detail string) {
		a.printf("%s\t%s\t%s\t%s\n", part, i.Key, term.Line(detail), term.Line(i.Summary))
	}
	if out.Branch != nil {
		line("branch", *out.Branch, out.Branch.Status)
	}
	for _, i := range out.InProgress {
		line("in-progress", i, i.Status)
	}
	for _, i := range out.UpNext.Issues {
		line("up-next", i, i.Status)
	}
	for _, i := range out.Attention {
		line("attention", i.Issue, i.Reason)
	}
	for _, i := range out.Changed {
		line("changed", i, i.Status)
	}
}
