<!-- block: load -->
# {title}

This file is a stub. The guide for this skill is in the `orca-bots` program, which prints the guide of its own version. You MUST load the guide before you do anything else for this skill, and then follow it:

```sh
orca-bots skills get {name}
```

- The output starts with a line that starts with `<!-- start of the guide`, and ends with one that starts with `<!-- end of the guide`. If either line is missing, or the harness says that it left part of the output out, you do not have the whole guide. Read the rest before you act: from the file where the harness kept the whole output, or by printing the guide again in pieces.
- You MUST NOT work from memory of an earlier run, or from a copy of the guide in the plugin's folders. The guide is what the program prints, and it changes with the program.
- If `orca-bots` is not on `PATH`, stop, and print the command that installs it: `curl -fsSL https://secondshift-labs.github.io/orca-bots/install.sh | sh`.
- If the command fails for any other reason, stop, and print its error. An `orca-bots` that does not know `skills get` is too old: say that `orca-bots update` brings a version that does.
<!-- block: values -->
## The values that the guide names

Only this file can give them. Bind each one before you act on the guide.
<!-- block: arguments -->
- **The arguments.** The guide writes `ARGUMENTS` after a dollar sign. In Claude Code they are between these brackets, and can be empty: [$ARGUMENTS]. Elsewhere they are the text that followed this skill's name.
<!-- block: root -->
- **The root.** The guide writes `<root>`. In Claude Code it is `${CLAUDE_PLUGIN_ROOT}`. Elsewhere, run `realpath "<folder of this SKILL.md>/../.."` and use the result.
<!-- block: folder -->
- **The skill's folder.** It is the folder of this SKILL.md, which in Claude Code is `${CLAUDE_SKILL_DIR}`. A path in the guide that starts with `references/` or `scripts/` is in it.
