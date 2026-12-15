# renovate

Command line for the [renovate-operator](https://github.com/mogenius/renovate-operator) (mogenius) in a Kubernetes cluster: see what every repo's last run did and what needs attention, list the pull requests it left open, read and follow logs, start, dry-run and cancel runs, pause jobs, and look for new repos.

[![CI](https://github.com/adegoodyer/renovate/actions/workflows/ci.yml/badge.svg?branch=master)](https://github.com/adegoodyer/renovate/actions/workflows/ci.yml)
[![Vulnerabilities](https://github.com/adegoodyer/renovate/actions/workflows/vulnerabilities.yml/badge.svg?branch=master)](https://github.com/adegoodyer/renovate/actions/workflows/vulnerabilities.yml)
[![Release](https://img.shields.io/github/v/release/adegoodyer/renovate)](https://github.com/adegoodyer/renovate/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/adegoodyer/renovate/total)](https://github.com/adegoodyer/renovate/releases)
[![Go version](https://img.shields.io/github/go-mod/go-version/adegoodyer/renovate)](go.mod)
[![Go Reference](https://pkg.go.dev/badge/github.com/adegoodyer/renovate.svg)](https://pkg.go.dev/github.com/adegoodyer/renovate)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

```
$ renovate status
   REPO        JOB    LAST RUN        TOOK    NEXT    OPEN PRS  MERGED  CREATED  UPDATED
✓  acme/api    apps   33m ago         1m 48s  in 19m         2       2        1        -
✗  acme/infra  infra  failed 6d ago   41s     in 16h
▸  acme/shop   apps   running for 1m          in 19m         4       -        -        1
!  acme/web    apps   29m ago         3m 5s   in 19m         1       -        1        -

Needs attention
  ✗  acme/infra  the last run failed
  !  acme/web    2 updates waiting for approval

4 repos, 2 needing attention · 7 open PRs: renovate pr
```

- [renovate](#renovate)
  - [Install](#install)
  - [Configure](#configure)
  - [Status](#status)
  - [Pull Requests](#pull-requests)
  - [Run](#run)
    - [Dry Run](#dry-run)
  - [Cancel](#cancel)
  - [Suspend and Resume](#suspend-and-resume)
  - [Discover](#discover)
  - [Logs](#logs)
  - [Exit Codes](#exit-codes)
  - [Good to Know](#good-to-know)
  - [Contributing](#contributing)
  - [License](#license)

> Not Renovate's own CLI. Its npm package also installs a command called `renovate`.

## Install
Linux and macOS, amd64 and arm64. Pick one:

```bash
# with Go 1.27 or newer
go install github.com/adegoodyer/renovate@latest

# or a release archive: unpack it and put renovate on your PATH
# https://github.com/adegoodyer/renovate/releases

# or from a checkout (needs Go and Task: https://taskfile.dev)
git clone https://github.com/adegoodyer/renovate && cd renovate && task install && cd -
```

Check it worked:

```bash
renovate --version
```

Tab completion of commands, jobs, repos and kube contexts (bash; `renovate completion --help` for others):

```bash
mkdir -p ~/.local/share/bash-completion/completions
renovate completion bash > ~/.local/share/bash-completion/completions/renovate
```

- job and repo names come from the operator, so they need `context` in the config file, or `--context` earlier on the line
- only what makes sense: `cancel` suggests running repos, `suspend` and `resume` the jobs they would change
- no suggestions when the operator doesn't answer within 2 seconds

## Configure
`~/.config/renovate/config.yaml`:

```yaml
context: my-cluster                             # or --context
namespace: renovate-operator                    # the default, or -n
service: renovate-operator-renovate-operator    # the default: <helm release>-renovate-operator
```

- the kubeconfig's current context is never used
- needs permission to get services, list pods and port-forward in that namespace
- operator 7.x; other versions get a warning

## Status
```bash
renovate status                  # everything
renovate status mrm              # no slash = a job: all its repos, with their PRs
renovate status adegoodyer/mrm   # slash = one repo
renovate status --json
```

A job or repo comes with its pull requests:

```
$ renovate status acme/api
   REPO      JOB   LAST RUN  TOOK    NEXT    OPEN PRS  MERGED  CREATED  UPDATED
✓  acme/api  apps  33m ago   1m 48s  in 19m         2       2        1        -

Pull requests for acme/api (as of 33m ago)
  #211  merged     Update module golang.org/x/crypto to v0.55.0     https://github.com/acme/api/pull/211
  #212  merged     Update module github.com/spf13/cobra to v1.11.0  https://github.com/acme/api/pull/212
  #214  created    Update dependency go to v1.27.5                  https://github.com/acme/api/pull/214
  #198  unchanged  Update postgres Docker tag to v19                https://github.com/acme/api/pull/198
        waiting    Update Node.js to v26                            renovate/node-26.x

1 repo, all fine
```

| Mark | Needs attention                                                                                                    |
| ---- | ------------------------------------------------------------------------------------------------------------------ |
| `✗`  | the last run failed or logged errors, a scheduled run was missed, or the operator rejected the job's configuration |
| `!`  | the last run logged warnings, or an update is waiting for approval                                                 |

- `OPEN PRS` is what the last run left open, including the ones it `CREATED` or `UPDATED`; `MERGED` is what it merged
- an update Renovate is holding back, usually by its limit on new PRs an hour, isn't counted: name the job or repo to see it as `waiting`

## Pull Requests
```bash
renovate pr                  # every repo's open PRs, in one list
renovate pr mrm              # no slash = a job
renovate pr adegoodyer/mrm   # slash = one repo
renovate pr --state all      # open, merged, waiting or all
renovate pr --json | jq -r '.[].url'
```

```
$ renovate pr
      acme/web   needs-approval  Update postgres Docker tag to v19  renovate/postgres-19.x
#214  acme/api   created         Update dependency go to v1.27.5    https://github.com/acme/api/pull/214
#87   acme/shop  updated         Update chart to v10                https://github.com/acme/shop/pull/87
#198  acme/api   unchanged       Update module golang.org/x/net     https://github.com/acme/api/pull/198

As of each repo's last run
  acme/api   33m ago
  acme/shop  running for 1m  listed from the run before
  acme/web   29m ago

3 open pull requests, 1 update waiting for approval in 3 repos
```

- what needs you first: updates waiting for approval on the dependency dashboard, then `created`, `updated` and `unchanged`
- an update waiting for approval has no PR until you approve it, so it shows its branch
- each `#123` is a link to the PR in terminals that support it, and the URL works with `gh pr view` or `gh pr merge`
- the footer says how old each repo's list is - a PR merged since then is still listed

## Run
```bash
renovate run adegoodyer/mrm            # one repo, now
renovate run adegoodyer/mrm --follow   # and watch its log until it ends
renovate run mrm --follow              # every repo in the mrm job: a line as each starts and ends
```

- a normal run, with no confirmation: it opens, updates and merges pull requests as the repo's Renovate config says
- one repo: refused when it is already running. A job: repos already queued or running are skipped
- refused when the job is [suspended](#suspend-and-resume), as the run would sit in the queue
- only repos the operator already knows: [discover](#discover) looks for new ones

### Dry Run
```bash
renovate run adegoodyer/mrm --dry-run --follow                       # what would a run do?
renovate run adegoodyer/mrm --dry-run --branch new-config --follow   # ...with the Renovate config on this branch?
```

- changes nothing: Renovate logs what it would do, and the summary lists it
- one repo at a time, and refused while a normal run is queued - the operator would turn that into the dry run
- `--branch` uses the branch's files too, so bring it up to date with the default branch first, or updates already merged there show again
- a repo whose config sets its own base branches ignores `--branch`: it says so and exits 2
- afterwards `status` shows the dry run's age and duration, next to the last normal run's pull requests and warnings

## Cancel
```bash
renovate cancel adegoodyer/mrm
```

- stops the repo's running run, with no confirmation, and deletes its log
- what the run already pushed or merged stays; the next run carries on from there
- only a run that has started: the operator can't take one out of the queue

## Suspend and Resume
```bash
renovate suspend mrm     # start no runs until it is resumed
renovate suspend --all   # every job, e.g. before a maintenance window
renovate resume --all
```

- a run that is going finishes; queued ones wait and start on resume. Scheduled runs missed meanwhile don't
- `resume --all` resumes every suspended job, whoever suspended it
- the operator has to allow it: `authorization.suspendFromUI: true` in its Helm values
- changes the RenovateJob in the cluster: a GitOps tool puts its own value back if its manifest sets `suspend`

## Discover
```bash
renovate discover mrm   # look for the repos the mrm job covers, as each scheduled run does
```

- a new repo gets its first run straight away: a normal one, that opens and merges pull requests. The job's other repos don't run
- a repo the job no longer covers is dropped, with what the operator knew of its last run
- waits for the result, usually under a minute

## Logs
```bash
renovate logs adegoodyer/mrm            # the latest run
renovate logs adegoodyer/mrm --follow   # watch a run that is going, or wait for a queued one
renovate logs adegoodyer/mrm --json     # the raw log, one JSON object a line
```

- only the latest run: the operator deletes the one before when a new one starts
- the latest goes with its pod: after `config.jobTTLSecondsAfterFinished` in the operator's Helm values, or sooner if its node is drained or rebooted
  - `config.logStorage.mode: s3` or `valkey` keeps it outside the pod
- large nested values show only on warnings and errors, shortened - `--json` has everything
- Ctrl-C stops watching; the run carries on
- `--job` picks the job when more than one covers the repo

## Exit Codes
| Code  | Meaning                                                       |
| ----- | ------------------------------------------------------------- |
| `0`   | ok - for `status`, even when something needs attention        |
| `1`   | a followed run failed or was cancelled, or a discovery failed |
| `2`   | couldn't do it: connection, config, unknown name, no log      |
| `130` | stopped with Ctrl-C                                           |

## Good to Know
- pull requests, warnings and errors are from the last run - a listed PR may be merged by now
- a run counts as missed 15 minutes after it was due with nothing happening. A job resumed after a suspension can show as missed until its next run
- the operator's API has no reference docs, so an operator upgrade can break this CLI: it stops with an error rather than guess
- operators with their own login (OIDC, GitHub) aren't supported

## Contributing
- bug reports and pull requests are welcome: [CONTRIBUTING.md](CONTRIBUTING.md), and [README-dev.md](README-dev.md) for how it is built
- report a security vulnerability privately, as [SECURITY.md](SECURITY.md) says, not in a public issue

## License
[MIT](LICENSE)
