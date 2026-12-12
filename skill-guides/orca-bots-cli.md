---
name: orca-bots-cli
summary: Check a machine, change a setting, update orca-bots, and look up any orca-bots command
description: >-
  Operate the `orca-bots` command-line program, and look up what any of its commands does: `orca-bots doctor` to check what a machine is missing, `orca-bots settings` to read or change a setting, `orca-bots update`, `orca-bots completion`, `orca-bots bots`, the commands of each bot (`orca-bots <bot> status`, `setup`, `update`, `print`, `precheck` and `image`), and `orca-bots skills`, each with its flags, its output and its exit statuses. orca-bots sets up and keeps the Orca bots of secondshift-labs, such as the gadfly review bot that was `gadfly bot`. Trigger on: "set up orca-bots", "is orca-bots installed right", "what does orca-bots doctor say", "change an orca-bots setting", "update orca-bots", "which bots are there", "how do I use the orca-bots command", "what happened to gadfly bot", or any question about an orca-bots command, flag, setting or exit status. This is the reference for the command. Each bot has a skill of its own, orca-bots-<bot>, for what is particular to it: for the gadfly review bot use orca-bots-gadfly-review.
allowed-tools:
  - Bash(orca-bots --help)
  - Bash(orca-bots --version)
  - Bash(orca-bots doctor)
  - Bash(orca-bots settings)
  - Bash(orca-bots settings --format json)
  - Bash(orca-bots bots)
  - Bash(orca-bots skills list)
---

# The orca-bots command

`orca-bots` sets up and keeps the Orca bots of secondshift-labs. A bot here is an Orca bot that orca-bots manages for its owner: its automations, the Orca project that its work nests under, and the steps that each automation follows. This guide is the command's reference: what each command does, what it prints, and what its exit status means. Each bot has a guide of its own, `orca-bots-<bot>`, which says what is particular to it.

orca-bots took over `gadfly bot`. The gadfly review bot is now `orca-bots gadfly-review`, and its commands are the commands that `gadfly bot` had.

## Start here

- Run `orca-bots doctor` first on a machine that is new to you. It prints one line for each thing that orca-bots and its bots need, and the fix for each gap.
- `orca-bots --help` lists every command, and `orca-bots <command> --help` prints one command's usage and options. Read the help before you guess a flag: a flag that a command does not know is refused.
- `orca-bots bots` lists the bots that this orca-bots manages. Each one is a command of its own, under its id.
- A command colors its lines only on a terminal, so what you read through a pipe is plain text. `orca-bots settings --format json` prints JSON for a program to read.
- Do not run `orca-bots update`, `orca-bots <bot> setup` or `orca-bots <bot> update` unless you were asked to: each one changes the machine or the owner's Orca. `status`, `print`, `precheck`, `doctor`, `settings` with no command, `bots` and `skills` only read.

## Help

`orca-bots --help` lists every command, under three headings: Setup, Bots and Skills. `orca-bots <command> --help` prints that command's usage, its options, and a few notes. The pages are short on purpose, and this guide describes each command at length.

## Exit statuses

Every command exits with one of these:

| Status | Meaning |
|---|---|
| `0` | The command did what was asked, or the answer is yes. |
| `1` | A check failed, the answer is no, or the command refused. |
| `2` | The arguments are wrong. |
| `3` | A fault, such as a call to another program that failed. |

A command that fails prints an `error:` line on stderr. When there is a command that mends it, a `fix:` line follows.

## Color

A command colors its lines when its output is a terminal that has color. The text is the same with and without color, so a pipe, a script and an agent get plain text. Set `NO_COLOR` to turn color off on a terminal too. The colors are gadfly's and loupe's: the Catppuccin palette, in its dark half unless `COLORFGBG` says that the background is light.

## `orca-bots --version`

Prints the word `orca-bots` and the version. A release prints three numbers, such as `1.2.0`. A build from a clone prints what `git describe` gave, such as `v1.1.0-12-gabc1234`. A build that set no version prints `dev`.

