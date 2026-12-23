# 0014 - Workflows are edited as files and apply needs the current version

- Status: accepted (2026-12-16)
- Recorded: 2026-12-23, from the decisions table in docs/design.md and the git history

## Context

A Jira workflow, which is the set of statuses and transitions an issue goes through, holds too much for command line flags. Applying a file over a workflow someone else changed since it was exported would quietly undo their change.

## Decision

`jira workflow export`, `diff`, `validate`, `apply` and `create` work with a YAML file. The file names statuses by name and keeps Jira's rules exactly as they are. `workflow apply` shows the changes and asks first and it requires the file to be of the workflow's current version. Jira checks a file before anything changes. `jira scheme assign` switches workflow schemes with `--map` for statuses the new workflows do not have.

## Considered

- Flags for each change - ruled out because of how much a workflow holds
- Rewriting Jira's rules into jira's own format - not chosen because rules are too varied to rewrite, so they are kept whole

## Consequences

- People edit workflows with their own editor and read a diff before applying
- Jira gives its own workflows' rules new IDs on every read, which 0.5.0 had to stop treating as changes
- The YAML library was moved to v4 on 2026-12-17 (commit 0f3b50b), keeping files unwrapped as before
- Workflows need the `manage:jira-configuration` scope and a Jira admin, as the changelog for 0.4.0 says
