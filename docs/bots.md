# Adding a bot

orca-bots is made for many bots. A bot is one package under `internal/bots/` and one line in the registry, `internal/bots/bots.go`. Nothing else changes: the commands, the settings, `orca-bots update`, `orca-bots doctor`, the shell completion, the skills and the plugin read every bot from the registry.

## What the engine does for every bot

`internal/bot` is the engine. For each bot in the registry it gives:

- the commands `orca-bots <id> status`, `setup`, `update`, `print <kind|setup>` and `precheck <kind>`, and `image <file>` for a bot with an image;
- the settings under `<id>.`: `<id>.name`, `<id>.precheckSeconds`, `<id>.precheckPath`, `<id>.statusRuns`, a name and a schedule for each automation, and `<id>.project` and `<id>.projectFolder` for a bot with a project;
- each automation's prompt, the one sentence "Run `<path>/orca-bots <id> print <kind>` and follow what it prints", and its precheck, `<path>/orca-bots <id> precheck <kind> --seconds <N>`, where `N` is the time that Orca gives the precheck;
- finding the bot and its automations in Orca, by name and then by the id on record;
- the state file, `<id>.json` in orca-bots' state folder, with the ids of the automations and the folders of the programs that the prechecks call;
- the step of `orca-bots update` that brings the bot's automations to the new wording;
- Orca's rows of `orca-bots doctor`, and the check that Orca still has every command that the bot's steps call.

## What a bot's package holds

A bot's package is `internal/bots/<name>/`, with a function `Spec() *bot.Spec`. `internal/bots/gadflyreview/` is the example to copy. The spec's fields, which `internal/bot/spec.go` documents one by one:

| Field | What it is | Needed |
|---|---|---|
| `ID` | The bot's command, the group of its settings and the name of its state file. Lower-case letters, digits and dashes. It MUST NOT be the name of a command of orca-bots, which `bot.Commands` lists and `Check` refuses. | yes |
| `Summary`, `Notes` | One line for `orca-bots bots` and the help, and the bot's own lines of its command's help. | `Summary` |
| `Name` | The default name of the bot in Orca. | yes |
| `Project`, `ProjectFolder` | The Orca project that the bot's work nests under, and the folder that `setup` makes it in. Both or neither. | no |
| `Automations` | Each kind of automation: its kind, its default name and schedule, and its steps, the text that `print <kind>` gives. A kind is not `setup` or `bot`. | at least one |
| `Describe`, `SetupSteps` | What the owner gives the bot as its description in Orca, and how to make the bot in Orca's app, which `print setup` gives. | yes |
| `Image`, `ImageName` | The bot's picture, a PNG, and the file name that the texts suggest. Both or neither. | no |
| `Tools` | The programs whose folders the state records, for the prechecks' short `PATH`. | no |
| `Precheck` | Whether a scheduled run of a kind goes ahead. | yes |
| `Words` | More words for the texts, each as `{{name}}`. | no |
| `Defaults` | Settings values below the file's and above the built-in ones, such as a gadfly flavor's. An error stops the bot's commands. | no |
| `Adopts`, `Recorded`, `Adopt` | Taking over what another program set up for the bot, once. `Recorded` reads that program's record, which the commands that only read use until the takeover. | no |
| `StepUses` | The Orca commands and flags that the steps tell the bot to run. | when the steps call Orca |
| `Doctor` | The bot's own rows of `orca-bots doctor`, such as a program that it needs. | no |
| `Guide` | The text of the bot's skill, `orca-bots-<id>.md` in the package, which the package embeds. | yes |

The texts are Markdown files in the package, which it embeds. The engine fills `{{orcaBots}}`, `{{bot}}`, `{{botName}}`, `{{project}}`, `{{describe}}`, `{{image}}`, and `{{<kind>Name}}`, `{{<kind>Schedule}}` and `{{<kind>Check}}` for each kind. A word that is left unfilled is an error that the registry's test finds.

## The steps

1. Make `internal/bots/<name>/` with `Spec()`, its texts, and its tests. A bot calls the programs it needs through `internal/proc`. It MUST NOT import another project's code: the gadfly review bot runs the `gadfly` command.
2. Add `<name>.Spec()` to `All()` in `internal/bots/bots.go`. The order there is the order of the help and of `orca-bots bots`.
3. Write the bot's skill, `internal/bots/<name>/orca-bots-<id>.md`, with the frontmatter that a core skill's guide has: `name`, `summary`, `description`, and `allowed-tools` for the commands that only read. Embed it as `Guide`.
4. Run `python3 scripts/skill_stubs.py --write`. It writes `skills/orca-bots-<id>/SKILL.md`, which the plugin carries, and which `release-please-config.json` picks up with its glob.
5. Add the bot to the table of bots in `README.md`, and its keys to [Install](install.md#settings).
6. Run `mise run check`.

The registry's tests check every bot: that its spec is whole, that its id and keys are its own, that no text is left with a word unfilled, and that its guide names its skill. The engine's tests, in `internal/bot` and in `internal/bots/gadflyreview/engine_test.go`, cover what every bot shares. A new bot's own tests cover its precheck, its defaults, its adoption and its doctor rows, with stand-ins for every program, as `internal/bots/gadflyreview/gadflyreview_test.go` does.
