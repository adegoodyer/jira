# jira

**Jira Cloud on the command line: quick, readable and easy to script.**

```
$ jira issue list
KEY     TYPE   STATUS       PRIORITY  UPDATED  SUMMARY
APP-42  Bug    In Progress  High      3h ago   Login times out on slow connections
APP-57  Story  To Do        Medium    2d ago   Remember the last project
```

> Early days: you can work with issues. Sprints, boards and the rest are on the [roadmap](docs/design.md#roadmap).
>
> Not made by or connected with Atlassian. [jira-cli](https://github.com/ankitpokhrel/jira-cli) also installs a command called `jira`; if you have both, the first on your `PATH` wins.

- [Install](#install)
- [Log in](#log-in)
- [Find Issues](#find-issues)
- [Change Issues](#change-issues)
  - [Fields](#fields)
  - [Descriptions and Comments](#descriptions-and-comments)
- [Default Project](#default-project)
- [Several Sites](#several-sites)
- [Scripts and CI](#scripts-and-ci)
- [Contributing](#contributing)
- [Licence](#licence)

## Install
Needs Go 1.27.5 or newer and [Task](https://taskfile.dev):

```sh
git clone https://github.com/adegoodyer/jira && cd jira && task install && cd -
```

Tab completion for bash (`jira completion --help` for others):

```sh
mkdir -p ~/.local/share/bash-completion/completions
jira completion bash > ~/.local/share/bash-completion/completions/jira
```

## Log in
1. Open [Atlassian API tokens](https://id.atlassian.com/manage-profile/security/api-tokens) and choose **Create API token with scopes**
2. Pick the **Jira** app, then these scopes:

   | Scope             | For                                             |
   | ----------------- | ----------------------------------------------- |
   | `read:jira-work`  | issues, comments and projects                   |
   | `read:jira-user`  | your account, and finding people                |
   | `write:jira-work` | creating and changing issues, and commenting    |

3. Log in with it:

   ```sh
   jira auth login
   jira auth status
   ```

- the token goes in your system keyring, or in a file only you can read when there isn't one
- tokens without scopes work too, but can do everything you can

## Find Issues
```sh
jira issue list                                     # yours that aren't finished
jira issue list --assignee none --type Bug          # bugs nobody has
jira issue list --status "In Review" --assignee any
jira issue list --jql "sprint in openSprints()"     # your own JQL

jira issue view ABC-123
jira issue view                                     # the one your git branch names: feat/ABC-123-new-login
jira issue view ABC-123 --web                       # in the browser
```

- an issue can be a key, a number in the current project, or its address
- leave it out on a branch named after one, for these and the commands below

## Change Issues
```sh
jira issue create                                   # asks for what it needs
jira issue create -t Bug --summary "Login times out" --assignee me
jira issue edit ABC-123                             # summary and description, in your editor ($VISUAL or $EDITOR)
jira issue edit ABC-123 --priority High --add-label urgent --due 2026-12-31

jira issue move ABC-123 "In Review"
jira issue move Done --comment "Shipped in 1.4"     # the issue your git branch names
jira issue assign ABC-123 me                        # or none, or a name
jira issue comment ABC-123 "Deployed to **staging**"
git log -5 --oneline | jira issue comment ABC-123 --file -
```

- `move` takes the status you want. If Jira doesn't allow it from here, it says what it does allow
- outside a terminal nothing is asked: a command says what's missing and exits 2

### Fields
```sh
jira issue edit ABC-123 -f points=5 -f "Target environment=Staging"
jira issue edit ABC-123 -f points=                  # clear it
jira config set field.env "Target environment"      # now -f env=Staging
```

- `-f` takes any field by the name Jira shows; repeat it for a list's values
- `points` is story points, whatever the project calls them
- people, dates, choices and numbers are checked before anything is sent

### Descriptions and Comments
- written and shown as Markdown: headings, lists, tasks, tables, code, quotes and links. A line break stays a line break
- `> **Info:** text` is a panel; Note, Warning, Success and Error work too
- parts of a description you don't touch stay exactly as they were
- if a change would lose something Markdown can't hold, such as a mention or an attachment, it stops and says what. `--force` goes ahead

## Default Project
```sh
jira config set project ABC            # for this git repository
jira config set project ABC --global   # everywhere else
jira config list
```

- without one, `jira issue list` covers every project on the site
- `--project` beats both

## Several Sites
- run `jira auth login` once for each
- an issue's key picks the site, so there's nothing to switch
- a project on two sites is never guessed: use `--site`, or `jira config set site <site>` in the repository
- with no project to go on, it's the default site: `jira config set site <site> --global`

## Scripts and CI
```sh
jira issue list --json
jira issue list --jq '.[] | select(.priority == "High") | .key'
```

- `--json` has readable names (`"Story Points": 5`, not `customfield_10021`), and they stay the same between releases
- piped output is tab-separated with no heading: key, type, status, priority, assignee, updated, summary
- set `JIRA_SITE`, `JIRA_EMAIL` and `JIRA_TOKEN` instead of logging in

| Exit code | Meaning                              |
| --------- | ------------------------------------ |
| 0         | it worked                            |
| 1         | it didn't                            |
| 2         | the command was wrong                |
| 4         | you need to log in, or log in again  |

## Contributing
- bug reports, ideas and pull requests are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md), and [DEVELOPMENT.md](DEVELOPMENT.md) for building and testing
- report a security problem privately, as [SECURITY.md](SECURITY.md) says, not in a public issue

## Licence
[MIT](LICENSE)
