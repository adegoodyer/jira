package cli

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/adf"
	"github.com/adegoodyer/jira/internal/jira"
)

func (a *App) issueLinkCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "link [<issue>] <relation> <issue>",
		Short: "Link two issues, such as ABC-1 blocks ABC-2",
		Long: `Link two issues. <relation> is how the first relates to the second, as Jira
words it: blocks, is blocked by, relates to, duplicates and so on, or enough of
it to tell which. Without the first issue, it's the one named in the current git
branch.`,
		Example: `  jira issue link ABC-1 blocks ABC-2
  jira issue link ABC-1 "is blocked by" ABC-2
  jira issue link relates ABC-7`,
		Args: args(2, 3),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 2 {
				args = append([]string{""}, args...)
			}
			return explain(a.issueLink(cmd.Context(), args[0], args[1], args[2]))
		},
	}
}

// pair works out two issues, which have to be on one site.
func (s *session) pair(ctx context.Context, first, second string) (*jira.Client, string, string, error) {
	c, key, err := s.issue(ctx, first)
	if err != nil {
		return nil, "", "", err
	}
	oc, other, err := s.issue(ctx, second)
	switch {
	case err != nil:
		return nil, "", "", err
	case oc.Host != c.Host:
		return nil, "", "", usagef("%s and %s are on different sites", key, other)
	case key == other:
		return nil, "", "", usagef("can't link %s to itself", key)
	}
	return c, key, other, nil
}

func (a *App) issueLink(ctx context.Context, first, relation, second string) error {
	s, err := a.session(ctx)
	if err != nil {
		return err
	}
	c, key, other, err := s.pair(ctx, first, second)
	if err != nil {
		return err
	}
	types, err := c.LinkTypes(ctx)
	if err != nil {
		return err
	}
	kind, forward, err := matchRelation(types, relation)
	if err != nil {
		return err
	}
	phrase := kind.Inward
	if forward {
		phrase = kind.Outward
	}
	links, err := c.Links(ctx, key)
	if err != nil {
		return missing(err, c, key)
	}
	if slices.ContainsFunc(links, func(l jira.IssueLink) bool { return l.Key == other && l.Type == kind.Name && l.Relation == phrase }) {
		a.notef("%s %s %s", key, with("already", phrase), other)
		return nil
	}
	from, to := key, other
	if !forward {
		from, to = other, key
	}
	if err := c.Link(ctx, kind, from, to); err != nil {
		return err
	}
	a.done("%s %s %s", key, phrase, other)
	return nil
}

// matchRelation finds the link type for how one issue relates to another, and
// whether it's that type's outward way, as in "blocks", or its inward one.
func matchRelation(types []jira.LinkType, relation string) (jira.LinkType, bool, error) {
	r := strings.ToLower(strings.Join(strings.Fields(relation), " "))
	type way struct {
		kind    jira.LinkType
		forward bool
		phrase  string
	}
	var all []way
	for _, t := range types {
		all = append(all, way{t, true, t.Outward})
		if !strings.EqualFold(t.Inward, t.Outward) {
			all = append(all, way{t, false, t.Inward})
		}
	}
	for _, w := range all {
		if strings.EqualFold(w.phrase, r) || w.forward && strings.EqualFold(w.kind.Name, r) {
			return w.kind, w.forward, nil
		}
	}
	var found []way
	var phrases, starting []string
	for _, w := range all {
		phrases = append(phrases, w.phrase)
		if strings.HasPrefix(strings.ToLower(w.phrase), r) {
			found, starting = append(found, w), append(starting, w.phrase)
		}
	}
	switch len(found) {
	case 0:
		return jira.LinkType{}, false, usagef("there's no link %q; there's %s", relation, strings.Join(phrases, ", "))
	case 1:
		return found[0].kind, found[0].forward, nil
	}
	return jira.LinkType{}, false, usagef("%q could be %s", relation, orList(starting))
}

