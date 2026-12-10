# Contributing to orca-bots

This guide is for anyone who changes orca-bots: a fix, a new bot, a new check, or a docs change. [README.md](README.md) is for people who install and use orca-bots.

## Setup

Run these once per clone:

```sh
mise trust && mise install
mise exec -- lefthook install
```

[mise](https://mise.jdx.dev) installs the pinned tools. The lefthook hooks run `mise run check` before each commit and check each commit subject.

## Layout

- `cmd/orca-bots/` holds the entry point of the `orca-bots` binary, and `internal/` holds its Go packages, one folder for each area. A Go file that holds logic has its test beside it. `mise run build` writes `dist/orca-bots`, and inside the clone mise puts `dist/` first on `PATH`.
- `internal/bot/` is the engine that every bot runs on: finding the bot and its automations in Orca, `setup`, `update`, `status`, `print`, `precheck`, the state file, and the settings of a bot. `bot.Spec` is what is one bot's own.
- `internal/bots/` is the registry, the one place that lists the bots. Each bot is a package of its own under it, such as `internal/bots/gadflyreview/`, which holds the bot's spec, its steps, its image, its checks for `orca-bots doctor`, and its skill's guide. [Adding a bot](docs/bots.md) says what a bot's package holds.
- `internal/cli/` holds the commands. It makes the commands of each bot from the registry, so a new bot adds no code here.
- `internal/orca/` calls the `orca` command, and `internal/orca/schema.go` lists every command and flag that orca-bots calls, which `orca-bots doctor` checks against Orca's own list.
- `internal/settings/` holds the settings: the table of keys, the file, the precedence and the checks. The update's keys are in `keys.go`. Each bot's keys come from its spec.
- `internal/update/` holds `orca-bots update` and the update in the background: the release, the checks of the archive, the install, and the plugin in each harness. `internal/harness/` installs the plugin in Claude Code, Codex and Pi.
- `internal/proc/` starts every other program. `internal/testutil/standin/` makes the stand-in programs that the tests run in place of `orca`, `gadfly`, `gh` and the harnesses. It never stands in for `git`: a test that needs git runs the real one in a temporary repository.
- `skill-guides/` holds the guides of the core skills, one file for each, and `guides.go` at the root embeds them, because Go embeds a file only from a Go file's own folder or from below it. A bot's guide is `orca-bots-<id>.md` in the bot's own package, which embeds it. The guide's frontmatter is what a harness reads about the skill, and its body is what `orca-bots skills get <name>` prints. `internal/skills/` serves them.
- `skills/` holds what a harness loads. `skills/<name>/SKILL.md` is a stub that tells the agent to run `orca-bots skills get <name>`. `scripts/skill_stubs.py --write` writes each stub from the skill's guide and from `skill-stubs/stub.md`, the one text of every stub. You MUST NOT edit a `SKILL.md`.
- `.claude-plugin/`, `.codex-plugin/`, `.agents/plugins/`, and `package.json` are the plugin's manifests for Claude Code, Codex, and Pi.
- `scripts/check_versions.py` checks that the versions match and that the release config lists every file that holds one. `scripts/skill_stubs.py` writes the stubs with `--write`, and checks them with no option. `scripts/release.sh` runs the release. `scripts/check_commit_msg.py` is the commit-msg hook.
- `tests/` holds the Python tests that `mise run check` runs.
- `docs/` holds the user guides that the README links to, plus `releasing.md` and `gadfly-migration.md`.

The reference for the commands is the guide of the skill `orca-bots-cli`, `skill-guides/orca-bots-cli.md`. A change to a command changes that guide in the same commit. A change to what a bot does changes that bot's guide in the same commit.

### Contract files

Each folder that holds code has an `EGM.md`, its contract in the Elephant-and-Goldfish Model: what the folder exposes, the invariants that a change MUST keep, and its side effects, each line citing its source as `[file:symbol]`. The root's `EGM.md` is the index of them all, and `internal/EGM.md` the index of the Go packages and of the direction in which they depend. They are written for an agent that starts with no context, and they hold no rule that the code and the tests do not. No skill, no command and no test reads one.

- A change to what a folder exposes, to an invariant or to a side effect changes that folder's `EGM.md` in the same commit. A new code folder gets one, and its parent's index links to it.
- `/egm:egm-drift-report` on a contract file checks it against the code. `/egm:egm-bootstrap` with `target_filename=EGM.md` writes or corrects them across a tree, and keeps what a person wrote. `/egm:egm-brainstorm` starts a design from a draft spec's issue.
- `skills/`, `skill-guides/`, `skill-stubs/`, `docs/` and `tests/` hold no code that a contract would cover, and have none. `skills/` MUST NOT get one: a harness loads every folder there as a skill.

## Making a change

1. Branch from `main`.
2. Commit each logical change on its own. `mise run check` MUST pass for each commit, and the pre-commit hook runs it.
3. Rebase onto `origin/main` and open a pull request against `main`.
4. A maintainer reviews it and lands it with **Rebase and merge**. `main` keeps a linear history with no merge commits.

CI runs `mise run check` on a pull request, the same check that the pre-commit hook runs on your machine. Say in the pull request what else you ran and what you could not verify.

### Draft specs

A spec that is drafted but not scheduled belongs in an issue titled `Draft spec: <topic>` with the `spec` label. The **Draft spec** issue template sets both. When the work is picked up, assign the issue to yourself, write the design from the issue body (with EGM, give the body to `/egm:egm-brainstorm`), and put `Closes #<issue>` in the pull request body.

## Commit messages

A rebase merge puts each of your commits on `main`, and release-please reads their subjects to pick the version and write the changelog. So every commit subject MUST be a Conventional Commit: `type(scope): summary`, with a lowercase imperative summary of at most 72 characters and no trailing period.

Pick the type for what an orca-bots user would notice. Use `feat` or `fix` for a change to a command, a bot, its steps or its prechecks. Use `docs`, `test`, `build`, `ci`, or `chore` for a change that users do not see. [Releasing](docs/releasing.md#commit-subjects) lists which types bump what.

## Rules

`mise run check` enforces most of these.

- A skill's name MUST start with `orca-bots-`, and its folder under `skills/` has the same name. A bot's skill is `orca-bots-<id>`. Pi and Codex keep every skill in one list, so the prefix is what keeps a name from another package's.
- The versions in `package.json`, `.claude-plugin/plugin.json`, `.codex-plugin/plugin.json`, `.release-please-manifest.json`, and every `skills/*/SKILL.md` MUST match. release-please bumps them, so you MUST NOT edit them by hand. A SKILL.md version line MUST end with `# x-release-please-version`, or release-please skips it.
- Go code MUST start a program only through `internal/proc`, from a list of arguments. It MUST NOT hand a command line to a shell.
- orca-bots calls other programs' commands and holds none of their code. A bot that needs gadfly runs `gadfly`. It MUST NOT import gadfly's packages or copy gadfly's logic.
- A command that writes to Orca MUST NOT change a schedule, turn an automation on or off, or change where results go. Those are the owner's.
- A test MUST NOT reach the real `orca`, `gadfly`, `gh` or harness on the machine. Use the stand-ins of `internal/testutil/standin`, with `standin.Only` where nothing else on `PATH` may answer, and a temporary `HOME`, `XDG_CONFIG_HOME` and `XDG_STATE_HOME`.
- A fixture or a test MUST NOT name a real organization, repository or login, other than this project's own. Use made-up names.
- A test that runs git MUST run it in its own temporary repository with `git -C <dir>`. git exports `GIT_DIR` and `GIT_INDEX_FILE` to a hook, so the pre-commit hook unsets them before `mise run check`. A new hook that runs the tests MUST do the same, or the tests write into this repository.

## Adding a bot

A bot is one package under `internal/bots/` and one line in `internal/bots/bots.go`. [Adding a bot](docs/bots.md) gives the whole of it.

## Releases

Maintainers cut releases with `mise run release`. [Releasing](docs/releasing.md) gives the whole procedure. release-please keeps a release pull request open on `release-please--branches--main`. That pull request MUST NOT be merged with GitHub's button: `mise run release` checks the versions on it first.

## License

By contributing, you agree that your contribution is licensed under the [MIT License](LICENSE).
