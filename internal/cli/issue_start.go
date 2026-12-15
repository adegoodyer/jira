package cli

import (
	"context"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"github.com/spf13/cobra"
	"golang.org/x/text/unicode/norm"

	"github.com/adegoodyer/jira/internal/gitrepo"
	"github.com/adegoodyer/jira/internal/jira"
)

const defaultBranch = "{type}/{key}-{summary}"

var placeholder = regexp.MustCompile(`\{[^{}]*\}`)

func checkTemplate(t string) error {
	for _, p := range placeholder.FindAllString(t, -1) {
		if p != "{type}" && p != "{key}" && p != "{summary}" {
			return usagef("%s isn't something a branch name can have; there's {type}, {key} and {summary}", p)
		}
	}
	if !strings.Contains(t, "{key}") {
		return usagef("a branch name needs {key}, as that's how Jira links the branch to the issue")
	}
	return nil
}

// branchName names the branch for an issue. Jira links a branch to an issue whose key
// is in its name, in capitals.
func branchName(template, kind, key, summary string) string {
	if template == "" {
		template = defaultBranch
	}
	prefix := "feat"
	if strings.EqualFold(kind, "bug") {
		prefix = "fix"
	}
	name := strings.NewReplacer("{type}", prefix, "{key}", key, "{summary}", slug(summary, 40)).Replace(template)
	name = regexp.MustCompile(`([-_./])[-_./]+`).ReplaceAllString(name, "$1")
	return strings.Trim(name, "-_./")
}

// slug turns a summary into lower-case words joined by dashes, at most max long.
func slug(s string, max int) string {
	var b strings.Builder
	dash := false
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		switch {
		case unicode.Is(unicode.Mn, r): // the accent on an é
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
		default:
			dash = true
		}
	}
	out := b.String()
	for len(out) > max {
		i := strings.LastIndexByte(out[:max+1], '-')
		if i <= 0 {
			return out[:max]
		}
		out = out[:i]
	}
	return out
}

func (a *App) issueBranchNameCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "branch-name [<issue>]",
		Short: "Print the name of the git branch for an issue",
		Long: `Print the name of the git branch for an issue, such as feat/ABC-123-new-login.
Set how it's made with: jira config set branch
` + whichIssue,
		Example: `  jira issue branch-name ABC-123
  git switch -c "$(jira issue branch-name ABC-123)"
  bb branch create "$(jira issue branch-name ABC-123)"`,
		Args: args(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			arg := ""
			if len(args) > 0 {
				arg = args[0]
			}
			ctx := cmd.Context()
			s, c, key, err := a.open(ctx, arg)
			if err != nil {
				return explain(err)
			}
			src, err := c.Source(ctx, key)
			if err != nil {
				return explain(missing(err, c, key))
			}
			a.printf("%s\n", branchName(s.setting(ctx, "branch"), src.Type, key, src.Summary))
			return nil
		},
	}
}

func (a *App) issueStartCmd() *cobra.Command {
	var status string
	var noBranch bool
	cmd := &cobra.Command{
		Use:   "start [<issue>]",
		Short: "Assign an issue to you, move it to in progress, and make its git branch",
		Long: `Start work on an issue: assign it to you, move it to In Progress, and make its git
branch, or switch to the branch if it's there already.

A workflow without an In Progress status goes to its only other status that counts
as in progress. If there are several, it asks, or use --status.

The branch is named as jira issue branch-name says. To make it some other way, such
as from the latest main on your remote, set a command:

  jira config set branch-command "git switch -c {branch} origin/main"
` + whichIssue,
		Example: `  jira issue start ABC-123
  jira issue start ABC-123 --status "In Development"`,
		Args: args(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			arg := ""
			if len(args) > 0 {
				arg = args[0]
			}
			s, c, key, err := a.open(cmd.Context(), arg)
			if err != nil {
				return explain(err)
			}
			return explain(a.start(cmd.Context(), s, c, key, status, noBranch))
		},
	}
	cmd.Flags().StringVarP(&status, "status", "s", "", "move it to this status, rather than the one that means in progress")
	cmd.Flags().BoolVar(&noBranch, "no-branch", false, "don't make a branch")
	return cmd
}

