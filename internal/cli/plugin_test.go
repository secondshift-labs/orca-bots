package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/secondshift-labs/orca-bots/internal/bots"
)

// The binary and the plugin carry one version, so a skill MUST NOT name a command or a flag that the binary
// lacks. This test reads the plugin's text, and each bot's texts, for every use of the orca-bots command. It is
// gadfly's test of the same name.

// pluginFiles returns the text that an agent reads: each skill's SKILL.md and its guide, and each bot's texts,
// which a bot reads at each run. A skill's steps are in its guide, which the binary prints, so a guide that
// names a command which the binary lacks is the worst case of all.
func pluginFiles(t *testing.T) []string {
	t.Helper()
	root := filepath.Join("..", "..")
	var files []string
	for _, pattern := range []string{"skills/*/SKILL.md", "skill-guides/*.md", "internal/bots/*/*.md"} {
		found, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil {
			t.Fatal(err)
		}
		if len(found) == 0 {
			t.Fatalf("no file matches %s; the plugin's layout changed and this test must follow it", pattern)
		}
		for _, f := range found {
			if info, err := os.Stat(f); err == nil && !info.IsDir() {
				files = append(files, f)
			}
		}
	}
	return files
}

var codeSpan = regexp.MustCompile("`([^`\n]+)`")

// fencedCommand matches a line of a fenced block that runs orca-bots: the command alone, or the command after a
// shell prompt, inside a substitution that a variable is set from, or after variables that are set for it,
// which a usage line can show in brackets.
var fencedCommand = regexp.MustCompile(`^(?:\$ |[A-Z_][A-Z0-9_]*=\$\(|\[[A-Z_][A-Z0-9_]*=[^\]]*\] |(?:[A-Z_][A-Z0-9_]*=\S+ )+)?(orca-bots .*)$`)

// commandTexts returns each code span that starts with "orca-bots ", and each command of a fenced block that
// runs orca-bots. A bot's text names the binary as {{orcaBots}}, which is filled in with its full path, and a
// guide names any bot as <bot>, which the first bot stands in for here. A command of a block can run over several lines, each but the last with a backslash at its
// end, and it is returned as one line.
func commandTexts(markdown string) []string {
	markdown = strings.ReplaceAll(markdown, "{{orcaBots}}", "orca-bots")
	markdown = strings.ReplaceAll(markdown, "orca-bots <bot>", "orca-bots "+bots.All()[0].ID)
	var texts []string
	fenced, pending := false, ""
	for _, line := range strings.Split(markdown, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced, pending = !fenced, ""
			continue
		}
		if fenced {
			if rest, more := strings.CutSuffix(trimmed, "\\"); more {
				pending += strings.TrimSpace(rest) + " "
				continue
			}
			whole := pending + trimmed
			pending = ""
			if m := fencedCommand.FindStringSubmatch(whole); m != nil {
				text := m[1]
				if strings.Contains(whole[:len(whole)-len(text)], "$(") {
					text = strings.TrimSuffix(text, ")")
				}
				texts = append(texts, text)
			}
			continue
		}
		for _, m := range codeSpan.FindAllStringSubmatch(line, -1) {
			if strings.HasPrefix(m[1], "orca-bots ") {
				texts = append(texts, m[1])
			}
		}
	}
	return texts
}

