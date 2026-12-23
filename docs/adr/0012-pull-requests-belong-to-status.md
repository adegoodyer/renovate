# 0012 - Pull requests are listed by `status <job | owner/repo>` and `renovate pr` is removed

- Status: accepted (2026-12-15)
- Supersedes: [0011 - A separate `renovate pr` command for every repo's open pull requests](0011-a-separate-pr-command.md)
- Recorded: 2026-12-23, from CHANGELOG.md (0.4.0) and git history (commit b0f2eff)

## Context
[0011](0011-a-separate-pr-command.md) added `renovate pr`, but the commit that removed it says it listed the same pull requests as `renovate status` does when a job or repo is named.

## Decision
`renovate pr` is removed in 0.4.0. `renovate status <job | owner/repo>` now ends like `pr` did, with how old each repo's pull requests are and how many are open, replacing "1 repo, all fine". If anything needs attention the last line still says so. The pull request headings no longer say how old they are, because the footer does and the last line of plain `status` no longer points to `pr`.

## Considered
- Keeping `renovate pr` - it listed the same pull requests as `status` for a job or repo

## Consequences
- Anyone using `renovate pr` has to move to `status <job | owner/repo>` or to `renovate status --json` for scripts
- The `--state` filter went with the command
