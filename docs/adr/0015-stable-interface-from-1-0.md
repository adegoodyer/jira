# 0015 - A stable interface from 1.0, with breaking changes made before it

- Status: accepted (2026-12-17)
- Recorded: 2026-12-23, from the changelog, the README and the git history

## Context

Scripts depend on what a command prints and how it is called. The versions before 1.0 (0.1.0 on 2026-12-15 to 0.5.0 on 2026-12-17) were released quickly while commands were being added, so names were not yet consistent.

## Decision

From 1.0.0 (2026-12-17) commands, flags, `--json` names, the columns of piped output and exit codes keep working in every 1.x release and new ones may be added. Before releasing 1.0 a review made names consistent (commit f5ead28) and 0.5.0 listed the breaking changes: `screen tab remove` became `screen tab delete`, `issue comment --file` became `--body-file` and several `--json` names changed (see [0005](0005-own-json-format.md)). 1.0.0 itself changed nothing since 0.5.0.

## Considered

- Not recorded

## Consequences

- Names and flags added from now on have to be right the first time, because they cannot be renamed or removed until 2.0
- The user guide, which ships in the release archives, repeats the promise
