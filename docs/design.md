# Design

- [What It Is](#what-it-is)
- [Decisions](#decisions)
- [Decision Records](#decision-records)
- [Roadmap](#roadmap)

## What It Is
- a full Jira Cloud client for people at a terminal: quick, readable, scriptable, open source
- Jira only. Nothing is shared with other tools but text, such as a branch name

## Decisions
This table gives the short reason for each decision. The ones that weighed a real alternative or changed something later have a full record in [Decision Records](#decision-records).

| Decision | Why |
| --- | --- |
| Jira Cloud only | Data Center has different logins, API and text format |
| `jira <thing> <action>`, with the same verbs throughout | guessable. `status`, `auth`, `api` and `completion` are the exceptions |
| "issue", not "work item" | it's what people say |
| API tokens, not OAuth | Atlassian's OAuth needs a client secret, which an open source program can't keep |
| The issue key picks the site; no switch command | a switch in one terminal would change every other |
| Plain output, no full-screen mode | it works in pipes and scripts; others do full-screen already |
| `--json` has its own format | Jira's is deeply nested, with names like `customfield_10021`. `jira api` will give the original |
| Markdown in and out | nobody writes Atlassian Document Format by hand. An edit that would lose something stops unless forced |
| An edit keeps every block of a description that's still the same | so changing one line can't damage a mention or an attachment elsewhere |
| Fields are set by name, and checked against what the issue really has | IDs differ between sites, and which fields exist differs between projects |
| `start` prefers a status called In Progress | most workflows have others that count as in progress, such as In Review, and these come later |
| `start` checks everything before changing anything | a branch name git would refuse, or a choice of status, shouldn't leave the issue half started |
| `status` shows each issue once, in the first part it's in | in progress and overdue is overdue; the same issue twice is noise |
| `status` falls back when a site lacks something | not every site has sprints, the Flagged field or `updatedBy()` |
| A sprint's issues come from a search, not the sprint endpoint | it needs no more scopes, and the issues come out as `issue list` gives them |
| A sprint is named by ID, name, `active` or `next` | IDs are what Jira knows; the rest is what people say |
| Epics are found by hierarchy level, not by type name | projects name them their own way, and in their own language |
| Epic commands check issue types before changing anything | Jira's own errors for a wrong parent are about project IDs, which doesn't help |
| A link is given as Jira words it: `ABC-1 blocks ABC-2` | it reads as a sentence, and works with a site's own link types |
| A time is checked before it's sent | Jira takes "0m" and makes an empty worklog |
| Downloads ask Jira not to redirect | the redirect goes to another address; this way the login only goes where it's meant for |
| A download keeps only the attachment's name | the name comes from Jira, and could hold a path |
| A clone copies each field in the form a new issue takes | Jira doesn't take back everything it gives, such as a team-managed project's restrictions |
| `field create` takes plain types, such as select, and sets the searcher | Jira's type and searcher keys are long, and a field without a searcher can't be searched |
| A workflow file has statuses by name and Jira's rules as they are | names are what people edit; rules are too varied to rewrite, and are kept whole |
| `workflow apply` needs the file to be of the workflow's current version | applying over someone else's change would quietly undo it |
| `sprint close` closes first, then moves unfinished issues | Jira's API leaves them in the closed sprint; moving them after, as Complete sprint does, keeps the sprint's report right |
| You name the status you want, not the transition | and it never goes through others to get there, as that can notify people |
| No Homebrew | installs are `go install`, a release archive, or a checkout |
| Risky changes ask first | `--yes` skips it, and scripts need it. Deleting a project or field means typing its name |
| Workflows are edited as files | export, diff, validate, apply: there's too much in one for flags |

## Decision Records
The longer reasoning is in [docs/adr](adr/README.md), one file per decision, written on 2026-12-23 from this table, the changelog and the git history:

- [Jira Cloud only](adr/0001-jira-cloud-only.md) and [API tokens, not OAuth](adr/0002-api-tokens-not-oauth.md)
- [the issue key picks the site](adr/0003-issue-key-picks-the-site.md), [plain output](adr/0004-plain-output-no-full-screen.md) and [`--json` format](adr/0005-own-json-format.md)
- [Markdown and kept blocks](adr/0006-markdown-in-and-out-keeping-unchanged-blocks.md), [fields by name](adr/0007-fields-by-name-checked-against-the-issue.md), [status by name](adr/0008-name-the-status-never-walk-transitions.md) and [`start` checks first](adr/0009-start-checks-everything-first.md)
- [sprint issues from a search](adr/0010-sprint-issues-from-a-search.md), [`sprint close`](adr/0011-sprint-close-moves-issues-after-closing.md) and [epics by level](adr/0012-epics-by-hierarchy-level.md)
- [risky changes ask first](adr/0013-risky-changes-ask-first.md), [workflows as files](adr/0014-workflows-edited-as-files.md) and [the 1.x promise](adr/0015-stable-interface-from-1-0.md)

## Roadmap
1. **Issues**
   - ✅ `auth`, `config`, `issue list`, `issue view`
   - ✅ `issue create`, `edit`, `assign`, `move`, `comment`
   - ✅ `issue branch-name`, and `issue start`: assign to you, move to In Progress, then make the branch with git or your own command
   - ✅ `status`: what needs you today, on every site
   - ✅ `api`
2. **Planning**
   - ✅ `sprint list`, `view`, `add`, `remove`; `board list`, `view`
   - ✅ `sprint create`, `start`, `close`, `edit`
   - ✅ `epic list`, `view`, `add`, `remove`; sub-tasks in `issue view`; `issue list --parent`
   - ✅ `issue link`, `unlink`, `watch`, `unwatch`, `log`
   - ✅ `issue attach`, `download`, `detach`
   - ✅ `issue clone`, `delete`
3. **Projects and fields**
   - ✅ `project list`, `view`
   - ✅ `version list`, `view`, `create`, `release`, `delete`; `component list`, `create`, `delete`
   - ✅ `project create`, `edit`, `delete`, `restore`
   - ✅ `field list`, `view`, `create`, `edit`, `delete`, `restore`
   - ✅ `field option list`, `add`, `rename`, `disable`, `enable`, `move`, `delete`; `field context list`, `create`, `edit`, `delete`
4. **Workflows, screens and schemes**
   - ✅ `workflow list`, `view`, `statuses`
   - ✅ `workflow export`, `validate`, `diff`, `apply`, `create`
   - ✅ `screen list`, `view`; `screen field add`, `remove`, `move`; `screen tab add`, `rename`, `move`, `delete`
   - ✅ `project schemes`, `scheme list`, `scheme assign`
5. **1.0**
   - ✅ a review: consistent `--json` names and commands, and a user guide
   - ✅ 1.0: what scripts use keeps working in every 1.x release
