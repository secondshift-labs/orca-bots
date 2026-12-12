# Install

## Requirements

`orca-bots doctor` checks a machine for each row of this table, and prints the fix for each gap. [The command reference](../skill-guides/orca-bots-cli.md#orca-bots-doctor) describes it.

| Check | What it looks for | Needed by |
|---|---|---|
| `orca` | `orca` is on `PATH` | every bot command but `print` |
| `orca-runtime` | Orca's runtime answers `orca status` | `setup`, `update` and `status` |
| `orca-schema` | Orca lists every command and flag that orca-bots and each bot's steps call | every bot |
| `plugin-version` | the orca-bots plugin in each harness on `PATH` is at the binary's version | the skills |
| `gadfly-review/gadfly` | `gadfly --version` runs | the gadfly review bot |
| `gadfly-review/gadfly-doctor` | `gadfly doctor --for gadfly-review-batch` has no gap | the gadfly review bot's sweep |

`orca-bots update` downloads with `gh`, which must be installed and logged in. The installer needs neither.

## The `orca-bots` binary

Install it from a release:

```
curl -fsSL https://secondshift-labs.github.io/orca-bots/install.sh | sh
```

The installer downloads the archive for your machine, checks it against the release's `checksums.txt`, and puts `orca-bots` in `~/.local/bin`. Then it runs `orca-bots update --plugins`, which installs the plugin at the same release in each of Claude Code, Codex and Pi on `PATH`.

GitHub Pages serves the installer of the `main` branch at that address. It downloads the release's files with `curl`, so it needs neither `gh` nor a login. Where `curl` is missing or gets no file, it falls back to `gh`.

| Variable | Effect |
|---|---|
| `ORCA_BOTS_VERSION` | Install that release, such as `0.1.0`, and not the latest one. |
| `ORCA_BOTS_INSTALL_DIR` | Install into that folder, and not `~/.local/bin`. |
| `ORCA_BOTS_NO_PLUGINS` | Install the binary alone. `CI` does the same. |

The macOS binaries are signed with a Developer ID and notarized.

### Updating

`orca-bots update` installs the latest release over the one that runs, then the plugin at the same release in each harness, then brings the automations of each bot that orca-bots set up to the new binary's wording. A bot that orca-bots has not set up is left alone: only its own `setup` or `update` starts to manage it. It asks GitHub and downloads through `gh`, which must be installed and logged in, unlike the installer. [The command reference](../skill-guides/orca-bots-cli.md#orca-bots-update) gives its checks.

- To hold a machine at one release, run `orca-bots settings set update.version 0.1.0`. `orca-bots update` then installs that release and no other. A machine that updates itself installs that release too, within a day, an earlier one as well.
- orca-bots updates itself. At most once a day, a command looks for a newer release and starts `orca-bots update` in the background, and a later command says how that ended. `orca-bots settings set update.auto false` turns that off. A command then only says on stderr that a newer release exists, and `orca-bots settings set update.notice false` turns that off too.
- The gadfly review bot's daily automation runs `orca-bots update` too, after `gadfly update`.
- `orca-bots update` installs a release over a release. A binary that mise or Homebrew installed is updated with that tool, and does not update itself: at most once in `update.noticeHours`, a day by default, a command says that a newer release is out and names that tool's command. For Homebrew it is `brew upgrade orca-bots`. For mise, orca-bots asks mise which config asks for the orca-bots that runs, and whether mise has a newer release for it, and names `mise upgrade --global --bump orca-bots` for the global config, `mise upgrade --bump orca-bots` with the project config that it edits, `mise -C ~ upgrade --bump orca-bots` for a `mise.toml` in your home folder when you work outside it (the command names the folder's full path, in quotes if it has a space), or `mise use -g github:secondshift-labs/orca-bots@latest` where no config asks for it, as after a bare `mise install`. Each uses the name that your mise config gives orca-bots, an alias too, and names the release that mise would install. Where mise still holds every newer release back with `minimum_release_age`, the command says nothing. After that tool installs the release, `orca-bots update` has nothing newer to install, and does its last step: it installs the plugin in each harness and brings each bot's automations to the new release. Unless mise's `pin` setting is on, `mise upgrade --bump` keeps how you asked for orca-bots: `latest` stays `latest`, and an exact version moves to the new release.

Each automation's prompt and precheck hold the binary's full path. After the binary moves to another folder, run `orca-bots <bot> update`.

### Shell completion

`orca-bots completion <shell>` prints a script that completes orca-bots' commands, flags, bots, skill names and setting keys at the tab key. Load it where your shell starts: `source <(orca-bots completion zsh)` after `compinit`, `source <(orca-bots completion bash)` with the bash-completion package, or `orca-bots completion fish | source`. The bash 3.2 that macOS ships needs `eval "$(orca-bots completion bash)"`. [The command reference](../skill-guides/orca-bots-cli.md#orca-bots-completion) has the line for PowerShell.

### From a clone

```
mise trust && mise install
mise run build
```

