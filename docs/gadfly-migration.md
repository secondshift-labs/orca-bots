# Moving from `gadfly bot`

The Orca bot that runs gadfly's review sweep moves out of gadfly in two phases.

- **Phase 1**, this repository: orca-bots does everything that `gadfly bot` did, as `orca-bots gadfly-review`. gadfly is not changed. While the installed gadfly still has `gadfly bot`, `orca-bots gadfly-review setup` and `update` refuse, and say to update gadfly first. Once it has not, on a machine that set the bot up with `gadfly bot`, the first `orca-bots gadfly-review setup` or `update` takes it over.
- **Phase 2**, in gadfly: gadfly drops the bot. This document says what phase 2 removes or changes, and what gadfly has to keep, because orca-bots calls it.

The paths and line numbers below are gadfly's at release 4.0.3, commit `50bae9e`. They move as gadfly changes, so phase 2 starts from a search for the words that each line names.

## What moved where

| `gadfly bot` | orca-bots |
|---|---|
| `gadfly bot status` | `orca-bots gadfly-review status` |
| `gadfly bot setup` | `orca-bots gadfly-review setup` |
| `gadfly bot update` | `orca-bots gadfly-review update` |
| `gadfly bot print <sweep\|daily\|setup>` | `orca-bots gadfly-review print <sweep\|daily\|setup>` |
| `gadfly bot image <file>` | `orca-bots gadfly-review image <file>` |
| none: the sweep's precheck was `gadfly sweep --check`, and the daily one `gadfly update --check` | `orca-bots gadfly-review precheck <sweep\|daily>`, which calls `gadfly sweep --check` or `gadfly update --check` |
| the bot's step at the end of `gadfly update` | the bot's step at the end of `orca-bots update`, for each bot |
| the bot's staleness in `gadfly update --check` | the daily precheck, which also lets the run go ahead for a newer orca-bots |
| `gadfly doctor --for bot` | `orca-bots doctor --for gadfly-review`, which runs `gadfly doctor --for gadfly-review-batch` for the sweep's own needs |
| the settings `bot.name`, `bot.project`, `bot.projectFolder`, `bot.sweepName`, `bot.dailyName`, `bot.sweepSchedule`, `bot.dailySchedule`, `bot.precheckSeconds`, `bot.precheckPath`, `bot.statusRuns` | the same names under `gadfly-review.` in orca-bots' settings file. The first setup or update copies each one that the owner set in gadfly's file or a variable. |
| a flavor's defaults for `bot.*` | still read, through `gadfly settings --format json`, below orca-bots' file and above the built-in values |
| `bot.json` in gadfly's state folder | `gadfly-review.json` in orca-bots' state folder. The first setup or update copies it, and leaves gadfly's as it was. |
| the prompt "Run `<path>/gadfly bot print <kind>` and follow what it prints." | "Run `<path>/orca-bots gadfly-review print <kind>` and follow what it prints." `orca-bots gadfly-review update` rewrites the one into the other. |
| the daily steps: `gadfly update` | the daily steps: `gadfly update`, then `orca-bots update` |
| the section `gadfly bot` of the skill `gadfly-cli`, and `docs/bot.md` | the skill `orca-bots-gadfly-review`, and the bot's commands in the skill `orca-bots-cli` |

## Why orca-bots calls gadfly and copies none of it

The bot's work is gadfly's: the review sweep, the queue, the flavor, `gadfly update`. Its steps already ran the `gadfly` command, and its prechecks already were `gadfly sweep --check` and `gadfly update --check`. orca-bots keeps that line. It runs `gadfly` as a program, with its arguments, and reads its exit status and its JSON.

- **One owner for each rule.** The flavor's chain, its overrides, the checks of its `defaults.json`, the sweep's queue and the update's checks stay in gadfly. A copy would drift from gadfly the first time either changed, and a flavor that gadfly reads one way would give orca-bots other values.
- **No Go import across repositories.** gadfly's packages are `internal/`, so Go refuses the import anyway. Making them public would freeze gadfly's internals as an API for one consumer.
- **The contract is small and already public.** It is the commands below, with their exit statuses and their JSON, which gadfly's command reference documents and which gadfly's users call already.
- **Each release stands alone.** orca-bots and gadfly update on their own schedules. A command line with documented statuses holds across versions in a way that shared code built at two different times does not.

