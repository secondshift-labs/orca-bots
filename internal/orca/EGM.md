# Orca wrapper

## Overview

This package holds every call that orca-bots makes to Orca's command-line program. [orca.go](./orca.go) holds the calls that read Orca's state and schema, [call.go](./call.go) the one way to run a command of the table, [bot.go](./bot.go) the calls of the bot engine, and [schema.go](./schema.go) the table of each Orca command and flag that the calls use, with a function that compares a table with Orca's own list. `orca-bots doctor` runs that comparison, so that a person sees a change in Orca before a command meets it.

## Interface

- `Client{Run}` makes the calls through a `proc.Runner`. [orca.go:Client]
- `Status(ctx)` runs `orca status --json` and returns whether the application runs, whether the runtime is reachable, and the runtime's state. [orca.go:Status]
- `AgentContext(ctx)` runs `orca agent-context --json` and returns the schema: each command's full name and its flags. Orca answers it without a running application. [orca.go:AgentContext] [orca.go:Schema]
- `Call(ctx, limit, command, flags...)` runs any command of `Uses`, by its name there, such as `automations list`, with `--json` and a time limit. It returns an `Answer{Result, Error, Code, TimedOut}`: the `result` of Orca's answer, or the reason that there is none. `With(name, value)` is a flag that takes a value, and `On(name)` is one that takes none. `Args(command, flags...)` is the call's argument list without `--json`, for a caller's message. [call.go:Call] [call.go:Answer] [call.go:With] [call.go:On] [call.go:Args]
- `Uses` lists each Orca command that this package calls and the flags that it passes: `repo list`, `bot list`, `repo add`, `automations list`, `automations create`, `automations edit` and `automations runs`. The commands that a bot's steps tell the bot to run are not in it: each bot lists its own as `bot.Spec.StepUses`. [schema.go:Uses] [schema.go:Use] [../bot/spec.go:StepUses]
- **The bot engine's calls.** `Bots`, `Repos` and `Automations` list what Orca has, `Runs` lists the last runs of one automation, `AddRepo` adds a folder as a project, `CreateAutomation` creates an automation for a bot, turned off, and `EditAutomation` replaces an automation's prompt and precheck with the precheck's time limit, and passes nothing else. Each goes through `Call`. A call that gave no result is a `*CallError` with Orca's reason. `IsMissing` tells an Orca that is not there to ask from one that refused: the program is not on `PATH`, or Orca's code is `runtime_unavailable`. `IsUnknown` tells an Orca that does not have the command: Orca answers it with the code `invalid_argument` and a message that starts with `Unknown command`. `SkippedPrecheck` is the status of a run that the precheck stopped. [bot.go:Bots] [bot.go:Repos] [bot.go:Automations] [bot.go:Runs] [bot.go:AddRepo] [bot.go:CreateAutomation] [bot.go:EditAutomation] [bot.go:CallError] [bot.go:IsMissing] [bot.go:IsUnknown] [bot.go:SkippedPrecheck] [bot_test.go:TestACallThatGaveNoResultSaysWhy]
- `Compare(schema, uses)` returns each entry of `uses` that the schema does not have: a command as `orca <command>`, and a flag as `orca <command> --<flag>`. `orca-bots doctor` gives it `Uses` and the `StepUses` of each bot that it checks. [schema.go:Compare] [schema_test.go:TestCompareNamesACommandAndAFlagThatWentAway] [../cli/doctor.go:newDoctor]

## Invariants

- A function that calls a new Orca command or passes a new flag MUST add it to `Uses`. `Call` holds its callers to that: it refuses a command or a flag that the table does not hold, before Orca is asked. So the table that `orca-bots doctor` compares with Orca's schema cannot fall behind the code. [schema.go:Uses] [call.go:Call] [call_test.go:TestCallRefusesACommandOrAFlagThatTheTableDoesNotHold] [schema_test.go:TestEveryCallOfThePackageIsInTheTable]
- **How `Call` reads an answer.** A call that runs past its limit sets `TimedOut`, and the caller words the message, because it names the limit. A status other than 0 with nothing on stdout is an error with what Orca printed on stderr. Output that is not JSON is an error that says so. An answer with `ok` false is an error with Orca's message and its code, or with the whole answer when it has no message. Any other answer is a result. [call.go:Call] [call_test.go:TestCallReadsEachWayThatACallHasNoResult]
- Every call passes `--json`, and the output is decoded whatever the exit status was, because Orca prints JSON for a refusal too. A call that prints no JSON is an error that names the call, the status and the first line of stderr. [orca.go:call] [orca_test.go:TestACallThatPrintsNoJSONFails]
- Orca's schema lists no output fields. A field that is missing from an answer is found when the answer is parsed, as an error that names the field. [orca.go:missing] [orca_test.go:TestAMissingFieldIsNamed] [bot_test.go:TestAnAnswerOfTheBotsCallsThatLacksItsFieldNamesTheField]
- A runtime that is not reachable is an answer of `Status`, and not an error. [orca.go:Status] [orca_test.go:TestStatusOfAStoppedRuntimeIsAnAnswer]
- Orca's own refusal, an answer with `ok` false, is returned as a `*Refusal` with Orca's command, code and message. It is never read as an answer that lacks a field. A runtime that is not ready refuses `orca status` this way. [orca.go:Refusal] [orca.go:call] [orca_test.go:TestARefusalIsOrcasOwnAnswerAndNotAMissingField]
- The calls that change Orca pass what they are given and nothing else: no schedule on an edit, and no flag that turns an automation on. [bot.go:EditAutomation] [bot_test.go:TestTheCallsThatChangeOrcaPassWhatTheyAreGivenAndNothingElse]

## Side Effects

- Starts `orca`. `Status`, `AgentContext`, `Bots`, `Repos`, `Automations` and `Runs` only read. `AddRepo`, `CreateAutomation` and `EditAutomation` change Orca's state, and only the bot engine's `setup` and `update` call them. [orca.go:call] [call.go:Call] [bot.go:AddRepo] [bot.go:CreateAutomation] [bot.go:EditAutomation]

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/orca/`.
- The tests use a stand-in `orca`. No test reaches the real one. `orca-bots doctor` runs `Status` and `AgentContext` against the real one.
