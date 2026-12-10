# Guide files, well formed and not

`guides.json` is a list of guide files, each as the text of `skill-guides/orca-bots-alpha.md`, with whether it is well formed.

Two programs read a guide's frontmatter, and neither uses a YAML library: `internal/skills/skills.go`, for the binary, and `scripts/skill_stubs.py`, which writes each skill's `SKILL.md`. They MUST accept and refuse the same files. A test of each one reads this list, so a rule that one of them gains and the other lacks fails a test.

To add a case, add an object with `case`, `ok` and `text`, and run both tests: `go test ./internal/skills/` and `python3 -m unittest tests/skill_stubs_test.py`.
