# 0002 - Never use the kubeconfig's current context

- Status: accepted (2026-12-13)
- Recorded: 2026-12-23, from README-dev.md, README.md, the comment in internal/kube and git history (commit 9240f2c)

## Context
A kubeconfig is the file that lists the clusters a user can reach and its "current context" is the one commands use when none is named. Several terminals on one machine share that file, so a `kubectl config use-context` in one terminal changes the target of every other terminal. A CLI that can start and cancel runs would then act on whichever cluster someone else last selected.

## Decision
The cluster is always named explicitly, by `context` in the config file or by `--context`. The kubeconfig's current context is never read. A context can also have its own `namespace` and `service` under `clusters` in the config file, which `--context` picks up and `-n` beats both.

## Considered
Not recorded.

## Consequences
- `context` has to be set in the config file or given with `--context`, because there is no fallback to the kubeconfig
- Tab completion of job and repo names needs a context too, from the config file or an earlier `--context` on the line
