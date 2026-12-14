# Contributing to renovate

Bug reports, feature requests and pull requests are welcome.

## Before you start
- Search [existing issues](https://github.com/adegoodyer/renovate/issues) first
- For a new command or a change in behaviour, open an issue to agree the design before writing code
- Problems with the operator itself, or with Renovate, belong in [renovate-operator](https://github.com/mogenius/renovate-operator/issues) or [Renovate](https://github.com/renovatebot/renovate/discussions)
- Security problems: follow [SECURITY.md](SECURITY.md), not a public issue

## Guidelines
- Read the [rules](README-dev.md#rules) first: most of them are there because the operator's API surprises
- Operator 7.x only. Its [source](https://github.com/mogenius/renovate-operator) is the reference for its API
- Test at the command level, against the fake operator in `cmd/*_test.go`

## Pull requests
- One change per pull request, on a branch named `<type>/<description>`: `feat`, `fix`, `docs` or `ci`
- Commit subjects: one line, starting with the area (e.g. `status: show when a job is suspended`)
- A user-visible change gets a line under `[Unreleased]` in [CHANGELOG.md](CHANGELOG.md), in the same commit
- Before pushing:

  ```bash
  task check && task vuln
  ```

## Licence
Contributions are accepted under the [MIT licence](LICENSE).