func (a *App) issueUnlinkCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "unlink [<issue>] <issue>",
		Short: "Remove the links between two issues",
		Long: `Remove every link between two issues. Without the first issue, it's the one
named in the current git branch.`,
		Example: `  jira issue unlink ABC-1 ABC-2`,
		Args:    args(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				args = append([]string{""}, args...)
			}
			return explain(a.issueUnlink(cmd.Context(), args[0], args[1]))
		},
	}
}

func (a *App) issueUnlink(ctx context.Context, first, second string) error {
	s, err := a.session(ctx)
	if err != nil {
		return err
	}
	c, key, other, err := s.pair(ctx, first, second)
	if err != nil {
		return err
	}
	links, err := c.Links(ctx, key)
	if err != nil {
		return missing(err, c, key)
	}
	links = slices.DeleteFunc(links, func(l jira.IssueLink) bool { return l.Key != other })
	if len(links) == 0 {
		return errorf("%s isn't linked to %s", key, other)
	}
	for _, l := range links {
		if err := c.Unlink(ctx, l.ID); err != nil {
			return err
		}
		a.done("%s %s %s", key, with("no longer", l.Relation), other)
	}
	return nil
}

func (a *App) issueWatchCmd() *cobra.Command {
	var user string
	cmd := &cobra.Command{
		Use:   "watch [<issue>...]",
		Short: "Watch issues, to be told when they change",
		Long: `Watch issues, so Jira tells you when they change. --user adds someone else.
Without an issue, it's the one named in the current git branch.`,
		Example: `  jira issue watch ABC-1 ABC-2
  jira issue watch ABC-1 --user "Bob Stone"`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return explain(a.issueWatch(cmd.Context(), args, user, true))
		},
	}
	cmd.Flags().StringVarP(&user, "user", "u", "", "someone else, by part of their `name` or email")
	return cmd
}

func (a *App) issueUnwatchCmd() *cobra.Command {
	var user string
	cmd := &cobra.Command{
		Use:   "unwatch [<issue>...]",
		Short: "Stop watching issues",
		Long: `Stop watching issues. --user takes someone else off. Without an issue, it's the
one named in the current git branch.`,
		Example: `  jira issue unwatch ABC-1`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return explain(a.issueWatch(cmd.Context(), args, user, false))
		},
	}
	cmd.Flags().StringVarP(&user, "user", "u", "", "someone else, by part of their `name` or email")
	return cmd
}

func (a *App) issueWatch(ctx context.Context, args []string, user string, watch bool) error {
	s, err := a.session(ctx)
	if err != nil {
		return err
	}
	c, keys, err := s.issues(ctx, args)
	if err != nil {
		return err
	}
	var who jira.User
	if user != "" {
		if who, err = findUser(ctx, c, user); err != nil {
			return err
		}
	} else if !watch { // taking yourself off needs your ID
		if who, err = c.Myself(ctx); err != nil {
			return err
		}
	}
	for _, key := range keys {
		if watch {
			err = c.Watch(ctx, key, who.ID)
		} else {
			err = c.Unwatch(ctx, key, who.ID)
		}
		if err != nil {
			return missing(err, c, key)
		}
	}
	switch {
	case user == "" && watch:
		a.done("Watching %s", keyList(keys))
	case user == "":
		a.done("Stopped watching %s", keyList(keys))
	case watch:
		a.done("%s is watching %s", who.Name, keyList(keys))
	default:
		a.done("%s isn't watching %s any more", who.Name, keyList(keys))
	}
	return nil
}

