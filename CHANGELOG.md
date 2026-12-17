# Changelog

## [Unreleased]

### Fixed
- Markdown in descriptions and comments: `\\` just before a line break gives one backslash, not two, and a bare link with `*` in it is linked whole

## [1.0.0] - 2026-12-17

### Changed
- 1.0: commands, flags, `--json` names, the columns of piped output and exit codes keep working in every 1.x release; new ones may be added. Nothing else changed since 0.5.0

## [0.5.0] - 2026-12-17

### Added
- `--json` for `jira auth status` and `jira config list`
- `jira workflow create` and `jira screen tab add` print the new workflow's or tab's ID, as the other create commands do

### Changed
- **scripts may need changing**: the `--json` names, `screen tab delete` and `--body-file` below are breaking changes, made so names are consistent before 1.0 freezes them
- the README is shorter: install, log in and a quick tour; everything else is in [the guide](https://github.com/adegoodyer/jira/blob/master/docs/guide.md), which comes in the release archives too
- in `--json`, board and sprint IDs, and a sprint's `board`, are strings, as every other ID is
- in `--json`, a project's and a component's number of issues is `issueCount`, not `issues`, which is a list of issues elsewhere
- in `--json`, a version's dates are `start` and `release`, not `startDate` and `releaseDate`, and a screen's schemes are `usedBy`, not `usedIn`
- `jira screen tab remove` is now `jira screen tab delete`, as it deletes the tab; remove means taking something off
- `jira issue comment --file` is now `--body-file`, still `-F`

### Fixed
- `jira workflow diff` and `apply` no longer see changes in a file of one of Jira's own workflows, whose rules Jira gives new IDs on every read

## [0.4.0] - 2026-12-16

### Added
- `jira workflow list`, `view`, with its statuses, transitions and the projects that use it, and `statuses`
- `jira workflow export`, `diff`, `validate`, `apply` and `create`: workflows edited as files, checked by Jira before they're changed
- `jira screen list` and `view`, `jira screen field add`, `remove` and `move`, and `jira screen tab add`, `rename`, `move` and `remove`
- `jira project schemes`, `jira scheme list`, with the projects that use each, and `jira scheme assign`, which switches workflow schemes with `--map` for statuses the new workflows haven't

### Changed
- `jira project delete` says that a company-managed project's workflow and schemes stay
- screens need `manage:jira-project` on a token with scopes; workflows and most schemes need `manage:jira-configuration`, as a Jira admin. See [Log in](https://github.com/adegoodyer/jira#log-in). The rest works without them

## [0.3.0] - 2026-12-16

### Added
- `jira project list`, on every site, and `jira project view`, with issue types, components and versions
- `jira version list`, `view`, `create`, `release` and `delete`, and `jira component list`, `create` and `delete`
- `jira project create`, `edit`, `delete`, which moves it to the trash once you've typed its name, and `restore`
- `jira field list`, `view`, with each context's projects, issue types and options, `create`, `edit`, `delete`, which moves it to the trash once you've typed its name, and `restore`
- `jira field option list`, `add`, `rename`, `disable`, `enable`, `move` and `delete`, and `jira field context list`, `create`, `edit` and `delete`

### Changed
- changing versions and components, and editing projects, need `manage:jira-project` on a token with scopes; creating and deleting projects, and fields, need `manage:jira-configuration`, as a Jira admin. See [Log in](https://github.com/adegoodyer/jira#log-in). The rest works without them

### Fixed
- when Jira refuses something with a 401 and says why, that's shown, not a suggestion that the token has expired

## [0.2.0] - 2026-12-15

### Added
- `jira sprint list`, `view`, `add` and `remove`: see a sprint's issues, and move issues into a sprint or back to the backlog
- `jira board list` and `view`, and `jira config set board` for a project with several boards
- `jira sprint create`, `start`, `close` and `edit`. `close` can move unfinished issues to another sprint, as Jira's Complete sprint does
- `jira epic list`, `view`, `add` and `remove`, and `jira issue list --parent`
- `jira issue view` lists sub-tasks, or an epic's issues
- `jira issue link` and `unlink`, `watch` and `unwatch`, and `log` for time spent; `jira issue view` shows links, watchers and time
- `jira issue attach`, `download` and `detach`; `jira issue view` lists attachments
- `jira issue clone`, which copies what a new issue can have and links the copy, and `jira issue delete`

### Changed
- `jira issue create --parent` only offers the types that can go there, and picks the sub-task type when it's the only one
- `jira board` and `jira sprint` need more scopes on a token with scopes: see [Log in](https://github.com/adegoodyer/jira#log-in). The rest works without them

## [0.1.0] - 2026-12-15

### Added
- `jira auth login`, `status` and `logout`, for any number of sites, with API tokens with or without scopes
- `jira issue list` with filters, JQL, JSON and jq, and `jira issue view`, which finds the issue from the git branch when you don't name one
- `jira issue create`, `edit`, `assign`, `move` and `comment`, with descriptions and comments in Markdown
- `--field` for any field by name, `points` for story points, and short names of your own with `jira config set field.<name>`
- `jira issue start` and `create --start`: assign the issue to you, move it to In Progress and make its git branch
- `jira issue branch-name`, and `jira config set branch` and `branch-command` to change how branches are named and made
- `jira status`: what's in progress, up next, overdue or flagged, and changed by others, on every site
- `jira api`: any request to Jira's REST API, with fields, `--paginate` for every paging style Jira uses, and `{issue}` and `{project}` in the path
- `jira config set`, `unset` and `list` for the default project and site, per git repository or everywhere
