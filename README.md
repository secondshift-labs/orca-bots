<h1 align="center">orca-bots</h1>

<p align="center">Sets up and keeps the Orca bots of secondshift-labs.</p>

An Orca bot runs agent work on a schedule: each of its automations starts at a time that its owner sets, runs a check first, and then follows its steps. orca-bots manages such bots for their owner. It makes each bot's automations and the Orca project that its work nests under, writes the steps that each automation follows, and brings them up to date when orca-bots updates. Each automation's prompt in Orca is one fixed sentence, "Run `orca-bots <bot> print <kind>` and follow what it prints", so a bot's steps are text inside the binary and change with a release.

The first bot is the gadfly review bot, which runs gadfly's review sweep every hour on working days, and updates gadfly and orca-bots once a day. It was `gadfly bot` until orca-bots took it over. [Moving from `gadfly bot`](docs/gadfly-migration.md) covers that move.

## Quick start

Install the `orca-bots` binary. The installer then installs the orca-bots plugin, at the same release, in each of Claude Code, Codex and Pi on `PATH`:

```sh
curl -fsSL https://secondshift-labs.github.io/orca-bots/install.sh | sh
```

An `orca-bots` that mise or Homebrew installed does not update itself: a command says when a release is out, and names that tool's command, then `orca-bots update`, which brings the plugin and the bots to the new release.

To install the plugin by hand, replace `vX.Y.Z` with a [release tag](https://github.com/secondshift-labs/orca-bots/releases), and run the lines for your harness:

```sh
# Claude Code
claude plugin marketplace add secondshift-labs/orca-bots#vX.Y.Z
claude plugin install orca-bots@orca-bots

# Codex
codex plugin marketplace add secondshift-labs/orca-bots --ref vX.Y.Z
codex plugin add orca-bots@orca-bots

# Pi
pi install git:github.com/secondshift-labs/orca-bots@vX.Y.Z
```

Then check the machine, and set up a bot:

```sh
orca-bots doctor
orca-bots gadfly-review print setup     # how to make the bot in Orca's app
orca-bots gadfly-review setup           # make its project and automations, turned off
orca-bots gadfly-review status
```

Orca makes a bot only from its own app, so `print setup` says how, and `setup` makes the rest. `setup` makes each automation turned off: you turn it on in Orca.

While the installed gadfly still has `gadfly bot`, `orca-bots gadfly-review setup` and `update` refuse, and say to update gadfly first: gadfly's own update would rewrite the bot's automations back to gadfly's wording every day. On a machine that set the bot up with `gadfly bot`, the first `setup` or `update` after that takes it over. [Moving from `gadfly bot`](docs/gadfly-migration.md) covers the order.

[Install](docs/install.md) covers the binary, updating, shell completion, a build from a clone, and every setting. [The command reference](skill-guides/orca-bots-cli.md) covers every command. It is the guide of the skill `orca-bots-cli`, so `orca-bots skills get orca-bots-cli` prints it too. [The gadfly review bot](internal/bots/gadflyreview/orca-bots-gadfly-review.md) covers that bot: its automations, its prechecks, its settings, and how it takes over a bot that `gadfly bot` set up.

## Usage

| Command | What it does |
|---|---|
| `orca-bots doctor [--for <bot>]` | Checks Orca, the plugin, and what each bot needs, and prints the fix for each gap. |
| `orca-bots settings` | Prints each setting, its value and its source. `set` and `unset` change one. |
| `orca-bots update` | Installs the latest release over the one that runs, then the plugin in each harness, then brings the automations of each bot that orca-bots set up to the new wording. |
| `orca-bots bots` | Lists the bots that this orca-bots manages. |
| `orca-bots <bot> status` | Prints the bot and each automation: its schedule, whether it is on, and whether its prompt and precheck are current. It only reads. |
| `orca-bots <bot> setup` | Finds the bot, makes its project and its automations, and leaves alone what is already there. |
| `orca-bots <bot> update` | Rewrites an automation's prompt, precheck or precheck time limit that differs from what this orca-bots writes. |
| `orca-bots <bot> print <kind\|setup>` | Prints the steps of one automation, or how to make the bot. The bot reads it at each run. |
| `orca-bots <bot> precheck <kind> [--seconds N]` | The check that Orca runs before each run. It exits 0 to run and 1 to skip. `--seconds` is Orca's time limit, which orca-bots writes beside it. |
| `orca-bots <bot> image <file>` | Writes the bot's picture to a PNG, to choose in Orca's app. |
| `orca-bots skills list\|get` | Prints the skills' guides, which the plugin's skills send an agent to. |

orca-bots never changes a schedule, turns an automation on or off, or changes where results go: those are the owner's.

| Bot | What it does | Automations |
|---|---|---|
| `gadfly-review` | Runs gadfly's review sweep every hour, and updates gadfly and orca-bots once a day. | `sweep`, `daily` |

### Skills

The plugin holds one skill for the command and one for each bot. Ask in plain words, such as "is the review bot running", or name the skill.

| Skill | Use it to |
|---|---|
| `orca-bots-cli` | check a machine, read or change a setting, update orca-bots, or look up what an `orca-bots` command does |
| `orca-bots-gadfly-review` | set up, check and keep the gadfly review bot, or move a bot from `gadfly bot` |

Each skill's file is a stub that tells the agent to run `orca-bots skills get <name>`, so the guide that an agent follows is the guide of the binary that it runs.

## Configuration

`orca-bots settings` shows every setting and where its value comes from, and `orca-bots settings set <key> <value>` changes one. The file is `settings.json` in the `orca-bots` folder under `XDG_CONFIG_HOME`, or under `~/.config`. It holds a group for the update and one for each bot, under the bot's id:

```json
{
  "update": {"auto": false},
  "gadfly-review": {"name": "Review Bot", "sweepSchedule": "0 * * * 1-5"}
}
```

The gadfly review bot also takes the defaults that a gadfly flavor sets for `gadfly bot`, below the file's values. [Install](docs/install.md#settings) lists every key.

## Development

```sh
mise trust && mise install
mise exec -- lefthook install
mise run check
```

The first two lines set up a clone and its git hooks. `mise run check` runs the linters and the tests, and it MUST pass before a commit. [CONTRIBUTING.md](CONTRIBUTING.md) covers the layout, the rules, and how a pull request reaches `main`. [Adding a bot](docs/bots.md) covers what a new bot is made of. [Releasing](docs/releasing.md) covers how a release is cut.

## License

MIT. See [LICENSE](LICENSE).
