# orca-bots Blueprint

## System Overview

orca-bots sets up and keeps the Orca bots of secondshift-labs. A bot is an Orca bot that orca-bots manages for its owner: its automations, the Orca project that its work nests under, and the steps that each automation follows. Each automation's prompt in Orca is one fixed sentence, "Run `<path>/orca-bots <bot> print <kind>` and follow what it prints.", and its precheck is `<path>/orca-bots <bot> precheck <kind>`, so a bot's steps are text inside the binary and change with a release. The first bot is the gadfly review bot, which was `gadfly bot`. [README.md](./README.md) is the guide for people who install and use it, [AGENTS.md](./AGENTS.md) holds the rules for agents that change it, and [CONTRIBUTING.md](./CONTRIBUTING.md) the layout and the workflow.

This file and the contract files that it links to cover the executable code, which sits in four places:

- The `orca-bots` binary, written in Go: its entry point in `cmd/orca-bots` and its packages in `internal`. Its commands: `orca-bots doctor`, which checks what a machine is missing, `orca-bots settings`, which shows the settings and changes one at a time, `orca-bots update`, which installs a release of the binary and the plugin and brings the automations of each bot that orca-bots set up to the new wording, `orca-bots completion`, which prints a shell's completion script, `orca-bots bots`, which lists the bots, one command for each bot with `status`, `setup`, `update`, `print`, `precheck` and `image`, and `orca-bots skills`, which prints the guide of each skill.
- The maintenance scripts: the check of the versions, the writer of the skills' stubs, the commit-msg hook, and the release command.
- The installer, `install.sh`, which a release carries and GitHub Pages serves.
- The Python tests in `tests/`, which `mise run check` runs.

The repository root holds one Go file, `guides.go`, and otherwise manifests and configuration: `go.mod`, `go.sum`, `.golangci.yml`, `mise.toml`, `lefthook.yml`, `renovate.json`, `package.json`, `release-please-config.json`, `.release-please-manifest.json`, `.claude-plugin/plugin.json`, `.codex-plugin/plugin.json`, the two `marketplace.json` files, and `.goreleaser.yaml`, which says how a release's archives are built and signed. `.github/dependabot.yml` has Dependabot bump the actions that the workflows pin by commit, once a week, each after a week's wait. Three workflows sit in `.github/workflows`: `release.yml`, which runs release-please on each push to `main`, and then the check, goreleaser and the attestation of the archives when a release was created; `ci.yml`, which runs `mise run check` on each pull request and each push to `main`, and when `release.yml` calls it; and `pages.yml`, which publishes `install.sh` to GitHub Pages.

Each entry below cites its source as `[file:symbol_or_flag]`, with the file path given from the repository root.

## Local Interface & Invariants

- `guides.go` is the package `orcabots`. `Guides` embeds `skill-guides/*.md`, the guides of the core skills, because Go embeds a file only from the folder of a Go file or from below it. `PluginVersion()` returns the version in the embedded `package.json`, which is the plugin's version that the binary was built beside. A bot's guide is not here: the bot's own package embeds it. [guides.go:Guides] [guides.go:PluginVersion]
- `install.sh` downloads the archive for the machine from a release, checks it against the release's `checksums.txt`, puts `orca-bots` in `~/.local/bin`, and runs `orca-bots update --plugins`. `ORCA_BOTS_VERSION` pins a release, `ORCA_BOTS_INSTALL_DIR` names another folder, and `ORCA_BOTS_NO_PLUGINS` or `CI` skips the plugins. It downloads with `curl` and falls back to `gh`. [install.sh:verify] [install.sh:choose_dir] [install.sh:fetch]

## Subdirectories & System Boundaries

