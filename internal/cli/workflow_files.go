package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/jira"
	"github.com/adegoodyer/jira/internal/textdiff"
	"github.com/adegoodyer/jira/internal/workflowfile"
)

func (a *App) workflowFileCmds() []*cobra.Command {
	return []*cobra.Command{a.workflowExportCmd(), a.workflowValidateCmd(), a.workflowDiffCmd(), a.workflowApplyCmd(), a.workflowCreateCmd()}
}

// exportWorkflow writes a workflow as a file.
func exportWorkflow(ctx context.Context, c *jira.Client, w jira.Workflow) ([]byte, error) {
	raw, statuses, err := c.ReadWorkflow(ctx, w.ID)
	if err != nil {
		return nil, err
	}
	return workflowfile.Export(raw, statuses, w.Project)
}

func (a *App) workflowExportCmd() *cobra.Command {
	var output string
	var clobber bool
	cmd := &cobra.Command{
		Use:   "export <workflow>",
		Short: "Write a workflow as a file to edit, for diff and apply",
		Long: `Write a workflow, by name or ID, as a YAML file to edit: its statuses by name, its
transitions, and their rules as Jira has them. Then see the changes with jira
workflow diff, and make them with jira workflow apply.`,
		Example: `  jira workflow export "Bug flow" -o bug-flow.yaml
  jira workflow export "Bug flow" | less`,
		Args: args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			path := ""
			if output != "" && output != "-" {
				path = a.path(output)
				if _, err := os.Stat(path); err == nil && !clobber {
					return errorf("%s is already there; --clobber replaces it", output)
				}
			}
			_, c, err := a.site(ctx)
			if err != nil {
				return explain(err)
			}
			w, err := findWorkflow(ctx, c, args[0])
			if err != nil {
				return explain(err)
			}
			b, err := exportWorkflow(ctx, c, w)
			if err != nil {
				return explain(err)
			}
			if path == "" {
				_, err = a.Out.Write(b)
				return err
			}
			if err := os.WriteFile(path, b, 0o644); err != nil {
				return err
			}
			a.done("Exported %s to %s", w.Name, output)
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "the `file` to write, rather than standard output")
	cmd.Flags().BoolVar(&clobber, "clobber", false, "replace the file if it's there")
	return cmd
}

// workflowFile reads and checks a file, - for standard input.
func (a *App) workflowFile(path string) (*workflowfile.File, string, error) {
	var b []byte
	var err error
	if path == "-" {
		b, err = io.ReadAll(a.In)
	} else {
		b, err = os.ReadFile(a.path(path))
	}
	if err != nil {
		return nil, "", err
	}
	f, err := workflowfile.Parse(b)
	if err != nil {
		return nil, "", errorf("%s: %v", path, err)
	}
	return f, string(b), nil
}

// plan is a file worked out against the site: what it would send, and what's there now.
type plan struct {
	c       *jira.Client
	file    *workflowfile.File
	text    string
	current *jira.Workflow // nil for a new workflow
	payload map[string]any
	update  bool
}

func (a *App) plan(ctx context.Context, path, name string, update bool) (*plan, error) {
	f, text, err := a.workflowFile(path)
	if err != nil {
		return nil, err
	}
	if name != "" {
		f.Workflow = name
	}
	_, c, err := a.site(ctx)
	if err != nil {
		return nil, err
	}
	statuses, err := c.AllStatuses(ctx)
	if err != nil {
		return nil, err
	}
	p := &plan{c: c, file: f, text: text, update: update}
	sc := workflowfile.Scope{Statuses: statuses}
	if !update {
		if f.Project != "" {
			found, err := c.Projects(ctx, strings.ToUpper(f.Project))
			if err != nil {
				return nil, err
			}
			if len(found) == 0 {
				return nil, errorf("there's no project %s on %s", f.Project, c.Host)
			}
			sc.ProjectID = found[0].ID
		}
		p.payload, err = f.Create(sc)
		return p, err
	}
	if f.ID == "" {
		return nil, errorf("%s has no id, so it isn't of a workflow on the site; make one from it with: jira workflow create %s", path, path)
	}
	w, err := findWorkflow(ctx, c, f.ID)
	if err != nil {
		return nil, err
	}
	p.current = &w
	raw, _, err := c.ReadWorkflow(ctx, w.ID)
	if err != nil {
		return nil, err
	}
	if raw.Scope.Project != nil {
		sc.ProjectID = raw.Scope.Project.ID
	}
	p.payload, err = f.Update(sc, raw)
	return p, err
}

// problems asks Jira what it thinks of a plan, and says so. It's an error when Jira
// wouldn't take it.
func (a *App) problems(ctx context.Context, p *plan) error {
	var found []jira.WorkflowProblem
	var err error
	if p.update {
		found, err = p.c.ValidateWorkflowUpdate(ctx, p.payload)
	} else {
		found, err = p.c.ValidateWorkflowCreate(ctx, p.payload)
	}
	if err != nil {
		return err
	}
	errors := 0
	for _, pr := range found {
		where := ""
		switch {
		case pr.Transition != "":
			where = "transition " + p.transitionName(pr.Transition) + ": "
		case pr.Status != "":
			where = "status " + p.statusName(pr.Status) + ": "
		}
		level := "warning"
		if pr.Level == "ERROR" {
			level, errors = "error", errors+1
		}
		a.notef("%s: %s%s", level, where, pr.Message)
	}
	if errors > 0 {
		a.notef("Jira won't take it as it is")
		return errReported
	}
	return nil
}

