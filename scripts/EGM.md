# Maintenance scripts

## Overview

`scripts/` holds the tooling that guards the repository and its release. Nothing here runs inside the `orca-bots` binary. The `mise` tasks, the git hooks and the tests in `tests/` run these files. `docs/releasing.md` gives the release procedure that two of them belong to.

- [check_versions.py](./check_versions.py) holds every version line equal, and the release config complete. It is the first command of `mise run check`. [check_versions.py:main]
- [skill_stubs.py](./skill_stubs.py) writes each skill's `SKILL.md` from the skill's guide and the text of the stub, and checks that the files in the tree are what it would write. The check is the second command of `mise run check`. [skill_stubs.py:main]
- [check_commit_msg.py](./check_commit_msg.py) is the commit-msg hook in `lefthook.yml`. It refuses a commit subject that is not a Conventional Commit. [check_commit_msg.py:main]
- [release.sh](./release.sh) is the release command behind `mise run release`. [release.sh:BRANCH]

## Interface

- `python3 scripts/check_versions.py [--root DIR]` checks `package.json`, `.claude-plugin/plugin.json`, `.codex-plugin/plugin.json`, the `version:` line of each `skills/*/SKILL.md`, and the `.` key of `.release-please-manifest.json`. It exits 0 with `check_versions: OK (<n> files at <version>)`, and 1 with one `<file>: <message>` line for each problem. `check(root)` is the same as a function, for the tests. [check_versions.py:main] [check_versions.py:check] [check_versions.py:MANIFESTS]
- `python3 scripts/skill_stubs.py [--write] [--root DIR]` reads each core guide, `skill-guides/<name>.md`, and each bot's guide, `internal/bots/*/orca-bots-*.md`. With `--write` it writes every `skills/<name>/SKILL.md`. With no option it exits 1 and names each `SKILL.md` that is not what it would write, with the line to run. [skill_stubs.py:main] [skill_stubs.py:stubs] [skill_stubs.py:GUIDES] [skill_stubs.py:BOT_GUIDES]
- `python3 scripts/check_commit_msg.py <file>` reads a commit message's file, and exits 1 with what is wrong when its subject does not pass. [check_commit_msg.py:main] [check_commit_msg.py:problems]
- `scripts/release.sh [--dry-run]`, through `mise run release`, fast-forwards `main` to the release pull request's branch, `release-please--branches--main`, and pushes it. With `--dry-run` it does every check and pushes nothing. [release.sh:BRANCH] [release.sh:DRY_RUN]

## Invariants

- **Every version is the same, and release-please bumps each.** Each file holds a semver version, they all agree, a `SKILL.md`'s version line carries the marker `x-release-please-version`, and `release-please-config.json` lists each file under `extra-files`, the skills by the glob `skills/*/SKILL.md`. [check_versions.py:versions] [check_versions.py:bumped] [check_versions.py:MARKER] [check_versions.py:CONFIG]
- **A skill has one source, its guide.** A stub is written from the guide's frontmatter and from `skill-stubs/stub.md`, the one text of every stub, so no `SKILL.md` is written by hand. The stub keeps its version line, which release-please bumps. [skill_stubs.py:render] [skill_stubs.py:TEMPLATE]
- **The reader of the guides here and the one in `internal/skills` accept and refuse the same files.** Neither uses a YAML library, and `internal/skills/testdata/guides.json` holds the cases that both are tested with. [skill_stubs.py:parse_guide] [../internal/skills/skills.go:parse]
- **A subject is `type(scope): summary`.** The type is one of `feat`, `fix`, `docs`, `style`, `refactor`, `perf`, `test`, `build`, `ci`, `chore` and `revert`, the summary starts lower-case, the subject has at most 72 characters and does not end with a period. A subject that git writes for a fixup, a squash, an amend or a merge passes. [check_commit_msg.py:SUBJECT] [check_commit_msg.py:TYPES] [check_commit_msg.py:MAX] [check_commit_msg.py:EXEMPT]
- **The release is a fast-forward of what was checked.** `release.sh` fetches `main` and the release branch, refuses a branch that does not contain `main` and a version that is already tagged, runs `check_versions.py` and `skill_stubs.py` from this checkout on a `git archive` of the branch's head, so that no code of the release branch runs, and pushes that head to `main`. A pull request that `GITHUB_TOKEN` opened starts no workflow, so this is the release pull request's check. [release.sh:BRANCH]

## Side Effects

- `check_versions.py` and `skill_stubs.py` with no option only read. `skill_stubs.py --write` writes the stubs under `skills/`. [skill_stubs.py:main]
- `release.sh` fetches from `origin`, writes a temporary folder that it removes, and pushes to `main` on `origin`, which runs the release workflow. [release.sh:BRANCH]

## Verification

- Run: `mise run check` from the repository root. The Python tests in `tests/` cover each script: `check_versions_test.py`, `skill_stubs_test.py`, `check_commit_msg_test.py`, and `release_please_test.py`, which runs release-please's own bump on a copy of the tracked files and checks the versions after it.
- `shellcheck` reads `release.sh` as part of the check. `mise run release -- --dry-run` runs the release's checks and pushes nothing.