## What gadfly has to keep

orca-bots calls these. Phase 2 MUST keep each one, with the same arguments, output and exit statuses, or change orca-bots in the same release.

| What | Who calls it | What it relies on |
|---|---|---|
| `gadfly sweep --check` | the sweep's precheck | exit `0` when the sweep has work, `1` when it has none. Any other status is a fault, and the run goes ahead. Its lines are passed on. |
| `gadfly update --check` | the daily precheck | the same statuses. Phase 2 drops the bot's staleness from it: orca-bots' precheck asks that question itself. |
| `gadfly update` | the daily steps | it runs from an agent's shell, and its last line and its `error:` and `fix:` lines are what the bot reports. |
| `gadfly --version` | `orca-bots doctor`, row `gadfly-review/gadfly` | it exits `0`. |
| `gadfly doctor --for gadfly-review-batch` | `orca-bots doctor`, row `gadfly-review/gadfly-doctor` | exit `0` with no gap, `1` with a gap, and its `error:` lines. |
| `gadfly bot print sweep` | the first `orca-bots gadfly-review setup` or `update`, which asks it whether gadfly still manages the bot | a gadfly that has handed the bot over answers with words that hold `moved to orca-bots`, on stdout or stderr, with any status, or exits `2` because it has no `bot` command. Any other answer refuses the first setup or update. It reads and writes nothing else, and starts no update in the background. |
| `gadfly settings --format json` | the flavor's defaults, and the first takeover | one JSON object that maps each `bot.<name>` to its `value` and its `source`: `built-in`, `flavor <name>`, or the file or a variable. A status other than `0`, or no JSON, stops the bot's commands. gadfly 4 prints nothing when any one of its keys is invalid, the bot's or another, so an invalid `batch.*` value stops them too; `gadfly bot` read the `bot.*` keys alone. |
| `gadfly settings` | the `fix:` line when `gadfly settings --format json` fails | it says which setting or flavor is wrong. |
| the skill `gadfly-review-batch`, with `sweep --quiet-repeats` | the sweep's steps | the worker that the sweep starts runs that skill's sweep, with those arguments. |
| `bot.json` in gadfly's state folder | the first takeover, which only reads it | its fields `bot`, `automations` and `tools`. A phase-2 gadfly MUST NOT delete it on its own: a machine that has not run orca-bots yet still needs it. |

## What phase 2 removes or changes in gadfly

### Code

Remove:

- `internal/bot/` whole: `bot.go`, `bot_test.go`, `state.go`, `describe.md`, `steps_setup.md`, `steps_sweep.md`, `steps_daily.md`, `avatar.png` and `EGM.md`.
- `internal/cli/bot.go` and `internal/cli/bot_test.go`: the command `gadfly bot`, `Deps.botEnv`, `botError`, `Deps.precheckPath()` and `Deps.botUpdate()`.
- `internal/orca/bot.go` and `internal/orca/bot_test.go`: `Bots`, `Repos`, `AddRepo`, `Automations`, `CreateAutomation`, `EditAutomation`, `Runs`, `IsMissing` and `IsUnknown`, which only `internal/bot` calls. Check with a search before removing each: a batch command that uses one keeps it.

Change:

