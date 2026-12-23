# 0006 - A dry run is one repo at a time and its result comes from its log

- Status: accepted (2026-12-13)
- Recorded: 2026-12-23, from README.md, README-dev.md, the comments in cmd/run.go, cmd/follow.go and internal/operator and git history (commit 174b65d)

## Context
`renovate run <repo> --dry-run` asks the operator to run Renovate without changing anything, optionally with the Renovate config from another branch (`--branch`). The operator turns a normal run and a dry run for the same repo into one run when both are queued and the dry run wins, which would turn someone's normal run into a dry one without telling them. The operator also keeps only the state and duration of a dry run, next to the last normal run's pull requests and warnings.

## Decision
- A dry run is for one repo at a time and is refused while a normal run is queued. The CLI looks at the queue first
- The result of a dry run is read from its log, because the operator doesn't keep it. The repo's pull requests and warnings stay those of the last normal run
- A repo whose own config sets base branches ignores `--branch`, so the command says so and exits 2 rather than reporting a run that didn't use the branch

## Considered
Not recorded.

## Consequences
- `status` after a dry run shows the dry run's age and duration next to the last normal run's results
- `--branch` uses that branch's files as they are, so the branch has to be up to date with the default branch or updates already merged there show again
