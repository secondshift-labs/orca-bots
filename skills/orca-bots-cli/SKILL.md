---
name: orca-bots-cli
version: 1.0.0 # x-release-please-version
description: >-
  Operate the `orca-bots` command-line program, and look up what any of its commands does: `orca-bots doctor` to check what a machine is missing, `orca-bots settings` to read or change a setting, `orca-bots update`, `orca-bots completion`, `orca-bots bots`, the commands of each bot (`orca-bots <bot> status`, `setup`, `update`, `print`, `precheck` and `image`), and `orca-bots skills`, each with its flags, its output and its exit statuses. orca-bots sets up and keeps the Orca bots of secondshift-labs, such as the gadfly review bot that was `gadfly bot`. Trigger on: "set up orca-bots", "is orca-bots installed right", "what does orca-bots doctor say", "change an orca-bots setting", "update orca-bots", "which bots are there", "how do I use the orca-bots command", "what happened to gadfly bot", or any question about an orca-bots command, flag, setting or exit status. This is the reference for the command. Each bot has a skill of its own, orca-bots-<bot>, for what is particular to it: for the gadfly review bot use orca-bots-gadfly-review.
allowed-tools:
  - Bash(orca-bots skills get orca-bots-cli)
  - Bash(orca-bots --help)
  - Bash(orca-bots --version)
  - Bash(orca-bots doctor)
  - Bash(orca-bots settings)
  - Bash(orca-bots settings --format json)
  - Bash(orca-bots bots)
  - Bash(orca-bots skills list)
---

# The orca-bots command

This file is a stub. The guide for this skill is in the `orca-bots` program, which prints the guide of its own version. You MUST load the guide before you do anything else for this skill, and then follow it:

```sh
orca-bots skills get orca-bots-cli
```

- The output starts with a line that starts with `<!-- start of the guide`, and ends with one that starts with `<!-- end of the guide`. If either line is missing, or the harness says that it left part of the output out, you do not have the whole guide. Read the rest before you act: from the file where the harness kept the whole output, or by printing the guide again in pieces.
- You MUST NOT work from memory of an earlier run, or from a copy of the guide in the plugin's folders. The guide is what the program prints, and it changes with the program.
- If `orca-bots` is not on `PATH`, stop, and print the command that installs it: `curl -fsSL https://secondshift-labs.github.io/orca-bots/install.sh | sh`.
- If the command fails for any other reason, stop, and print its error. An `orca-bots` that does not know `skills get` is too old: say that `orca-bots update` brings a version that does.
