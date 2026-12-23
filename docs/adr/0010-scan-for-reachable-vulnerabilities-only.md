# 0010 - Scan for known vulnerabilities on every pull request and weekly, failing only on reachable ones

- Status: accepted (2026-12-13)
- Recorded: 2026-12-23, from README-dev.md, Taskfile.yml, .github/workflows/vulnerabilities.yml and git history (commit 27d567a)

## Context
The CLI depends on the Kubernetes client and many indirect modules and any of them can have a published vulnerability. The reasoning behind failing only on reachable ones was not recorded.

## Decision
govulncheck, Go's vulnerability scanner, runs on every pull request and every Friday through `task vuln`. It is pinned in `tools/go.mod` and updated by Renovate with the other dependencies. It fails only on vulnerabilities the code can reach.

## Considered
Not recorded.

## Consequences
- A failed scan stops Renovate merging, but it doesn't stop a release
- Renovate skips indirect modules, so those are updated by hand with `go get <module>@<fixed version> && go mod tidy` and a Security line in the changelog
- The same day, golang.org/x/net 0.64.0 fixed GO-2026-7051 (a crafted hostname could use a lot of CPU) in 0.1.1, found with the scan
