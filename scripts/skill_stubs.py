#!/usr/bin/env python3
"""Write each skill's SKILL.md from its guide and the text of the stub.

usage: skill_stubs.py [--write] [--root DIR]

A skill has one source: its guide. A core skill's guide is `skill-guides/<name>.md`, and a bot's is
`internal/bots/<package>/orca-bots-<id>.md`, beside the bot's code. The guide's frontmatter is what a harness reads
about the skill, and its body is what `orca-bots skills get <name>` prints. `skills/<name>/SKILL.md` is a stub that
sends the agent to that command. This script writes every stub, from the guide's frontmatter and from
`skill-stubs/stub.md`, so no SKILL.md is written by hand.

With no option it checks: it exits 1 and names each SKILL.md that is not what it would write.
"""
import json
import re
import sys
from pathlib import Path

GUIDES = "skill-guides"
# Where a bot keeps its guide: in its own package, named after its skill.
BOT_GUIDES = "internal/bots/*/orca-bots-*.md"
TEMPLATE = "skill-stubs/stub.md"
MARKER = "# x-release-please-version"
BLOCK = re.compile(r"\A<!-- block: ([a-z][a-z-]*) -->\Z")
KEY = re.compile(r"\A([a-z][a-z-]*):(.*)\Z")
# What a harness reads, in the order that a stub gives it, and the one line that only `orca-bots skills list` reads.
KEYS = ("name", "summary", "description", "argument-hint", "allowed-tools")
# A path of the skill's own folder, as a guide writes it: in a link or in a code span.
OWN_PATH = re.compile(r"\]\((references|scripts)/|`(references|scripts)/")

# The form of a guide's frontmatter. internal/skills/skills.go reads the same files with the same rules, and
# internal/skills/testdata/guides.json holds the cases that both are tested with. Neither uses a YAML library,
# so each value is held to a form that every YAML reader takes one way.
NAME = re.compile(r"\A[a-z][a-z0-9-]*\Z")
QUOTED = re.compile(r'\A"(?:[^"\\]|\\.)*"\Z')
ITEM = re.compile(r"\A  - (\S(?:.*\S)?)\Z")
# The marks that start a text which runs over the lines under its key.
BLOCK_MARKS = (">-", ">", "|", "|-")
# A character that makes YAML read the start of a plain text as something else.
YAML_START = "[]{}\"'&*!%@`|>#?,:-"
# How the first and the last line of a printed guide start. No line of a guide may start so.
PRINTED = ("<!-- start of the guide", "<!-- end of the guide")


class Refused(Exception):
    """A guide or the stub's text that the script cannot read. Its message names the file."""


def plain(text):
    """Report whether every YAML reader takes the text as one plain value."""
    return not (text[0] in YAML_START or ": " in text or " #" in text or text.endswith(":"))


def parse_guide(text, path):
    """Return the guide's frontmatter, as each key's own lines, its body, and its title."""
    def refuse(why):
        raise Refused(f"{path}: {why}")

    if "\r" in text:
        refuse("the file holds a carriage return, and a guide has Unix line ends")
    rest = text[4:]
    if not text.startswith("---\n") or "\n---\n" not in rest:
        refuse("the file does not start with a frontmatter between two lines of ---")
    front, body = rest.split("\n---\n", 1)
    fields, key = {}, None
    for line in front.split("\n"):
        top = KEY.match(line)
        if top:
            key = top.group(1)
            if key not in KEYS:
                refuse(f"the frontmatter key {key} is not one of {', '.join(KEYS)}")
            if key in fields:
                refuse(f"the frontmatter has {key} twice")
            fields[key] = [line]
        elif line.startswith(" ") and key:
            fields[key].append(line)
        else:
            refuse(f"the frontmatter line {line!r} starts no key and continues none")

    def value(key):
        return fields[key][0].split(":", 1)[1].strip()

    def one(key):
        if key not in fields or not value(key):
            refuse(f"the frontmatter has no {key}")
        if len(fields[key]) != 1:
            refuse(f"the frontmatter's {key} is more than one line")
        return value(key)

    stem = Path(path).stem
    if "name" not in fields or len(fields["name"]) != 1 or value("name") != stem or not NAME.match(stem):
        refuse(f"the name {value('name') if 'name' in fields else ''!r} is not the file's name, {stem!r}")
    one("summary")
    # The description is a line, or a text that runs over the lines under its key.
    if "description" not in fields or not value("description"):
        refuse("the frontmatter has no description")
    if value("description") in BLOCK_MARKS:
        if len(fields["description"]) < 2:
            refuse("the description has no text under it")
    elif len(fields["description"]) > 1:
        refuse("a description that starts on its key's line goes on to the next")
    if "argument-hint" in fields and not QUOTED.match(one("argument-hint")):
        refuse("the argument-hint is not one text in double quotes")
    if "allowed-tools" in fields:
        items = fields["allowed-tools"][1:]
        if value("allowed-tools") or not items:
            refuse("allowed-tools is a list, with each item on a line of its own under the key")
        for line in items:
            item = ITEM.match(line)
            if not item or not plain(item.group(1)):
                refuse(f"the allowed-tools line {line!r} is not `  - <text>`, with a text that YAML reads as it is written")

    text_of_guide = body.strip("\n")
    if not text_of_guide:
        refuse("the guide is empty")
    title, fenced = None, False
    for line in text_of_guide.split("\n"):
        if line.startswith(PRINTED):
            refuse(f"the line {line!r} starts as the first or the last line of a printed guide does")
        if line.lstrip().startswith("```"):
            fenced = not fenced
        elif not fenced and title is None and line.startswith("# ") and line[2:].strip():
            title = line[2:].strip()
    if title is None:
        refuse("the guide has no heading of the first level, outside a fenced block")
    return fields, body, title


