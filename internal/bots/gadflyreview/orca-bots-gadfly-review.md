---
name: orca-bots-gadfly-review
summary: Set up, check and keep the Orca bot that runs gadfly's review sweep
description: >-
  Set up, check and keep the gadfly review bot: the Orca bot that runs gadfly's review sweep every hour, and `gadfly update` and `orca-bots update` once a day. Covers `orca-bots gadfly-review status`, `setup`, `update`, `print`, `precheck` and `image`, the bot's settings under `gadfly-review.`, its prechecks, the defaults that a gadfly flavor gives it, and how it takes over a bot that `gadfly bot` set up. Trigger on: "set up the review bot", "is the gadfly bot running", "why did the sweep not run", "why was the sweep skipped", "the bot's automations are out of date", "move my gadfly bot to orca-bots", "gadfly bot is gone", "change the bot's schedule", or any question about the gadfly review bot. It reviews nothing itself: to review code use gadfly's skills, and to run a sweep by hand use gadfly-review-batch.
allowed-tools:
  - Bash(orca-bots gadfly-review status)
  - Bash(orca-bots gadfly-review print setup)
  - Bash(orca-bots doctor --for gadfly-review)
  - Bash(orca-bots settings)
---

# The gadfly review bot

The gadfly review bot is an Orca bot that runs gadfly's review sweep for its owner every hour on working days, and updates gadfly and orca-bots once a day. It was `gadfly bot` until orca-bots took it over. The sweep, the review and the queue are still gadfly's: the bot's steps and prechecks call the `gadfly` command, and orca-bots holds none of gadfly's code. orca-bots owns the bot's automations: their prompts, their prechecks and their precheck time limits.

The orca-bots-cli skill is the reference of every orca-bots command. This guide is what is particular to this bot.

## Start here

- Run `orca-bots doctor --for gadfly-review` first. It checks Orca, then `gadfly --version`, then `gadfly doctor --for gadfly-review-batch`, which says what gadfly's sweep needs on this machine.
- Run `orca-bots gadfly-review status` to see the bot and its two automations. It only reads.
- Do not run `orca-bots gadfly-review setup` or `orca-bots gadfly-review update` unless you were asked to: each one writes to Orca. Neither ever turns an automation on or off, or changes a schedule.

## The two automations

| Kind | Default name | Default schedule | What a run does |
|---|---|---|---|
| `sweep` | `gadfly review sweep` | `0 9-17 * * 1-5` | Starts one Orca worker in the project `code-reviews`, which runs the sweep of gadfly's gadfly-review-batch skill, and reports what the worker passed on. |
| `daily` | `gadfly daily update` | `30 8 * * 1-5` | Runs `gadfly update`, and then `orca-bots update`, even when the first one fails, and reports how each ended. |

Each automation's prompt is one sentence: "Run `<path>/orca-bots gadfly-review print <kind>` and follow what it prints." So the steps are text inside the orca-bots binary, and change with an update of orca-bots. Each precheck is `<path>/orca-bots gadfly-review precheck <kind> --seconds <N>`, where `N` is the time that Orca gives it. Both strings hold the binary's full path.

## The prechecks

Orca runs a precheck before each scheduled run: status 0 runs it, and any other status skips it.

- The sweep's precheck runs `gadfly sweep --check`, and takes its answer: 0 when the sweep has work, 1 when it has none. gadfly's lines are passed on.
- The daily precheck lets the run go ahead when a newer orca-bots is there to install, when an automation of the bot has a prompt, a precheck or a time limit that differs from what this orca-bots writes, or when `gadfly update --check` exits 0.

A fault never skips a run. A precheck that fails, or a gadfly check that ends with a status other than 0 or 1, prints an `error:` line and exits 0, so that the run meets the same fault where its owner reads it. The precheck gives itself a quarter less time than Orca gives it, at least one second less, so that it is the one that runs out and not Orca's limit. That time counts from its start: asking `gadfly settings` for the flavor's defaults spends it too, and a gadfly that answers late leaves the check less of it.

