# The commands

## Overview

This package holds the commands of the `orca-bots` binary, built with cobra: one file for each command or group, the wiring of a command to the process, and the one place that turns an error into an exit status. The reference for what each command does is the guide of the skill `orca-bots-cli`, [skill-guides/orca-bots-cli.md](../../skill-guides/orca-bots-cli.md). A change to a command changes that guide in the same commit.

- [root.go](./root.go): `Execute`, the first command, its three groups, and `Deps`, what the commands read from the process.
- [errors.go](./errors.go): the three kinds of error and their exit statuses.
- [help.go](./help.go): the one shape of every help page.
- [style.go](./style.go): the colors of a line on a terminal, by the line's label.
- [doctor.go](./doctor.go): `orca-bots doctor`.
- [settings.go](./settings.go): `orca-bots settings`, `set` and `unset`.
- [update.go](./update.go): `orca-bots update`, and the look for a release that follows a command.
- [completion.go](./completion.go): `orca-bots completion`, and what a shell is offered at the tab key.
- [bots.go](./bots.go): `orca-bots bots`, and the commands of each bot of the registry.
- [skills.go](./skills.go): `orca-bots skills list` and `get`.

## Interface

- `Execute(deps, args)` runs one command line and returns the exit status. `Process()` gives the `Deps` of the real process: its streams, its environment, its home folder, a real `proc.Runner`, and whether stdout and stderr are terminals. A test gives its own `Deps`. [root.go:Execute] [root.go:Process] [root.go:Deps]
- `version` and `pluginVersion` are set at build time with `-ldflags -X`. A build that sets no version is `dev`, and one that sets no plugin version reads it from the embedded `package.json`. `Deps` can give its own of each. [root.go:version] [root.go:pluginVersion] [root_test.go:TestDepsPreferTheirOwnVersions]
- **The commands.** Under Setup: `doctor`, `settings`, `update` and `completion`. Under Bots: `bots`, and one command for each bot of the registry, by its id, with `status`, `setup`, `update`, `print`, `precheck` and, for a bot with an image, `image`. Under Skills: `skills`. [root.go:newRoot] [bots.go:botCommands] [bots.go:newBot] [root_test.go:TestEachBotOfTheRegistryGetsItsCommandsAndItsSettings]
- **Errors.** `*Error{Kind, Msg, Fix}` is a command's failure: `Refused` exits 1, `Usage` exits 2, and `Fault` exits 3. `report` prints `error: <msg>`, and `fix: <fix>` when there is one, on stderr. An `Error` with no message prints nothing: the command has said what it found. [errors.go:Error] [errors.go:Kind] [errors.go:report] [errors_test.go:TestEachKindGivesItsStatusAndItsLines]

## Invariants

