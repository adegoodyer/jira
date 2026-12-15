package cli

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/jira"
	"github.com/adegoodyer/jira/internal/term"
)

// projectKeyFormat is Jira's usual rule for project keys.
var projectKeyFormat = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)

// templates are Jira's software templates, by how the project is managed and run.
var templates = map[string]string{
	"team scrum":     "com.pyxis.greenhopper.jira:gh-simplified-agility-scrum",
	"team kanban":    "com.pyxis.greenhopper.jira:gh-simplified-agility-kanban",
	"company scrum":  "com.pyxis.greenhopper.jira:gh-simplified-scrum-classic",
	"company kanban": "com.pyxis.greenhopper.jira:gh-simplified-kanban-classic",
	"company basic":  "com.pyxis.greenhopper.jira:gh-simplified-basic",
}

// template works out the template key, and the type of project it makes.
func template(managed, name string) (key, kind string, err error) {
	if strings.Contains(name, ":") { // one of Jira's own keys
		switch {
		case strings.Contains(name, "servicedesk"):
			return name, "service_desk", nil
		case strings.Contains(name, "jira-core"), strings.Contains(name, "business"):
			return name, "business", nil
		}
		return name, "software", nil
	}
	if managed != "team" && managed != "company" {
		return "", "", usagef("--managed is team or company")
	}
	if name != "scrum" && name != "kanban" && name != "basic" {
		return "", "", usagef("--template is scrum, kanban, basic or the key of one of Jira's templates")
	}
	key, ok := templates[managed+" "+name]
	if !ok {
		return "", "", usagef("a team-managed project can be scrum or kanban; basic is for --managed company")
	}
	return key, "software", nil
}

// remember adds or removes a project in the site's saved list, so its key finds the site.
func (s *session) remember(host, key string, add bool) error {
	site := s.cfg.Site(host)
	if site == nil || s.env != nil {
		return nil
	}
	site.Projects = slices.DeleteFunc(site.Projects, func(k string) bool { return k == key })
	if add {
		site.Projects = append(site.Projects, key)
	}
	return s.cfg.Save()
}

func (a *App) projectCreateCmd() *cobra.Command {
	var p jira.NewProject
	var managed, tmpl, lead string
	cmd := &cobra.Command{
		Use:   "create <key>",
		Short: "Make a project",
		Long: `Make a project, led by you unless --lead says, and print its address.

It's team-managed unless --managed company, and scrum unless --template kanban,
or basic for a company-managed one. --template also takes the key of any of
Jira's templates, such as one for a service project.`,
		Example: `  jira project create SHOP --name "Shop app"
  jira project create OPS --name Operations --managed company --template kanban`,
		Args: args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p.Key = strings.ToUpper(args[0])
			if !projectKeyFormat.MatchString(p.Key) {
				return usagef("a project key is 2 to 10 capital letters and digits, starting with a letter, such as ABC")
			}
			var err error
			if p.Template, p.Type, err = template(managed, tmpl); err != nil {
				return err
			}
			if p.Name == "" {
				if a.Prompt == nil {
					return usagef("the project needs a --name")
				}
				if p.Name, err = a.Prompt.Ask("Name"); err != nil {
					return err
				}
				if p.Name = strings.TrimSpace(p.Name); p.Name == "" {
					return usagef("the project needs a name")
				}
			}
			return explain(a.projectCreate(cmd.Context(), p, lead))
		},
	}
	f := cmd.Flags()
	f.StringVar(&p.Name, "name", "", "its name")
	f.StringVar(&p.Description, "description", "", "what it's for")
	f.StringVar(&managed, "managed", "team", "team or company: who sets up its workflows and fields")
	f.StringVar(&tmpl, "template", "scrum", "scrum, kanban, basic, or the key of one of Jira's templates")
	f.StringVar(&lead, "lead", "", "who leads it, by part of their `name` or email; you unless given")
	return cmd
}

func (a *App) projectCreate(ctx context.Context, p jira.NewProject, lead string) error {
	s, err := a.session(ctx)
	if err != nil {
		return err
	}
	c, err := s.forProject(ctx, "")
	if err != nil {
		return err
	}
	var who jira.User
	if lead != "" {
		who, err = findUser(ctx, c, lead)
	} else {
		who, err = c.Myself(ctx)
	}
	if err != nil {
		return err
	}
	p.Lead = who.ID
	if err := c.CreateProject(ctx, p); err != nil {
		return err
	}
	a.done("Created project %s, %s", p.Key, term.Line(p.Name))
	a.printf("%s\n", c.BrowseURL(p.Key))
	return s.remember(c.Host, p.Key, true)
}

