# Contributing

Bug reports, ideas and pull requests are welcome.

## Before you start
- search the [existing issues](https://github.com/adegoodyer/jira/issues) first
- for a new command or a change in behaviour, open an issue to agree it before writing code
- for a security problem, follow [SECURITY.md](SECURITY.md) instead of opening an issue

## Guidelines
- [docs/design.md](docs/design.md) has what's planned, and the decisions already made
- Jira Cloud only, not Data Center
- commands are `jira <thing> <action>`, with the same actions throughout
- names in `--json` output don't change
- write the test first, and have it run the whole command: see [DEVELOPMENT.md](DEVELOPMENT.md#testing)
- try changes on a Jira site of your own, never one other people rely on

## Pull requests
- one change each, on a branch named `<type>/<description>`, such as `fix/comment-links`
- commit subjects: one line saying what it does, such as `Add sprint list`
- add a line under `[Unreleased]` in [CHANGELOG.md](CHANGELOG.md) for anything a user would notice, and show new commands in [the guide](docs/guide.md)
- run `task check` before pushing

## Licence
Contributions are accepted under the [MIT licence](LICENSE).
