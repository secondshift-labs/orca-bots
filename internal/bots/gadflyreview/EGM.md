# The gadfly review bot

## Overview

This package is the gadfly review bot: an Orca bot that runs gadfly's review sweep for its owner every hour on working days, and `gadfly update` and `orca-bots update` once a day. It was `gadfly bot`. The review, the sweep, the queue and the flavor stay in gadfly: the bot's steps and prechecks call the `gadfly` command, and this package copies none of gadfly's code. The engine in [../../bot/EGM.md](../../bot/EGM.md) does what every bot shares, and this package gives what is this bot's own.

[gadflyreview.go](./gadflyreview.go) holds the spec and the precheck. [flavor.go](./flavor.go) reads the defaults that a gadfly flavor sets. [adopt.go](./adopt.go) takes over what `gadfly bot` recorded. [doctor.go](./doctor.go) holds the bot's rows of `orca-bots doctor`. The texts are Markdown files that the package embeds: `describe.md`, `steps_setup.md`, `steps_sweep.md` and `steps_daily.md`, the image `avatar.png`, and the guide of the bot's skill, [orca-bots-gadfly-review.md](./orca-bots-gadfly-review.md).

## Interface

- `Spec()` returns the bot's `bot.Spec`. `ID` is `gadfly-review`. `Sweep` and `Daily` are the kinds of its two automations. [gadflyreview.go:Spec] [gadflyreview.go:ID] [gadflyreview.go:Sweep] [gadflyreview.go:Daily] [gadflyreview_test.go:TestTheSpecIsWhole]
- **The defaults.** The bot's name is `Gadfly Reviewer`, its project `code-reviews` in `~/orca/projects`, the sweep `gadfly review sweep` at `0 9-17 * * 1-5`, and the daily automation `gadfly daily update` at `30 8 * * 1-5`. Its `Tools` are `orca`, `gh`, `git`, `loupe` and `gadfly`. [gadflyreview.go:Spec]
- **The texts' own word.** `{{gadfly}}` is the `gadfly` that the texts name: the one on `PATH` by its full path, else the one in the folder that the state records, else the bare name. [gadflyreview.go:gadflyPath]
- **The steps' Orca commands.** `repo list --json`, and `orchestration worker-start` with `--worktree`, `--agent`, `--task-title` and `--spec-file`, which the sweep's steps tell the bot to run. `orca-bots doctor` checks that Orca has them. [gadflyreview.go:Spec]

## Invariants

