# 0007 - Fields are set by name and checked against what the issue has

- Status: accepted (2026-12-14)
- Recorded: 2026-12-23, from the decisions table in docs/design.md and the git history

## Context

Jira identifies custom fields by IDs such as `customfield_10021` and these differ between sites. Which fields exist also differs between projects and issue types.

## Decision

`--field` sets any field by its name. The name is checked against the fields the issue really has before anything is sent. `points` is a built-in name for story points and `jira config set field.<name>` lets a person add short names of their own.

## Considered

- Using field IDs - not chosen because they differ between sites. Other alternatives not recorded

## Consequences

- The same command works on sites whose field IDs differ
- A field the issue does not have is caught before anything is sent
