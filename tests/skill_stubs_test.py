import importlib.util
import io
import json
import shutil
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
spec = importlib.util.spec_from_file_location("skill_stubs", ROOT / "scripts" / "skill_stubs.py")
skill_stubs = importlib.util.module_from_spec(spec)
spec.loader.exec_module(skill_stubs)

PLAIN = """---
name: orca-bots-alpha
summary: Do a thing
description: >-
  Do a thing when someone asks for it. Trigger on: "do it".
---

# Alpha

Do the thing, and stop.
"""

# A guide that names every value that a stub can bind, and asks for two commands of its own.
FULL = """---
name: orca-bots-beta
summary: Do another thing
description: >-
  Do another thing. Trigger on: "do the other".
argument-hint: "[what to do]"
allowed-tools:
  - Bash(orca-bots beta run)
  - Bash(orca-bots beta check)
---

<!-- cap: 100 -->

# Beta Thing

Read `<root>/core/references/slots.md`. From `$ARGUMENTS`, pick the thing. See [the notes](references/notes.md).

<!-- /cap -->
"""

PLAIN_STUB_HEAD = """---
name: orca-bots-alpha
version: 1.2.3 # x-release-please-version
description: >-
  Do a thing when someone asks for it. Trigger on: "do it".
allowed-tools:
  - Bash(orca-bots skills get orca-bots-alpha)
---

# Alpha

This file is a stub."""