// checkCommandText requires that the text names orca-bots and a command of the tree, and that each --flag after
// the command exists on it. A text with no command is the first command itself, which is right only with one
// of its own flags, as in `orca-bots --help`. A flag can stand in the brackets of a usage line, as in
// `orca-bots update [--check | --plugins]`.
func checkCommandText(root *cobra.Command, text string) error {
	words := strings.Fields(text)
	for i, word := range words {
		words[i] = strings.TrimRight(strings.TrimLeft(word, "["), "]")
	}
	if len(words) == 0 || words[0] != root.Name() {
		return fmt.Errorf("%q does not start with %s", text, root.Name())
	}
	cmd, depth := root, 1
	for depth < len(words) {
		var next *cobra.Command
		for _, sub := range cmd.Commands() {
			if sub.Name() == words[depth] || sub.HasAlias(words[depth]) {
				next = sub
				break
			}
		}
		if next == nil {
			break
		}
		cmd, depth = next, depth+1
	}
	cmd.InitDefaultHelpFlag()
	cmd.InitDefaultVersionFlag()
	flags := 0
	for _, word := range words[depth:] {
		if !strings.HasPrefix(word, "--") || word == "--" {
			continue
		}
		name, _, _ := strings.Cut(strings.TrimPrefix(word, "--"), "=")
		name = strings.TrimRight(name, ".,;:)")
		if cmd.Flag(name) == nil {
			return fmt.Errorf("%q passes --%s, which `%s` does not have", text, name, cmd.CommandPath())
		}
		flags++
	}
	if cmd == root && flags == 0 {
		return fmt.Errorf("%q names no command of orca-bots", text)
	}
	return nil
}

func TestThePluginNamesOnlyCommandsAndFlagsThatExist(t *testing.T) {
	root := newRoot(Deps{})
	for _, file := range pluginFiles(t) {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range commandTexts(string(b)) {
			if err := checkCommandText(root, text); err != nil {
				t.Errorf("%s: %v", file, err)
			}
		}
	}
}

func TestCommandTextsFindsSpansAndFencedLines(t *testing.T) {
	markdown := strings.Join([]string{
		"Run `orca-bots doctor` first, then `orca-bots doctor --for gadfly-review`.",
		"The skill `orca-bots-cli` is not a command, and neither is `orca-bots`.",
		"A bot's text runs `{{orcaBots}} gadfly-review setup`, and a guide names `orca-bots <bot> status`.",
		"```",
		"  orca-bots settings set update.auto false",
		"echo orca-bots doctor",
		"$ orca-bots update --check",
		"VERSION=$(orca-bots --version)",
		"ORCA_BOTS_INSTALL_DIR=/opt orca-bots update",
		"orca-bots settings set gadfly-review.precheckPath \\",
		"  /opt/a /opt/b",
		// What a command printed is no command.
		"ok    orca  orca is on PATH",
		"```",
		"A line that starts with orca-bots doctor outside a block is prose.",
	}, "\n")
	want := []string{"orca-bots doctor", "orca-bots doctor --for gadfly-review", "orca-bots gadfly-review setup", "orca-bots gadfly-review status",
		"orca-bots settings set update.auto false", "orca-bots update --check", "orca-bots --version", "orca-bots update",
		"orca-bots settings set gadfly-review.precheckPath /opt/a /opt/b"}
	got := commandTexts(markdown)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("texts = %q, want %q", got, want)
	}
}

func TestCheckCommandText(t *testing.T) {
	root := newRoot(Deps{})
	for _, ok := range []string{
		"orca-bots doctor",
		"orca-bots doctor --for <bot>",
		"orca-bots doctor --for=gadfly-review",
		"orca-bots --help",
		"orca-bots --version",
		"orca-bots <command> --help",
		"orca-bots update [--check | --plugins]",
		"orca-bots gadfly-review print sweep",
		"orca-bots settings --format json",
	} {
		if err := checkCommandText(root, ok); err != nil {
			t.Errorf("%v", err)
		}
	}
	for text, want := range map[string]string{
		"orca-bots nope":                 "names no command",
		"orca-bots <command>":            "names no command",
		"orca-bots 1.2.0":                "names no command",
		"orca-bots --nope":               "passes --nope",
		"orca-bots update [--nope]":      "passes --nope",
		"orca-bots doctor --fix":         "passes --fix",
		"orca-bots gadfly-review --list": "passes --list",
	} {
		err := checkCommandText(root, text)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want one that says %q", text, err, want)
		}
	}
}
