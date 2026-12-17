# jira

**Jira Cloud on the command line: quick, readable and easy to script.**

[![CI](https://github.com/adegoodyer/jira/actions/workflows/ci.yml/badge.svg)](https://github.com/adegoodyer/jira/actions/workflows/ci.yml)
[![govulncheck](https://github.com/adegoodyer/jira/actions/workflows/govulncheck.yml/badge.svg)](https://github.com/adegoodyer/jira/actions/workflows/govulncheck.yml)
[![Release](https://img.shields.io/github/v/release/adegoodyer/jira)](https://github.com/adegoodyer/jira/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/adegoodyer/jira/total)](https://github.com/adegoodyer/jira/releases)
[![Go version](https://img.shields.io/github/go-mod/go-version/adegoodyer/jira)](go.mod)
[![Go Reference](https://pkg.go.dev/badge/github.com/adegoodyer/jira.svg)](https://pkg.go.dev/github.com/adegoodyer/jira)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

```
$ jira issue list
KEY     TYPE   STATUS       PRIORITY  UPDATED  SUMMARY
APP-42  Bug    In Progress  High      3h ago   Login times out on slow connections
APP-57  Story  To Do        Medium    2d ago   Remember the last project
```

> Jira Cloud only, not Data Center. Commands, flags, `--json` names, the columns of piped output and exit codes keep working in every 1.x release; new ones may be added. `jira api` reaches the rest of Jira's API.
>
> Not made by or connected with Atlassian. [jira-cli](https://github.com/ankitpokhrel/jira-cli) also installs a command called `jira`; if you have both, the first on your `PATH` wins.

- [Install](#install)
- [Log in](#log-in)
- [A Quick Tour](#a-quick-tour)
- [Contributing](#contributing)
- [Licence](#licence)

## Install
Linux, macOS and Windows, on amd64 and arm64. Pick one:

```sh
# with Go 1.27.5 or newer
go install github.com/adegoodyer/jira@latest

# or a release archive: unpack it and put jira on your PATH
# https://github.com/adegoodyer/jira/releases/latest

# or from a checkout (needs Go and Task: https://taskfile.dev)
git clone https://github.com/adegoodyer/jira && cd jira && task install && cd -
```

- each release has `checksums.txt` for checking the download
- check it worked: `jira --version`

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

   For sprints and boards, also these. Without them the rest still works, and `jira sprint` and `jira board` name the one that's missing:

   | Scope                             | For                                                      |
   | --------------------------------- | -------------------------------------------------------- |
   | `read:board-scope:jira-software`  | boards                                                   |
   | `read:project:jira`               | finding a project's boards                               |
   | `read:issue-details:jira`         | a board by its ID                                        |
   | `read:sprint:jira-software`       | sprints                                                  |
   | `write:sprint:jira-software`      | making and changing sprints, and moving issues into them |
   | `write:board-scope:jira-software` | moving issues back to the backlog                        |

   For versions, components, screens and editing projects, also `manage:jira-project`; for creating and deleting projects, fields, workflows and schemes, `manage:jira-configuration`.

3. Log in with it:

   ```sh
   jira auth login
   jira auth status
   ```

- the token goes in your system keyring, or in a file only you can read when there isn't one
- tokens without scopes work too, but can do everything you can

## A Quick Tour
```sh
jira issue list                           # yours that aren't finished
jira issue view ABC-123                   # or the one your git branch names
jira issue create -t Bug --summary "Login times out"
jira issue start ABC-123                  # assign it to you, move it to In Progress, make its branch
jira issue move Done --comment "Shipped"
jira status                               # what needs you, on every site
jira sprint view                          # the active sprint and its issues
jira api /rest/api/3/myself               # anything else in Jira's API
```

Everything else, from comments and attachments to sprints, epics, fields, workflows and schemes, is in **[the guide](docs/guide.md)**:

- Everyday work: [find issues](docs/guide.md#find-issues), [change issues](docs/guide.md#change-issues), [start work](docs/guide.md#start-work), [what needs you](docs/guide.md#what-needs-you), [sprints and boards](docs/guide.md#sprints-and-boards), [epics and sub-tasks](docs/guide.md#epics-and-sub-tasks)
- Setting up: [default project](docs/guide.md#default-project), [several sites](docs/guide.md#several-sites)
- Running Jira: [projects](docs/guide.md#projects), [custom fields](docs/guide.md#custom-fields), [workflows](docs/guide.md#workflows), [screens](docs/guide.md#screens), [schemes](docs/guide.md#schemes)
- Scripts: [scripts and CI](docs/guide.md#scripts-and-ci)

## Contributing
- bug reports, ideas and pull requests are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md), and [DEVELOPMENT.md](DEVELOPMENT.md) for building and testing
- report a security problem privately, as [SECURITY.md](SECURITY.md) says, not in a public issue

## Licence
[MIT](LICENSE)
