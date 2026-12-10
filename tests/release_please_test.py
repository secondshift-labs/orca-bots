"""release-please's own updaters, run as release-please-config.json asks, leave a tree that passes the version rule."""

import contextlib
import importlib.util
import io
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
NEW_VERSION = "9.8.7"


def release_please_dir():
    env = os.environ.get("RELEASE_PLEASE_DIR")
    if env:
        return Path(env)
    try:
        out = subprocess.run(["mise", "where", "npm:release-please"], check=True,
                             capture_output=True, text=True).stdout.strip()
    except (OSError, subprocess.CalledProcessError) as e:
        raise RuntimeError("release-please is not installed: run `mise install`, "
                           "or set RELEASE_PLEASE_DIR to the release-please package folder") from e
    # mise has kept an npm tool's package in either of two places, depending on its version.
    for parts in (("lib", "node_modules"), ("node_modules",)):
        found = Path(out).joinpath(*parts, "release-please")
        if found.is_dir():
            return found
    return Path(out) / "lib" / "node_modules" / "release-please"


def load_checker():
    spec = importlib.util.spec_from_file_location("check_versions", REPO / "scripts" / "check_versions.py")
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


class TestReleasePleaseBump(unittest.TestCase):
    def setUp(self):
        self.pkg = release_please_dir()
        self.assertTrue((self.pkg / "build" / "src").is_dir(), f"no release-please build at {self.pkg}")
        self.root = Path(tempfile.mkdtemp()) / "tree"
        # Only tracked files: an ignored local file, such as a binary drop, is not part of the release.
        tracked = subprocess.run(["git", "-C", str(REPO), "ls-files", "-z"], capture_output=True,
                                 text=True, check=True).stdout.split("\0")
        for rel in filter(None, tracked):
            src = REPO / rel
            if src.is_file():
                (self.root / rel).parent.mkdir(parents=True, exist_ok=True)
                shutil.copy2(src, self.root / rel)
        self.addCleanup(shutil.rmtree, self.root.parent)

    def bump(self):
        result = subprocess.run(
            ["node", str(REPO / "tests" / "release_please_bump.cjs"), str(self.pkg), str(self.root), NEW_VERSION],
            capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        return result.stdout

    def test_bump_updates_every_versioned_file(self):
        out = self.bump()
        self.assertNotIn("unchanged", out, out)
        for rel in ("package.json", ".claude-plugin/plugin.json", ".codex-plugin/plugin.json"):
            self.assertEqual(json.loads((self.root / rel).read_text())["version"], NEW_VERSION, rel)
        self.assertEqual(json.loads((self.root / ".release-please-manifest.json").read_text())["."], NEW_VERSION)
        skills = sorted((self.root / "skills").glob("*/SKILL.md"))
        self.assertTrue(skills)
        for skill in skills:
            m = re.search(r"^version: (\S+) # x-release-please-version$", skill.read_text(), re.M)
            self.assertIsNotNone(m, skill)
            self.assertEqual(m.group(1), NEW_VERSION, skill)

    def test_bumped_tree_passes_version_rule(self):
        self.bump()
        _, problems = load_checker().check(self.root)
        self.assertEqual(problems, [])

    def test_bumped_tree_still_holds_the_stubs_that_the_script_writes(self):
        """Each SKILL.md is written from its guide, with the version of package.json. release-please bumps
        both, so the check of the stubs passes on a release pull request with no step in between."""
        spec = importlib.util.spec_from_file_location("skill_stubs", REPO / "scripts" / "skill_stubs.py")
        stubs = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(stubs)
        self.bump()
        wanted = stubs.stubs(self.root)
        self.assertTrue(wanted)
        for rel, text in wanted.items():
            self.assertIn(f"version: {NEW_VERSION} # x-release-please-version", text, rel)
            self.assertEqual((self.root / rel).read_text(), text, rel)

    def test_bump_touches_only_version_lines(self):
        # Bytes, not text: the tree holds binary files such as the bot's image.
        before = {p: p.read_bytes() for p in self.root.rglob("*") if p.is_file()}
        self.bump()
        for path, data in before.items():
            after = path.read_bytes()
            if after == data:
                continue
            old, new = data.decode().splitlines(), after.decode().splitlines()
            self.assertEqual(len(old), len(new), path)
            for a, b in zip(old, new):
                if a != b:
                    self.assertEqual(re.sub(r"\d+\.\d+\.\d+", NEW_VERSION, a, count=1), b, path)


if __name__ == "__main__":
    unittest.main()
