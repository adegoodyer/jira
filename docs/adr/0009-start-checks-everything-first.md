# 0009 - `issue start` checks everything before changing anything

- Status: accepted (2026-12-15)
- Recorded: 2026-12-23, from the decisions table in docs/design.md and the git history

## Context

`jira issue start` does three things: assign the issue to you, move it to In Progress and make a git branch. A branch name git refuses or an unclear choice of status, discovered at the last step would leave the issue half started.

Most workflows also have several statuses that count as in progress, such as In Review, which come later in the flow.

## Decision

`start` works out the branch name and the status to move to and stops if either is a problem, before it changes the issue. It prefers a status called In Progress when there are several candidates.

## Considered

- Not recorded

## Consequences

- A branch name git would refuse or an unclear choice of status, stops the command before the issue is touched
- `jira config set branch` and `branch-command` let a person change how the branch is named and made and those are checked too