class SkillStubsTest(unittest.TestCase):
    """scripts/skill_stubs.py: each SKILL.md is written from its guide and the stub's text, and checked."""

    def setUp(self):
        self.root = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.root)
        (self.root / "skill-guides").mkdir()
        (self.root / "skill-stubs").mkdir()
        (self.root / "skills").mkdir()
        shutil.copy(ROOT / "skill-stubs" / "stub.md", self.root / "skill-stubs" / "stub.md")
        (self.root / "package.json").write_text(json.dumps({"name": "orca-bots", "version": "1.2.3"}))
        self.guide("orca-bots-alpha", PLAIN)

    def guide(self, name, text):
        (self.root / "skill-guides" / f"{name}.md").write_text(text)

    def stub(self, name):
        return (self.root / "skills" / name / "SKILL.md").read_text()

    def run_it(self, *args):
        out, err = io.StringIO(), io.StringIO()
        with redirect_stdout(out), redirect_stderr(err):
            code = skill_stubs.main(["--root", str(self.root), *args])
        return code, out.getvalue(), err.getvalue()

    def test_write_makes_a_stub_from_the_guides_frontmatter_and_the_stubs_text(self):
        code, out, err = self.run_it("--write")
        self.assertEqual((code, err), (0, ""), out)
        self.assertEqual(out, "skill-stubs: wrote skills/orca-bots-alpha/SKILL.md\n")
        stub = self.stub("orca-bots-alpha")
        self.assertTrue(stub.startswith(PLAIN_STUB_HEAD), stub)
        self.assertIn("```sh\norca-bots skills get orca-bots-alpha\n```\n", stub)
        # The summary is for `orca-bots skills list` alone, and no harness reads it.
        self.assertNotIn("summary", stub)
        # This guide names no value that a harness fills in, so its stub binds none.
        self.assertNotIn("## The values that the guide names", stub)
        self.assertTrue(stub.endswith("say that `orca-bots update` brings a version that does.\n"), stub[-200:])

    def test_a_stub_binds_each_value_that_its_guide_names_and_grants_its_commands(self):
        self.guide("orca-bots-beta", FULL)
        self.assertEqual(self.run_it("--write")[0], 0)
        stub = self.stub("orca-bots-beta")
        front = stub[: stub.index("\n---\n", 4)]
        self.assertEqual(front.split("\n")[1:], [
            "name: orca-bots-beta",
            "version: 1.2.3 # x-release-please-version",
            "description: >-",
            '  Do another thing. Trigger on: "do the other".',
            'argument-hint: "[what to do]"',
            "allowed-tools:",
            # The command that loads the guide is first, and the guide's own commands follow in their order.
            "  - Bash(orca-bots skills get orca-bots-beta)",
            "  - Bash(orca-bots beta run)",
            "  - Bash(orca-bots beta check)",
        ])
        # The title is the guide's first heading, past a cap marker.
        self.assertIn("\n# Beta Thing\n", stub)
        values = stub[stub.index("## The values that the guide names"):]
        self.assertEqual([line.split("**")[1] for line in values.split("\n") if line.startswith("- **")],
                         ["The arguments.", "The root.", "The skill's folder."])
        self.assertTrue(stub.endswith("is in it.\n"), stub[-120:])
        # The other skill's stub is not touched by a value that only this guide names.
        self.assertNotIn("## The values that the guide names", self.stub("orca-bots-alpha"))

    def test_a_bots_guide_in_its_package_gets_a_stub_beside_the_core_skills(self):
        # A bot keeps its guide in its own package, named after its skill, so a new bot brings its skill along.
        package = self.root / "internal" / "bots" / "beta"
        package.mkdir(parents=True)
        (package / "orca-bots-beta.md").write_text(FULL)
        # A Markdown file of the package with another name is one of the bot's own texts, and no guide.
        (package / "steps.md").write_text("# Steps\n")
        code, out, err = self.run_it("--write")
        self.assertEqual((code, err), (0, ""), out)
        self.assertEqual(out, "skill-stubs: wrote skills/orca-bots-alpha/SKILL.md\nskill-stubs: wrote skills/orca-bots-beta/SKILL.md\n")
        self.assertIn("```sh\norca-bots skills get orca-bots-beta\n```\n", self.stub("orca-bots-beta"))
        # A bot's guide is held to the same rules, and its error names the file in the bot's package.
        (package / "orca-bots-beta.md").write_text(FULL.replace("name: orca-bots-beta", "name: orca-bots-gamma"))
        code, _, err = self.run_it()
        self.assertEqual(code, 2)
        self.assertIn("internal/bots/beta/orca-bots-beta.md: the name", err)

    def test_a_bots_guide_may_not_take_the_name_of_a_core_guide(self):
        package = self.root / "internal" / "bots" / "alpha"
        package.mkdir(parents=True)
        (package / "orca-bots-alpha.md").write_text(PLAIN)
        code, _, err = self.run_it("--write")
        self.assertEqual(code, 2)
        self.assertIn("internal/bots/alpha/orca-bots-alpha.md: another guide has the name orca-bots-alpha", err)

    def test_check_passes_on_what_write_made_and_names_a_stub_that_was_edited(self):
        self.run_it("--write")
        self.assertEqual(self.run_it(), (0, "skill-stubs: OK (1 stubs)\n", ""))
        path = self.root / "skills" / "orca-bots-alpha" / "SKILL.md"
        path.write_text(path.read_text().replace("This file is a stub.", "This file is the skill."))
        code, out, err = self.run_it()
        self.assertEqual((code, out), (1, ""))
        self.assertIn("skills/orca-bots-alpha/SKILL.md is not what its guide and skill-stubs/stub.md give", err)
        self.assertIn("python3 scripts/skill_stubs.py --write", err)
        # The check writes nothing.
        self.assertIn("This file is the skill.", path.read_text())

    def test_check_names_a_stub_that_is_missing_and_a_change_to_the_guide_or_the_version(self):
        self.assertEqual(self.run_it()[0], 1)  # nothing is written yet
        self.run_it("--write")
        self.guide("orca-bots-alpha", PLAIN.replace("Do a thing when someone", "Do one thing when someone"))
        self.assertEqual(self.run_it()[0], 1)
        self.run_it("--write")
        self.assertEqual(self.run_it()[0], 0)
        # release-please bumps the version in package.json and in each SKILL.md, and the two stay equal.
        (self.root / "package.json").write_text(json.dumps({"version": "2.0.0"}))
        self.assertEqual(self.run_it()[0], 1)
        path = self.root / "skills" / "orca-bots-alpha" / "SKILL.md"
        path.write_text(path.read_text().replace("version: 1.2.3 #", "version: 2.0.0 #"))
        self.assertEqual(self.run_it()[0], 0)

    def test_a_skill_folder_with_no_guide_is_refused(self):
        self.run_it("--write")
        stray = self.root / "skills" / "orca-bots-gamma"
        stray.mkdir()
        (stray / "SKILL.md").write_text("---\nname: orca-bots-gamma\n---\n")
        for args in ((), ("--write",)):
            code, _, err = self.run_it(*args)
            self.assertEqual(code, 1, args)
            self.assertIn("skills/orca-bots-gamma/SKILL.md has no guide in skill-guides/", err)

    def test_a_guide_that_is_not_well_formed_is_refused_and_named(self):
        for name, text, want in (
            ("no frontmatter", "# Alpha\n", "does not start with a frontmatter"),
            ("another name", PLAIN.replace("name: orca-bots-alpha", "name: orca-bots-other"), "is not the file's name, 'orca-bots-alpha'"),
            ("no summary", PLAIN.replace("summary: Do a thing\n", ""), "has no summary"),
            ("no description", PLAIN.replace('description: >-\n  Do a thing when someone asks for it. Trigger on: "do it".\n', ""), "has no description"),
            ("a key that is not known", PLAIN.replace("summary:", "version: 1.0.0\nsummary:"), "the frontmatter key version is not one of"),
            ("a key twice", PLAIN.replace("summary:", "name: orca-bots-alpha\nsummary:"), "has name twice"),
            ("a line under no key", PLAIN.replace("name: orca-bots-alpha", "  - x\nname: orca-bots-alpha"), "starts no key and continues none"),
            ("tools that are no list", PLAIN.replace("---\n\n# Alpha", "allowed-tools: Bash(ls)\n---\n\n# Alpha"), "allowed-tools is a list"),
            ("a tool that YAML would cut", PLAIN.replace("---\n\n# Alpha", "allowed-tools:\n  - Bash(gh pr view #1)\n---\n\n# Alpha"), "a text that YAML reads as it is written"),
            ("a hint with no quotes", PLAIN.replace("---\n\n# Alpha", "argument-hint: [a PR]\n---\n\n# Alpha"), "is not one text in double quotes"),
            ("Windows line ends", PLAIN.replace("\n", "\r\n"), "holds a carriage return"),
            ("no heading", PLAIN.replace("# Alpha\n", "Alpha\n"), "has no heading"),
        ):
            self.guide("orca-bots-alpha", text)
            code, out, err = self.run_it("--write")
            self.assertEqual((code, out), (2, ""), name)
            self.assertIn("skill-guides/orca-bots-alpha.md", err, name)
            self.assertIn(want, err, name)
            self.assertFalse((self.root / "skills" / "orca-bots-alpha").exists(), name)

    def test_the_script_and_the_binary_read_the_same_guides(self):
        """internal/skills/testdata/guides.json lists guide files, well formed and not. The Go reader of
        internal/skills has a test on the same list, so the two accept and refuse the same files."""
        cases = json.loads((ROOT / "internal" / "skills" / "testdata" / "guides.json").read_text())
        self.assertGreaterEqual(len(cases), 40)
        for case in cases:
            try:
                fields, _, title = skill_stubs.parse_guide(case["text"], "skill-guides/orca-bots-alpha.md")
            except skill_stubs.Refused as refusal:
                self.assertFalse(case["ok"], f'{case["case"]}: {refusal}')
                self.assertTrue(str(refusal).startswith("skill-guides/orca-bots-alpha.md: "), case["case"])
                continue
            self.assertTrue(case["ok"], case["case"])
            self.assertEqual((fields["name"], title), (["name: orca-bots-alpha"], "Alpha"), case["case"])

    def test_a_stubs_title_is_the_first_heading_that_is_no_line_of_a_command(self):
        self.guide("orca-bots-alpha", PLAIN.replace("# Alpha\n", "```sh\n# list the files\nls\n```\n\n# Alpha\n"))
        self.assertEqual(self.run_it("--write")[0], 0)
        self.assertIn("\n# Alpha\n", self.stub("orca-bots-alpha"))
        self.assertNotIn("# list the files", self.stub("orca-bots-alpha"))

    def test_the_stubs_text_must_hold_its_five_blocks(self):
        path = self.root / "skill-stubs" / "stub.md"
        whole = path.read_text()
        path.write_text(whole.replace("<!-- block: root -->\n", ""))
        code, _, err = self.run_it("--write")
        self.assertEqual(code, 2)
        self.assertIn("skill-stubs/stub.md: the blocks are", err)
        path.write_text(whole + "<!-- block: root -->\nagain\n")
        self.assertIn("the block root is there twice", self.run_it()[2])

    def test_the_stubs_of_this_repository_are_what_the_script_writes(self):
        out, err = io.StringIO(), io.StringIO()
        with redirect_stdout(out), redirect_stderr(err):
            code = skill_stubs.main([])
        self.assertEqual((code, err.getvalue()), (0, ""))
        self.assertRegex(out.getvalue(), r"^skill-stubs: OK \(\d+ stubs\)\n$")


if __name__ == "__main__":
    unittest.main()
