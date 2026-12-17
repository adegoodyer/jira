package cli

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/config"
	"github.com/adegoodyer/jira/internal/jira"
)

const tokenURL = "https://id.atlassian.com/manage-profile/security/api-tokens"

func (a *App) authCmd() *cobra.Command {
	return group("auth", "Log in to Jira sites", a.loginCmd(), a.authStatusCmd(), a.logoutCmd())
}

func (a *App) loginCmd() *cobra.Command {
	var email string
	var withToken bool
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Log in to a site, or replace its token",
		Long: `Log in to a site, or replace its token.

Create a token at ` + tokenURL + `
with "Create API token with scopes", the Jira app, and these scopes:

  read:jira-work    issues, comments and projects
  read:jira-user    your account, and finding people
  write:jira-work   creating and changing issues, and commenting

Tokens without scopes work too, but can do everything you can.

The token is kept in the system keyring, or in a file only you can read when there
isn't one. In CI, set JIRA_SITE, JIRA_EMAIL and JIRA_TOKEN instead of logging in.`,
		Example: `  jira auth login
  jira auth login --site example --email you@example.com --with-token < token.txt`,
		Args: args(0, 0),
		RunE: func(cmd *cobra.Command, _ []string) error { return a.login(cmd.Context(), email, withToken) },
	}
	cmd.Flags().StringVar(&email, "email", "", "email address of your Atlassian account")
	cmd.Flags().BoolVar(&withToken, "with-token", false, "read the token from standard input")
	return cmd
}

func (a *App) login(ctx context.Context, email string, withToken bool) error {
	site := a.siteFlag
	if a.Prompt == nil || withToken {
		if site == "" || email == "" || !withToken {
			return usagef("without a terminal to ask on, --site, --email and --with-token are all needed")
		}
	}
	var err error
	if site == "" {
		if site, err = a.Prompt.Ask("Site (such as example.atlassian.net)"); err != nil {
			return err
		}
	}
	host, err := parseHost(site)
	if err != nil {
		return err
	}
	if email == "" {
		if email, err = a.Prompt.Ask("Email"); err != nil {
			return err
		}
	}
	var token string
	if withToken {
		b, err := io.ReadAll(io.LimitReader(a.In, 1<<16))
		if err != nil {
			return err
		}
		if token = strings.TrimSpace(string(b)); token == "" {
			return usagef("there's no token on standard input")
		}
	} else {
		a.notef("Create a token at %s\nSee jira auth login --help for the scopes it needs.", tokenURL)
		if token, err = a.Prompt.Secret("API token"); err != nil {
			return err
		}
		if token == "" {
			return usagef("no token given")
		}
	}

	c, me, err := jira.Connect(ctx, a.httpClient(), a.userAgent(), host, email, token)
	if jira.IsStatus(err, http.StatusUnauthorized) {
		if e, _ := errors.AsType[*jira.Error](err); e.Scope == "" {
			return authf("%s rejected the email or token", host)
		}
	}
	if err != nil {
		return explain(err)
	}
	projects, err := c.ProjectKeys(ctx)
	if err != nil {
		return explain(err)
	}

	cfg, err := a.config()
	if err != nil {
		return err
	}
	if old := cfg.Site(host); old != nil && old.Email != email {
		_ = cfg.DeleteToken(a.Keyring, old) // best effort: the new login works either way
	}
	s := &config.Site{Host: host, CloudID: c.CloudID, Gateway: c.Gateway, Email: email, Name: me.Name, Projects: projects}
	inKeyring, err := cfg.SetToken(a.Keyring, s, token)
	if err != nil {
		return err
	}
	cfg.Put(s)
	if err := cfg.Save(); err != nil {
		return err
	}
	if !inKeyring {
		a.notef("There's no system keyring, so the token is in %s, which only you can read", cfg.TokenFile())
	}
	a.notef("%s Logged in to %s as %s", a.errStyle().Green("✓"), host, me.Name)
	if cfg.DefaultSite != host {
		a.notef("The default site is still %s; change it with: jira config set site %s --global", cfg.DefaultSite, shortHost(host))
	}
	return nil
}