## `orca-bots doctor`

```
orca-bots doctor [--for <bot>]
```

`doctor` prints one line for each check: `ok`, `gap`, `skip` or `note`, then the check's id and what it looked for. A gap is followed by an `error:` line and a `fix:` line. The checks run in this order:

| Id | What it checks |
|---|---|
| `orca` | `orca` is on `PATH`. |
| `orca-runtime` | Orca's runtime answers `orca status`. Fix: `orca open`. |
| `orca-schema` | `orca agent-context --json` lists every command and flag that orca-bots calls, and every one that a bot's steps tell the bot to call. A gap names what is missing: update Orca, or update orca-bots where Orca is current. |
| `plugin-version` | The orca-bots plugin in each harness on `PATH` is at this binary's version. It is skipped for a build that is no release. Fix: `orca-bots update --plugins`. |
| `<bot>/<check>` | Each bot's own checks, such as `gadfly-review/gadfly`, which runs `gadfly --version`. |

`--for <bot>` runs Orca's checks and that bot's, and leaves out the plugin's. A word that names no bot is a usage error.

It exits `0` with no gap, `1` with a gap, `2` for wrong arguments, and `3` for a fault.

## `orca-bots settings`

```
orca-bots settings [--format <text|json>]
orca-bots settings set <key> [value...]
orca-bots settings unset <key>
```

`settings` prints each key, its value and where the value came from. The file is `settings.json` in the `orca-bots` folder under `XDG_CONFIG_HOME`, or under `~/.config`. It is one JSON object, with a group for the update and one for each bot:

```json
{
  "update": {"auto": false},
  "gadfly-review": {"name": "Review Bot", "sweepSchedule": "0 * * * 1-5"}
}
```

A value comes from the settings file first. Then, for a bot's key, a default that the bot reads elsewhere: the gadfly review bot takes the defaults that a gadfly flavor sets, and shows each with the source `flavor <name>`. Then the built-in value. `--format json` prints one object in which each key maps to its `value` and its `source`.

| Command | Effect |
|---|---|
| `set <key> [value...]` | Write one key into the file, after the key's check. A list key takes one argument for each item, and none for an empty list. A folder that is given from the working folder is written as its full path. It refuses a key that is not a setting, and a value that fails the key's check. |
| `unset <key>` | Remove the key from the file. It exits `0` when the key was not set, and also removes a key that this orca-bots does not know. |

The update's keys:

| Key | Default | What it is |
|---|---|---|
| `update.version` | none | A release to hold this machine at, as `X.Y.Z`. |
| `update.auto` | `true` | Whether a command installs a newer release in the background. |
| `update.notice` | `true` | Whether a command says that a newer release exists. |
| `update.noticeHours` | `24` | How often a command looks for a newer release. |
| `update.noticeSeconds` | `2` | How long that look may take. |
| `update.lockWaitSeconds` | `60` | How long an update waits for another update to finish. |
| `update.checkSeconds` | `45` | When `orca-bots update --check` gives up. |
| `update.attestation` | `when-present` | `required` makes an update refuse a release with no attestation from the start. |
| `update.harnesses` | none | The harnesses whose plugin an update installs: `claude`, `codex` or `pi`. With no value, each one on `PATH`. |

Each bot's keys are under its id, and its guide lists them. Every bot has `<bot>.name`, `<bot>.precheckSeconds`, `<bot>.precheckPath`, `<bot>.statusRuns`, and a name and a schedule for each of its automations. A bot whose work nests under an Orca project has `<bot>.project` and `<bot>.projectFolder` too.

A key that the file holds and this orca-bots does not know is said in a `warning:` line, and is ignored, so that an older orca-bots can read a file that a newer one wrote. A value that a key does not take, in the file or in a flavor, is a fault that names the key and where the value came from.

