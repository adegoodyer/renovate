# 0007 - Release automatically every Monday, with the version picked from the changelog

- Status: accepted (2026-12-13)
- Recorded: 2026-12-23, from README-dev.md, .github/scripts/release.py, .github/workflows/release.yml and git history (commit deb58e8)

## Context
The CLI's dependencies are updated by Renovate, which merges most of them on its own ([0008](0008-renovate-merges-updates-except-those-ci-cannot-vouch-for.md)), so master changes without anyone choosing to release. Reasons for choosing a weekly release over another schedule were not recorded.

## Decision
- A GitHub Actions workflow runs every Monday, due at 08:00 UTC though GitHub can start it many hours late and releases when master has notes under `[Unreleased]`, newer Go modules or a newer Go since the last tag
- `.github/scripts/release.py` picks the version: Added, Changed, Deprecated or Removed notes make a minor release and anything else a patch. It dates the changelog section, commits and tags and the workflow pushes both and publishes the four archives
- A release can also be started by hand from the Actions tab for an early release, a dry run or a chosen version. A major version always has to be chosen and is never picked automatically
- The release stops without pushing if the checks fail or master moved meanwhile and is run again

## Considered
Not recorded.

## Consequences
- Every user-visible change needs a line under `[Unreleased]` in the same commit, because the release is built from those notes
- `task release:next` shows what Monday's release would ship
- The first release had to be chosen by hand, because with no tag and no version there is nothing to release
