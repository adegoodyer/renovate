# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.5.0] - 2026-12-21

### Added
- `clusters` in the config file: a context's own `namespace` or `service`, used whenever that context is, from the file or `--context`.

### Changed
- The operator's service no longer has to be configured when the Helm release isn't called `renovate-operator`: without `service`, renovate looks for the chart's default name, else the one service in the namespace with `renovate-operator` in its name and a port named `http`. Needs permission to list services, not only get them.
- Dependency updates: `k8s.io/api` v0.37.4 to v0.38.0, `k8s.io/apimachinery` v0.37.4 to v0.38.0, `k8s.io/client-go` v0.37.4 to v0.38.0, and 29 indirect modules.

## [0.4.0] - 2026-12-15

### Changed
- `renovate status <job | owner/repo>`: ends like `renovate pr` did, with how old each repo's pull requests are and how many are open, instead of "1 repo, all fine". If anything needs attention, the last line still says so. The pull request headings no longer say how old they are, as the footer does.
- `renovate status`: the last line no longer points to `renovate pr`.

### Removed
- `renovate pr`, added in 0.3.0: it listed the same pull requests as `renovate status <job | owner/repo>`. Use that instead, or `renovate status --json` for scripts.

## [0.3.0] - 2026-12-15

### Added
- `renovate pr [job | owner/repo]`: every repo's open pull requests in one list, with what needs you first: updates waiting for approval on the dependency dashboard, then created, updated and unchanged. A footer says how old each repo's list is. `--state open|merged|waiting|all`, and `--json` for scripts.

### Changed
- `renovate status`: each pull request line starts with its number, which is a link to the PR in terminals that support links. Without a job or repo, the last line says how many pull requests are open and points to `renovate pr`.
- Dependency updates: `golang.org/x/term` v0.48.0 to v0.49.0, and 1 indirect module.

## [0.2.0] - 2026-12-15

### Added
- `renovate discover <job>`: look for a job's repos now, without waiting for its next scheduled run. New ones get their first run straight away.
- `renovate cancel <owner/repo>`: stop a repo's running run.
- `renovate suspend` and `renovate resume`: stop jobs from starting runs, and let them again. Name jobs, or use `--all`. The operator has to allow it, with `authorization.suspendFromUI` in its Helm values.
- Tab completion of job and repo names, from the operator.

## [0.1.1] - 2026-12-13

### Changed
- Dependency updates: 2 indirect modules.
- Built with Go 1.27.5 (was 1.27.4).

### Fixed
- `renovate status` counted updates Renovate is holding back, such as by its limit on new pull requests an hour, as open pull requests. They now show as `waiting` when you name a job or repo, and `--json` counts them in `waiting` instead of `unchanged`.

### Security
- `golang.org/x/net` 0.64.0 fixes [GO-2026-7051](https://pkg.go.dev/vuln/GO-2026-7051): a crafted hostname could use a lot of CPU.

## [0.1.0] - 2026-12-13

### Added
- `renovate status`: every repo's last run, next run and what needs attention. Name a job or a repo to see only that, with its pull requests; `--json` for scripts.
- `renovate logs <owner/repo>`: the latest run's log as readable lines, or raw with `--json`. `--follow` watches a run until it ends, or waits for a queued one, and exits 1 if it failed or was cancelled.
- Tab completion for `--context` from the kubeconfig's contexts. Set it up with `renovate completion` (see the README).
- `renovate run <job | owner/repo>`: run Renovate now, on one repo or every repo in a job. `--follow` watches until it ends, and exits 1 if a run failed or was cancelled.
- `renovate run <owner/repo> --dry-run`: see what a run would do without changing anything. `--branch` tries the Renovate config on another branch.

