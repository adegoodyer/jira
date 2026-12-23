# 0011 - `sprint close` closes first, then moves unfinished issues

- Status: accepted (2026-12-15)
- Recorded: 2026-12-23, from the decisions table in docs/design.md and the git history

## Context

Closing a sprint in Jira can move its unfinished issues to another sprint or the backlog. Jira's API leaves them in the closed sprint when asked to close, so something else has to move them. The web interface's Complete sprint button moves them after closing.

## Decision

`jira sprint close` closes the sprint, then moves any unfinished issues to the sprint or backlog chosen, in that order, as Complete sprint does.

## Considered

- Moving the issues before closing - not chosen because moving them after, as Complete sprint does, keeps the sprint's report right

## Consequences

- The sprint's report stays right, matching the web interface
- jira has to make a second request to move the issues
