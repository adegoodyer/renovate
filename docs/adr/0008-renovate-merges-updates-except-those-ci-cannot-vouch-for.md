# 0008 - Renovate merges dependency updates itself, except the ones CI can't vouch for

- Status: accepted (2026-12-13)
- Recorded: 2026-12-23, from README-dev.md, renovate.json and git history (commit deb58e8)

## Context
The project keeps its Go modules, `mise.toml` tools (Go, Task and GoReleaser), the `tools/go.mod` that pins govulncheck and its GitHub Actions up to date with Renovate. Merging every pull request by hand would be slow for a small project, but some updates can pass CI and still be wrong, because CI has no cluster and can't see how a changed version behaves.

## Decision
Renovate merges an update once CI passes and three days after the upstream release (`minimumReleaseAge`). These are merged by hand instead:
- **majors**, because a new major can build and still change behaviour
- **Kubernetes client minors** (`k8s.io/**`), because the port-forward needs a real cluster that CI doesn't have, so `task test:live` is run on the branch first
- **go-cron**, which stays at the version the operator's own `go.mod` uses, so the next-run times match the operator's

Go module minor and patch updates share one pull request because they all touch `go.mod` and `go.sum`. `go.mod`'s `go` line is the minimum Go version and is raised by hand.

## Considered
Not recorded.

## Consequences
- Indirect modules are skipped by Renovate, so security fixes to them are made by hand ([0010](0010-scan-for-reachable-vulnerabilities-only.md))
- A failed vulnerability scan stops Renovate merging and if two fixes arrive in separate pull requests each fails on the other, so they are merged by hand
