package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jiratest"
)

func TestLoginAsksForWhatIsMissing(t *testing.T) {
	e := newEnv(t, acme()).tty("https://acme.atlassian.net/jira/your-work", "ada@example.com", "s3cret")
	r := e.ok("auth", "login")
	has(t, r.err, "Logged in to acme.atlassian.net as Ada Lovelace")
	if len(e.asked) != 3 {
		t.Errorf("asked %q", e.asked)
	}
	has(t, e.ok("auth", "status").out, "acme.atlassian.net", "Ada Lovelace", "ada@example.com", "2 projects", "default")
}

func TestLoginSiteNames(t *testing.T) {
	for _, name := range []string{"acme", "ACME.atlassian.net", "https://acme.atlassian.net/", "acme.atlassian.net/browse/APP-1"} {
		e := newEnv(t, acme()).login(name)
		has(t, e.ok("auth", "status").out, "acme.atlassian.net")
	}
}

func TestLoginWithoutATerminalNamesTheMissingFlags(t *testing.T) {
	e := newEnv(t, acme())
	e.run("auth", "login").fails(t, exitUsage, "--site", "--email", "--with-token")
	if len(e.jira.Requests) != 0 {
		t.Errorf("sent %v", e.jira.Requests)
	}
}

func TestLoginWithATokenWithoutScopesUsesTheSiteAddress(t *testing.T) {
	site := acme()
	site.Tokens[0].Scopes = nil
	e := newEnv(t, site).login("acme")
	e.ok("issue", "list")
	if got := e.jira.Last("search/jql").Host; got != "acme.atlassian.net" {
		t.Errorf("searched on %s", got)
	}
}

func TestLoginWithScopesUsesTheGateway(t *testing.T) {
	e := newEnv(t, acme()).login("acme")
	e.ok("issue", "list")
	if got := e.jira.Last("search/jql").Host; got != jiratest.Gateway {
		t.Errorf("searched on %s", got)
	}
}

func TestLoginNamesAMissingScopeAndSavesNothing(t *testing.T) {
	for _, missing := range []string{"read:jira-work", "read:jira-user"} {
		site := acme()
		site.Tokens[0].Scopes = nil
		for _, s := range jiratest.AllScopes {
			if s != missing {
				site.Tokens[0].Scopes = append(site.Tokens[0].Scopes, s)
			}
		}
		e := newEnv(t, site)
		e.runIn("s3cret", "auth", "login", "--site", "acme", "--email", "ada@example.com", "--with-token").
			fails(t, exitAuth, missing)
		e.run("issue", "list").fails(t, exitAuth, "jira auth login")
	}
}

func TestLoginRejected(t *testing.T) {
	e := newEnv(t, acme())
	e.runIn("wrong", "auth", "login", "--site", "acme", "--email", "ada@example.com", "--with-token").
		fails(t, exitAuth, "rejected the email or token")
	e.runIn("s3cret", "auth", "login", "--site", "nowhere", "--email", "ada@example.com", "--with-token").
		fails(t, exitError, "no Jira site at nowhere.atlassian.net")
	e.runIn("", "auth", "login", "--site", "acme", "--email", "ada@example.com", "--with-token").
		fails(t, exitUsage, "no token on standard input")
}

func TestLoginWithoutAKeyringKeepsTheTokenInAPrivateFile(t *testing.T) {
	e := newEnv(t, acme())
	e.keyring.Fail = true
	r := e.runIn("s3cret", "auth", "login", "--site", "acme", "--email", "ada@example.com", "--with-token")
	if r.code != 0 {
		t.Fatal(r.err)
	}
	file := filepath.Join(e.vars["JIRA_CONFIG_DIR"], "credentials.yaml")
	has(t, r.err, "no system keyring", file)
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode())
	}
	e.ok("issue", "list")
}

func TestTokenIsNotInTheConfigFile(t *testing.T) {
	e := newEnv(t, acme()).login("acme")
	b, err := os.ReadFile(filepath.Join(e.vars["JIRA_CONFIG_DIR"], "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	hasNot(t, string(b), "s3cret")
}

func TestStatusReportsALoginThatStoppedWorking(t *testing.T) {
	site := acme()
	e := newEnv(t, site, globex()).login("acme", "globex")
	site.Tokens = nil
	r := e.run("auth", "status")
	r.fails(t, exitAuth)
	has(t, r.out, "acme.atlassian.net", "jira auth login --site acme", "globex.atlassian.net", "1 project")
}

func TestLogout(t *testing.T) {
	e := newEnv(t, acme(), globex()).login("acme", "globex")
	e.run("auth", "logout").fails(t, exitUsage, "--site")
	e.ok("auth", "logout", "--site", "acme")
	hasNot(t, e.ok("auth", "status").out, "acme")
	has(t, e.ok("auth", "status").out, "globex.atlassian.net", "default")
	e.ok("auth", "logout")
	e.run("auth", "status").fails(t, exitAuth, "jira auth login")
}

func TestEnvironmentLogin(t *testing.T) {
	e := newEnv(t, acme(), globex()).login("globex")
	e.vars["JIRA_TOKEN"] = "s3cret"
	e.run("issue", "list").fails(t, exitUsage, "JIRA_SITE", "JIRA_EMAIL")
	e.vars["JIRA_SITE"], e.vars["JIRA_EMAIL"] = "acme", "ada@example.com"
	e.ok("issue", "list")
	has(t, e.jira.Last("search/jql").Path, "cloud-acme")
	e.run("issue", "list", "--site", "globex").fails(t, exitUsage, "JIRA_SITE")
}

func TestAuthStatusJSON(t *testing.T) {
	e := newEnv(t, acme(), globex()).login("acme", "globex")
	r := e.ok("auth", "status", "--jq", "[.[] | [.site, .default, .name, .scopedToken, .projectCount, .fromEnvironment]]")
	if want := `[["acme.atlassian.net",true,"Ada Lovelace",true,2,false],["globex.atlassian.net",false,"Ada Lovelace",true,1,false]]`; strings.TrimSpace(r.out) != want {
		t.Errorf("got  %s\nwant %s", r.out, want)
	}
}