`settings` exits `0` when done, `1` for a refusal, and `3` for a fault.

## `orca-bots update`

```
orca-bots update [--check | --plugins]
```

`update` installs the latest release of orca-bots over the one that runs. The setting `update.version` holds a machine at one release. It takes these steps, and stops at the first that fails:

1. It takes the update's lock, and waits for another update for as long as `update.lockWaitSeconds` gives. After a wait it looks again: when another update has replaced the binary meanwhile, it installs nothing and says so.
2. It downloads the release's archive and `checksums.txt` beside the binary, with `gh`.
3. It makes three checks. The archive matches `checksums.txt`. On macOS, the new binary carries a valid signature of the Developer ID team that signed the running one. When GitHub lists an attestation of build provenance for the archive, `gh attestation verify` passes.
4. It runs the new binary twice, with `--version` and with `update --check`.
5. It keeps the present binary as `orca-bots.previous` in the same folder, and puts the new one in its place.
6. It runs the binary where it now is. When that fails, it puts the previous binary back, and skips that release from then on.
7. It starts the new binary for the last step: it installs the plugin in each harness, and brings the automations of each bot that orca-bots set up to the new binary's wording, as `orca-bots <bot> update` does. A bot with no record in orca-bots' state folder is left alone: only `orca-bots <bot> setup` or `update` starts to manage it, and takes it over from another program.

With nothing newer, `update` does only the last step, with the binary that runs.

Once a machine has installed a release that had an attestation, it installs only a release that has one, and no setting turns that off. `update.version` can still name a release from before the first one that passed on that machine.

For the plugin, `update` acts on each harness on `PATH`, or on the ones that `update.harnesses` names: Claude Code, Codex and Pi. In Claude Code it changes the marketplace `orca-bots` in your own settings only. It leaves alone a plugin that somebody set up by hand, from a local folder or from another repository. Restart running sessions to load a plugin that it installed.

| Flag | Effect |
|---|---|
| `--plugins` | Install the plugin at the binary's own version in each harness, and download no binary. |
| `--check` | Exit 0 when a release is there to install, and 1 when there is nothing to do. It exits 0 on an error too, after an `error:` line, so that a check that fails never holds an update back. It gives up after `update.checkSeconds`. |

`update` refuses three things, and prints the command to run instead: a build from a clone, a binary that mise or Homebrew installed, and a folder that it cannot write.

`update` exits:

- `0` when it installed a release, or had nothing newer to install.
- `1` when it refused, when another update held the lock past the wait, when the plugin was not installed in a harness, or when a bot's automations were not brought up to date. The binary stays in the last two cases.

A bot whose defaults cannot be read, such as the gadfly review bot with a gadfly flavor that gadfly cannot read, is no failure of the update. Its last step prints a `warning:` line that says why, and the `fix:` line under it, leaves that bot's automations as they are, and goes on: the binary and the plugin did install. So does gadfly's own update.
- `2` for wrong arguments.
- `3` for a fault, such as a download that failed, or a new binary that failed where it was installed.

### Updates in the background

