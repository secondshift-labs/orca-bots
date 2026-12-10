#!/usr/bin/env bash
# Release orca-bots: fast-forward main to the open release pull request's branch and push it.
# The release workflow then tags the release and creates its GitHub Release.
# Usage: scripts/release.sh [--dry-run]
set -euo pipefail

BRANCH="release-please--branches--main"
DRY_RUN=0
case "${1-}" in
  "") ;;
  --dry-run) DRY_RUN=1 ;;
  *) echo "usage: scripts/release.sh [--dry-run]" >&2; exit 2 ;;
esac

die() { echo "release: $*" >&2; exit 1; }

git fetch --quiet --tags origin main "$BRANCH" \
  || die "cannot fetch main and $BRANCH from origin. Is a release pull request open?"
head="$(git rev-parse "refs/remotes/origin/$BRANCH")"

git merge-base --is-ancestor refs/remotes/origin/main "$head" \
  || die "$BRANCH is behind main. Wait for the release workflow on main's newest push to refresh it."

version="$(git show "$head:.release-please-manifest.json" | python3 -c 'import json, sys; print(json.load(sys.stdin)["."])')"
git rev-parse -q --verify "refs/tags/v$version" >/dev/null \
  && die "v$version is already tagged, so $BRANCH holds no new release."

# A pull request that GITHUB_TOKEN opened starts no workflow, so this is the release pull request's check: every file
# that holds the version holds v$version, and every stub is the one that its guide writes. Both run the local scripts
# on the release's files as data, so no code from the release branch runs.
tree="$(mktemp -d)"
trap 'rm -rf "$tree"' EXIT
git archive "$head" | tar -x -C "$tree"
python3 "$(dirname "$0")/check_versions.py" --root "$tree" || die "the check of the versions failed on v$version at $head."
python3 "$(dirname "$0")/skill_stubs.py" --root "$tree" || die "the check of the skills' stubs failed on v$version at $head."

if [ "$DRY_RUN" = 1 ]; then
  echo "release: dry run. Would fast-forward main to $head and release v$version."
  exit 0
fi
git push origin "$head:refs/heads/main"
echo "release: pushed v$version to main. Watch the release workflow tag it."