Orca gives a precheck a short `PATH`, which holds `gh` and `git` and not `orca` or `gadfly`. So a precheck first adds, after its own `PATH`, the folders where `setup` or `update` found `orca`, `gh`, `git`, `loupe` and `gadfly`, or the folders of the setting `gadfly-review.precheckPath` in their place.

`orca-bots gadfly-review status` counts the runs that each precheck skipped. Many skipped sweeps is a queue with nothing new; a sweep that never runs at all is worth `orca-bots gadfly-review precheck sweep` by hand, which prints what gadfly says.

## Settings

The bot's settings are in orca-bots' settings file, under `gadfly-review.`. `orca-bots settings` lists them with their sources.

| Key | Default | What it is |
|---|---|---|
| `gadfly-review.name` | `Gadfly Reviewer` | The bot's name in Orca. |
| `gadfly-review.project` | `code-reviews` | The Orca project that the sweep's workers nest under. |
| `gadfly-review.projectFolder` | `~/orca/projects` | The folder in which `setup` makes that project. |
| `gadfly-review.sweepName`, `gadfly-review.dailyName` | `gadfly review sweep`, `gadfly daily update` | The automations' names. |
| `gadfly-review.sweepSchedule`, `gadfly-review.dailySchedule` | `0 9-17 * * 1-5`, `30 8 * * 1-5` | The schedules that `setup` makes the automations with. A schedule that you change in Orca stays as you set it. |
| `gadfly-review.precheckSeconds` | `60` | The time that Orca gives a precheck, from 1 to 600. `update` rewrites an automation whose limit differs. |
| `gadfly-review.precheckPath` | none | The folders where a precheck looks for programs, after its own `PATH`. |
| `gadfly-review.statusRuns` | `50` | How many past runs `status` counts. |

A value comes from orca-bots' settings file first. Where the file does not set a key, a gadfly flavor's default for the same key under `bot.` counts next, as it did for `gadfly bot`: orca-bots asks `gadfly settings --format json`, and takes each `bot.*` value whose source is a flavor. `orca-bots settings` shows such a value with the source `flavor <name>`. Only then does the built-in value count. A machine with no gadfly has the built-in values. A gadfly whose settings cannot be read stops the bot's commands, as a flavor that could not be read stopped `gadfly bot`'s: with the built-in values in the flavor's place, `update` would write them over the ones that the flavor sets. `gadfly settings --format json` prints nothing when any one of gadfly's settings is invalid, the bot's or another, such as a `batch.*` value, so an invalid setting that is not the bot's stops the bot's commands too. The error gives gadfly's own line, which names the setting, and the command exits `1` with the `fix:` line `gadfly settings`, which says what is wrong. A precheck says the error and lets the run go ahead, and `orca-bots settings` says it in a `warning:` line and shows the rest. `orca-bots update`, the daily run's, says it in a `warning:` line with the `fix:` line under it, leaves the automations as they are, and exits `0`, as `gadfly update` does: its binary and its plugin did install. The daily run reports both lines.

## Taking over from `gadfly bot`

gadfly 4's `gadfly bot` finds the bot's automations by their names, and its `gadfly update` rewrites them to gadfly's wording. So orca-bots starts to manage the bot only once the installed gadfly has let it go. The first `orca-bots gadfly-review setup` or `update` on a machine, while orca-bots has no record of the bot, asks `gadfly bot print sweep` first:

