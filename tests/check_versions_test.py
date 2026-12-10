"""Tests for scripts/check_versions.py."""

import importlib.util
import json
import shutil
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
spec = importlib.util.spec_from_file_location("check_versions", REPO / "scripts" / "check_versions.py")
MOD = importlib.util.module_from_spec(spec)
spec.loader.exec_module(MOD)


class TestCheckVersions(unittest.TestCase):
    def setUp(self):
        self.root = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.root)
        for rel in MOD.MANIFESTS + (".release-please-manifest.json", MOD.CONFIG):
            (self.root / rel).parent.mkdir(parents=True, exist_ok=True)
            shutil.copy(REPO / rel, self.root / rel)
        shutil.copytree(REPO / "skills", self.root / "skills")

    def problems(self):
        return [msg for _, msg in MOD.check(self.root)[1]]

    def test_the_repository_passes(self):
        self.assertEqual(MOD.check(REPO)[1], [])
        self.assertEqual(self.problems(), [])

    def test_a_version_that_differs_is_named(self):
        path = self.root / ".codex-plugin/plugin.json"
        data = json.loads(path.read_text())
        data["version"] = "9.9.9"
        path.write_text(json.dumps(data))
        self.assertTrue(any("the versions differ" in p for p in self.problems()), self.problems())

    def test_a_skill_without_the_marker_is_named(self):
        skill = next(self.root.glob("skills/*/SKILL.md"))
        skill.write_text(skill.read_text().replace(" # x-release-please-version", ""))
        self.assertTrue(any("lacks '# x-release-please-version'" in p for p in self.problems()), self.problems())

    def test_a_file_that_release_please_does_not_bump_is_named(self):
        path = self.root / MOD.CONFIG
        config = json.loads(path.read_text())
        config["packages"]["."]["extra-files"] = [e for e in config["packages"]["."]["extra-files"]
                                                  if e.get("path") != ".codex-plugin/plugin.json"]
        path.write_text(json.dumps(config))
        self.assertIn(".codex-plugin/plugin.json holds the version, and no extra-file bumps it "
                      "(JSON needs type json with jsonpath $.version, SKILL.md needs type generic)", self.problems())

    def test_a_version_that_is_not_semver_is_named(self):
        (self.root / ".release-please-manifest.json").write_text('{".": "one"}')
        self.assertIn("version 'one' is not semver", self.problems())


if __name__ == "__main__":
    unittest.main()
