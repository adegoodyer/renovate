# 0005 - Test at the command level against a fake operator and let each command send only its own changes

- Status: accepted (2026-12-13)
- Recorded: 2026-12-23, from CONTRIBUTING.md, README-dev.md, Taskfile.yml, cmd/status_test.go and git history (commits 9240f2c and a3452be)

## Context
Most commands in this CLI change something in a cluster: `run`, `cancel`, `suspend`, `resume` and `discover` all send requests to the operator. `status`, `logs` and the completions must never change anything and a mistake in a shared helper could make one of them do so. CI has no cluster to test against.

## Decision
- Tests run a command end to end against a fake operator HTTP server in `cmd/*_test.go`
- The fake knows, in the `changes` map in `cmd/status_test.go`, which request paths change something and which command may send them. A command that sends anything other than a GET or its own changes fails its test
- A separate `task test:live CONTEXT=<name>` runs read-only checks against a real operator and is run after each operator upgrade, because the fake can't tell whether the real API still answers as it did

## Considered
Not recorded.

## Consequences
- A new command that changes something has to be added to `changes`, which makes the change visible in review
- The fake can drift from the real operator, which is why the live check exists and why Kubernetes client minors are merged by hand ([0008](0008-renovate-merges-updates-except-those-ci-cannot-vouch-for.md))
