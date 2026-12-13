# renovate - Developer Notes

- [renovate - Developer Notes](#renovate---developer-notes)
  - [Layout](#layout)
  - [Rules](#rules)
  - [Tasks](#tasks)
  - [Roadmap](#roadmap)

## Layout
```
main.go               build info from ldflags -> cmd
cmd/                  cobra commands; root.go connects, status.go builds the report and prints it,
                      run.go queues runs, logs.go prints a log, follow.go waits for a run and
                      reports how it ended
internal/
  config/             YAML config (strict, only read)
  kube/               kubeconfig context -> ready pod -> port-forward on 127.0.0.1
  operator/           HTTP client and types for the operator's API; PR links
  attention/          what needs attention, and when a job was last due
  runlog/             Renovate's JSON log lines -> readable ones
  term/               colour, table, ages, cleaning text from elsewhere
```

## Rules
- **Never use the kubeconfig's current context** - terminals share it
- **An unexpected answer is an error**, never an empty list: the API has no reference docs, the operator's source (`src/ui/renovateController.go`) is the reference
- **A log ending doesn't mean the run ended**: the operator sends the same `done` when it loses the pod. A run's result comes from its state (`follow.go`)
- **After queuing, wait for the repo's state to change** before believing it: the operator answers from a cache that can still hold the run before (`moved` in `run.go`)
- **The operator makes one run of two requests**, and a dry run wins: look at the queue first (`runRepo`)
- **A dry run's result is only in its log**: the repo's PRs and warnings stay the last normal run's (`dryOutcome`)
- **Only `run` changes anything**: the tests fail if another command sends more than a GET
- **Say job and repo** - the API's "project" is a repo. Only `internal/operator` knows
- **Clean text from PRs and logs** (`term.Clean`) before printing it
- every user-visible change gets a line under `[Unreleased]` in [CHANGELOG.md](CHANGELOG.md)

## Tasks
```bash
task check                      # gofmt, vet, race tests - before committing
task build                      # bin/renovate
task test:live CONTEXT=<name>   # read-only, against a real operator - after each operator upgrade
```

## Roadmap
1. ✅ connection, config, `status`
2. ✅ `logs <owner/repo> [--follow]` - latest run only
3. ✅ `run <job | owner/repo> [--follow]`
4. ✅ `run <owner/repo> --dry-run [--branch <name>]`
