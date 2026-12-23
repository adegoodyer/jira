# 0003 - The issue key picks the site, with no switch command

- Status: accepted (2026-12-14)
- Recorded: 2026-12-23, from the decisions table in docs/design.md and the git history

## Context

jira can be logged in to several Jira sites at once. Every command needs to know which site it is talking to. A command that switches a "current" site and stores it would affect every terminal open on the same machine.

## Decision

The site is worked out from what the command is given. An issue key such as `ABC-123` belongs to a project and so to a site and `--site` or `--project` name one directly. A default project and site can be set per git repository or everywhere with `jira config set`. There is no command to switch the current site.

## Considered

- A switch command, as some tools have - not chosen because a switch made in one terminal would change the site every other terminal uses

## Consequences

- Commands that list things, such as `jira status`, cover every site logged in unless `--site` or `--project` narrows them
- Nothing is shared between terminals except the saved defaults, which are explicit
