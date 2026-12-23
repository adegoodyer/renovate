# 0003 - An unexpected answer from the operator is an error

- Status: accepted (2026-12-13)
- Recorded: 2026-12-23, from README-dev.md, README.md, the comment in internal/operator and git history (commit 9240f2c)

## Context
The renovate-operator's HTTP API has no reference documentation. The client's types were written from the operator's source (`src/ui/renovateController.go`), so an operator upgrade can change an answer without any notice. A response that no longer fits the types could be read as "nothing there", which would show a clean status while repos failed.

## Decision
A response that doesn't fit the client's types is an error and the command stops. The client never turns it into an empty list. It supports one release line, operator 7.x and warns on any other version. The operator's source is the reference when the API's behaviour is in doubt.

## Considered
Not recorded.

## Consequences
- An operator upgrade can break the CLI and the README says so
- `task test:live CONTEXT=<name>` runs read-only checks against a real operator and is meant to be run after each operator upgrade ([0005](0005-test-at-command-level-against-a-fake-operator.md))
- The CLI stops with an error rather than guess at what an answer means
