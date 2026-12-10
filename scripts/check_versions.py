#!/usr/bin/env python3
"""Check that every file that holds orca-bots' version holds the same one, and that release-please bumps each.

usage: check_versions.py [--root DIR]

The files are package.json, both plugin manifests, the `version:` line of each skills/*/SKILL.md, and
.release-please-manifest.json. It is the version rule of gadfly's package check, which orca-bots has without the
rest of that check, about gadfly's review material.

It exits 0 with one OK line, and 1 with one `file: message` line for each problem.
"""
import fnmatch
import json
import re
import sys
from pathlib import Path

SEMVER = re.compile(r"^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$")
FRONTMATTER = re.compile(r"\A---\n(.*?)\n---\n", re.S)
VERSION_LINE = re.compile(r"^version:[ \t]*([^\s#]+)[ \t]*(#.*)?$", re.M)
MARKER = "x-release-please-version"
MANIFESTS = ("package.json", ".claude-plugin/plugin.json", ".codex-plugin/plugin.json")
CONFIG = "release-please-config.json"


def json_version(path):
    try:
        return json.loads(path.read_text(encoding="utf-8")).get("version")
    except (OSError, json.JSONDecodeError, AttributeError):
        return None


def versions(root, problems):
    """Return each versioned file's version, by its path under the root."""
    found = {}
    for rel in MANIFESTS:
        v = json_version(root / rel)
        if v is None:
            problems.append((rel, "has no version"))
        else:
            found[rel] = v
    for skill in sorted((root / "skills").glob("*/SKILL.md")):
        rel = str(skill.relative_to(root))
        fm = FRONTMATTER.match(skill.read_text(encoding="utf-8"))
        m = VERSION_LINE.search(fm.group(1)) if fm else None
        if not m:
            problems.append((rel, "has no version line in its frontmatter"))
            continue
        if MARKER not in (m.group(2) or ""):
            problems.append((rel, f"its version line lacks '# {MARKER}', so release-please will not bump it"))
        found[rel] = m.group(1)
    manifest = ".release-please-manifest.json"
    try:
        released = json.loads((root / manifest).read_text(encoding="utf-8")).get(".")
    except (OSError, json.JSONDecodeError, AttributeError) as e:
        problems.append((manifest, f"cannot be read: {e}"))
    else:
        if released is None:
            problems.append((manifest, "has no '.' version"))
        else:
            found[manifest] = released
    return found


def bumped(root, rels, problems):
    """Every versioned file MUST be an extra-file that release-please bumps."""
    try:
        extra = json.loads((root / CONFIG).read_text(encoding="utf-8"))["packages"]["."]["extra-files"]
    except (OSError, json.JSONDecodeError, KeyError, TypeError) as e:
        problems.append((CONFIG, f"cannot read packages['.']['extra-files']: {e!r}"))
        return
    entries = [e if isinstance(e, dict) else {"path": e} for e in extra]
    for rel in rels:
        def covers(e):
            path = e.get("path", "")
            if not (fnmatch.fnmatchcase(rel, path) if e.get("glob") else rel == path):
                return False
            if rel.endswith(".json"):
                return e.get("type") == "json" and e.get("jsonpath") == "$.version"
            return e.get("type") == "generic"
        if not any(covers(e) for e in entries):
            problems.append((CONFIG, f"{rel} holds the version, and no extra-file bumps it "
                                     "(JSON needs type json with jsonpath $.version, SKILL.md needs type generic)"))


def check(root):
    problems = []
    found = versions(root, problems)
    for rel, v in found.items():
        if not SEMVER.match(str(v)):
            problems.append((rel, f"version '{v}' is not semver"))
    bumped(root, [rel for rel in found if rel != ".release-please-manifest.json"], problems)
    if len(set(found.values())) > 1:
        problems.append(("package.json", "the versions differ: " + ", ".join(f"{k}={v}" for k, v in sorted(found.items()))))
    return found, problems


def main(argv=None):
    args = list(sys.argv[1:] if argv is None else argv)
    root = Path(args[args.index("--root") + 1]) if "--root" in args else Path(__file__).resolve().parent.parent
    found, problems = check(root)
    for rel, msg in problems:
        print(f"{rel}: {msg}")
    if problems:
        return 1
    print(f"check_versions: OK ({len(found)} files at {next(iter(found.values()))})")
    return 0


if __name__ == "__main__":
    sys.exit(main())
