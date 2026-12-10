# Working in the orca-bots repository

This file is for coding agents that change orca-bots. [CONTRIBUTING.md](CONTRIBUTING.md) holds the setup, the layout, the workflow, the commit rules, and how to add a bot. You MUST read it before you change a file, and its rules bind you. The rules below are for agents only.

## Rules

- You MUST run `mise run check` before a commit, and it MUST pass.
- You MUST NOT merge a pull request, push to `main`, or force-push a branch that someone else pushed. A maintainer decides when a change reaches `main`. The one exception is `mise run release`, run with a maintainer's go, which pushes the release to `main`.
- You MUST NOT run `orca-bots update`, `orca-bots <bot> setup` or `orca-bots <bot> update` against the owner's own Orca, from a build or from a test, unless the owner asked for it. Each one writes to Orca: it makes or rewrites the automations of a real bot. `status`, `print`, `doctor`, `settings` with no command, `bots` and `skills` only read.
- A test MUST NOT reach the real `orca`, `gadfly`, `gh` or harness on the machine. It runs them as stand-ins from `internal/testutil/standin`, with `standin.Only` where the stand-ins are to be the whole of `PATH`, and with `HOME`, `XDG_CONFIG_HOME` and `XDG_STATE_HOME` in a temporary folder.

## Releases

- You MUST NOT tag, create a GitHub Release, or edit `.release-please-manifest.json` or a version line by hand.
- You MUST NOT run `mise run release` without a maintainer's go. It pushes to `main` and publishes a release.
- You MUST NOT merge the release pull request on `release-please--branches--main` any way other than `mise run release`.
