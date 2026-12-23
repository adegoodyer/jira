# 0008 - You name the status you want and jira never passes through others

- Status: accepted (2026-12-14)
- Recorded: 2026-12-23, from the decisions table in docs/design.md and the git history

## Context

In Jira an issue moves between statuses through transitions that a workflow allows. Moving to a status that is not reachable directly could mean going through several others. Each transition can notify people, such as the reporter or watchers.

## Decision

`jira issue move Done` takes the status wanted, not the transition. It never goes through other statuses to get there.

## Considered

- Walking through intermediate transitions to reach the status - not chosen because it can notify people. Other alternatives not recorded

## Consequences

- Nobody gets notifications for steps they did not ask for
