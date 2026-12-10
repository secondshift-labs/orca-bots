# The skills' guides

## Overview

This package serves each skill's guide from the binary. A skill has one source, its guide. A core skill's guide is `skill-guides/<name>.md` at the repository's root. A bot's guide is `orca-bots-<id>.md` in the bot's own package, which embeds it as `bot.Spec.Guide`, so that a new bot brings its skill with it and changes no file outside its package but the registry. The guide's frontmatter is what a harness reads about the skill, and its body is the skill's text. What a harness loads is `skills/<name>/SKILL.md`, a stub that tells the agent to run `orca-bots skills get <name>` and to follow what that prints. So the guide that an agent follows is the guide of the `orca-bots` that it runs.

[skills.go](./skills.go) holds all of it. The core guides are embedded by `guides.go` at the repository's root, because Go embeds a file only from the folder of a Go file or from below it. `internal/cli/skills.go` is the command. `scripts/skill_stubs.py` writes each stub from its guide and from `skill-stubs/stub.md`, and [scripts/EGM.md](../../scripts/EGM.md) is its contract. The layout is gadfly's.

## Interface

- `Guide{Name, Summary, Body}` is one guide. `Name` is the skill's name, which is the name of the guide's file and of the skill's folder. `Summary` is one line for a list. `Body` is the guide as Markdown, without its frontmatter, and ends with one newline. [skills.go:Guide]
- `All()` returns every guide that the binary carries, in the order of their names: the core skills' and each registered bot's. A bot's guide is named `BotPrefix` and the bot's id, and a bot's guide that takes a core guide's name is an error. [skills.go:All] [skills.go:gather] [skills.go:BotPrefix] [skills_test.go:TestABotsGuideIsReadFromItsSpec]
- `Get(name)` returns one guide. For a name that no guide has, the error is an `*Unknown`, which holds the name and the names that exist. [skills.go:Get] [skills.go:Unknown] [skills_test.go:TestGetReturnsOneGuideAndNamesTheOthersForANameItDoesNotHave]
- `Guide.Print(version)` returns what `orca-bots skills get` writes: the line `<!-- start of the guide <name>, <N> lines -->`, an empty line, the body, an empty line, and the line `<!-- end of the guide <name>, from orca-bots <version> -->`. `<N>` counts every line of the output. [skills.go:Print]
- `StartPrefix` and `EndPrefix` are how those two lines start. Each stub names both. [skills.go:StartPrefix]
- `MaxPrinted` is the most bytes that a printed guide may have: 45,000. [skills.go:MaxPrinted]

## Invariants

- **A guide file has one form.** It starts with a frontmatter, and the guide follows. A file in another form is an error that names the file, and never a guide with a part missing. [skills.go:parse] [skills.go:frontKeys] [skills_test.go:TestAGuideFileThatIsNotWellFormedIsRefused]
  - The file has Unix line ends.
  - The frontmatter's keys are `name`, `summary`, `description`, `argument-hint` and `allowed-tools`, each at most once, and any other is refused. A line under a key starts with a space and goes on with it.
  - `name` and `summary` are one line each. The name is the file's name, in lower-case letters, digits and dashes.
  - `description` is one line, or one of the marks `>-`, `>`, `|` and `|-` with its text on the lines under it.
  - `argument-hint` is one text in double quotes.
  - `allowed-tools` has nothing on its own line, and under it one item to a line, each as `  - <text>`.
  - The guide is not empty, holds a heading of the first level outside a fenced block, and has no line that starts as a printed guide's first or last line does.
