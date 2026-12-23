# 0004 - Plain output, no full-screen mode

- Status: accepted (2026-12-14)
- Recorded: 2026-12-23, from the decisions table in docs/design.md and the git history

## Context

Some command line tools for Jira open a full-screen interface that takes over the terminal. jira is meant to be quick, readable and easy to script.

## Decision

Every command prints plain text: tables, lines and `--json`. There is no full-screen mode.

## Considered

- A full-screen interface - not chosen because plain output works in pipes and scripts. Other tools already do full-screen

## Consequences

- Output can be piped to other commands and used in scripts
- Anyone who wants an interactive browser has to use another tool