At most once in `update.noticeHours`, a command looks for the release that `update` would install. The look gives up after `update.noticeSeconds`, and is silent on any failure. With `update.auto`, on by default, the command then starts `orca-bots update` in the background, logged to `update.log` in the state folder, which is `orca-bots` under `XDG_STATE_HOME` or `~/.local/state`. A later command says once how it ended, and names a harness or a bot that its last step left behind, or a bot whose defaults it could not read. With `update.auto` off, or where `update` would refuse, the command only says that a release is out, unless `update.notice` is off or `update.version` is set. The line names the command that installs it: `orca-bots update`, or for a binary that mise or Homebrew installed, which never updates itself, that tool's own: `brew upgrade orca-bots`, or for mise what mise answers for the config that asks for that orca-bots, `mise upgrade --global --bump orca-bots`, `mise upgrade --bump orca-bots` with the project config that it edits, `mise -C ~ upgrade --bump orca-bots` for the home folder's own `mise.toml` (with the folder's full path, in quotes if it has a space), or `mise use -g github:secondshift-labs/orca-bots@latest` where no config asks for it, with the name that the config gives orca-bots and the release that mise would install. Where mise holds every newer release back with `minimum_release_age`, there is no line. The line ends with `then orca-bots update`: on a binary of mise or Homebrew with nothing newer to install, `update` is not refused, and does its last step, the plugin and the bots. Its lines go to stderr, to a terminal only.

No look follows `orca-bots update`, `skills`, `completion`, `<bot> print`, `<bot> precheck`, `--version`, or a shell's question of what can follow. A bot reads `print` at each run, and Orca runs `precheck` before each run.

## `orca-bots completion`

```
orca-bots completion <bash|zsh|fish|powershell>
```

`completion` prints a script for a person's shell. Once the shell has loaded it, the tab key completes orca-bots' commands and flags, the bots' commands, the names of the skills after `orca-bots skills get`, and the keys after `orca-bots settings set`. An agent has no use for it.

- bash: `source <(orca-bots completion bash)`, with the bash-completion package. On the bash 3.2 that macOS ships: `eval "$(orca-bots completion bash)"`.
- zsh: `source <(orca-bots completion zsh)`, after `compinit` has run
- fish: `orca-bots completion fish | source`
- PowerShell: `orca-bots completion powershell | Out-String | Invoke-Expression`

It exits `0` when it printed the script, and `2` for a word that names none of the four shells.

## `orca-bots bots`

Prints one line for each bot that this orca-bots manages: its id, what it does, and the kinds of its automations. It asks Orca nothing.

```
$ orca-bots bots
gadfly-review  Run gadfly's review sweep every hour, and update gadfly and orca-bots once a day (automations: sweep, daily)
```

## `orca-bots <bot>`

```
orca-bots <bot> status
orca-bots <bot> setup
orca-bots <bot> update
orca-bots <bot> print <kind|setup>
orca-bots <bot> precheck <kind> [--seconds N]
orca-bots <bot> image <file>
```

Every bot has these commands. `<kind>` is one of the bot's automations, such as `sweep` or `daily` for the gadfly review bot.

Orca keeps two strings for each automation: its prompt and its precheck. The prompt is one fixed sentence, "Run `<path>/orca-bots <bot> print <kind>` and follow what it prints." So the steps that the bot follows are text inside the binary, and change with an update of orca-bots. The precheck is `<path>/orca-bots <bot> precheck <kind> --seconds <N>`, where `N` is the time that Orca gives the precheck, written in the same edit as that time, so that the precheck knows Orca's limit before it reads any setting. Both strings hold the binary's full path. Orca also keeps the time that it gives the precheck, which is the setting `<bot>.precheckSeconds`, from 1 to 600 seconds.

| Command | Effect |
|---|---|
| `status` | Prints the bot, and for each automation its schedule, whether it is on, whether its prompt, its precheck and the precheck's time limit are current, and how many of its last runs the precheck skipped. `<bot>.statusRuns` gives how many runs it counts. It names a program that is no longer in the folder where a precheck looks for it, and any other automation of the bot. It only reads. |
| `setup` | Finds the bot named by `<bot>.name`. For a bot with a project, finds the Orca project named by `<bot>.project`, or makes it: a git repository with one empty commit in the folder of `<bot>.projectFolder`. Creates each automation, named and scheduled by the settings, turned off. What it finds, it leaves as it is, so it can run again. |
| `update` | Compares each automation's prompt, precheck and precheck time limit with what this orca-bots writes, rewrites what differs, and prints the old value. An old prompt of several lines is one that its owner wrote: `update` first writes it whole into a file under `<bot>-replaced` in orca-bots' state folder, and prints its first line and that file's path. `orca-bots update` runs it as its last step for each bot that orca-bots set up. |
| `print` | Prints one text with the settings' values and the binary's full path in place: each kind is the steps of that automation, and `setup` says how to make the bot. It asks Orca nothing and writes nothing. |
| `precheck` | The precheck that Orca runs before each run of an automation. It exits `0` to run it and `1` to skip it. A fault exits `0` too, after an `error:` line, so that a fault never skips a run. It gives itself a quarter less time than Orca gives it, which `--seconds` says, and at least a second less, counted from its start, so that reading a bot's defaults, such as a gadfly flavor's, spends that time too. An automation that an older orca-bots wrote has no `--seconds`: its precheck still runs, with the setting `<bot>.precheckSeconds`, until `update` rewrites it. |
| `image <file>` | Writes the bot's image to a new PNG file, to choose as your bot's image in Orca. A bot with no image has no such command. |

The first `setup` or `update` of a bot, with no record of orca-bots' for it, takes over what another program recorded for the bot, where the bot has such a program: the gadfly review bot takes over `gadfly bot`. A bot can refuse that first run while the other program still manages it. Nothing is written then, and the next `setup` or `update` asks again.

Three things orca-bots does not do. It does not make the bot: Orca makes one only from its own app, so with no bot `setup` prints the text of `print setup` and exits 1. It never changes a schedule, turns an automation on or off, or changes where results go: those are the owner's. And it never reads or writes the bot's own files.

`setup` refuses two bots with the name, two projects with the name, a project folder that holds files and is no git repository of its own, and a folder that Orca already tracks under another name than `<bot>.project`. `update` changes nothing and reports no failure on a machine with no Orca, an Orca from before bots, no bot of that name or no automation. It then prints `nothing was updated:` and which of them it is, and exits `0`. It prints `the bot's automations are current` only when it compared one.

`<bot>.json` in orca-bots' state folder records the bot's name, the id of each automation, and the folder where each program that the prechecks call was found. An automation is found by its name. Where no automation of the bot has the name, the one with the id on record is it, for as long as its prompt is still orca-bots' sentence. So an automation that you renamed in Orca stays the bot's, and `setup` makes no second one beside it. To take an automation back, rename it in Orca and give it a prompt of your own: orca-bots then leaves it alone. With that file lost, `setup` finds the automations again by their names.

Orca gives a precheck a short `PATH`. So a precheck first adds, after its own `PATH`, the folders that `setup` and `update` recorded, or the folders of the setting `<bot>.precheckPath` in their place.

`setup` and `update` write this binary's full path into Orca. From a build that is no release they say so: `orca-bots update` does not replace such a build, so the automations run it until a released orca-bots' `orca-bots <bot> update` rewrites them. Run `orca-bots <bot> update` after the binary moves to another folder too.

Each bot's commands exit `0` when done, `1` for a refusal, `2` for wrong arguments, and `3` for a fault.

## `orca-bots skills`

```
orca-bots skills list
orca-bots skills get <name>
```

Each orca-bots skill has two files. `skills/<name>/SKILL.md` is a stub, which is what a harness loads. The guide is the skill's text, and the binary carries it: the core skills' guides are in `skill-guides/`, and each bot's is in the bot's own package. The stub tells the agent to run `orca-bots skills get <name>` and to follow what that prints. So the guide that an agent follows is the guide of the `orca-bots` that it runs.

`skills list` prints one line for each guide: its name, and what the skill does. `orca-bots-cli` is this guide, and `orca-bots-<bot>` is each bot's.

`skills get <name>` prints one guide as Markdown. The first and the last line of the output are not part of the guide. Each is an HTML comment. The first names the guide and says how many lines the output has, and the last names the guide and the version of the binary that printed it.

Both commands read the binary alone. They read no file and no setting, and they start no other program, so they work on a machine where everything else is broken.

`skills` exits `0` when it printed, and `2` for wrong arguments, which includes a name that no guide has.
