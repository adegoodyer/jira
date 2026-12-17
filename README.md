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

> Pre-1.0, so details may still change between minor releases. Jira Cloud only, not Data Center. What's next is on the [roadmap](docs/design.md#roadmap); `jira api` reaches the rest of Jira's API already.
>
> Not made by or connected with Atlassian. [jira-cli](https://github.com/ankitpokhrel/jira-cli) also installs a command called `jira`; if you have both, the first on your `PATH` wins.

- [Install](#install)
- [Log in](#log-in)
- [Find Issues](#find-issues)
- [Change Issues](#change-issues)
  - [Fields](#fields)
  - [Descriptions and Comments](#descriptions-and-comments)
  - [Links, Watchers and Time](#links-watchers-and-time)
  - [Attachments](#attachments)
- [Start Work](#start-work)
- [Sprints and Boards](#sprints-and-boards)
- [Epics and Sub-tasks](#epics-and-sub-tasks)
- [What Needs You](#what-needs-you)
- [Projects](#projects)
- [Custom Fields](#custom-fields)
- [Workflows](#workflows)
- [Screens](#screens)
- [Schemes](#schemes)
- [Default Project](#default-project)
- [Several Sites](#several-sites)
- [Scripts and CI](#scripts-and-ci)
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

## Find Issues
```sh
jira issue list                                     # yours that aren't finished
jira issue list --assignee none --type Bug          # bugs nobody has
jira issue list --status "In Review" --assignee any
jira issue list --jql "sprint in openSprints()"     # your own JQL

jira issue view ABC-123
jira issue view                                     # the one your git branch names: feat/ABC-123-new-login
jira issue view ABC-123 --web                       # in the browser
jira issue list --parent ABC-40                     # in an epic, or sub-tasks of an issue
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
git log -5 --oneline | jira issue comment ABC-123 --body-file -

jira issue clone ABC-123 --subtasks                 # a copy, linked to it as Jira's Clone does
jira issue delete ABC-123                           # asks first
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

### Links, Watchers and Time
```sh
jira issue link ABC-1 blocks ABC-2                  # or "is blocked by", relates, duplicates...
jira issue unlink ABC-1 ABC-2
jira issue watch ABC-1 ABC-2                        # --user for someone else
jira issue unwatch ABC-1
jira issue log ABC-123 "1h 30m" --comment "Fixed the timeout"
jira issue log 2h --remaining 1d                    # the issue your git branch names, with a new estimate
```

- a link reads the way Jira words it, first issue first; enough of the words to tell which will do
- `issue view` shows links, how many are watching, and the time logged against the estimate

### Attachments
```sh
jira issue attach ABC-123 screenshot.png app.log
kubectl logs deploy/api | jira issue attach ABC-123 - --name api.log
jira issue download ABC-123 screenshot.png          # or --all, into --dir
jira issue detach ABC-123 old-screenshot.png        # asks first
```

- by name, or by ID when two share a name; `issue view` lists them
- a download never replaces a file that's there unless you add `--clobber`, and only the attachment's name is used, never a path in it

## Start Work
```sh
jira issue start ABC-123                  # assign it to you, move it to In Progress, make its branch
jira issue create -t Bug --summary "Login times out" --start
jira issue branch-name ABC-123            # feat/ABC-123-new-login, or fix/ for a bug
```

- run it in your clone: it makes the branch, or switches to it if it's there already
- in a workflow with no In Progress status, it uses the only other one that counts as in progress, or asks
- the issue's key goes in the branch name, so Jira links the two once your site is connected to Bitbucket, GitHub or GitLab

To make branches some other way, or name them differently:

```sh
jira config set branch-command "git switch -c {branch} origin/main"   # for this repository
jira config set branch "{key}-{summary}" --global
```

## Sprints and Boards
```
$ jira sprint view
APP Sprint 12  active
2026-12-07 to 2026-12-21, 7 days left
Goal: Ship the new login
https://example.atlassian.net/secure/RapidBoard.jspa?rapidView=12

KEY     TYPE   STATUS       PRIORITY  ASSIGNEE      UPDATED  SUMMARY
APP-42  Bug    In Progress  High      Ada Lovelace  3h ago   Login times out on slow connections
APP-57  Story  To Do        Medium                  2d ago   Remember the last project

1 to do, 1 in progress, 0 done
```

```sh
jira sprint list                          # active and future; --all for closed ones too
jira sprint view next                     # or an ID, or a name or part of one
jira sprint add next ABC-123 ABC-124      # move issues into a sprint
jira sprint add active                    # the issue your git branch names
jira sprint remove ABC-123                # back to the backlog

jira sprint create --start 2027-01-04 --length 2w   # named after the last: ABC Sprint 8
jira sprint start                         # the next one; asks first
jira sprint close --unfinished next       # unfinished issues go to the next sprint, or the backlog
jira sprint edit --goal "Ship the login"

jira board list
jira board view --web
```

- the board is the current project's. If it has several, pick one with `--board`, or `jira config set board <board>`
- a sprint's ID needs no board: IDs are unique on a site
- piped, `jira sprint view` prints its issues as `jira issue list` does
- `start` and `close` can't be undone, so they ask first; `--yes` skips that, and scripts need it

## Epics and Sub-tasks
```sh
jira epic list                                      # the project's epics that aren't finished
jira epic view ABC-40                               # an epic and its issues
jira epic view                                      # the epic of the issue your git branch names
jira epic add ABC-40 ABC-123 ABC-124
jira epic remove ABC-123

jira issue create --parent ABC-123 --summary "Write tests"   # a sub-task
jira issue create --parent ABC-40 -t Story --summary "Dark mode"
```

- epics are found by where they sit, above stories and below nothing, so it works whatever a project calls them
- `issue view` lists an issue's sub-tasks, or an epic's issues
- under an epic a new issue can be any type but an epic or sub-task; under anything else, only a sub-task, which is picked when there's one

## What Needs You
```
$ jira status
In progress
  APP-42  In Progress  3h ago  Login times out on slow connections

Up next, in the sprint
  APP-57  Medium  Remember the last project

Needs attention
  APP-31  overdue by 2 days  Renew the certificate

Changed in the last day
  APP-12  Bob Stone  1h ago  Search is slow
```

- every site you're logged in to; `--site` or `--project` for one
- up next is your to-dos in an open sprint, or your most important ones when there's no sprint
- needs attention is overdue, due within 3 days, or flagged
- changed is what you reported or watch, and someone else changed but you didn't
- each issue is shown once; `--json` for scripts

## Projects
```sh
jira project list                         # on every site; --site for one
jira project view ABC                     # lead, issue types, components and versions
jira project view --web                   # the current project, in the browser
jira project create SHOP --name "Shop app"          # team-managed scrum, led by you, unless you say
jira project edit SHOP --lead "Bob Stone"
jira project delete SHOP                  # to the trash, once you've typed its name; a company-managed one's schemes stay
jira project restore SHOP

jira version list                         # unreleased first, with how many issues are done
jira version view 1.4                     # and the issues it's the fix version of
jira version create 1.6 --release-date 2027-01-31
jira version release 1.4 --unfinished 1.5 # unfinished issues move on, as Jira's Release does
jira version delete 1.5 --move-to 1.6     # asks first

jira component list
jira component create Search --lead "Bob Stone"
jira component delete Web --move-to Frontend
```

- listing projects also remembers them, so a new project's key finds its site straight away
- creating, releasing and deleting versions and components needs the `manage:jira-project` scope, and deleting them needs the Administer projects permission in the project
- `project edit` needs `manage:jira-project` too; `project create`, `delete` and `restore` need `manage:jira-configuration`, as a Jira admin

## Custom Fields
```sh
jira field list                           # custom fields; --all adds Jira's own, --search narrows it
jira field view "Story Points"            # its type, JQL name, and each context's projects, issue types and options
jira field create Risk --type select --option Low --option High
jira field edit Risk --description "How bad it could be"
jira field delete Risk                    # to the trash, with its values, once you've typed its name
jira field restore customfield_10050

jira field option add Risk Medium         # rename, disable, enable, move and delete too
jira field option move Risk Medium --after Low
jira field option disable Risk Unknown    # kept on issues that have it, but can't be chosen
jira field context create Area Shop --project SHOP --type Bug
jira field context edit Area Shop --add-project WEB
```

- a field is its name, or its ID: `customfield_10050`, `10050` or `cf[10050]`
- locked fields belong to Jira or an app, and can't be changed
- these need `manage:jira-configuration`, as a Jira admin, apart from `list` and the basics in `view`
- a new field isn't on any screen, so it can't be set on issues until it's added to one in Jira's settings
- a field's contexts say which projects and issue types it's for, each with options of its own: `--context` picks one, or `-p` the one for a project
- team-managed projects have fields of their own, so a site's field can't be set up for them

## Workflows
```sh
jira workflow list
jira workflow view "Bug flow"             # its statuses, the transitions between them, and who uses it
jira workflow statuses -p ABC             # the statuses a project's issues can have

jira workflow export "Bug flow" -o flow.yaml        # edit it, then:
jira workflow diff flow.yaml              # what would change
jira workflow validate flow.yaml          # what Jira thinks of it
jira workflow apply flow.yaml             # shows the changes, asks, then makes them
jira workflow create flow.yaml --name "Bug flow, with review"
```

- these need `manage:jira-configuration`, as a Jira admin, apart from `workflow statuses`
- the file has statuses by name, and transitions from `any`, `create` or a list of statuses; rules are Jira's own, as it gave them
- a new status needs a category: `{name: Blocked, category: in-progress}`
- a file has to be of the workflow as it is: if someone's changed it since the export, export it again

## Screens
```sh
jira screen list --search bug
jira screen view "ABC: Scrum Bug Screen"  # its tabs and fields, and the screen schemes that use it
jira screen field add "ABC: Scrum Bug Screen" Risk --tab Details
jira screen field move "ABC: Scrum Bug Screen" Risk --after Priority
jira screen field remove "ABC: Scrum Bug Screen" Environment
jira screen tab add "ABC: Scrum Bug Screen" Estimates     # rename, move --to and delete too
```

- these need `manage:jira-project`
- a field is its name or ID, as in `jira field view`; one the screen has already is left where it is

## Schemes
```sh
jira project schemes ABC                  # the workflow, issue type, screen, field, permission, notification and security schemes it uses
jira scheme list workflow                 # and which projects use each; issue-type, permission, notification...
jira scheme assign permission "Locked down" -p ABC                # asks first
jira scheme assign workflow "Bug flows" -p ABC --map "In Review=In Progress"
```

- switching a workflow scheme moves the project's issues to the new workflows' statuses: when it hasn't all of them, `--map` says where issues in each go, and the error lists the project's statuses
- a team-managed project sets itself up, so it doesn't use shared schemes apart from its own permission, notification and security ones
- seeing and changing them needs `manage:jira-configuration`, as a Jira admin, apart from permission schemes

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
- `jira api` makes any request to [Jira's REST API](https://developer.atlassian.com/cloud/jira/platform/rest/v3/), for anything the commands don't cover:

```sh
jira api issue/{issue} --jq .fields.status.name             # {issue} is the one your branch names
jira api search/jql -f jql="project = ABC" --paginate --jq ".[].key"
jira api /rest/agile/1.0/board --paginate                   # boards and sprints too
jira api -X PUT issue/ABC-123 -F fields.customfield_10016=5
```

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
