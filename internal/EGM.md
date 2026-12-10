# orca-bots' Go packages

## Overview

This folder holds the Go packages of the `orca-bots` binary. The module is `github.com/secondshift-labs/orca-bots`. Outside the standard library it needs cobra and pflag, `golang.org/x/term`, `golang.org/x/sys`, and lipgloss with colorprofile and `x/ansi`. Nothing outside this module can import these packages, because they are under `internal`. Eight of them are gadfly's packages of the same name with orca-bots' names: `proc`, `lock`, `style`, `ghcli`, `orca`, `harness`, `update` and `testutil/standin`. The bot engine, the registry, the bots, the settings, the skills and the commands are orca-bots' own.

A Go file that holds logic has a test file beside it. The tests run the real commands against stand-in programs, and against the real `git` where a test needs git.

## Subdirectories & Boundaries

- cli: [cli/EGM.md](./cli/EGM.md) - The commands, one file for each, the wiring of a command to the process, and the one place that turns an error into an exit status. Each bot's commands are made from the registry.
- bot: [bot/EGM.md](./bot/EGM.md) - The bot engine: a bot's `Spec`, and what every bot shares: finding the bot and its automations in Orca, `setup`, `update`, `status`, `print`, `precheck`, the image and the bot's state file.
- bots: [bots/EGM.md](./bots/EGM.md) - The registry, the one place that lists the bots, and one package for each bot under it.
- bots/gadflyreview: [bots/gadflyreview/EGM.md](./bots/gadflyreview/EGM.md) - The gadfly review bot, which was `gadfly bot`: its spec, its texts, its prechecks that call `gadfly`, the defaults that a gadfly flavor gives it, and the takeover of what `gadfly bot` recorded.
- settings: [settings/EGM.md](./settings/EGM.md) - The table of keys, the settings file, and the order in which a value is taken from the file, a bot's defaults or the built-in value.
- update: [update/EGM.md](./update/EGM.md) - `orca-bots update`: the install of a release over the binary that runs, with its three checks and its way back, the plugin in each harness, and the look for a newer release that follows a command and can start that install in the background.
- harness: [harness/EGM.md](./harness/EGM.md) - What orca-bots knows about each harness's plugin commands: how to read the installed version, and how to install the plugin at a tag.
- skills: [skills/EGM.md](./skills/EGM.md) - The skills' guides, which the binary carries and `orca-bots skills get` prints: the core guides and each bot's, and the rules that tie each skill's stub to its guide.
- orca: [orca/EGM.md](./orca/EGM.md) - The calls to Orca's command-line program, and the table of the commands and flags that those calls use.
- ghcli: [ghcli/EGM.md](./ghcli/EGM.md) - The calls to GitHub that an update makes, each through the `gh` command.
- lock: [lock/EGM.md](./lock/EGM.md) - A lock of one file, which lets one update at a time install, and one command at a time look for a release.
- style: [style/EGM.md](./style/EGM.md) - The one place that decides appearance on a terminal: the palette, a role for each use, and when color is on.
- proc: [proc/EGM.md](./proc/EGM.md) - The one package that starts a child process, always from a list of arguments.
- testutil/standin: [testutil/standin/EGM.md](./testutil/standin/EGM.md) - A test helper that writes small `sh` programs to stand in for `orca`, `gadfly`, `gh` and the harnesses.

## Invariants

- Only `proc` starts a process. Every other package goes through a `proc.Runner`. `standin` is the one exception in spirit: it writes programs for a test and starts none. [proc/proc.go:Runner]
- **orca-bots calls other programs and holds none of their code.** The gadfly review bot runs the `gadfly` command, and no package imports gadfly's. [bots/gadflyreview/gadflyreview.go:gadflyCheck]
- The packages depend in one direction: `cli` on `bot`, `bots`, `skills`, `update`, `harness`, `orca`, `settings`, `style`, `proc` and the package at the repository's root, which holds the embedded guides and `package.json`; `skills` on `bot`, `bots` and the package at the root; `bots` on `bot` and each bot's package; a bot's package, such as `gadflyreview`, on `bot`, `orca`, `settings` and `proc`; `bot` on `orca`, `settings` and `proc`; `update` on `ghcli`, `harness`, `lock`, `settings` and `proc`; `ghcli`, `orca` and `harness` on `proc`. `settings`, `lock`, `style` and `proc` import none of the others, and no package imports `cli`. [cli/root.go:newRoot] [skills/skills.go:All] [bots/bots.go:All] [update/install.go:Install]
- **A new bot changes the registry and its own package, and nothing else.** The commands, the settings, the update's last step, the doctor, the completion and the skills read every bot from `bots.All`. [bots/bots.go:All]
- A package returns an ordinary error. `cli` decides the exit status. [cli/errors.go:report]

## Verification

- Run: `mise run check` from the repository root. Its Go steps are `go vet ./...`, `golangci-lint run` and `go test ./...`.
