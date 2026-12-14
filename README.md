# jira

**Jira Cloud on the command line: quick, readable and easy to script.**

```
$ jira issue list
KEY     TYPE   STATUS       PRIORITY  UPDATED  SUMMARY
APP-42  Bug    In Progress  High      3h ago   Login times out on slow connections
APP-57  Story  To Do        Medium    2d ago   Remember the last project
```

> Early days: you can log in, and list and view issues. Creating and changing them comes next; see the [roadmap](docs/design.md#roadmap).
>
> Not made by or connected with Atlassian. [jira-cli](https://github.com/ankitpokhrel/jira-cli) also installs a command called `jira`; if you have both, the first on your `PATH` wins.

- [Install](#install)
- [Log in](#log-in)
- [Issues](#issues)
- [Default Project](#default-project)
- [Several Sites](#several-sites)
- [Scripts and CI](#scripts-and-ci)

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

   | Scope            | For                                  |
   | ---------------- | ------------------------------------ |
   | `read:jira-work` | issues, comments and projects        |
   | `read:jira-user` | your account, and finding people     |

3. Log in with it:

   ```sh
   jira auth login
   jira auth status
   ```

- the token goes in your system keyring, or in a file only you can read when there isn't one
- tokens without scopes work too, but can do everything you can

## Issues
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
- descriptions and comments are shown as Markdown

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
