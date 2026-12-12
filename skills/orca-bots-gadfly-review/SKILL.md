---
name: orca-bots-gadfly-review
version: 1.0.1 # x-release-please-version
description: >-
  Set up, check and keep the gadfly review bot: the Orca bot that runs gadfly's review sweep every hour, and `gadfly update` and `orca-bots update` once a day. Covers `orca-bots gadfly-review status`, `setup`, `update`, `print`, `precheck` and `image`, the bot's settings under `gadfly-review.`, its prechecks, the defaults that a gadfly flavor gives it, and how it takes over a bot that `gadfly bot` set up. Trigger on: "set up the review bot", "is the gadfly bot running", "why did the sweep not run", "why was the sweep skipped", "the bot's automations are out of date", "move my gadfly bot to orca-bots", "gadfly bot is gone", "change the bot's schedule", or any question about the gadfly review bot. It reviews nothing itself: to review code use gadfly's skills, and to run a sweep by hand use gadfly-review-batch.
allowed-tools:
  - Bash(orca-bots skills get orca-bots-gadfly-review)
  - Bash(orca-bots gadfly-review status)
  - Bash(orca-bots gadfly-review print setup)
  - Bash(orca-bots doctor --for gadfly-review)
  - Bash(orca-bots settings)
---

# The gadfly review bot

This file is a stub. The guide for this skill is in the `orca-bots` program, which prints the guide of its own version. You MUST load the guide before you do anything else for this skill, and then follow it:

```sh
orca-bots skills get orca-bots-gadfly-review
```

- The output starts with a line that starts with `<!-- start of the guide`, and ends with one that starts with `<!-- end of the guide`. If either line is missing, or the harness says that it left part of the output out, you do not have the whole guide. Read the rest before you act: from the file where the harness kept the whole output, or by printing the guide again in pieces.
- You MUST NOT work from memory of an earlier run, or from a copy of the guide in the plugin's folders. The guide is what the program prints, and it changes with the program.
- If `orca-bots` is not on `PATH`, stop, and print the command that installs it: `curl -fsSL https://secondshift-labs.github.io/orca-bots/install.sh | sh`.
- If the command fails for any other reason, stop, and print its error. An `orca-bots` that does not know `skills get` is too old: say that `orca-bots update` brings a version that does.