- A gadfly that prints the sweep's steps still has `gadfly bot`. The command refuses, exits `1`, and says to update gadfly first. It writes nothing and asks Orca nothing.
- A gadfly with no `bot` command lets the command go on: it exits `2`, and says `error: unknown command "bot" for "gadfly"`, exactly.
- orca-bots looks for gadfly on `PATH`, then where gadfly's installer puts it, the folder of `GADFLY_INSTALL_DIR` or `~/.local/bin`, then in the prechecks of gadfly's own automations in Orca. A machine where none of them has gadfly goes on only when gadfly's record of the bot is not there either. With the record there, the command refuses, and says to put gadfly on `PATH`: a gadfly 4 off this shell's `PATH` would still rewrite the automations at each daily run.
- Any other answer is one that orca-bots cannot read, and it refuses too. Its `fix:` line says to run `gadfly bot print sweep` by hand to see why: a gadfly that hangs, or fails on its own settings, says what is wrong there.
- A gadfly 4's refusal says what it would do: its `gadfly update` would rewrite the automations back to gadfly's wording.
- Before the takeover, `status` says that another program still writes an automation whose prompt is gadfly's, and promises no rewrite: the update would refuse while gadfly still manages the bot.

`orca-bots update` never starts this on its own: its last step updates only a bot that orca-bots already has a record of. The daily automation and an update in the background leave a bot that gadfly still manages alone.

Then the first setup or update looks for gadfly's record of the bot, `bot.json` in gadfly's state folder. When it is there, orca-bots takes it over once:

- It copies the ids of the two automations and the folders of the tools into its own record, `gadfly-review.json` in orca-bots' state folder.
- It copies each `bot.*` setting that the owner set in gadfly's settings file or in a variable into orca-bots' file under `gadfly-review.`, where orca-bots' file does not set it yet. A flavor's value is not copied: it stays a default, and follows the flavor.
- It leaves gadfly's record and gadfly's settings as they were.
- It copies the settings before it writes its own record, which marks the takeover as done. When `gadfly settings` cannot be read, the command stops with that error and writes no record, and the next `setup` or `update` takes the bot over again.
- A record that cannot be read brings no automation's id, and the automations are found by their names. It still brings the owner's settings, which do not depend on it.

Before the takeover, `status`, `print` and the prechecks read gadfly's record and the owner's settings in gadfly's file as the takeover will, and write nothing: they find the bot by the name that the owner set in gadfly's file, and an automation that the owner renamed by the id in gadfly's record. `orca-bots settings` shows such a value with the source `gadfly file` or `gadfly variable`, until the takeover copies it.

After the takeover, orca-bots finds each automation by its name, or by the recorded id for as long as its prompt is still gadfly's sentence or orca-bots'. `update` rewrites gadfly's prompts and prechecks to orca-bots'. An automation that its owner renamed and gave a prompt of their own is the owner's, and is left alone.

Once orca-bots has its record, it manages the bot. A gadfly that brought `gadfly bot` back, such as one that was put back to an older release, would again rewrite the automations at each `gadfly update`: keep gadfly at a release without it.

## When something is wrong

| What you see | What to do |
|---|---|
| `status` says that Orca has no bot of the name | Make the bot in Orca's app, as `orca-bots gadfly-review print setup` says, or set `gadfly-review.name` to the name that it has. |
| `status` says that a prompt or a precheck differs | `orca-bots gadfly-review update` rewrites it. The daily run does that too. |
| `status` says that a program is no longer where a precheck looks for it | `orca-bots gadfly-review update` records where it is now, or set `gadfly-review.precheckPath`. |
| The sweep's runs are all skipped | Run `orca-bots gadfly-review precheck sweep`: it prints what `gadfly sweep --check` says. |
| `doctor` has a gap on `gadfly-review/gadfly-doctor` | Run `gadfly doctor --for gadfly-review-batch`, and mend what it says. |
| Each run of an automation fails with `unknown command "bot" for "gadfly"` | gadfly was updated to a release without `gadfly bot`, and the automations still hold gadfly's prompts. Run `orca-bots gadfly-review update` right away: it takes the bot over and rewrites them. |
| `setup` or `update` says that gadfly still manages this bot | Update gadfly to a release that hands the bot to orca-bots, and run it again. Until then the bot stays `gadfly bot`'s. |
| A command that says that gadfly's settings cannot be read | Run `gadfly settings`, and mend the setting or the flavor that it names. Until then the bot's commands stop, so that none of them writes the built-in values over the flavor's. |
| A setup that says the project folder holds files | Set `gadfly-review.projectFolder` to another folder, or move the files. |
