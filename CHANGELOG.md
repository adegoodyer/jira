# Changelog

## [Unreleased]

### Added
- `jira auth login`, `status` and `logout`, for any number of sites, with API tokens with or without scopes
- `jira issue list` with filters, JQL, JSON and jq
- `jira issue view`, which finds the issue from the git branch when you don't name one
- `jira issue create`, `edit`, `assign`, `move` and `comment`, with descriptions and comments in Markdown
- `--field` for any field by name, `points` for story points, and short names of your own with `jira config set field.<name>`
- `jira config set`, `unset` and `list` for the default project and site, per git repository or everywhere