The build writes `dist/orca-bots`. Inside the clone, mise puts `dist/` first on `PATH`, so `orca-bots` is the build of that worktree. Such a build is not a release: `orca-bots update` refuses it, and it prints its version as `git describe` gives it. `setup` and `update` of a bot say so when they write the path of such a build into Orca.

## The plugin

orca-bots is a public repository. Each harness clones it with git, and needs no login for that. Pin a release tag: the [Releases page](https://github.com/secondshift-labs/orca-bots/releases) lists each one. `orca-bots update --plugins` does what the lines below do, at the binary's own version.

### Claude Code

```
claude plugin marketplace add secondshift-labs/orca-bots#vX.Y.Z
claude plugin install orca-bots@orca-bots
```

The `#vX.Y.Z` suffix pins the marketplace to that tag. Without it, the marketplace follows `main`. To try a local checkout, run `claude plugin marketplace add /path/to/orca-bots`, then `claude plugin install orca-bots@orca-bots`. `orca-bots update` leaves such a plugin alone.

### Codex

```
codex plugin marketplace add secondshift-labs/orca-bots --ref vX.Y.Z
codex plugin add orca-bots@orca-bots
```

Codex reads `.agents/plugins/marketplace.json`.

### Pi

```
pi install git:github.com/secondshift-labs/orca-bots@vX.Y.Z
```

To move to a new tag, run `pi remove` with the old source, then `pi install` with the new one.

### Skill names

Every skill's name starts with `orca-bots-`: `orca-bots-cli` for the command, and `orca-bots-<bot>` for each bot. Claude Code names a skill `/orca-bots:orca-bots-cli`, Pi names it `/skill:orca-bots-cli`, and Codex uses the bare name.

## Settings

A setting is a value in the settings file, or a default that a bot reads from elsewhere. `orca-bots settings` prints each key, its value and where the value came from, and [the command reference](../skill-guides/orca-bots-cli.md#orca-bots-settings) describes its commands.

The file is `settings.json` in the `orca-bots` folder under `XDG_CONFIG_HOME`, or under `~/.config` when that variable is not set. It is one JSON object, in which a key with a dot is a nested object: `update.auto` is the member `auto` of the member `update`. orca-bots keeps its state, such as each bot's record and the update's log, in the `orca-bots` folder under `XDG_STATE_HOME`, or `~/.local/state`.

```
orca-bots settings set gadfly-review.name "Review Bot"
orca-bots settings unset gadfly-review.name
```

A value comes from the first of these that has it:

1. The settings file.
2. For a bot's key, a default that the bot reads elsewhere. The gadfly review bot reads the defaults that a gadfly flavor sets for `gadfly bot`, through `gadfly settings --format json`, and `orca-bots settings` shows each with the source `flavor <name>`.
3. The built-in value.

A key that the file holds and this orca-bots does not know is said in a `warning:` line, and is ignored, so that an older orca-bots can read a file that a newer one wrote. A value that fails its check is an error that names the key and where the value came from.

### The update's keys

| Key | Type | Default | What it is |
|---|---|---|---|
| `update.version` | text | none | A release to hold this machine at, as `X.Y.Z`. |
| `update.auto` | true or false | `true` | Whether a command installs a newer release in the background. |
| `update.notice` | true or false | `true` | Whether a command says that a newer release exists. |
| `update.noticeHours` | whole number | `24` | How often a command looks for a newer release. |
| `update.noticeSeconds` | whole number | `2` | How long that look may take. |
| `update.lockWaitSeconds` | whole number | `60` | How long an update waits for another update to finish. |
| `update.checkSeconds` | whole number | `45` | When `orca-bots update --check` gives up and lets the update run. |
| `update.attestation` | text | `when-present` | `required` makes an update refuse a release with no attestation from the start. |
| `update.harnesses` | list of text | none | The harnesses whose plugin an update installs: `claude`, `codex` or `pi`. With no value, each one on `PATH`. |

### The gadfly review bot's keys

| Key | Type | Default | What it is |
|---|---|---|---|
| `gadfly-review.name` | text | `Gadfly Reviewer` | The bot's name in Orca. |
| `gadfly-review.project` | text | `code-reviews` | The Orca project that the sweep's workers nest under. |
| `gadfly-review.projectFolder` | text | `~/orca/projects` | The folder in which `setup` makes that project. |
| `gadfly-review.sweepName` | text | `gadfly review sweep` | The sweep automation's name. |
| `gadfly-review.sweepSchedule` | text | `0 9-17 * * 1-5` | The schedule that `setup` makes the sweep with. |
| `gadfly-review.dailyName` | text | `gadfly daily update` | The daily automation's name. |
| `gadfly-review.dailySchedule` | text | `30 8 * * 1-5` | The schedule that `setup` makes the daily automation with. |
| `gadfly-review.precheckSeconds` | whole number | `60` | The time that Orca gives a precheck, from 1 to 600. |
| `gadfly-review.precheckPath` | list of text | none | The folders where a precheck looks for programs, after its own `PATH`. |
| `gadfly-review.statusRuns` | whole number | `50` | How many past runs `status` counts. |

`orca-bots settings` is the list that is always current: it prints every key of the binary that runs, with its help.
