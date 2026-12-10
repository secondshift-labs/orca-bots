# The registry of bots

## Overview

This package is the registry: the one place that lists the bots of orca-bots. A bot is a package of its own under this folder that returns a `bot.Spec`, and one line in `All`. Nothing else changes for a new bot: the commands, the settings, the update, the doctor, the completion and the skills read every bot from here. The code is in [bots.go](./bots.go). [Adding a bot](../../docs/bots.md) says what a bot's package holds.

## Interface

- `All()` lists every bot, in the order that the help and `orca-bots bots` show them. [bots.go:All]
- `Find(id)` returns the bot with an id, and whether there is one. [bots.go:Find] [bots_test.go:TestFindGivesTheBotOfAnID]
- The bots:
  - gadflyreview: [gadflyreview/EGM.md](./gadflyreview/EGM.md) - The gadfly review bot, `gadfly-review`: gadfly's review sweep every hour, and `gadfly update` and `orca-bots update` once a day. It was `gadfly bot`.

## Invariants

- **Every bot's spec is whole.** Its `Check` passes, and its guide names its skill, `orca-bots-<id>`. [bots_test.go:TestEachBotsSpecIsWhole]
- **Every bot has an id of its own,** and every key of its settings is under that id, so that no two bots share a command, a group of settings or a state file. [bots_test.go:TestEachBotHasAnIdOfItsOwn]
- **No text of any bot leaves a word unfilled.** Each of a bot's texts, filled by the engine and by the bot's `Words`, holds no `{{word}}`. [bots_test.go:TestEveryTextOfEveryBotIsFilled] [../bot/spec.go:Unfilled]
- **No bot takes the name of a command.** A bot's id is a command of `orca-bots`, beside `doctor`, `settings`, `update` and the others. [../cli/root_test.go:TestNoBotOfTheRegistryTakesTheNameOfACommand]
- This package imports the engine and the bots, and nothing imports it but `cli` and `skills`. [../skills/skills.go:All]

## Side Effects

- None. `All` builds each spec, and a spec starts nothing until a command runs it.

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/bots/...`.
