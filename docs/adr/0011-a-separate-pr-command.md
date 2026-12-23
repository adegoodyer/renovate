# 0011 - A separate `renovate pr` command for every repo's open pull requests

- Status: superseded by [0012](0012-pull-requests-belong-to-status.md) (2026-12-15)
- Recorded: 2026-12-23, from CHANGELOG.md (0.3.0 and 0.4.0) and git history (commits fbeb4d6 and a260c67)

## Context
`renovate status` shows each repo's last run and what needs attention. There was no way to see every repo's open pull requests in one list. The reasoning for a command of its own was not recorded.

## Decision
Add `renovate pr [job | owner/repo]`, released in 0.3.0: every repo's open pull requests in one list, with updates waiting for approval first, then created, updated and unchanged. A footer says how old each repo's list is, `--state open|merged|waiting|all` filters it and `--json` is for scripts. `status` lines start with the pull request number as a link to the PR in terminals that support links and its last line points to `renovate pr`.

## Considered
Not recorded.

## Consequences
- Two commands listed the same pull requests, which led to [0012](0012-pull-requests-belong-to-status.md) a day later
