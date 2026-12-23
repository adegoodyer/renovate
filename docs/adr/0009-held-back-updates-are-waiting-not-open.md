# 0009 - Updates Renovate is holding back are "waiting", not open pull requests

- Status: accepted (2026-12-13)
- Recorded: 2026-12-23, from CHANGELOG.md (0.1.1), README.md and git history (commit c4c3d7f)

## Context
Renovate can hold an update back, usually because of its limit on new pull requests an hour. The first release (0.1.0, the same day) counted those as open pull requests, so `status` showed pull requests that didn't exist yet and `--json` counted them as `unchanged`.

## Decision
A held-back update is shown as `waiting` and is not counted under `OPEN PRS`. It appears when a job or repo is named and `--json` counts it in `waiting` rather than `unchanged`. An update waiting for approval on the dependency dashboard is also shown under "Needs attention".

## Considered
Not recorded.

## Consequences
- The open pull request count matches what is on the repository
- `status` with no name doesn't list waiting updates, so the way to see them is to name the job or repo
