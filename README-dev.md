# renovate - Developer Notes

- [renovate - Developer Notes](#renovate---developer-notes)
  - [Layout](#layout)
  - [Rules](#rules)
  - [Decisions](#decisions)
  - [Tasks](#tasks)
  - [Releasing](#releasing)
  - [Dependencies](#dependencies)

## Layout
```
main.go               build info from ldflags -> cmd
cmd/                  cobra commands; root.go connects, status.go builds the report and prints it,
                      run.go queues runs, cancel.go stops one, suspend.go suspends and resumes jobs,
                      discover.go looks for a job's repos, logs.go prints a log, follow.go waits for a
                      run and reports how it ended, complete.go suggests names on Tab
internal/
  config/             YAML config (strict, only read)
  kube/               kubeconfig context -> ready pod -> port-forward on 127.0.0.1
  operator/           HTTP client and types for the operator's API; PR links
  attention/          what needs attention, and when a job was last due
  runlog/             Renovate's JSON log lines -> readable ones
  term/               colour, table, ages, cleaning text from elsewhere
tools/                go.mod of its own that pins govulncheck
```

## Rules
- **Never use the kubeconfig's current context** - terminals share it
- **An unexpected answer is an error**, never an empty list: the API has no reference docs, the operator's source (`src/ui/renovateController.go`) is the reference
- **A log ending doesn't mean the run ended**: the operator sends the same `done` when it loses the pod. A run's result comes from its state (`follow.go`)
- **After queuing, wait for the repo's state to change** before believing it: the operator answers from a cache that can still hold the run before (`moved` in `run.go`)
- **The operator makes one run of two requests**, and a dry run wins: look at the queue first (`runRepo`)
- **Only cancel a running run**: for any other the operator cancels nothing, but still deletes the last run's log
- **A dry run's result is only in its log**: the repo's PRs and warnings stay the last normal run's (`dryOutcome`)
- **Each command sends only its own changes** (`changes` in `status_test.go`), and the others only GETs: the tests fail otherwise
- **Say job and repo** - the API's "project" is a repo. Only `internal/operator` knows
- **Clean text from PRs and logs** (`term.Clean`) before printing it
- every user-visible change gets a line under `[Unreleased]` in [CHANGELOG.md](CHANGELOG.md)

## Decisions
The reasons behind the design are in [docs/adr](docs/adr/README.md), one short file for each choice that had an alternative. Read the one for an area before changing it and add a new one (rather than editing an accepted one) when a decision changes.

## Tasks
```bash
task check                      # gofmt, vet, race tests - before committing
task vuln                       # known vulnerabilities the code can reach
task build                      # bin/renovate
task test:live CONTEXT=<name>   # read-only, against a real operator - after each operator upgrade
task release:next               # what Monday's release would ship
```

## Releasing
- automatic: every Monday, due 08:00 UTC but GitHub can start it many hours late ([release.yml](.github/workflows/release.yml)), if master has `[Unreleased]` notes, newer Go modules or a newer Go since the last tag
- [release.py](.github/scripts/release.py) picks the version, dates the CHANGELOG section, commits and tags; the workflow pushes both and publishes the four archives
  - Added, Changed, Deprecated or Removed notes -> minor; anything else -> patch
- by hand, from the Actions tab: an early release, a dry run, or a chosen version
  - **a major needs the version chosen** - it is never picked for you
- stops without pushing if the checks fail or master moved meanwhile: run it again

## Dependencies
- [renovate.json](renovate.json): `go.mod`, [mise.toml](mise.toml) (Go, Task, GoReleaser), `tools/go.mod` (govulncheck) and the GitHub Actions
- merged by Renovate once CI passes, 3 days after the upstream release
- merged by hand, as CI can't tell whether they work:
  - majors
  - new Kubernetes client minors - the port-forward needs a cluster: run `task test:live` on the branch
  - `go-cron` - keep the version in the operator's `go.mod`, or the next-run times can differ from the operator's
- `go.mod`'s `go` line is the minimum Go and is raised by hand
- **vulnerabilities** ([vulnerabilities.yml](.github/workflows/vulnerabilities.yml)): every PR and every Friday; fails only on ones the code can reach
  - Renovate skips indirect modules, so update those by hand: `go get <module>@<fixed version> && go mod tidy`, and a Security line in the CHANGELOG
  - a failed scan stops Renovate merging, but not a release. If the fixes come in separate PRs each fails on the other's: merge them by hand
