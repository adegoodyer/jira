# 0010 - A sprint's issues come from a search, not the sprint endpoint

- Status: accepted (2026-12-15)
- Recorded: 2026-12-23, from the decisions table in docs/design.md and the git history

## Context

Jira Software has endpoints for sprints and boards. The sprint endpoint needs more scopes (permissions on a token) than a search does and its issues would not come out as `jira issue list` gives them. Not every site has sprints either.

## Decision

`jira sprint view` finds a sprint's issues with an ordinary issue search. A sprint can be named by its ID, its name, `active` or `next`, because IDs are what Jira knows and the rest is what people say. `jira status` falls back when a site lacks sprints, the Flagged field or `updatedBy()`.

## Considered

- Reading the issues from the sprint endpoint - not chosen because it needs more scopes and the issues would not look like `issue list`'s

## Consequences

- The issues in a sprint are listed with the same columns and `--json` names as any other list
- The sprint and board commands still need extra scopes for the sprints themselves and name the one that is missing
