# 0006 - Markdown in and out and edits keep blocks that did not change

- Status: accepted (2026-12-14)
- Recorded: 2026-12-23, from the decisions table in docs/design.md and the git history

## Context

Jira Cloud stores descriptions and comments in Atlassian Document Format (ADF), a nested JSON structure. Nobody writes it by hand. ADF can hold things Markdown cannot show, such as mentions of people and attachments, so turning a description into Markdown and back could lose them.

## Decision

Descriptions and comments are shown and written as Markdown, converted by `internal/adf`. When an issue is edited, every block of the description that is still the same is kept exactly as Jira had it, so changing one line cannot damage a mention or an attachment elsewhere. An edit that would still lose something stops unless it is forced.

## Considered

- Having people write ADF - ruled out because nobody writes it by hand. Other alternatives not recorded

## Consequences

- The converter needs careful testing: DEVELOPMENT.md asks for a fuzz test (`FuzzPlainText`) after changing how text is escaped, so that any text survives being shown and put back
- Markdown fixes keep appearing in the changelog, such as how a backslash before a line break is shown
- The Markdown library was changed to goldmark v2 on 2026-12-17 (commit 7ceab9a), which rewrote part of the converter without changing this decision