- cmd/orca-bots: [cmd/orca-bots/EGM.md](./cmd/orca-bots/EGM.md) - The entry point of the `orca-bots` binary. It calls `cli.Execute` and exits with the status that comes back, and holds no logic.
- internal: [internal/EGM.md](./internal/EGM.md) - The Go packages of the binary: the commands in `cli`, the bot engine in `bot`, the registry and the bots in `bots`, the settings, the update, the harnesses' plugin commands, the skills' guides, the wrappers of `orca` and `gh`, the lock, the style, the one process runner, and the stand-in programs that the tests use.
- scripts: [scripts/EGM.md](./scripts/EGM.md) - Maintenance tooling that never runs inside the binary: `check_versions.py`, `skill_stubs.py`, `check_commit_msg.py` and `release.sh`.
- skill-guides: the guide of each core skill, which the binary carries. Markdown only, so no contract file. [internal/skills/EGM.md](./internal/skills/EGM.md) holds the rules that tie a guide to its stub.
- skills: one folder for each skill, with its `SKILL.md`, a stub that `scripts/skill_stubs.py` writes. Markdown only, and the package manifest hands the folder to a harness as the place to load skills from, so it holds skill folders only and no contract file. [package.json:pi]
- skill-stubs: `stub.md`, the one text of every stub. Markdown only, no contract file.
- docs: the user guides, the release procedure, how to add a bot, and the plan for moving `gadfly bot` out of gadfly. Markdown only, no contract file.
- tests: the Python tests that `mise run check` runs. Test code only, so it has no contract file.

## Global Invariants

- **A bot is a package and a line of the registry.** A new bot adds `internal/bots/<name>/` and one line to `bots.All`, and the commands, the settings, the update, the doctor, the completion, the skills and the plugin take it from there. [internal/bots/bots.go:All]
- **orca-bots never changes what is the owner's in Orca.** No command changes a schedule, turns an automation on or off, or changes where results go. Orca makes a bot only from its own app, and orca-bots never makes one. [internal/bot/bot.go:Setup] [internal/bot/bot.go:Update]
- **orca-bots calls other programs and holds none of their code.** Every program starts through `internal/proc`, from a list of arguments, and the gadfly review bot runs the `gadfly` command. [internal/proc/proc.go:Runner]
- **The guide that an agent follows is the binary's.** Each `SKILL.md` is a stub that sends the agent to `orca-bots skills get <name>`, and the stubs are written from the guides, never by hand. [scripts/skill_stubs.py:main] [internal/skills/skills.go:Get]
- **Versions MUST be equal.** `package.json`, both `plugin.json` files, the `.` key of `.release-please-manifest.json`, and every `SKILL.md` hold the same semver version, each `SKILL.md` version line carries the release-please marker, and `release-please-config.json` bumps each of them. [scripts/check_versions.py:check]
- **goreleaser has one version.** `mise.toml` and `release.yml` pin the same one, and a test fails when they differ. [mise.toml:goreleaser]
- **A release is built, signed and attested by the workflow.** The macOS binaries are signed and notarized in the `release` environment, the archives are attested by the `attest` job, and `orca-bots update` checks the checksum, the signer and the attestation before it installs. [internal/update/install.go:Install]

## Global Side Effects

- **Orca.** `orca-bots <bot> setup` adds a project and creates automations, and `orca-bots <bot> update` and `orca-bots update` edit automations' prompts, prechecks and precheck time limits. The other commands only read Orca. [internal/orca/bot.go:CreateAutomation] [internal/orca/bot.go:EditAutomation]
- **The machine.** `orca-bots update` replaces the binary, keeps `orca-bots.previous` beside it, and changes each harness's plugins. A command may start such an update in the background. [internal/update/install.go:Install] [internal/update/auto.go:AfterCommand]
- **Files.** The settings file, `settings.json` in `orca-bots` under `XDG_CONFIG_HOME` or `~/.config`, and the state folder, `orca-bots` under `XDG_STATE_HOME` or `~/.local/state`, with each bot's state, the update's state, its log and its locks. [internal/settings/paths.go:FilePath] [internal/settings/paths.go:StateDir]
- **GitHub.** `orca-bots update` reads releases and attestations through `gh`. [internal/ghcli/ghcli.go:Release]

## System Verification

- Run: `mise run check` from the repository root. It runs the check of the versions, the check of the stubs, the Python tests, `go vet`, `golangci-lint`, `go test`, `shellcheck`, `actionlint` and `goreleaser check`.
- `mise run build` writes `dist/orca-bots`. No test reaches the real Orca, gadfly, GitHub or a harness.
