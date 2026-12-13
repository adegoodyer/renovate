# renovate

Command line for the [renovate-operator](https://github.com/mogenius/renovate-operator) (mogenius) in a Kubernetes cluster.

- [renovate](#renovate)
  - [Install](#install)
  - [Configure](#configure)
  - [Status](#status)
  - [Good to Know](#good-to-know)

> Not Renovate's own CLI. Its npm package also installs a command called `renovate`.

## Install
From a checkout (needs Go and [Task](https://taskfile.dev)):

```bash
task install
renovate --version
```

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

| Mark | Needs attention                                                                                                    |
| ---- | ------------------------------------------------------------------------------------------------------------------ |
| `✗`  | the last run failed or logged errors, a scheduled run was missed, or the operator rejected the job's configuration |
| `!`  | the last run logged warnings, or an update is waiting for approval                                                 |

- `OPEN PRS` is what the last run left open, including the ones it `CREATED` or `UPDATED`; `MERGED` is what it merged
- exit codes: `0` ok, even when something needs attention; `2` couldn't do it (connection, config, unknown name)

## Good to Know
- pull requests, warnings and errors are from the last run - a listed PR may be merged by now
- a run counts as missed 15 minutes after it was due with nothing happening. A job resumed after a suspension can show as missed until its next run
- the operator's API has no reference docs, so an operator upgrade can break this CLI: it stops with an error rather than guess
- operators with their own login (OIDC, GitHub) aren't supported