func (a *App) issueLogCmd() *cobra.Command {
	var comment, started, remaining string
	cmd := &cobra.Command{
		Use:   "log [<issue>] <time>",
		Short: "Log time spent on an issue",
		Long: `Log time spent on an issue, such as 1h 30m, 2d or 45m. Jira takes it off the
estimate of what's left, unless --remaining gives a new one. Without an issue,
it's the one named in the current git branch.`,
		Example: `  jira issue log ABC-123 "1h 30m" --comment "Fixed the timeout"
  jira issue log 2h --started "2026-12-14 09:00"
  jira issue log ABC-123 3h --remaining 1d`,
		Args: args(0, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			arg, value, hasValue := splitArgs(args)
			if !hasValue {
				return usagef("how long? Give a time such as 1h 30m")
			}
			w := jira.Work{Started: a.Now()}
			var err error
			if w.Spent, err = parseTime(value); err != nil {
				return err
			}
			if w.Spent == "" {
				return usagef("log more than no time")
			}
			if remaining != "" {
				if w.Remaining, err = parseTime(remaining); err != nil {
					return usagef("--remaining: %v", err)
				}
				if w.Remaining == "" {
					w.Remaining = "0m"
				}
			}
			if started != "" {
				if w.Started, err = a.parseDate("--started", started); err != nil {
					return err
				}
			}
			if comment != "" {
				if w.Comment, err = adf.FromMarkdown(comment); err != nil {
					return err
				}
			}
			return explain(a.issueLog(cmd.Context(), arg, w))
		},
	}
	cmd.Flags().StringVarP(&comment, "comment", "c", "", "what it was spent on, in Markdown")
	cmd.Flags().StringVar(&started, "started", "", "when the work started, such as 2026-12-31 09:00; now unless given")
	cmd.Flags().StringVar(&remaining, "remaining", "", "the new estimate of what's left, such as 1d")
	return cmd
}

func (a *App) issueLog(ctx context.Context, arg string, w jira.Work) error {
	_, c, key, err := a.open(ctx, arg)
	if err != nil {
		return err
	}
	if err := c.LogWork(ctx, key, w); err != nil {
		return missing(err, c, key)
	}
	a.done("Logged %s on %s", w.Spent, key)
	return nil
}

var (
	timePattern = regexp.MustCompile(`^\s*([0-9]+(\.[0-9]+)?\s*[wdhm]\s*)+$`)
	timePart    = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*([wdhm])`)
)

// parseTime reads a time in Jira's format, and writes it the way Jira does: 1h 30m.
// It's "" for no time at all.
func parseTime(v string) (string, error) {
	if !timePattern.MatchString(strings.ToLower(v)) {
		return "", usagef("%q isn't a time; use one such as 1h 30m, 2d or 45m", v)
	}
	var parts []string
	for _, m := range timePart.FindAllStringSubmatch(strings.ToLower(v), -1) {
		if n, _ := strconv.ParseFloat(m[1], 64); n > 0 {
			parts = append(parts, m[1]+m[2])
		}
	}
	return strings.Join(parts, " "), nil
}

// with puts a word such as "already" into a relation: "already blocks", but "is
// already blocked by".
func with(word, relation string) string {
	if rest, ok := strings.CutPrefix(relation, "is "); ok {
		return "is " + word + " " + rest
	}
	return word + " " + relation
}

// timeText says how an issue's time stands, as in "1h logged, 3h left of 4h".
func timeText(t *jira.Time) string {
	if t == nil {
		return ""
	}
	var parts []string
	if t.Spent != "" && t.Spent != "0m" {
		parts = append(parts, t.Spent+" logged")
	}
	left := ""
	if t.Remaining != "" && (len(parts) > 0 || t.Remaining != t.Estimate) {
		left = t.Remaining + " left"
	}
	switch {
	case left != "" && t.Estimate != "":
		parts = append(parts, left+" of "+t.Estimate)
	case left != "":
		parts = append(parts, left)
	case t.Estimate != "":
		parts = append(parts, t.Estimate+" estimated")
	}
	return strings.Join(parts, ", ")
}

// watchText says who's watching, briefly.
func watchText(n int, you bool) string {
	switch {
	case n == 0:
		return ""
	case you && n == 1:
		return "you"
	case you:
		return fmt.Sprintf("%d, you too", n)
	}
	return strconv.Itoa(n)
}
