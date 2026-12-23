# Architecture Decision Records

This folder records the decisions that shaped jira, the Jira Cloud command line tool in this repository: what was decided, what led to it, what else was considered and what it costs. It is for anyone who wants to know why the tool works the way it does before changing it. Short decisions with no real alternative stay as rows in the table in [docs/design.md](../design.md#decisions).

The records were written on 2026-12-23 from the design doc, the changelog and the git history, so each carries a `Recorded` line. Where the reason was never written down it says "not recorded" instead of guessing. New decisions get the next number and an ADR in the same change as the code. An accepted ADR is never rewritten: a changed decision gets a new ADR which names the one it replaces.

| ADR | Status | Summary |
| --- | ------ | ------- |
| [0001](0001-jira-cloud-only.md) | accepted (2026-12-14) | Jira Cloud only, because Data Center differs in login, API and text format |
| [0002](0002-api-tokens-not-oauth.md) | accepted (2026-12-14) | API tokens, because OAuth needs a client secret an open source program cannot keep |
| [0003](0003-issue-key-picks-the-site.md) | accepted (2026-12-14) | the issue key picks the site, with no switch command that would affect other terminals |
| [0004](0004-plain-output-no-full-screen.md) | accepted (2026-12-14) | plain output for pipes and scripts, no full-screen mode |
| [0005](0005-own-json-format.md) | accepted (2026-12-14) | `--json` with readable names and `jira api` for Jira's original |
| [0006](0006-markdown-in-and-out-keeping-unchanged-blocks.md) | accepted (2026-12-14) | Markdown for descriptions and comments, keeping blocks an edit did not change |
| [0007](0007-fields-by-name-checked-against-the-issue.md) | accepted (2026-12-14) | fields set by name and checked against the issue |
| [0008](0008-name-the-status-never-walk-transitions.md) | accepted (2026-12-14) | name the status wanted, never go through other statuses |
| [0009](0009-start-checks-everything-first.md) | accepted (2026-12-15) | `issue start` checks everything before changing anything |
| [0010](0010-sprint-issues-from-a-search.md) | accepted (2026-12-15) | a sprint's issues come from a search, not the sprint endpoint |
| [0011](0011-sprint-close-moves-issues-after-closing.md) | accepted (2026-12-15) | `sprint close` closes first, then moves unfinished issues |
| [0012](0012-epics-by-hierarchy-level.md) | accepted (2026-12-15) | epics found by hierarchy level, not by type name |
| [0013](0013-risky-changes-ask-first.md) | accepted (2026-12-15) | risky changes ask first, `--yes` skips the question |
| [0014](0014-workflows-edited-as-files.md) | accepted (2026-12-16) | workflows edited as files, applied only to the current version |
| [0015](0015-stable-interface-from-1-0.md) | accepted (2026-12-17) | a stable interface from 1.0, with breaking changes made before it |
