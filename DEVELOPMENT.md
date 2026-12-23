# Developing jira

- [Layout](#layout)
- [Tasks](#tasks)
- [Testing](#testing)
- [Rules](#rules)
- [Releasing](#releasing)

## Layout
```
main.go              terminal, signals, version -> internal/cli
internal/
  cli/               the commands. site.go picks the site, project and issue
  jira/              API client, and the types --json prints
  adf/               Jira's text format <-> Markdown. Edit keeps the blocks that didn't change
  config/            sites and defaults; tokens in the keyring
  gitrepo/           branch, and settings in the repository's git config
  term/              colour, tables, ages, cleaning text from Jira
  workflowfile/      workflows as files people edit, and back into Jira's requests
  textdiff/          the line diff workflow diff and apply show
  jiratest/          fake Jira for the tests
```

- what's planned and why: [docs/design.md](docs/design.md) and the reasoning behind each decision in [docs/adr](docs/adr/README.md)
- API reference: [platform](https://developer.atlassian.com/cloud/jira/platform/rest/v3/) and [software](https://developer.atlassian.com/cloud/jira/software/rest/) (boards, sprints). Each endpoint lists its scopes; the software pages are long, and [its OpenAPI file](https://dac-static.atlassian.com/cloud/jira/software/swagger.v3.json) has them all

## Tasks
```sh
task check     # everything CI runs - before committing
task build     # bin/jira
task install   # ~/go/bin/jira
```

## Testing
- `go test ./internal/adf -fuzz FuzzPlainText` after changing how text is escaped: any text has to survive being shown and put back
- write the test first. Each runs a whole command against the fake Jira: `newEnv(t, acme()).login("acme").ok("issue", "list")`
- the fake refuses wrong scopes, the wrong address for a token, and requests it doesn't know. Make it behave like the real thing, not like the code
- no real Jira in tests or CI. Try changes by hand on a personal site, never a work one
- `JIRA_CONFIG_DIR=$(mktemp -d)` keeps a trial away from your own logins

## Rules
- **Tokens with scopes only work through `api.atlassian.com`**, and ones without only on the site's own address. `jira.Connect` finds out which
- **Pass the scope to every request**, so an error can name the one that's missing. Jira Software's API (boards, sprints) has no classic scopes: give all the granular ones its reference lists, separated by spaces
- **A search that finds nothing may be a mistake**: for a field or value that doesn't exist, Jira answers with no issues and no error. `Search` then asks `jql/parse`
- **"scope does not match" can also mean the address is wrong**: the gateway says the same for an endpoint that doesn't exist, so `jira api` says both
- **Jira pages lists three ways**: `startAt` with `total` or `isLast`, `nextPageToken`, or not at all. `apiPages` follows each
- **A link's ends are named backwards**: for "ABC-1 blocks ABC-2", ABC-1 is the `inwardIssue`. `jira.Link` takes them in reading order
- **Files have no time limit**: uploads and downloads use `Client.transfer`, which only the context ends. An upload is never repeated, as its file can't be read twice
- **Jira doesn't take back what it gives**: a field's value from an issue isn't always one a new issue takes. `jira.Clone` turns each kind it knows into the form for a new issue, and leaves the rest out
- **"No permission" can come as a 400, 401 or 403**: go by Jira's message. A 401 with `errorMessages` is Jira refusing, not the gateway refusing the login (`Error.Explained`)
- **Asking for a field's options is a 400 when it has none**: `Contexts` takes that as no options
- **A new select or date field isn't found by JQL at first**, though its searcher is set: not after minutes, nor on a screen no project uses. A new text field is found at once (seen 2026-12-16). Don't test searching straight after `field create`
- **Field contexts conflict on a project and issue type**: two contexts can't both cover the same project for the same issue type, where every project and every issue type count as values of their own. A team-managed project in a context is "not found", so `projectIDs` refuses it first
- **A transition's `jira.i18n.title` property beats its name**: `workflowfile` drops it when a transition is renamed. A workflow update can't rename the workflow, and has to list every status it uses, new ones with a category and no ID
- **A status a workflow update makes belongs to the whole site**, and stays when the workflow stops using it
- **Some lists aren't paged**: `workflowscheme/project` gives just `values`, whatever `startAt` says. `pages` takes a list without `isLast` or `total` as whole; anything else would ask for ever
- **`status` leaves out statuses no project uses**; `statuses/search` has them all
- **A workflow scheme switch is a task**: Jira answers 303, Go follows it to the task, and `waitTask` waits. A task's `result` is an object. Jira wants status mappings for every issue type, and its error names types, not statuses
- **Only repeat a change after a 429**: after anything else it may have been made
- **Don't lose what someone typed**: if text from the editor can't be used, `keep` saves it and says where
- **An editor can return before the file is saved**, as `code` does. `waitOption` has the option each one needs; for others it asks
- **Quote what goes into a branch command** (`runBranchCommand`): the name can come from a template with any characters in it
- **Ask Jira what fields there are** (`CreateFields`, `EditFields`): a team-managed project may have no priority, and a company-managed one no story points
- **Clean text from Jira** (`term.Clean`, `term.Line`) before printing it
- **1.x keeps what scripts use**: commands, flags, `--json` names, the columns of piped output and exit codes don't change or go; adding is fine. Anything else waits for a 2.0
- **Messages go to standard error**, results to standard output
- a decision with a real alternative gets a record in [docs/adr](docs/adr/README.md), numbered next and added to its index, in the same change as the code
- every user-visible change gets a line under `[Unreleased]` in [CHANGELOG.md](CHANGELOG.md), and new commands a place in [the guide](docs/guide.md); the README keeps install, log in and a short tour

## Releasing
1. rename `[Unreleased]` in the changelog to the version, such as `## [0.1.0] - 2026-12-31`, and start a new one above it
2. merge, then tag `v0.1.0` and push the tag. The workflow builds it, with that section as the notes
