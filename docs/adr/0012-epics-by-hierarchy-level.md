# 0012 - Epics are found by hierarchy level, not by type name

- Status: accepted (2026-12-15)
- Recorded: 2026-12-23, from the decisions table in docs/design.md and the git history

## Context

Jira projects name their issue types in their own way and in their own language, so a type called "Epic" cannot be relied on. Each issue type has a hierarchy level, a number saying where it sits (epics above ordinary issues, sub-tasks below). Jira's own error for putting an issue under a wrong parent talks about project IDs, which does not help the person.

## Decision

The epic commands (`jira epic list`, `view`, `add` and `remove`) find epics by hierarchy level. They check issue types before changing anything, so a wrong parent gets a clear message. `jira issue create --parent` only offers the types that can go there and picks the sub-task type when it is the only one.

## Considered

- Matching on the type name "Epic" - not chosen because projects name them their own way and in their own language

## Consequences

- The same commands work on projects with renamed or translated epic types
- The epic commands check issue types before changing anything