func (p *plan) transitionName(id string) string {
	for _, t := range p.file.Transitions {
		if t.ID == id {
			return t.Name
		}
	}
	return id
}

func (p *plan) statusName(ref string) string {
	statuses, _ := p.payload["statuses"].([]map[string]any)
	for _, s := range statuses {
		if s["statusReference"] == ref {
			return fmt.Sprint(s["name"])
		}
	}
	return ref
}

func (a *App) workflowValidateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "validate <file>",
		Short: "Ask Jira what's wrong with a workflow file, without changing anything",
		Long: `Check a workflow file, then ask Jira whether it would take it: as a change to the
workflow it was exported from, or as a new one when it has no id.`,
		Example: `  jira workflow validate bug-flow.yaml`,
		Args:    args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			f, _, err := a.workflowFile(args[0])
			if err != nil {
				return err
			}
			p, err := a.plan(ctx, args[0], "", f.ID != "")
			if err != nil {
				return explain(err)
			}
			if err := a.problems(ctx, p); err != nil {
				return explain(err)
			}
			a.done("Jira finds nothing wrong with it")
			return nil
		},
	}
}

// jiraIDs are the IDs Jira makes for workflows and rules. Jira gives its own
// read-only workflows' rules new ones on every read, so they're left out when
// comparing: apply keeps the file's anyway.
var jiraIDs = regexp.MustCompile(`(?m)^(\s*(- )?id: )[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// changes is how a file differs from its workflow as it is now.
func (a *App) changes(ctx context.Context, p *plan) (string, error) {
	now, err := exportWorkflow(ctx, p.c, *p.current)
	if err != nil {
		return "", err
	}
	placeholder := "${1}<made by Jira>"
	return textdiff.Lines(jiraIDs.ReplaceAllString(string(now), placeholder), jiraIDs.ReplaceAllString(p.text, placeholder), 3), nil
}

func (a *App) workflowDiffCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "diff <file>",
		Short:   "Show how a workflow file differs from the workflow on the site",
		Example: `  jira workflow diff bug-flow.yaml`,
		Args:    args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			p, err := a.plan(ctx, args[0], "", true)
			if err != nil {
				return explain(err)
			}
			d, err := a.changes(ctx, p)
			if err != nil {
				return explain(err)
			}
			if d == "" {
				a.notef("No changes")
				return nil
			}
			a.printf("%s", d)
			return nil
		},
	}
}

func (a *App) workflowApplyCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "apply <file>",
		Short: "Make a workflow what its file says",
		Long: `Make the workflow a file was exported from what the file says. It's checked
first, by this and by Jira, and the changes are shown; then it asks, as projects
that use the workflow follow it at once.

The file has to be of the workflow as it is now: if it's changed since the
export, export it again.`,
		Example: `  jira workflow apply bug-flow.yaml`,
		Args:    args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			p, err := a.plan(ctx, args[0], "", true)
			if err != nil {
				return explain(err)
			}
			d, err := a.changes(ctx, p)
			if err != nil {
				return explain(err)
			}
			if d == "" {
				a.notef("Nothing to change")
				return nil
			}
			if err := a.problems(ctx, p); err != nil {
				return explain(err)
			}
			a.printf("%s", d)
			users, err := p.c.WorkflowUsers(ctx, p.current.ID)
			if err != nil {
				return explain(err)
			}
			question := "Apply these changes to " + p.current.Name + "?"
			if len(users) > 0 {
				question += fmt.Sprintf(" %s uses it, so they apply to its issues at once", strings.Join(users, ", "))
				if len(users) > 1 {
					question = strings.Replace(question, " uses it, so they apply to its issues", " use it, so they apply to their issues", 1)
				}
			}
			if strings.Contains(p.current.Description, "managed internally") {
				a.notef("Jira says it manages this workflow itself, and that it shouldn't be changed by hand")
			}
			if err := a.confirm(yes, "Changing a workflow", question); err != nil {
				return err
			}
			if err := p.c.UpdateWorkflows(ctx, p.payload); err != nil {
				return explain(err)
			}
			a.done("Updated %s, now version %d", p.current.Name, *p.file.Version+1)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "don't ask first")
	return cmd
}

func (a *App) workflowCreateCmd() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:   "create <file>",
		Short: "Make a new workflow from a file, and print its ID",
		Long: `Make a new workflow from a file, such as one exported and changed. --name gives it
a name of its own, as a workflow's name has to be new; project: in the file makes
it a team-managed project's own. It isn't used until a scheme or project uses it.`,
		Example: `  jira workflow export "Bug flow" -o flow.yaml
  jira workflow create flow.yaml --name "Bug flow, with review"`,
		Args: args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			p, err := a.plan(ctx, args[0], name, false)
			if err != nil {
				return explain(err)
			}
			if err := a.problems(ctx, p); err != nil {
				return explain(err)
			}
			ids, err := p.c.CreateWorkflows(ctx, p.payload)
			if err != nil {
				return explain(err)
			}
			a.done("Created workflow %s", p.file.Workflow)
			for _, id := range ids {
				a.printf("%s\n", id)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "the new workflow's name, in place of the file's")
	return cmd
}
