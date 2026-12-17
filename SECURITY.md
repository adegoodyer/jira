# Security policy

## Supported versions
- only the latest 1.x release gets security fixes; within 1.x, moving to it never breaks a script

## Reporting a vulnerability
- report it privately through [GitHub security advisories](https://github.com/adegoodyer/jira/security/advisories/new), not as a public issue
- include the version (`jira --version`), your operating system and steps to reproduce
- leave out tokens, and anything private from your Jira site
- expect a reply within 7 days

## In scope
- exposure of API tokens: in the keyring or `credentials.yaml`, in output, errors or the config file
- credentials sent anywhere other than `api.atlassian.com` or the site you logged in to
- a change made to the wrong site or issue
- text from Jira that can control the terminal
- commands run through a branch name, a file name or text from Jira

## Out of scope
- vulnerabilities in Jira itself: report those to [Atlassian](https://www.atlassian.com/trust/security/report-a-vulnerability)
- tokens kept in a file when there's no system keyring. This is documented, `jira auth login` says when it happens, and only you can read the file
- whatever `$VISUAL` or `$EDITOR` is set to being run