- `internal/orca/schema.go`: remove the uses flagged `Bot: true` (`bot list`, `repo add`, `automations list`, `automations create`, `automations edit`, `automations runs`, and the bot's `orchestration worker-start`), the field `Bot bool`, and the parameter `bot` of `Compare`. A use that a batch command also makes stays, without the flag.
- `internal/cli/update.go`:
  - around line 123, the call of `deps.precheckPath()` before `--check`;
  - around line 144, `bot.Stale` in `--check`: `gadfly update --check` answers for gadfly alone;
  - lines 158 to 184, `updateFinish`: drop `botUpdate`, so the step after a new binary is the plugin in each harness and the extensions. The status is the harnesses' alone.
- `internal/cli/batch.go:148`: the call of `deps.precheckPath()` before `sweep --check`. orca-bots' precheck puts the recorded folders on `PATH` before it starts gadfly, so gadfly inherits them. An automation that orca-bots has not taken over yet runs `gadfly sweep --check` as its own precheck, with Orca's short `PATH`; see [The order of the two releases](#the-order-of-the-two-releases).
- `internal/cli/root.go`: the group `orcaBot = "bot"` at line 170, and its heading at line 202.
- `internal/cli/doctor.go:65`: the help of `--for`, which says "or bot".

### Settings

- `internal/settings/keys.go` lines 149 to 159: the 10 `bot.*` keys, their help at lines 204 to 213, and the two pairs of `below` at lines 241 and 242, which hold `sweep.checkSeconds` and `update.checkSeconds` below `bot.precheckSeconds`.

  These keys are also the contract of `gadfly settings --format json` above. Phase 2 MUST choose one of these, and the recommendation is the first:

  1. **Keep the 10 keys in the table, and stop reading them.** No gadfly command reads them. `gadfly settings --format json` still reports each with its source, so a flavor's defaults keep reaching orca-bots, and the takeover keeps copying the owner's values. `gadfly settings set bot.<name>` refuses, with the fix `orca-bots settings set gadfly-review.<name>`, so that a new value goes where it takes effect. The help of each key says that orca-bots' gadfly review bot reads it from a flavor. The two `below` pairs go: gadfly no longer sees the limit that orca-bots gives a precheck.
  2. **Remove the keys, and give a flavor's raw defaults another command,** such as `gadfly flavor defaults --format json`. orca-bots then changes in the same release to ask that command. This is cleaner, and needs both programs to ship together.

  With neither, orca-bots gets no flavor's defaults: `gadfly settings --format json` no longer names `bot.*`, and the bot falls back to its built-in values. A bot whose name, project or precheck time comes from a flavor would then be looked for under the built-in name.
- `internal/settings/keys_test.go`: the count of 47 keys at line 38, the `bot.projectFolder` case at line 32, and the `bot.precheckSeconds` cases at lines 57 and 206 to 208, as the choice above decides.
- `internal/settings/file_test.go` lines 105 and 106, and `internal/settings/resolve_test.go`: their `bot.*` cases, as the choice decides.
- `internal/flavor/flavor_test.go` lines 381 and 520 to 526: the checks of `bot.*` values in a flavor's `defaults.json`. Under choice 1 they stay. Under choice 2 they move with the defaults.
- `internal/settingsui/` and `internal/settingsui/settingsui_test.go`: the bot's group in the editor, which goes under either choice.

### Doctor

- `internal/doctor/checks.go`: the target `Bot = "bot"` at line 40, the bot's branches of the `orca-schema` row at lines 274 to 286, the settings group `bot` at line 538, and the comments at lines 91, 330, 456, 494 and 532.
- `internal/doctor/doctor.go` line 34: a check for the bot target also runs each check that `gadfly-review-batch` needs.
- `internal/doctor/doctor_test.go` lines 178 and 220 to 221, and the comment at line 326.

`gadfly doctor --for bot` then becomes a usage error. Under the stub below it MAY say `orca-bots doctor --for gadfly-review` in its `fix:` line.

### Tests

Beyond the ones named above, the tests that name the bot:

- `internal/cli/help_test.go` lines 52 to 56 and 199: the heading of the bot's group and its commands.
- `internal/cli/completion_test.go` line 110: `bot` among the completions.
- `internal/cli/plugin_test.go` lines 148, 167 and 182: the bot's step after the plugin.
- `internal/cli/update_test.go` line 370: the bot's step of `update`.
- `internal/cli/settings_test.go`, `internal/cli/style_test.go` line 131 and `internal/cli/flavor_test.go` lines 530 to 535: the `bot.*` rows of the listing, and the warning that the bot's step was skipped for a flavor that cannot be read.
- `internal/orca/orca_test.go` and `internal/orca/schema_test.go`: the bot's uses.

`internal/batch/overlap_test.go` and `internal/queue/classify_test.go` say "bot" about GitHub's bot accounts, and stay.

### Commands

- `gadfly bot` and its five commands go, or become the stub below.
- `gadfly update` no longer touches Orca. `gadfly update --check` answers for gadfly alone.
- `gadfly doctor --for bot` goes.

### Skills

The skill `gadfly-cli`, whose guide is `skill-guides/gadfly-cli.md`:

- its `description` names `gadfly bot` among the commands: take it out, and add "for the Orca bot that runs the sweep, use orca-bots-gadfly-review";
- line 28: drop `gadfly bot setup` and `gadfly bot update` from the commands not to run unasked;
- line 94: drop "or `bot`" from `--for`;
- line 147: the example of a group that `unset` refuses is `bot`; take another group;
- lines 238, 248, 259: the steps of `update`, the bot's step after the plugin, and the bot's staleness in `--check`;
- line 274: drop `bot print` from the commands that no look follows;
- line 430: the sweep check's `PATH` comes from the folders that `bot setup` recorded and from `bot.precheckPath`; say instead that orca-bots' precheck gives it that `PATH`;
- lines 451 to 481: replace the section `## gadfly bot` with three lines that say the bot moved to orca-bots, name `orca-bots gadfly-review` and the skill `orca-bots-gadfly-review`, and give the install line `curl -fsSL https://secondshift-labs.github.io/orca-bots/install.sh | sh`.

Then run `python3 scripts/skill_stubs.py --write`, which rewrites `skills/gadfly-cli/SKILL.md` from the new description.

No other skill, agent, harness or slot of gadfly names `gadfly bot`. The skill `gadfly-review-batch` keeps its sweep, which the bot's worker runs. The words "bot" in `gadfly-pr-feedback`, `gadfly-review-pr` and `core/recon/review-issue-comments.md` are about GitHub's bot accounts, and stay.

### Docs

- `docs/bot.md`: replace with a short page that says the bot moved, links to orca-bots, and gives the commands' table from [What moved where](#what-moved-where). Keep the file, so that the links to it from other places and from old releases land somewhere.
- `README.md` lines 33 and 37: drop `gadfly bot setup` from what the binary does, and the link to `docs/bot.md`; add one line that orca-bots runs the sweep on a schedule.
- `docs/install.md` lines 19 to 30: the rows that say "and the Orca bot", and the notes on `--for bot` and the `orca-schema` row. Lines 188 to 208: the `bot.*` keys, and the order of `sweep.checkSeconds` below `bot.precheckSeconds`, as the choice above decides.
- `docs/extensions.md` lines 49, 137, 141 and 145: the daily precheck's `PATH` and `bot.precheckPath`, and the time limit below `bot.precheckSeconds` with `gadfly bot update`. Name `gadfly-review.precheckPath`, `gadfly-review.precheckSeconds` and `orca-bots gadfly-review update` instead.
- `docs/flavors.md` line 110: "such as the bot's" names the bot's commands as readers of a setting.
- The `EGM.md` contract files that name the bot: the root's, `internal/EGM.md`, and those of `internal/cli`, `internal/doctor`, `internal/orca` and `internal/settings`. `internal/bot/EGM.md` goes with its folder.
- `docs/designs/gadfly-cli-and-flavors.md` is a record of a past design, and stays as it is. So does `CHANGELOG.md`.

### Release config

Nothing. `.goreleaser.yaml`, `release-please-config.json`, `package.json`, both plugin manifests, the release workflow and `scripts/release_gate.py` name nothing of the bot. The bot's files are not part of the method, so the release gate is not touched. A phase-2 release that removes a command is a breaking change for anyone who calls `gadfly bot`: its subject is `feat!:` or carries a `BREAKING CHANGE:` footer, which makes it gadfly 5.0.0.

## Does `gadfly bot` keep a stub?

orca-bots asks `gadfly bot print sweep` before its first setup or update on a machine, and goes on only when the answer holds the words `moved to orca-bots`, or when gadfly exits `2` for a command that it does not know. So the stub's text and its error MUST hold those words. Without a stub, `gadfly bot` is unknown, which lets orca-bots go on as well.

This is for the owner to decide. The recommendation is a stub for one major release, hidden from the help:

- `gadfly bot print <sweep|daily>` prints a short text for the bot to follow: report one line that the bot moved to orca-bots, with the command `orca-bots gadfly-review update`, and do nothing else. An automation that orca-bots has not taken over yet then tells its owner at its next run, where the owner reads it, and starts no sweep.
- Each other `gadfly bot` command, and `gadfly doctor --for bot`, prints `error: gadfly bot moved to orca-bots` and a `fix:` line with the same command under `orca-bots gadfly-review`, with the install line when `orca-bots` is not on `PATH`, and exits `1`.
- The release after it removes the stub.

Without a stub, `gadfly bot print sweep` is an unknown command, and an automation that still has gadfly's prompt reports a usage error at each run, which says nothing of where the bot went. A stub costs one small file and one test, and the prompts that Orca holds are the reason for it: they name `gadfly bot print` until something rewrites them.

## The order of the two releases

While gadfly still has `gadfly bot`, `gadfly update` brings the automations to gadfly's wording, and `orca-bots update` brings them to orca-bots'. On a machine with both, they rewrite each other's prompts every day. So:

1. Release orca-bots. Its first `gadfly-review setup` or `update` on a machine refuses while the installed gadfly still has `gadfly bot`, and `orca-bots update` updates only a bot that orca-bots already has a record of, so nothing takes the bot over before step 3.
2. Release gadfly's phase 2. From then on `gadfly update` leaves the automations alone.
3. On each machine, install orca-bots and run `orca-bots gadfly-review update` once. It takes over gadfly's record and settings, and rewrites each prompt and precheck to orca-bots'. The daily automation then runs `orca-bots update` too, so the machine keeps itself current from then on.

Between steps 2 and 3, a machine's automations still hold gadfly's prompts. Their prechecks, `gadfly sweep --check` and `gadfly update --check`, still work, but they lose the folders that `gadfly bot setup` put on their `PATH` once phase 2 removes `precheckPath()`, so a check that needs `orca` or `loupe` off Orca's short `PATH` fails, and a fault lets the run go ahead. The run then meets the stub, which says what to do. The window is as long as an owner waits for step 3.

## Open items for phase 2

- **The flavor's contract**: keep the `bot.*` keys, or give a flavor's defaults a command of their own. See [Settings](#settings).
- **A setting that is not the bot's.** `gadfly settings --format json` stops at the first key that it cannot resolve, and prints nothing, so an invalid `batch.*` value stops every `orca-bots gadfly-review` command and makes each precheck a fault, which lets every sweep run. `gadfly bot` resolved the `bot.*` keys alone. orca-bots names gadfly's own line and the fix `gadfly settings`, and can do no more without reading gadfly's settings itself. Phase 2 restores the old reach if `--format json` prints every key that it can resolve, with a status other than `0` and an `error:` line for the rest, so that orca-bots can read the `bot.*` rows; or with choice 2 of [Settings](#settings), a command for the bot's defaults alone.
- **The stub**: see above.
- **The order across programs.** gadfly held `sweep.checkSeconds` and `update.checkSeconds` below `bot.precheckSeconds`. After phase 2 nothing holds them below `gadfly-review.precheckSeconds`, which is orca-bots'. orca-bots' precheck gives gadfly's check its own time limit and stops it there, which ends as a fault that lets the run go ahead, so a check that is too slow costs a run and never skips one. `orca-bots doctor` can compare the two, through `gadfly settings --format json`, in a later release of orca-bots.
- **gadfly's record.** `bot.json` stays in gadfly's state folder after the takeover, and nothing deletes it. A later gadfly MAY delete it once orca-bots' record of the bot exists, or leave it.
