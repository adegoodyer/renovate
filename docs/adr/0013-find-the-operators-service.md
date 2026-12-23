# 0013 - Find the operator's service instead of requiring its name

- Status: accepted (2026-12-16)
- Recorded: 2026-12-23, from CHANGELOG.md (0.5.0), README.md, the comments in internal/kube and git history (commit 8adfe5c)

## Context
The operator is installed with Helm, which names its service after the release. The chart's default is `renovate-operator-renovate-operator` and only `fullnameOverride` makes it something else. Until 0.5.0 the CLI assumed the default, so a release with another name needed the service named in the config.

## Decision
- Without `service` set, the CLI looks for the chart's default name, else the one service in the namespace that has `renovate-operator` in its name, a selector and a port named `http`. A port named `http` alone is too common to go by
- When that finds none or more than one, the error says so and shows the `clusters` entry to add
- `service` and `namespace` can be set per context under `clusters` in the config file, which is used whenever that context is, whether from the file or from `--context`

## Considered
- Requiring `service` in the config - this was the behaviour before and the one the change removes
- Matching any service with a port named `http` - too common to go by

## Consequences
- The CLI needs permission to list services, not only get them
- `service` only has to be set when the search finds none or more than one