- **Each value is in a form that every YAML reader takes one way.** A harness reads the stub's frontmatter as YAML, and the script copies these values into it as they are written. So an `argument-hint` without quotes is refused, and so is an `allowed-tools` item that starts with a character which YAML gives a meaning, that holds a colon before a space or a space before a hash, or that ends with a colon. [skills.go:plain] [skills.go:quoted]
- **This package and the script that writes the stubs MUST accept and refuse the same files.** Both read a guide's frontmatter, and neither uses a YAML library. This package uses the name and the summary. The script copies the rest into the stub. `testdata/guides.json` lists guide files, well formed and not, and a test of each reader reads it, so a rule that one gains and the other lacks fails a test. [skills.go:parse] [skills_test.go:guideCases]
- **A printed guide starts and ends with a line of its own, and no line of a guide starts as either does.** A harness cuts a long output short, and each keeps a different part: Claude Code keeps the start, Pi keeps the end, and Codex keeps both ends. A reader that has met both lines, with no word from the harness that it left part out, has the whole guide. [skills.go:Print] [skills.go:parse] [skills_test.go:TestAPrintedGuideStartsAndEndsWithALineOfItsOwn]
- **No printed guide is larger than `MaxPrinted`.** Pi keeps the last 50 KB of a command's output, and Codex 0.171 delivered an output of exactly that size whole, made of the largest guide's own text, so a guide of that size arrives whole in both. Claude Code keeps an output over about 30 KB in a file and shows its start, and the agent reads the rest from the file. [skills_test.go:TestNoPrintedGuideIsLargerThanWhatEveryHarnessDeliversWhole]
- **Every skill has a guide, and every guide has a skill.** The guides in the binary are the folders under `skills/` that hold a `SKILL.md`, and each bot of the registry that has a guide has its skill. [skills_test.go:TestTheBinaryCarriesAGuideForEverySkill] [skills_test.go:TestEachRegisteredBotHasAGuide]
- **This package reads the binary alone.** It reads no file, no setting and no variable, and starts no program. So a guide can be loaded on a machine where everything else is broken, and from any working folder. [skills.go:load]
- **What ties a stub to its guide.** These are rules about the files under `skills/`. The script writes the stubs to them, and the tests here hold them a second time, from the files alone. [skills_test.go:TestEachStubSendsItsReaderToItsGuideAndBindsWhatTheGuideNames]
  - The stub gives `orca-bots skills get <name>` as a command to run, with its own folder's name, and grants it as the first line of `allowed-tools`, so that a run with no one to approve can load the guide.
  - The stub names `StartPrefix` and `EndPrefix`, and tells the agent to read the rest when either line is missing.
  - Every skill needs the binary, so the stub stops when the command fails. It prints the command that installs `orca-bots` when there is none on `PATH`, and the command's error for any other failure.
  - A copy of the guide in the plugin's folders can be another version than the binary's. No stub names one, and each one tells the agent not to work from one. The file that a harness keeps a long output in is no such copy: it holds what the program printed, and the stub sends the agent to it for the rest of a guide that was cut.
  - A harness fills values into a `SKILL.md` as it loads it, and fills nothing into the output of a program. So each value that a guide names is bound in its stub: the arguments, the root, and the skill's folder. A stub binds no value that its guide does not name. A guide never names the plugin root or the skill's folder as a variable.
  - The stub holds no step of the skill, and is at most 360 words.
- **No command in a guide holds a value that only a harness fills in.** In a guide's prose, `$ARGUMENTS` is a word that the stub binds. In a fenced block it would be a shell variable that no shell has, and the command would run with nothing in its place. A command that needs such a value asks the agent to write it in. [skills_test.go:TestNoCommandInAGuideHoldsAValueThatOnlyAHarnessFillsIn]
- **A skill's name starts with `orca-bots-`.** Pi and Codex keep every skill in one list, so the prefix is what tells orca-bots' skills from another package's. [skills_test.go:TestTheBinaryCarriesAGuideForEverySkill]
- **The summary is a line of a list:** at most 90 characters, with no full stop at the end. [skills_test.go:TestTheBinaryCarriesAGuideForEverySkill]

## Side Effects

None. The package reads what the binary holds, and writes nothing.

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/skills/`.
- The tests read the embedded guides, and the stubs from `skills/` in the repository. No test starts a program.
- `orca-bots skills get <name>` in a real harness is how an agent loads a guide. No test here runs a harness.