func (a *App) projectEditCmd() *cobra.Command {
	var nameFlag, description, lead string
	cmd := &cobra.Command{
		Use:   "edit [<project>]",
		Short: "Change a project's name, lead or description",
		Long:  `Change a project's name, lead or description. Without a key, it's the current project.`,
		Example: `  jira project edit ABC --name "Shop app" --lead "Bob Stone"
  jira project edit --description ""`,
		Args: args(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var ch jira.ProjectChange
			if cmd.Flags().Changed("name") {
				if strings.TrimSpace(nameFlag) == "" {
					return usagef("a project needs a name")
				}
				ch.Name = &nameFlag
			}
			if cmd.Flags().Changed("description") {
				ch.Description = &description
			}
			if ch == (jira.ProjectChange{}) && lead == "" {
				return usagef("nothing to change; give --name, --lead or --description")
			}
			key := ""
			if len(args) > 0 {
				key = args[0]
			}
			return explain(a.projectEdit(cmd.Context(), key, ch, lead))
		},
	}
	cmd.Flags().StringVar(&nameFlag, "name", "", "its new name")
	cmd.Flags().StringVar(&description, "description", "", `what it's for; "" for nothing`)
	cmd.Flags().StringVar(&lead, "lead", "", "who leads it, by part of their `name` or email")
	return cmd
}

// projectFor is the client for a project given as an argument, or the current one.
func (a *App) projectFor(ctx context.Context, key string) (*session, *jira.Client, string, error) {
	s, err := a.session(ctx)
	if err != nil {
		return nil, nil, "", err
	}
	if key = strings.ToUpper(key); key == "" {
		if key = s.project(ctx); key == "" {
			return nil, nil, "", usagef("which project? Give its key, or set one with: jira config set project <key>")
		}
	}
	c, err := s.forProject(ctx, key)
	return s, c, key, err
}

func (a *App) projectEdit(ctx context.Context, key string, ch jira.ProjectChange, lead string) error {
	_, c, key, err := a.projectFor(ctx, key)
	if err != nil {
		return err
	}
	if lead != "" {
		u, err := findUser(ctx, c, lead)
		if err != nil {
			return err
		}
		ch.Lead = &u.ID
	}
	if err := c.EditProject(ctx, key, ch); err != nil {
		return err
	}
	a.done("Changed %s", key)
	return nil
}

func (a *App) projectDeleteCmd() *cobra.Command {
	var confirm string
	cmd := &cobra.Command{
		Use:   "delete <project>",
		Short: "Move a project to the trash",
		Long: `Move a project and everything in it to the trash, from which it can be restored
for 60 days. As it's so much to lose, it needs the project's name typed; with
nobody to ask, give it with --confirm.`,
		Example: `  jira project delete ABC
  jira project delete ABC --confirm "Shop app"`,
		Args: args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return explain(a.projectDelete(cmd.Context(), args[0], confirm, cmd.Flags().Changed("confirm")))
		},
	}
	cmd.Flags().StringVar(&confirm, "confirm", "", "the project's `name`, to show it's the one meant")
	return cmd
}

func (a *App) projectDelete(ctx context.Context, key, confirm string, confirmed bool) error {
	s, c, key, err := a.projectFor(ctx, key)
	if err != nil {
		return err
	}
	found, err := c.Projects(ctx, key)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return jira.ErrNoProject{Key: key, Host: c.Host}
	}
	p := found[0]
	switch {
	case confirmed:
		if strings.TrimSpace(confirm) != p.Name {
			return usagef("--confirm has to be its name, %q", p.Name)
		}
	case a.Prompt == nil:
		return usagef("deleting a project needs you to type its name\nWith nobody to ask, give it with: --confirm %q", p.Name)
	default:
		answer, err := a.Prompt.Ask(fmt.Sprintf("Delete %s, %s, and its %s? To go ahead, type its name", key, term.Line(p.Name), plural(p.Issues, "issue")))
		if err != nil {
			return err
		}
		if strings.TrimSpace(answer) != p.Name {
			a.notef("Nothing changed")
			return errReported
		}
	}
	if err := c.DeleteProject(ctx, key); err != nil {
		return err
	}
	a.done("Moved %s to the trash. Restore it within 60 days with: jira project restore %s", key, key)
	return s.remember(c.Host, key, false)
}

func (a *App) projectRestoreCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "restore <project>",
		Short: "Bring a project back from the trash",
		Long: `Bring a project back from the trash, or from the archive. It's looked for on the
site set with --site, or the default one.`,
		Example: `  jira project restore ABC`,
		Args:    args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return explain(a.projectRestore(cmd.Context(), strings.ToUpper(args[0])))
		},
	}
}

func (a *App) projectRestore(ctx context.Context, key string) error {
	s, err := a.session(ctx)
	if err != nil {
		return err
	}
	// Its key isn't on any site's list, so the site has to be the default or --site.
	c, err := s.forProject(ctx, "")
	if err != nil {
		return err
	}
	if err := c.RestoreProject(ctx, key); err != nil {
		return err
	}
	a.done("Restored %s", key)
	return s.remember(c.Host, key, true)
}
