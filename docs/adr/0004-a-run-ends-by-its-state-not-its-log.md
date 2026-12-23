# 0004 - Decide how a run ended from the repo's state, not from its log

- Status: accepted (2026-12-13)
- Recorded: 2026-12-23, from README-dev.md, the comments in cmd/follow.go, cmd/run.go and internal/operator and git history (commits cc18d3e and 33aa910)

## Context
`renovate logs --follow` and `renovate run --follow` watch a run's log and then report whether the run succeeded, so the exit code says whether it failed or was cancelled. The operator is the service that runs Renovate and keeps each repo's state, such as running, completed or failed. It sends the same `done` at the end of a log when the run finishes as when it loses the pod, so the log ending doesn't mean the run ended. The operator also answers from a cache, which can still hold the run before when a new one has just been queued.

## Decision
- The result of a run comes from the repo's state, which the CLI polls for a few looks after the log ends and not from the log
- After queuing a run the CLI waits for the repo's state to change before believing anything, using the `moved` check in `cmd/run.go`
- Only when the operator has already moved on to the next run does the CLI fall back to the log and then it says that the result is from the log

## Considered
Not recorded.

## Consequences
- A followed run takes a few polls longer to report, because the operator is checked about every 10 seconds
- Exit code 1 means a followed run failed or was cancelled and 130 means it was stopped with Ctrl-C, in which case the run carries on
