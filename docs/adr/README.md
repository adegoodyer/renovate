# Architecture Decision Records

An architecture decision record (ADR) is a short file saying what was decided, what led to it, what else was considered and what it costs. They explain choices that the code and the README only show the result of. This directory is for anyone changing renovate, a command line for the [renovate-operator](https://github.com/mogenius/renovate-operator) that runs Renovate, the dependency update bot, in a Kubernetes cluster.

The first ADRs were written on 2026-12-23 from the README, the changelog and git history and say "Recorded" for that reason. Where a reason or an alternative was never written down they say "Not recorded" rather than guess. A decision that changes gets a new ADR that supersedes the old one, which stays as it was with its status changed.

| ADR | Status | Summary |
| --- | ------ | ------- |
| [0001](0001-reach-the-operator-by-port-forward.md) | accepted (2026-12-13) | The operator's API is reached through a port-forward to its pod |
| [0002](0002-never-use-the-current-kube-context.md) | accepted (2026-12-13) | The kubeconfig's current context is never used, because terminals share it |
| [0003](0003-an-unexpected-answer-is-an-error.md) | accepted (2026-12-13) | An answer that doesn't fit the client's types is an error, never an empty list |
| [0004](0004-a-run-ends-by-its-state-not-its-log.md) | accepted (2026-12-13) | How a run ended comes from the repo's state, not from its log ending |
| [0005](0005-test-at-command-level-against-a-fake-operator.md) | accepted (2026-12-13) | Command-level tests against a fake operator, where a command may send only its own changes |
| [0006](0006-dry-run-reads-its-result-from-the-log.md) | accepted (2026-12-13) | A dry run is one repo at a time and its result comes from its log |
| [0007](0007-weekly-automatic-release-majors-by-hand.md) | accepted (2026-12-13) | A weekly automatic release, with majors chosen by hand |
| [0008](0008-renovate-merges-updates-except-those-ci-cannot-vouch-for.md) | accepted (2026-12-13) | Renovate merges updates itself, except majors, Kubernetes client minors and go-cron |
| [0009](0009-held-back-updates-are-waiting-not-open.md) | accepted (2026-12-13) | Updates Renovate holds back are "waiting", not open pull requests |
| [0010](0010-scan-for-reachable-vulnerabilities-only.md) | accepted (2026-12-13) | A vulnerability scan on every pull request and weekly, failing only on reachable ones |
| [0011](0011-a-separate-pr-command.md) | superseded by [0012](0012-pull-requests-belong-to-status.md) (2026-12-15) | A separate `renovate pr` command |
| [0012](0012-pull-requests-belong-to-status.md) | accepted (2026-12-15) | Pull requests are listed by `status <job \| owner/repo>` and `renovate pr` is removed |
| [0013](0013-find-the-operators-service.md) | accepted (2026-12-16) | The operator's service is found, not configured |
