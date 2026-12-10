# Settings

## Overview

This package holds orca-bots' settings: the table of keys, the file that stores them, and the order in which a value is taken. [keys.go](./keys.go) holds the `Key` row, the update's table and the checks that a key can carry. [file.go](./file.go) reads and writes the file and resolves a value. [paths.go](./paths.go) names the folders. It imports nothing of orca-bots.

Each bot's keys are not here: the bot engine makes a bot's table from its spec, under the bot's id. A command loads the settings with the table that it needs, and `orca-bots settings` with the update's table and every bot's. [../bot/spec.go:Keys] [../cli/settings.go:newSettings]

## Interface

- `Env{Home, Lookup}` is what the settings read from the process: the home folder and the variables. A test supplies its own. [paths.go:Env]
- **Folders.** `FilePath(env)` is `settings.json` in `ConfigDir(env)`, which is `orca-bots` under `XDG_CONFIG_HOME` or `~/.config`. `StateDir(env)` is `orca-bots` under `XDG_STATE_HOME` or `~/.local/state`, and `StateHome(env)` is the folder above it, where gadfly keeps its own state folder too. `ExpandHome(path, home)` turns a leading `~` into the home folder. [paths.go:FilePath] [paths.go:ConfigDir] [paths.go:StateDir] [paths.go:StateHome] [paths.go:ExpandHome] [settings_test.go:TestTheFoldersFollowXDG]
- **The table.** `Key{Path, Kind, Help, Choices, Default, Folder, Check}` is one row, and `Table` a list of rows with `Find(path)`. `Kind` is `Text`, `List`, `Whole` or `Bool`. `Update` is the table of the update's keys, `Attestations` and `Harnesses` the values that two of them take. [keys.go:Key] [keys.go:Table] [keys.go:Kind] [keys.go:Update] [keys.go:Attestations] [keys.go:Harnesses]
- **The checks.** `AtLeast(n)`, `Between(lo, hi)`, `NotEmpty`, `OneOf(values...)`, `Matches(re, form)`, `Each(check)`, `Folder` and `Cron`. Each returns what is wrong with a value, or nil. [keys.go:AtLeast] [keys.go:Between] [keys.go:NotEmpty] [keys.go:OneOf] [keys.go:Matches] [keys.go:Each] [keys.go:Folder] [keys.go:Cron] [settings_test.go:TestTheChecks]
- `Load(env, table)` reads the file into a `*Settings`. `Under(defaults)` puts a `Defaults` function below the file: a value with its source, such as a gadfly flavor's, for a key that the file does not set. [file.go:Load] [file.go:Under] [file.go:Defaults]
- `Resolve(path)` returns a `Value{Path, V, Source}`: the file's value with the source `file`, a default's with its own source, or the built-in one with `built-in`. `Text`, `Int`, `Bool` and `List` return a key's value as its Go type. [file.go:Resolve] [file.go:Value] [file.go:Text] [file.go:Int] [file.go:Bool] [file.go:List] [settings_test.go:TestAValueComesFromTheFileThenTheDefaultsThenTheBuiltInValue]
- `Unknown()` lists the keys of the file that the table does not hold. [file.go:Unknown] [settings_test.go:TestUnknownNamesTheKeysThatTheTableLacks]
- `Set(env, table, path, words)` writes one key after its check. `Unset(env, table, path)` removes one key and reports whether it was there. `SetRaw(env, table, values)` writes keys as they are, with no check, and only those that the file does not hold yet, for a copy of values that another program already checked. [file.go:Set] [file.go:Unset] [file.go:SetRaw] [settings_test.go:TestSetChecksTheValueAndKeepsTheRestOfTheFile] [settings_test.go:TestUnsetRemovesOneKey] [settings_test.go:TestSetRawWritesOnlyTheKeysThatTheFileLacks]
- `Format(v)` writes a value as the commands print it: a text as it is, a list as JSON, and none as `none`. [file.go:Format] [settings_test.go:TestFormat]
- **Errors.** `*Invalid` is a value, in the file or from a default, that its key does not take, and names the key and where the value came from. `*Refused` is a change that the settings will not make, with a `Fix` when one command mends it. `*BadUse` is a command whose words do not fit the key, such as two values for a key that takes one. [file.go:Invalid] [file.go:Refused] [file.go:BadUse]

## Invariants

- **A value comes from the file, then from the defaults, then from the built-in value.** No environment variable sets a key. [file.go:Resolve] [settings_test.go:TestAValueComesFromTheFileThenTheDefaultsThenTheBuiltInValue]
- **A value is checked where it is read.** A value of the file or of a default that fails its key's kind or check is an `*Invalid`, never a value that is used, and never the built-in value in its place. [file.go:Resolve] [file.go:fromJSON] [settings_test.go:TestAValueThatFailsItsCheckNamesWhereItCameFrom]
- **A key with a dot is a nested object.** `gadfly-review.name` is the member `name` of the member `gadfly-review`. [file.go:get] [file.go:put]
- **A file that is not there is no setting at all.** A file that is not one JSON object is an error that names the file. [file.go:Load] [file.go:readRaw] [settings_test.go:TestAFileThatIsNotThereIsNoSettingAndOneThatIsNotAnObjectIsAnError]
- **A key that this orca-bots does not know is kept.** `Unknown` names it, `Set` leaves it in the file, and `Unset` removes it when asked, so that an older orca-bots can read and change a file that a newer one wrote. [file.go:Unknown] [file.go:Unset]
- **`Unset` removes one key.** It refuses the name of a group of the table's keys, such as `update`. A group that only a newer orca-bots knows can be removed whole. Removing a group's last key removes the group. [file.go:Unset] [file.go:remove]
- **`Set` refuses what does not fit.** A path that is not a key is a `*Refused` whose fix lists the keys. A value that fails its kind or its check is a `*Refused` that starts with "the value for <key> is not valid". A wrong count of words is a `*BadUse`. [file.go:Set] [file.go:fromWords] [file.go:listKeys]
- **A folder is written as a full path.** A folder key's value that is given from the working folder is turned into its full path, because the file is read from every folder. A value that starts with `~` stays as it is, and `~` is expanded where the value is used. [file.go:absolute] [paths.go:ExpandHome]
- **The file is written whole.** The new text goes to a temporary file in the same folder, which is then renamed onto the file. A file that is a link is written where the link points. [file.go:write]

## Side Effects

- `Load` and `Resolve` read the settings file. `Set`, `Unset` and `SetRaw` write it, and create its folder when it is missing. [file.go:write]
- `Folder` reads the file system, to find whether a folder is there. [keys.go:Folder]
- Starts no process.

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/settings/`.
- Each test reads and writes a settings file under its own temporary home. No test touches the settings of the person who runs it.
