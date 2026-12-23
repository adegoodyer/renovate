# 0001 - Reach the operator's API through a port-forward to its pod

- Status: accepted (2026-12-13)
- Recorded: 2026-12-23, from README.md, README-dev.md, the comments in internal/kube and internal/operator and git history (commit 9240f2c)

## Context
renovate is a command line for the renovate-operator (mogenius), a Kubernetes operator that runs Renovate, the dependency update bot, on a schedule for a set of repositories. The operator has a web UI with an HTTP API behind it and the CLI needs that API to list runs, start them and read their logs. The operator runs inside a cluster and the reason for choosing a route to it was not recorded.

## Decision
The CLI opens a port-forward, which is a tunnel from a local port to a port on a pod, the same way `kubectl port-forward` does. It finds the operator's service, picks a ready pod behind it and forwards a free port on 127.0.0.1 to the service's UI port. The HTTP client then talks to that local port and the tunnel is closed when the command ends.

## Considered
Not recorded.

## Consequences
- The CLI needs permission to get and list services, list pods and port-forward in the operator's namespace
- The HTTP client uses no proxy and follows no redirects, because the base address is a local port and a redirect would be a login page rather than the API
- Operators that sit behind their own login (OIDC or GitHub) aren't supported, as the README says
