package cli

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/config"
)

func (a *App) configCmd() *cobra.Command {
	return group("config", "Set the project and site to use by default", a.configListCmd(), a.configSetCmd(), a.configUnsetCmd())
}

// setting is what --json prints for one, so its field names have to stay the same
// between releases.
type setting struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	// From is repository or global.
	From string `json:"from"`
}

func (a *App) configListCmd() *cobra.Command {
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "list",
		Short: "Show the settings, and where each comes from",
		Long: `Show the settings, and where each comes from: this git repository, or global. A
repository's beats the global one.

The output is tab-separated: name, value, where from.`,
		Args: args(0, 0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := j.check(); err != nil {
				return err
			}
			cfg, err := a.config()
			if err != nil {
				return err
			}
			all := []setting{}
			for _, name := range settings {
				if v := a.repo().Get(cmd.Context(), name); v != "" {
					all = append(all, setting{name, v, "repository"})
				}
				if v := *globalSetting(cfg, name); v != "" {
					all = append(all, setting{name, v, "global"})
				}
			}
			for _, name := range slices.Sorted(maps.Keys(cfg.Fields)) {
				all = append(all, setting{"field." + name, cfg.Fields[name], "global"})
			}
			if j.on() {
				return a.printJSON(cmd.Context(), &j, all)
			}
			for _, s := range all {
				from := s.From
				if from == "repository" {
					from = "this repository"
				}
				a.printf("%s\t%s\t%s\n", s.Name, s.Value, from)
			}
			return nil
		},
	}
	j.add(cmd)
	return cmd
}

func (a *App) configSetCmd() *cobra.Command {
	var global bool
	cmd := &cobra.Command{
		Use:   "set <setting> <value>",
		Short: "Set the project, site or branches for this git repository, or everywhere with --global",
		Long: `Set something for this git repository, or everywhere with --global. A repository's
setting is kept in its own git config, and beats the global one.

  project          the project to work in. --project beats it
  site             the site to use when there's no project to go on. --site beats it
  board            the board for jira board and sprint, by ID or name. --board and
                   --project beat it
  branch           how jira issue start names branches: {type}/{key}-{summary} unless
                   set. {type} is fix for a bug and feat for anything else
  branch-command   what jira issue start runs to make the branch: git switch unless set.
                   {branch} is the branch's name, and {key} the issue's

field.<name> is a short name for --field, and works everywhere. Give several fields,
separated by commas, to use whichever a project has.`,
		Example: `  jira config set project ABC
  jira config set site example --global
  jira config set board "Mobile team"
  jira config set branch-command "git switch -c {branch} origin/main"
  jira config set field.env "Environment, Target environment"`,
		Args: args(2, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, name, value := cmd.Context(), args[0], args[1]
			if short, ok := strings.CutPrefix(name, "field."); ok {
				return a.setShortName(short, value)
			}
			if err := a.checkSetting(ctx, name, global); err != nil {
				return err
			}
			switch name {
			case "project", "site":
				s, err := a.session(ctx)
				if err != nil {
					return explain(err)
				}
				if name == "project" {
					value = strings.ToUpper(value)
					if err := s.checkProject(ctx, value); err != nil {
						return explain(err)
					}
				} else {
					site, err := s.named(value)
					if err != nil {
						return err
					}
					value = site.Host
				}
			case "board":
				s, err := a.session(ctx)
				if err != nil {
					return explain(err)
				}
				project := s.project(ctx)
				c, err := s.forProject(ctx, project)
				if err != nil {
					return explain(err)
				}
				b, err := findBoard(ctx, c, value)
				if err != nil {
					return explain(err)
				}
				value = strconv.Itoa(b.ID)
			case "branch":
				if err := checkTemplate(value); err != nil {
					return err
				}
			}
			if !global {
				return a.repo().Set(ctx, name, value)
			}
			cfg, err := a.config()
			if err != nil {
				return err
			}
			*globalSetting(cfg, name) = value
			return cfg.Save()
		},
	}
	cmd.Flags().BoolVar(&global, "global", false, "set it for everywhere, not just this repository")
	return cmd
}

func (a *App) configUnsetCmd() *cobra.Command {
	var global bool
	cmd := &cobra.Command{
		Use:   "unset {project | site | board | branch | branch-command | field.<name>}",
		Short: "Remove a setting",
		Args:  args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if short, ok := strings.CutPrefix(args[0], "field."); ok {
				return a.setShortName(short, "")
			}
			if err := a.checkSetting(cmd.Context(), args[0], global); err != nil {
				return err
			}
			if !global {
				return a.repo().Unset(cmd.Context(), args[0])
			}
			if args[0] == "site" {
				return usagef("there's always a default site; change it with: jira config set site <site> --global")
			}
			cfg, err := a.config()
			if err != nil {
				return err
			}
			*globalSetting(cfg, args[0]) = ""
			return cfg.Save()
		},
	}
	cmd.Flags().BoolVar(&global, "global", false, "remove the global setting, not this repository's")
	return cmd
}

var settings = []string{"project", "site", "board", "branch", "branch-command"}

// globalSetting is where a setting is kept in the config file.
func globalSetting(cfg *config.Config, name string) *string {
	switch name {
	case "project":
		return &cfg.DefaultProject
	case "site":
		return &cfg.DefaultSite
	case "board":
		return &cfg.DefaultBoard
	case "branch":
		return &cfg.Branch
	}
	return &cfg.BranchCommand
}

// setting is this repository's value, or the global one.
func (s *session) setting(ctx context.Context, name string) string {
	if v := s.app.repo().Get(ctx, name); v != "" {
		return v
	}
	return *globalSetting(s.cfg, name)
}

// setShortName sets a short name for a field, or removes it when value is "".
func (a *App) setShortName(name, value string) error {
	if name == "" || strings.Contains(name, "=") {
		return usagef("a short name looks like field.points")
	}
	cfg, err := a.config()
	if err != nil {
		return err
	}
	if cfg.Fields == nil {
		cfg.Fields = map[string]string{}
	}
	name = strings.ToLower(name)
	if cfg.Fields[name] = value; value == "" {
		delete(cfg.Fields, name)
	}
	return cfg.Save()
}

func (a *App) checkSetting(ctx context.Context, name string, global bool) error {
	if !slices.Contains(settings, name) {
		return usagef("there's no setting %q; there's %s and field.<name>", name, strings.Join(settings, ", "))
	}
	if !global && !a.repo().Exists(ctx) {
		return usagef("this isn't a git repository; add --global to set it everywhere")
	}
	return nil
}

// checkProject makes sure a project exists before it's saved.
func (s *session) checkProject(ctx context.Context, project string) error {
	if s.env != nil || len(s.having(project)) > 0 {
		return nil
	}
	if err := s.refresh(ctx); err != nil {
		return err
	}
	if len(s.having(project)) == 0 {
		return errorf("none of your sites has a project %s", project)
	}
	return nil
}
