# 0013 - Risky changes ask first and `--yes` skips the question

- Status: accepted (2026-12-15)
- Recorded: 2026-12-23, from the decisions table in docs/design.md and the git history

## Context

Some commands delete or overwrite things in Jira, such as an issue, a project or a field. Deleted projects and fields go to Jira's trash and can be restored (`project restore`, `field restore`). The date is that of the first commit with a deletion (127d229, `issue delete`) and is not written down in the design doc.

## Decision

Risky changes ask for confirmation. `--yes` skips the question and scripts need it. Deleting a project or a field means typing its name. `jira project delete` says that a company-managed project's workflow and schemes stay behind.

## Considered

- Not recorded

## Consequences

- Scripts have to pass `--yes` deliberately
- Typing a name makes the most damaging deletions hard to do by accident