def blocks(template, path):
    """Return the stub's text as its blocks, by name."""
    found, name = {}, None
    for line in template.split("\n"):
        marker = BLOCK.match(line)
        if marker:
            name = marker.group(1)
            if name in found:
                raise Refused(f"{path}: the block {name} is there twice")
            found[name] = []
        elif name is None:
            if line.strip():
                raise Refused(f"{path}: the line {line!r} is before the first block")
        else:
            found[name].append(line)
    wanted = {"load", "values", "arguments", "root", "folder"}
    if set(found) != wanted:
        raise Refused(f"{path}: the blocks are {sorted(found)}, and the stub has {sorted(wanted)}")
    return {name: "\n".join(lines).strip("\n") for name, lines in found.items()}


def render(name, fields, body, title, parts, version):
    """Return the text of the skill's SKILL.md."""
    front = [f"name: {name}", f"version: {version} {MARKER}", *fields["description"], *fields.get("argument-hint", []),
             "allowed-tools:", f"  - Bash(orca-bots skills get {name})", *fields.get("allowed-tools", [])[1:]]
    # A stub binds each value that its guide names, and no other.
    values = [parts[block] for block, named in (
        ("arguments", "$ARGUMENTS" in body),
        ("root", "<root>" in body),
        ("folder", bool(OWN_PATH.search(body))),
    ) if named]
    text = parts["load"].replace("{title}", title).replace("{name}", name)
    if values:
        text += "\n\n" + parts["values"] + "\n\n" + "\n".join(values)
    return "---\n" + "\n".join(front) + "\n---\n\n" + text + "\n"


def stubs(root):
    """Return what each skill's SKILL.md holds, by its path under the root."""
    template = root / TEMPLATE
    parts = blocks(template.read_text(encoding="utf-8"), TEMPLATE)
    version = json.loads((root / "package.json").read_text(encoding="utf-8"))["version"]
    core = sorted((root / GUIDES).glob("*.md"))
    if not core:
        raise Refused(f"{GUIDES}: no guide is there")
    out = {}
    for guide in core + sorted(root.glob(BOT_GUIDES)):
        rel = str(guide.relative_to(root))
        target = f"skills/{guide.stem}/SKILL.md"
        if target in out:
            raise Refused(f"{rel}: another guide has the name {guide.stem}")
        # Bytes, so that a carriage return reaches the check and is not read as a plain line end.
        fields, body, title = parse_guide(guide.read_bytes().decode("utf-8"), rel)
        out[target] = render(guide.stem, fields, body, title, parts, version)
    return out


def main(argv=None):
    args = list(sys.argv[1:] if argv is None else argv)
    write = "--write" in args
    root = Path(args[args.index("--root") + 1]) if "--root" in args else Path(__file__).resolve().parent.parent
    try:
        wanted = stubs(root)
    except (Refused, OSError, json.JSONDecodeError, KeyError) as e:
        print(f"skill-stubs: {e}", file=sys.stderr)
        return 2
    # A skill's folder with no guide is a stub that nothing writes, and that the binary has no guide for.
    strays = sorted(str(p.relative_to(root)) for p in (root / "skills").glob("*/SKILL.md")
                    if str(p.relative_to(root)) not in wanted)
    stale = []
    for rel, text in wanted.items():
        path = root / rel
        if path.is_file() and path.read_text(encoding="utf-8") == text:
            continue
        stale.append(rel)
        if write:
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(text, encoding="utf-8")
    for rel in strays:
        print(f"skill-stubs: {rel} has no guide in {GUIDES}/ or in a bot's package. Add the guide, or remove the skill's folder.", file=sys.stderr)
    if write:
        for rel in stale:
            print(f"skill-stubs: wrote {rel}")
        return 1 if strays else 0
    for rel in stale:
        print(f"skill-stubs: {rel} is not what its guide and {TEMPLATE} give. "
              "Do not edit a SKILL.md: run `python3 scripts/skill_stubs.py --write`.", file=sys.stderr)
    if stale or strays:
        return 1
    print(f"skill-stubs: OK ({len(wanted)} stubs)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
