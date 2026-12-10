"""The release job and a developer's machine run the same goreleaser, and the release job runs the check of ci.yml."""

import re
import tomllib
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
RELEASE = REPO / ".github" / "workflows" / "release.yml"


class ReleaseToolsTest(unittest.TestCase):
    def test_mise_pins_the_goreleaser_that_the_release_runs(self):
        # A config that passes `goreleaser check` and a snapshot build here must pass in the release job too.
        # That job fails only after the tag and the draft release exist.
        local = tomllib.loads((REPO / "mise.toml").read_text())["tools"]["goreleaser"]
        self.assertRegex(local, r"^\d+\.\d+\.\d+$", "mise.toml must pin goreleaser to one exact version")
        pinned = re.findall(r"^\s+version: v(\d+\.\d+\.\d+)\s*$", RELEASE.read_text(), re.MULTILINE)
        self.assertEqual(pinned, [local], "release.yml and mise.toml name different goreleaser versions")

    def test_the_release_runs_the_check_of_ci(self):
        # One copy of the check's setup: a system package that only ci.yml installed would pass CI and fail
        # the release.
        text = RELEASE.read_text()
        self.assertIn("uses: ./.github/workflows/ci.yml", text)
        self.assertIn("workflow_call:", (REPO / ".github" / "workflows" / "ci.yml").read_text())
        self.assertNotIn("mise run check", text, "the check runs in ci.yml, away from the signing keys")
        self.assertRegex(text, r"needs: \[release-please, check\]", "goreleaser must wait for the check")


if __name__ == "__main__":
    unittest.main()