// loginStatus is what --json prints for a login, so its field names have to stay
// the same between releases.
type loginStatus struct {
	Site         string `json:"site"`
	Default      bool   `json:"default"`
	Name         string `json:"name"`
	Email        string `json:"email"`
	ScopedToken  bool   `json:"scopedToken"`
	ProjectCount int    `json:"projectCount"`
	// FromEnvironment is true for the login JIRA_TOKEN gives.
	FromEnvironment bool `json:"fromEnvironment"`
	// Error is why the login doesn't work, or "" when it does.
	Error string `json:"error,omitempty"`
}

func (a *App) authStatusCmd() *cobra.Command {
	var j jsonFlags
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show the sites you're logged in to, and check that the logins work",
		Args:  args(0, 0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := j.check(); err != nil {
				return err
			}
			ctx := cmd.Context()
			s, err := a.session(ctx)
			if err != nil {
				return explain(err)
			}
			var logins []loginStatus
			if s.env != nil {
				me, err := s.env.Myself(ctx)
				if err != nil {
					return explain(err)
				}
				logins = append(logins, loginStatus{Site: s.env.Host, Name: me.Name, Email: s.env.Email, ScopedToken: s.env.Gateway, FromEnvironment: true})
			}
			failed := false
			for _, site := range s.cfg.Sites {
				if s.env != nil {
					break
				}
				l := loginStatus{Site: site.Host, Default: site.Host == s.cfg.DefaultSite, Email: site.Email, ScopedToken: site.Gateway}
				c, err := s.client(site)
				if err == nil {
					var me jira.User
					if me, err = c.Myself(ctx); err == nil {
						site.Name = me.Name
						var keys []string
						if keys, err = c.ProjectKeys(ctx); err == nil {
							site.Projects = keys
						}
					}
				}
				if err != nil {
					failed = true
					l.Error = explain(err).Error()
				}
				l.Name, l.ProjectCount = site.Name, len(site.Projects)
				logins = append(logins, l)
			}
			if s.env == nil {
				if err := s.cfg.Save(); err != nil {
					return err
				}
			}
			if j.on() {
				if err := a.printJSON(ctx, &j, logins); err != nil {
					return err
				}
			} else {
				a.printLogins(logins)
			}
			if failed {
				return authf("not every login works")
			}
			return nil
		},
	}
	j.add(cmd)
	return cmd
}

func (a *App) printLogins(logins []loginStatus) {
	st := a.style()
	for _, l := range logins {
		title := st.Bold(l.Site)
		if l.Default {
			title += " (default)"
		}
		switch {
		case l.FromEnvironment:
			a.printf("%s %s\n  %s (%s), from JIRA_TOKEN\n", st.Green("✓"), title, l.Name, l.Email)
		case l.Error != "":
			a.printf("%s %s\n  %s\n", st.Red("✗"), title, strings.ReplaceAll(l.Error, "\n", "\n  "))
		default:
			kind := "token with scopes"
			if !l.ScopedToken {
				kind = "token without scopes"
			}
			a.printf("%s %s\n  %s (%s)\n  %s, %s\n", st.Green("✓"), title, l.Name, l.Email, plural(l.ProjectCount, "project"), kind)
		}
	}
}

func (a *App) logoutCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Forget a site and its token",
		Long:  "Forget a site and its token.\n\nThe token itself keeps working until you revoke it at " + tokenURL,
		Args:  args(0, 0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := a.config()
			if err != nil {
				return err
			}
			if len(cfg.Sites) == 0 {
				return authf("you aren't logged in to a Jira site")
			}
			s := &session{app: a, cfg: cfg}
			site := cfg.Sites[0]
			switch {
			case a.siteFlag != "":
				if site, err = s.named(a.siteFlag); err != nil {
					return err
				}
			case len(cfg.Sites) > 1:
				hosts := make([]string, len(cfg.Sites))
				for i, o := range cfg.Sites {
					hosts[i] = o.Host
				}
				if a.Prompt == nil {
					return usagef("you're logged in to %s; pick one with --site", strings.Join(hosts, " and "))
				}
				i, err := a.Prompt.Choose("Log out of which site", hosts)
				if err != nil {
					return err
				}
				site = cfg.Sites[i]
			}
			if err := cfg.DeleteToken(a.Keyring, site); err != nil {
				return err
			}
			cfg.Remove(site.Host)
			if err := cfg.Save(); err != nil {
				return err
			}
			a.notef("%s Logged out of %s", a.errStyle().Green("✓"), site.Host)
			return nil
		},
	}
}