- **Every error has a kind.** `run` wraps each command's function, and an error with no kind is a fault. A usage error of cobra's, such as an unknown flag or a wrong count of arguments, exits 2. [root.go:run] [root_test.go:TestRunGivesEveryErrorAKind] [root_test.go:TestWrongArgumentsExitTwo]
- **A package returns an ordinary error, and the command decides the status.** `botError` makes a `bot.Refusal` and a `bot.DefaultsUnreadable` a refusal, `settingsError` makes a `settings.Refused` a refusal and a `settings.BadUse` a usage error, `updateError` makes an `update.Refusal` a refusal and keeps the status of an `update.Exit`, and anything else is a fault. [bots.go:botError] [settings.go:settingsError] [update.go:updateError]
- **Each bot's commands come from the registry.** No file here names a bot. A bot's id that is the name of a command of orca-bots fails a test. [bots.go:botCommands] [root_test.go:TestNoBotOfTheRegistryTakesTheNameOfACommand]
- **A precheck's exit status is the run's.** `<bot> precheck <kind> --seconds <N>` exits 0 to run and 1 to skip, with `N` Orca's limit, from 1 to 600; with no `--seconds`, the setting counts, and a fault exits 0 after its `error:` line. [bots.go:newPrecheck] [bots_test.go:TestAPrecheckExitsZeroToRunAndOneToSkip] [bots_test.go:TestAPrecheckTakesOrcasLimitFromItsCommandLine] [bots_test.go:TestAPrecheckLooksForItsProgramsInTheRecordedFolders]
- **The last step of an update is the plugin and then each bot that orca-bots set up.** `update --finish`, which the new binary runs, installs the plugin in each harness, then runs the `update` of each bot that has a state file. A bot with none is left alone, so that no update that its owner did not ask for takes it over from another program. [bots_test.go:TestUpdateLeavesABotThatOrcaBotsDidNotSetUp] A harness or a bot that fails does not stop the others. A bot whose defaults cannot be read, a `bot.DefaultsUnreadable`, is a `warning:` line and its `fix:` line: its automations are left as they are, and it is not counted as left behind, as gadfly's own update does. It is recorded as `Unread` in the step, so that a later command's notice names it after an update in the background. [bots_test.go:TestUpdateWarnsAndGoesOnPastDefaultsThatCannotBeRead] The step records what it left behind for an update in the background, and exits 1 when anything was left behind. [update.go:updateFinish] [update_test.go:TestUpdateKeepsTheBinaryWhenTheStepsThatFollowFail] [bots_test.go:TestUpdateEndsWithEachBotsUpdate] [update_test.go:TestFinishRecordsWhatItLeftBehind]
- **`update --check` never holds an update back.** It exits 0 when a release is there to install, 1 when there is nothing to do, and 0 on an error after its `error:` line. [update.go:updateCheck] [update_test.go:TestUpdateCheckSaysWhetherAReleaseIsThereToInstall]
- **What follows a command.** After its own output, a command looks for a newer release and may start an update in the background, through `update.AfterCommand`. A command annotated `noUpdate` does neither: `update`, `skills`, `completion`, `<bot> print` and `<bot> precheck`, because a bot reads `print` at each run and Orca runs `precheck` before each. A command annotated `noNotice` looks and prints nothing. The first command alone, which is `--version` and `--help`, never looks, because an update runs the new binary with `--version`. Nor does a shell's question of what can follow. The notice goes to stderr, and only to a terminal. [update.go:notice] [update.go:noUpdate] [update.go:noNotice] [update_test.go:TestWhichCommandsLookForARelease] [update_test.go:TestACommandStartsTheUpdateAndALaterOneSaysHowItEnded]
- **Every help page has one shape:** a line of usage, the command's lists, and a few notes, no line longer than 118 columns, the value of each flag that takes one, and no hidden flag. [help.go:help] [help_test.go:TestEveryCommandsHelpHasTheOneShape] [help_test.go:TestTheHelpShowsAFlagsValueAndLeavesOutAHiddenFlag]
- **Color changes no byte of the text.** A line is painted by its label, `ok`, `gap`, `error:` and the others, only on a terminal with color, and what a pipe gets is the same text without it. [style.go:painted] [style_test.go:TestPaintedKeepsEveryByteOfTheText] [style_test.go:TestThePaintFunctionsChangeOnlyTheColor]
- **`settings` shows every key, and goes on past a bot whose defaults cannot be read.** It loads the update's table and every bot's, with each bot's defaults under the file. A bot whose defaults cannot be read, a `bot.DefaultsUnreadable`, gets a `warning:` line that names the bot and the fix, and its keys show the file's and the built-in values. [settings.go:table] [settings.go:defaults] [settings_test.go:TestSettingsWarnsWhenABotsDefaultsCannotBeRead]
- **`doctor` prints one line for each check, and a gap's two lines.** The rows are Orca's, then the plugin's, then each bot's. `--for <bot>` keeps Orca's and that bot's. The schema row compares Orca's commands with `orca.Uses` and the `StepUses` of each bot that it checks. [doctor.go:doctorRows] [doctor.go:orcaSchema] [doctor_test.go:TestDoctorForOneBotLeavesOutThePlugin] [doctor_test.go:TestDoctorNamesWhatOrcaAndGadflyLack]
- **`skills` reads the binary alone,** so it works where nothing else does. [skills.go:newSkills] [skills_test.go:TestSkillsReadsTheBinaryAlone]
- **The guides name only commands and flags that exist.** A test reads each command and flag that a guide names in a code span or a fenced line, and checks it against the commands that this package builds. [plugin_test.go:TestThePluginNamesOnlyCommandsAndFlagsThatExist]
- **A shell is offered what can follow:** the commands and flags, the bots' commands and texts, the skills' names after `skills get`, the keys after `settings set`, and for a key its choices, `true` and `false`, folders, or nothing. [completion.go:completes] [completion.go:settingKeys] [completion_test.go:TestAShellIsOfferedWhatCanFollow]

## Side Effects

- The commands' side effects are those of the packages that they call: `update` replaces the binary and changes each harness's plugin, `<bot> setup` and `<bot> update` write to Orca, `settings set` and `unset` write the settings file, and `<bot> image` writes a file. `status`, `print`, `precheck`, `doctor`, `settings` with no command, `bots`, `skills` and `completion` only read. [update.go:newUpdate] [bots.go:newBot] [settings.go:newSettingsSet] [settings.go:newSettingsUnset]
- A command may start `orca-bots update` in the background after its own work, and write `update.json`, `update.lock` and `update.log` in the state folder. [update.go:notice]

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/cli/`.
- The tests run whole command lines through `Execute` with their own `Deps`: a temporary home, stand-ins for `orca`, `gadfly`, `gh` and the harnesses, and a fake runner for a process that would start in the background. No test reaches the real Orca, GitHub or a harness, and none replaces the binary of the person who runs it.