func (a *App) start(ctx context.Context, s *session, c *jira.Client, key, status string, noBranch bool) error {
	src, err := c.Source(ctx, key)
	if err != nil {
		return missing(err, c, key)
	}
	// Work out every change before making any.
	var move *jira.Transition
	if status != "" || src.StatusCategory != "in-progress" {
		if move, err = a.inProgress(ctx, c, key, src, status); err != nil {
			return err
		}
	}
	name := branchName(s.setting(ctx, "branch"), src.Type, key, src.Summary)
	if !noBranch && !gitrepo.ValidBranch(ctx, name) {
		return errorf("git won't accept %q as a branch name; change how it's made with: jira config set branch", name)
	}
	me, err := c.Myself(ctx)
	if err != nil {
		return err
	}
	if src.Assignee != nil && src.Assignee.ID == me.ID {
		a.notef("%s is already assigned to you", key)
	} else if err := c.Assign(ctx, key, me.ID); err != nil {
		return err
	} else {
		a.done("%s is assigned to %s", key, me.Name)
	}
	switch {
	case move != nil:
		if err := a.moveTo(ctx, s, c, key, src.Status, move, nil, ""); err != nil {
			return err
		}
	case src.StatusCategory == "in-progress" && status == "":
		a.notef("%s is already %s", key, src.Status)
	}
	if noBranch {
		return nil
	}
	if err := a.makeBranch(ctx, s, key, name); err != nil {
		return errorf("%s is started, but the branch wasn't made: %w\nTo try again: jira issue start %s", key, err, key)
	}
	return nil
}

// inProgress finds the transition to make, or nil when there's none to an in-progress status.
func (a *App) inProgress(ctx context.Context, c *jira.Client, key string, src jira.Source, status string) (*jira.Transition, error) {
	all, err := c.Transitions(ctx, key)
	if err != nil {
		return nil, err
	}
	if status != "" {
		var statuses []string
		for _, t := range all {
			if !slices.Contains(statuses, t.To) {
				statuses = append(statuses, t.To)
			}
		}
		return a.pickTransition(all, key, src.Status, status, statuses)
	}
	var found []jira.Transition
	var names []string
	for _, t := range all {
		if t.Category == "in-progress" && !slices.Contains(names, t.To) {
			found, names = append(found, t), append(names, t.To)
		}
	}
	if i := slices.IndexFunc(found, func(t jira.Transition) bool { return strings.EqualFold(t.To, "In Progress") }); i >= 0 {
		return &found[i], nil // others, such as In Review, usually come later
	}
	switch {
	case len(found) == 0:
		a.notef("From %s there's no status that means in progress, so %s stays %s", src.Status, key, src.Status)
		return nil, nil
	case len(found) == 1:
		return &found[0], nil
	case a.Prompt == nil:
		return nil, usagef("from %s, these all mean in progress: %s\nPick one with --status", src.Status, strings.Join(names, ", "))
	}
	i, err := a.Prompt.Choose("Move "+key+" to", names)
	if err != nil {
		return nil, err
	}
	return &found[i], nil
}

// makeBranch makes the branch, or switches to it, with git or the command set for it.
func (a *App) makeBranch(ctx context.Context, s *session, key, name string) error {
	if command := s.setting(ctx, "branch-command"); command != "" {
		return a.runBranchCommand(ctx, command, key, name)
	}
	repo := a.repo()
	if !repo.Exists(ctx) {
		a.notef("This is not a git repository, so no branch was made; it would be %s", name)
		return nil
	}
	if repo.HasBranch(ctx, name) {
		if err := repo.Switch(ctx, name, false); err != nil {
			return err
		}
		a.done("Back on %s", name)
	} else {
		if err := repo.Switch(ctx, name, true); err != nil {
			return err
		}
		a.done("On a new branch: %s", name)
	}
	a.printf("%s\n", name)
	return nil
}

func (a *App) runBranchCommand(ctx context.Context, command, key, name string) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		parts := strings.Fields(command)
		for i, p := range parts {
			parts[i] = strings.NewReplacer("{branch}", name, "{key}", key).Replace(p)
		}
		cmd = exec.CommandContext(ctx, parts[0], parts[1:]...)
	} else {
		quote := func(v string) string { return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'" }
		cmd = exec.CommandContext(ctx, "sh", "-c", strings.NewReplacer("{branch}", quote(name), "{key}", quote(key)).Replace(command))
	}
	cmd.Dir, cmd.Stdout, cmd.Stderr = a.Dir, a.Err, a.Err // standard output is for the branch's name
	if err := cmd.Run(); err != nil {
		return errorf("%s failed: %v", command, err)
	}
	a.done("Made the branch %s with: %s", name, command)
	a.printf("%s\n", name)
	return nil
}
