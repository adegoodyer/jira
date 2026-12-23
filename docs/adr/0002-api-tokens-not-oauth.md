# 0002 - API tokens, not OAuth

- Status: accepted (2026-12-14)
- Recorded: 2026-12-23, from the decisions table in docs/design.md and the git history

## Context

Jira Cloud offers two ways for a program to act as a user. OAuth is a sign-in flow where the user approves the program in a browser and the program receives a token. An API token is a string the user creates in their Atlassian account settings and gives to the program. Atlassian's OAuth needs a client secret, which is a password belonging to the program itself. An open source program cannot keep one because anyone can read its source code.

## Decision

`jira auth login` takes an API token, with or without scopes (a scope limits what the token can do, such as `read:jira-work`). The token is stored in the system keyring or in a file only the user can read when there is no keyring. Any number of sites can be logged in at once.

## Considered

- OAuth - not chosen because the client secret could not be kept private in an open source program

## Consequences

- The user creates a token by hand and picks its scopes, which the README's Log in section walks through
- A token with scopes limits what the tool can do, so commands that need more scopes say which one is missing. A token without scopes can do everything the user can
- The README and changelog list the scopes each group of commands needs
