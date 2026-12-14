package cli

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/adegoodyer/jira/internal/config"
	"github.com/adegoodyer/jira/internal/jira"
)

var hostPattern = regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)+$`)

// parseHost accepts a site's name, its host, or any address on it.
func parseHost(s string) (string, error) {
	h := strings.ToLower(strings.TrimSpace(s))
	if _, rest, ok := strings.Cut(h, "://"); ok {
		h = rest
	}
	h, _, _ = strings.Cut(h, "/")
	if h != "" && !strings.Contains(h, ".") {
		h += ".atlassian.net"
	}
	if !hostPattern.MatchString(h) {
		return "", usagef("%q isn't a Jira site; use a name such as example or example.atlassian.net", s)
	}
	return h, nil
}

// session is the choice of site, made once per command.
type session struct {
	app *App
	cfg *config.Config
	// env is set when the login comes from JIRA_TOKEN, which overrides everything saved.
	env *jira.Client
}

func (a *App) session(ctx context.Context) (*session, error) {
	cfg, err := a.config()
	if err != nil {
		return nil, err
	}
	s := &session{app: a, cfg: cfg}
	token := a.Getenv("JIRA_TOKEN")
	if token == "" {
		if len(cfg.Sites) == 0 {
			return nil, authf("you aren't logged in to a Jira site\nLog in with: jira auth login")
		}
		return s, nil
	}
	site, email := a.Getenv("JIRA_SITE"), a.Getenv("JIRA_EMAIL")
	if site == "" || email == "" {
		return nil, usagef("JIRA_TOKEN is set, so JIRA_SITE and JIRA_EMAIL have to be set too")
	}
	host, err := parseHost(site)
	if err != nil {
		return nil, err
	}
	if a.siteFlag != "" {
		if h, err := parseHost(a.siteFlag); err != nil {
			return nil, err
		} else if h != host {
			return nil, usagef("--site %s doesn't match JIRA_SITE, which is %s", a.siteFlag, host)
		}
	}
	s.env, _, err = jira.Connect(ctx, a.httpClient(), a.userAgent(), host, email, token)
	if jira.IsStatus(err, http.StatusUnauthorized) {
		if e, _ := errors.AsType[*jira.Error](err); e.Scope == "" {
			return nil, authf("%s rejected the email or token in JIRA_EMAIL and JIRA_TOKEN", host)
		}
	}
	return s, err
}

func (s *session) client(site *config.Site) (*jira.Client, error) {
	token, err := s.cfg.Token(s.app.Keyring, site)
	if errors.Is(err, config.ErrNoToken) {
		return nil, authf("there's no token saved for %s\nLog in with: jira auth login --site %s", site.Host, shortHost(site.Host))
	}
	if err != nil {
		return nil, err
	}
	return &jira.Client{HTTP: s.app.httpClient(), UserAgent: s.app.userAgent(), Host: site.Host,
		CloudID: site.CloudID, Gateway: site.Gateway, Email: site.Email, Token: token}, nil
}

// forProject picks the site for a project, or for no project in particular when it's "".
func (s *session) forProject(ctx context.Context, project string) (*jira.Client, error) {
	if s.env != nil {
		return s.env, nil
	}
	site, err := s.choose(ctx, project)
	if err != nil {
		return nil, err
	}
	return s.client(site)
}

func (s *session) choose(ctx context.Context, project string) (*config.Site, error) {
	if s.app.siteFlag != "" {
		return s.named(s.app.siteFlag)
	}
	var saved *config.Site
	if v := s.app.repo().Get(ctx, "site"); v != "" {
		var err error
		if saved, err = s.named(v); err != nil {
			return nil, err
		}
	}
	if project == "" {
		if saved != nil {
			return saved, nil
		}
		return s.named(s.cfg.DefaultSite)
	}
	if len(s.cfg.Sites) == 1 {
		return s.cfg.Sites[0], nil
	}
	found := s.having(project)
	if len(found) == 0 {
		// It may be newer than the saved lists.
		if err := s.refresh(ctx); err != nil {
			return nil, err
		}
		found = s.having(project)
	}
	if len(found) == 0 {
		return nil, errorf("none of your sites has a project %s\nIf it was renamed, pick the site with --site", project)
	}
	if len(found) == 1 {
		return found[0], nil
	}
	if slices.Contains(found, saved) {
		return saved, nil
	}
	hosts := make([]string, len(found))
	for i, f := range found {
		hosts[i] = f.Host
	}
	if s.app.Prompt == nil {
		return nil, usagef("project %s is on %s\nPick one with --site, or for this repository: jira config set site <site>", project, strings.Join(hosts, " and "))
	}
	i, err := s.app.Prompt.Choose("Project "+project+" is on several sites. Which one", hosts)
	if err != nil {
		return nil, err
	}
	return found[i], nil
}

func (s *session) named(name string) (*config.Site, error) {
	host, err := parseHost(name)
	if err != nil {
		return nil, err
	}
	if site := s.cfg.Site(host); site != nil {
		return site, nil
	}
	return nil, authf("you aren't logged in to %s\nLog in with: jira auth login --site %s", host, shortHost(host))
}

func (s *session) having(project string) []*config.Site {
	var found []*config.Site
	for _, site := range s.cfg.Sites {
		if slices.Contains(site.Projects, project) {
			found = append(found, site)
		}
	}
	return found
}

// refresh reads every site's projects again. A site that can't be reached is
// reported but doesn't stop the others.
func (s *session) refresh(ctx context.Context) error {
	for _, site := range s.cfg.Sites {
		c, err := s.client(site)
		if err == nil {
			var keys []string
			if keys, err = c.ProjectKeys(ctx); err == nil {
				site.Projects = keys
			}
		}
		if err != nil {
			s.app.notef("Couldn't check %s: %v", site.Host, explain(err))
		}
	}
	return s.cfg.Save()
}

// project is the one to work in: --project, then this repository's, then the default.
func (s *session) project(ctx context.Context) string {
	for _, p := range []string{s.app.projectFlag, s.app.repo().Get(ctx, "project"), s.cfg.DefaultProject} {
		if p != "" {
			return strings.ToUpper(p)
		}
	}
	return ""
}

var (
	keyPattern    = regexp.MustCompile(`^[A-Z][A-Z0-9_]+-[1-9][0-9]*$`)
	numberPattern = regexp.MustCompile(`^[1-9][0-9]*$`)
	// Jira only links branches whose key is in capitals, so that's all this looks for.
	branchPattern = regexp.MustCompile(`[A-Z][A-Z0-9_]+-[1-9][0-9]*`)
)

func projectOf(key string) string { return key[:strings.LastIndex(key, "-")] }

// issue works out which issue is meant, and the client for its site. arg is a key, a
// number in the current project, an address, or "" for the one the git branch names.
func (s *session) issue(ctx context.Context, arg string) (*jira.Client, string, error) {
	key := ""
	switch upper := strings.ToUpper(arg); {
	case arg == "":
		var err error
		if key, err = s.branchIssue(ctx); err != nil {
			return nil, "", err
		}
	case strings.Contains(arg, "://"):
		u, err := url.Parse(arg)
		if err != nil {
			return nil, "", usagef("%q isn't an address", arg)
		}
		for part := range strings.SplitSeq(u.Path, "/") {
			if keyPattern.MatchString(part) {
				key = part
			}
		}
		if k := u.Query().Get("selectedIssue"); keyPattern.MatchString(k) { // an issue open on a board
			key = k
		}
		if key == "" {
			return nil, "", usagef("there's no issue key in %s", arg)
		}
		if s.env != nil {
			if s.env.Host != strings.ToLower(u.Host) {
				return nil, "", usagef("%s isn't on JIRA_SITE, which is %s", arg, s.env.Host)
			}
			return s.env, key, nil
		}
		site, err := s.named(u.Host)
		if err != nil {
			return nil, "", err
		}
		c, err := s.client(site)
		return c, key, err
	case numberPattern.MatchString(arg):
		p := s.project(ctx)
		if p == "" {
			return nil, "", usagef("%s in which project? Use a key such as ABC-%s, or --project", arg, arg)
		}
		key = p + "-" + arg
	case keyPattern.MatchString(upper):
		key = upper
	default:
		return nil, "", usagef("%q isn't an issue; use a key such as ABC-123", arg)
	}
	c, err := s.forProject(ctx, projectOf(key))
	return c, key, err
}

func (s *session) branchIssue(ctx context.Context) (string, error) {
	branch := s.app.repo().Branch(ctx)
	if branch == "" {
		return "", usagef("which issue? Give a key such as ABC-123, or run this on a git branch named after one")
	}
	found := branchPattern.FindAllString(branch, -1)
	// Something like UTF-8 looks like a key too, so prefer one whose project exists.
	for _, key := range found {
		if len(s.having(projectOf(key))) > 0 {
			return key, nil
		}
	}
	if len(found) == 0 {
		return "", usagef("which issue? There's no key such as ABC-123 in the name of the branch %q", branch)
	}
	return found[0], nil
}
