# 0005 - `--json` has its own format, with `jira api` for Jira's original

- Status: accepted (2026-12-14)
- Recorded: 2026-12-23, from the decisions table in docs/design.md, the changelog and the git history

## Context

Jira's own JSON is deeply nested and names custom fields by number, such as `customfield_10021`, which differs between sites. Scripts that read it have to know those numbers. A tool's `--json` output is also what scripts depend on, so its names matter once people use it.

## Decision

`--json` prints jira's own format with readable names, such as `"Story Points": 5`. `jira api` sends any request to Jira's REST API and gives the original response for anything the commands do not cover.

Before 1.0 the names were made consistent (commit f5ead28, 2026-12-17): IDs are always strings, a project's and component's count of issues is `issueCount`, a version's dates are `start` and `release` and a screen's schemes are `usedBy`. That release said plainly that scripts may need changing, so names would be settled before 1.0 froze them (see [0015](0015-stable-interface-from-1-0.md)).

## Considered

- Passing Jira's JSON through - not chosen because of the nesting and the numbered custom field names. `jira api` covers anyone who wants the original

## Consequences

- Every command maps Jira's response to jira's format, which needs tests
- Detail jira does not map is only reachable through `jira api`
