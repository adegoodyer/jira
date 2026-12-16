// Package cli is the jira command line.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/itchyny/gojq"
	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/config"
	"github.com/adegoodyer/jira/internal/gitrepo"
	"github.com/adegoodyer/jira/internal/jira"
	"github.com/adegoodyer/jira/internal/term"
)

const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
	exitAuth  = 4
)

// App is everything a command needs from the outside, so tests can replace it.
type App struct {
	In       io.Reader
	Out, Err io.Writer
	OutTTY   bool
	ErrTTY   bool
	NoColor  bool
	Width    int
	// Prompt is nil when there's nobody to ask.
	Prompt    Prompter
	Now       func() time.Time
	Getenv    func(string) string
	Dir       string
	Transport http.RoundTripper
	Keyring   config.Keyring
	OpenURL   func(string) error
	// Edit opens text in the person's editor and returns what they save.
	Edit func(context.Context, string) (string, error)
	// TempDir is where text is kept when it couldn't be used; "" is the usual place.
	TempDir string
	Version string

	siteFlag, projectFlag string
}

type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func usagef(format string, args ...any) error { return usageError{fmt.Sprintf(format, args...)} }

type authError struct{ msg string }

func (e authError) Error() string { return e.msg }

func authf(format string, args ...any) error { return authError{fmt.Sprintf(format, args...)} }

// errReported is for a failure that has already been shown.
var errReported = errors.New("reported")

// Run runs one command line and returns the exit code.
func Run(ctx context.Context, a *App, args []string) int {
	a.siteFlag, a.projectFlag = "", ""
	root := a.rootCmd()
	root.SetArgs(args)
	root.SetIn(a.In)
	root.SetOut(a.Out)
	root.SetErr(a.Err)
	err := root.ExecuteContext(ctx)
	if err == nil {
		return exitOK
	}
	if ctx.Err() != nil {
		a.notef("Cancelled")
		return exitError
	}
	if !errors.Is(err, errReported) {
		a.notef("%s %s", a.errStyle().Red("error:"), term.Clean(err.Error()))
	}
	if _, ok := errors.AsType[usageError](err); ok {
		return exitUsage
	}
	if _, ok := errors.AsType[authError](err); ok {
		return exitAuth
	}
	return exitError
}

func (a *App) rootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "jira",
		Short:         "Jira Cloud on the command line",
		Version:       a.Version,
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.ArbitraryArgs,
		RunE:          runGroup,
	}
	root.PersistentFlags().StringVar(&a.siteFlag, "site", "", "Jira site, such as example or example.atlassian.net")
	root.PersistentFlags().StringVarP(&a.projectFlag, "project", "p", "", "project key, such as ABC")
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return usagef("%v\nSee %s --help", err, cmd.CommandPath())
	})
	root.AddCommand(a.apiCmd(), a.authCmd(), a.boardCmd(), a.componentCmd(), a.configCmd(), a.epicCmd(), a.fieldCmd(), a.issueCmd(), a.projectCmd(), a.schemeCmd(), a.screenCmd(), a.sprintCmd(), a.statusCmd(), a.versionCmd(), a.workflowCmd())
	return root
}

// group is a command that only holds others.
func group(use, short string, subs ...*cobra.Command) *cobra.Command {
	cmd := &cobra.Command{Use: use, Short: short, RunE: runGroup}
	cmd.AddCommand(subs...)
	return cmd
}

func runGroup(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return usagef("unknown command %q for %s\nSee %s --help", args[0], cmd.CommandPath(), cmd.CommandPath())
	}
	return cmd.Help()
}

// args checks the number of arguments, as a usage error.
func args(least, most int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) < least || len(args) > most {
			return usagef("usage: %s", cmd.UseLine())
		}
		return nil
	}
}

func (a *App) style() term.Style    { return term.Style(a.OutTTY && !a.NoColor) }
func (a *App) errStyle() term.Style { return term.Style(a.ErrTTY && !a.NoColor) }

func (a *App) repo() gitrepo.Repo { return gitrepo.Repo{Dir: a.Dir} }

// notef writes a message for the person, kept apart from output a script would read.
func (a *App) notef(format string, args ...any) { _, _ = fmt.Fprintf(a.Err, format+"\n", args...) }

func (a *App) printf(format string, args ...any) { _, _ = fmt.Fprintf(a.Out, format, args...) }

func (a *App) config() (*config.Config, error) {
	dir, err := config.Dir(a.Getenv)
	if err != nil {
		return nil, err
	}
	return config.Load(dir)
}

func (a *App) httpClient() *http.Client {
	return &http.Client{Transport: a.Transport, Timeout: 30 * time.Second}
}

func (a *App) userAgent() string { return "jira/" + a.Version }

// explain adds what to do about an error from Jira.
func explain(err error) error {
	e, ok := errors.AsType[*jira.Error](err)
	// Jira sometimes refuses something you aren't allowed to do with a 401, and says
	// so: that's not the login.
	if !ok || e.Status != http.StatusUnauthorized || e.Explained {
		return err
	}
	if e.ScopeUnknown {
		return authf("%v\nCheck the path. If it's right, create a token with the scope it needs, then: jira auth login --site %s", e, shortHost(e.Host))
	}
	if e.Scope != "" {
		return authf("%v\nCreate a token that has it, then: jira auth login --site %s", e, shortHost(e.Host))
	}
	return authf("%s no longer accepts your token; it may have expired\nCreate a new one, then: jira auth login --site %s", e.Host, shortHost(e.Host))
}

// jsonFlags are --json and --jq.
type jsonFlags struct {
	json bool
	jq   string
	code *gojq.Code
}

func (j *jsonFlags) add(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&j.json, "json", false, "print JSON")
	cmd.Flags().StringVar(&j.jq, "jq", "", "print only what this jq `expression` picks from the JSON")
}

func (j *jsonFlags) on() bool { return j.json || j.jq != "" }

// check compiles the expression, so a mistake in it is reported before any request is made.
func (j *jsonFlags) check() error {
	if j.jq == "" {
		return nil
	}
	q, err := gojq.Parse(j.jq)
	if err == nil {
		j.code, err = gojq.Compile(q)
	}
	if err != nil {
		return usagef("--jq: %v", err)
	}
	return nil
}

func (a *App) printJSON(ctx context.Context, j *jsonFlags, v any) error {
	out := a.Out
	if a.OutTTY {
		out = cleaner{a.Out}
	}
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	if a.OutTTY {
		enc.SetIndent("", "  ")
	}
	if j.code == nil {
		return enc.Encode(v)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	var plain any
	if err := json.Unmarshal(b, &plain); err != nil {
		return err
	}
	for iter := j.code.RunWithContext(ctx, plain); ; {
		v, ok := iter.Next()
		if !ok {
			return nil
		}
		if err, ok := v.(error); ok {
			if halt, ok := errors.AsType[*gojq.HaltError](err); ok && halt.Value() == nil {
				return nil
			}
			return fmt.Errorf("--jq: %w", err)
		}
		if s, ok := v.(string); ok {
			a.printf("%s\n", term.Clean(s))
		} else if err := enc.Encode(v); err != nil {
			return err
		}
	}
}

// cleaner removes control characters on the way to a terminal. The encoder writes
// each value whole, so no character is split between calls.
type cleaner struct{ w io.Writer }

func (c cleaner) Write(b []byte) (int, error) {
	_, err := io.WriteString(c.w, term.Clean(string(b)))
	return len(b), err
}

func errorf(format string, args ...any) error { return fmt.Errorf(format, args...) }

func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}

func shortHost(host string) string { return strings.TrimSuffix(host, ".atlassian.net") }
