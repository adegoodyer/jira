# 0001 - Jira Cloud only, not Data Center

- Status: accepted (2026-12-14)
- Recorded: 2026-12-23, from the decisions table in docs/design.md and the git history

## Context

Jira comes in two forms: Jira Cloud, which Atlassian hosts and Jira Data Center, which organisations run themselves. The two have different logins, a different API (the HTTP interface a program uses to read and change Jira) and a different text format for descriptions and comments. The first commit with the login and issue commands (3b19511) already targets Cloud only.

## Decision

jira talks to Jira Cloud only. The README says so at the top, so nobody installs it for a Data Center site expecting it to work.

## Considered

- Supporting Data Center as well - not chosen because its login, API and text format all differ. Other alternatives not recorded

## Consequences

- People on Data Center cannot use the tool at all
- The README notes that it is not made by or connected with Atlassian
