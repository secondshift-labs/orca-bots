"""Tests for scripts/check_commit_msg.py."""

import importlib.util
import unittest
from pathlib import Path

spec = importlib.util.spec_from_file_location(
    "check_commit_msg", Path(__file__).resolve().parent.parent / "scripts" / "check_commit_msg.py")
MOD = importlib.util.module_from_spec(spec)
spec.loader.exec_module(MOD)


class TestCommitMsg(unittest.TestCase):
    def test_accepts(self):
        for s in ("feat: add a bot", "fix(update): keep the old binary", "feat(gadfly-review)!: drop the old flag",
                  "chore(main): release 3.2.0", "docs: name `orca-bots@orca-bots` in the readme",
                  "fixup! feat: add a bot", "Merge branch 'x'"):
            self.assertEqual(MOD.problems(s), [], s)

    def test_refuses(self):
        for s in ("release 3.1.0", "Feat: add a bot", "feat: Add a bot", "feature: add a bot",
                  "feat:add a bot", "feat(Update): add", "feat: add a bot.", "feat: " + "a" * 70):
            self.assertTrue(MOD.problems(s), s)

    def test_subject_skips_comments_and_blank_lines(self):
        self.assertEqual(MOD.subject_of("# comment\n\nfix: x\n\nbody\n"), "fix: x")


if __name__ == "__main__":
    unittest.main()
