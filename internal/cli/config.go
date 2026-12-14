package cli

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

func (a *App) configCmd() *cobra.Command {
	return group("config", "Set the project and site to use by default", a.configListCmd(), a.configSetCmd(), a.configUnsetCmd())
}

func (a *App) configListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "Show the settings, and where each comes from",
		Args:  args(0, 0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := a.config()
			if err != nil {
				return err
			}
			for _, l := range []struct{ name, where, value string }{
				{"project", "this repository", a.repo().Get(cmd.Context(), "project")},
				{"project", "global", cfg.DefaultProject},
				{"site", "this repository", a.repo().Get(cmd.Context(), "site")},
				{"site", "global", cfg.DefaultSite},
			} {
				if l.value != "" {
					a.printf("%s\t%s\t%s\n", l.name, l.value, l.where)
				}
			}
			for _, name := range slices.Sorted(maps.Keys(cfg.Fields)) {
				a.printf("field.%s\t%s\tglobal\n", name, cfg.Fields[name])
			}
			return nil
		},
	}
}

func (a *App) configSetCmd() *cobra.Command {
	var global bool
	cmd := &cobra.Command{
		Use:   "set {project | site | field.<name>} <value>",
		Short: "Set the project or site for this git repository, or everywhere with --global",
		Long: `Set the project or site for this git repository, or everywhere with --global.

A repository's setting is kept in its own git config and beats the global one.
--project and --site beat both.

field.<name> is a short name for --field, and works everywhere. Give several fields,
separated by commas, to use whichever a project has.`,
		Example: `  jira config set project ABC
  jira config set site example --global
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
			if !global {
				return a.repo().Set(ctx, name, value)
			}
			if name == "project" {
				s.cfg.DefaultProject = value
			} else {
				s.cfg.DefaultSite = value
			}
			return s.cfg.Save()
		},
	}
	cmd.Flags().BoolVar(&global, "global", false, "set it for everywhere, not just this repository")
	return cmd
}

func (a *App) configUnsetCmd() *cobra.Command {
	var global bool
	cmd := &cobra.Command{
		Use:   "unset {project | site | field.<name>}",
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
			cfg.DefaultProject = ""
			return cfg.Save()
		},
	}
	cmd.Flags().BoolVar(&global, "global", false, "remove the global setting, not this repository's")
	return cmd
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
	if name != "project" && name != "site" {
		return usagef("there's no setting %q; there's project, site and field.<name>", name)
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