- **The sweep's precheck is gadfly's.** It runs `gadfly sweep --check`, passes its lines on, and takes its answer: status 0 runs the sweep and 1 skips it. [gadflyreview.go:precheck] [gadflyreview.go:gadflyCheck] [gadflyreview_test.go:TestTheSweepsPrecheckIsGadflysSweepCheck]
- **The daily precheck runs for any of three.** It lets the run go ahead when a newer orca-bots is there to install, when an automation of the bot differs from what this orca-bots writes, or when `gadfly update --check` exits 0. It asks them in that order and stops at the first yes. [gadflyreview.go:precheck] [gadflyreview_test.go:TestTheDailyPrecheckRunsForAReleaseAnAutomationOrGadfly]
- **Any other end of a gadfly check is a fault, and a fault lets the run go ahead.** A status other than 0 or 1, a check that did not answer, and a check that ran out of the precheck's time are errors, which the engine prints and lets the run go ahead on. [gadflyreview.go:gadflyCheck] [gadflyreview_test.go:TestAPrecheckThatRunsOutOfTimeLetsTheRunGoAhead]
- **A flavor's defaults are below orca-bots' file and above the built-in values.** `flavorDefaults` asks `gadfly settings --format json`, and takes each `bot.<name>` of `carried` whose source starts with `flavor `, as `gadfly-review.<name>` with that source. The answer is kept for the length of the process, by the settings file that it was asked for. [flavor.go:flavorDefaults] [flavor.go:askFlavor] [flavor.go:asked] [gadflyreview_test.go:TestAFlavorsDefaultsAreBelowTheFileAndAboveTheBuiltInValues]
- **A machine with no gadfly has the built-in values,** and a gadfly that cannot read its flavor stops the bot's commands. `gadfly settings` has `flavorLimit`, or less where the context that it is given ends sooner, as a precheck's does. A `gadfly settings` that did not answer, ended with a status other than 0, or printed no JSON object is a `bot.DefaultsUnreadable` whose fix is `gadfly flavor check`. With the built-in values in the flavor's place, `update` would write them over the flavor's, as `gadfly bot` also refused to. [flavor.go:readFlavor] [flavor.go:flavorLimit] [gadflyreview_test.go:TestAFlavorThatCannotBeReadStopsTheBotsCommands]
- **No takeover while gadfly still manages the bot.** gadfly 4's `gadfly update` finds the automations by their names and rewrites them. So `adopt`, which runs on the first `setup` or `update` with no state of orca-bots' for the bot, first runs `gadfly bot print sweep`, and refuses unless its output holds `moved to orca-bots`, it exits `2`, or gadfly is not on `PATH`. The refusal says to update gadfly first, and nothing is written. [adopt.go:letGo] [adopt.go:moved] [gadflyreview_test.go:TestTheFirstSetupOrUpdateWaitsUntilGadflyLetsTheBotGo]
- **What `gadfly bot` recorded is taken over once.** On the first `setup` or `update`, with no state of orca-bots' for the bot, `adopt` reads `bot.json` in gadfly's state folder. It copies the ids of the automations and the folders of the tools into the bot's state, and each `bot.*` setting that the owner set in gadfly's file or in a variable into orca-bots' file, where that file does not set it yet. A flavor's value and a built-in value are not copied. gadfly's record and settings are left as they were. A record that cannot be read brings nothing, and a setting that cannot be copied is said and stops nothing. [adopt.go:adopt] [adopt.go:copySettings] [adopt.go:gadflyState] [adopt.go:carried] [gadflyreview_test.go:TestTheFirstUpdateTakesOverWhatGadflyBotRecorded] [gadflyreview_test.go:TestAMachineWithNoGadflyBotTakesOverNothing]
- **gadfly's prompts are the bot's too.** `Adopts` takes a prompt of gadfly's sentence, "Run `<path> bot print <kind>` and follow what it prints.", as the bot's, so that an automation of `gadfly bot` that is found by its recorded id is rewritten to orca-bots' sentence. [gadflyreview.go:Spec]
- **The doctor asks gadfly.** The row `gadfly` passes when `gadfly --version` runs, with the install line of gadfly as its fix. The row `gadfly-doctor` runs `gadfly doctor --for gadfly-review-batch`, with two minutes, and names each `gap` line that it printed. [doctor.go:doctor] [doctor.go:batchSkill] [doctor.go:gadflyInstall] [gadflyreview_test.go:TestDoctorAsksGadflyWhatTheSweepNeeds]

## Side Effects

- Starts `gadfly`: `sweep --check` and `update --check` in the prechecks, `bot print sweep` before the takeover, `settings --format json` for the defaults and the takeover, and `--version` and `doctor --for gadfly-review-batch` in the doctor. Each only reads. [gadflyreview.go:gadflyCheck] [flavor.go:readFlavor] [adopt.go:copySettings] [doctor.go:doctor]
- `adopt` reads gadfly's `bot.json`, and writes the bot's state and orca-bots' settings file. [adopt.go:adopt]
- What the engine does for the bot is the engine's: [../../bot/EGM.md](../../bot/EGM.md).

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/bots/gadflyreview/`.
- The tests use stand-ins for `orca` and `gadfly`, with `standin.Only` where no real program may answer, and a temporary home. `engine_test.go` tests the engine through this bot. No test reaches the real Orca or the real gadfly.
