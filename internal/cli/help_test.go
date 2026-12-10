package cli

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/secondshift-labs/orca-bots/internal/style"
)

// The help of every command has one shape, made to be scanned: the command, a usage line, one sentence, and
// short lists. These tests hold the shape, and two whole pages.

const rootHelp = `orca-bots

Usage: orca-bots <command> [options]

Set up and keep the Orca bots of secondshift-labs

Setup:
  doctor          Check what this machine is missing for each bot
  settings        Show each setting, its value and where the value came from
  settings set    Set one key in the settings file
  settings unset  Remove one key from the settings file
  update          Install the latest release of orca-bots and its plugin
  completion      Print the script that completes orca-bots' commands in your shell

Bots:
  bots                    List the bots that this orca-bots manages
  gadfly-review status    Show the bot, its automations, and how often a precheck skipped a run
  gadfly-review setup     Create the bot's automations, turned off, and the Orca project that its work nests under
  gadfly-review update    Rewrite an automation's prompt and precheck to what this orca-bots writes
  gadfly-review print     Print the steps that an automation follows, or how to make the bot
  gadfly-review precheck  Decide whether a scheduled run of an automation goes ahead
  gadfly-review image     Write the bot's image to a file, to give your bot in Orca

Skills:
  skills list  List the guides that this orca-bots carries
  skills get   Print a skill's guide as Markdown

Options:
  --version  Show orca-bots' version
  --help     Show this help message

Notes:
  Run orca-bots doctor first. It says what this machine is missing, and how to mend each gap.
  Each bot is a command of its own: orca-bots <bot> status, setup, update and print.
  orca-bots skills get orca-bots-cli prints a guide that describes each command at length.

Run ` + "`orca-bots <command> --help`" + ` for command-specific usage.
`

const printHelp = `orca-bots gadfly-review print

Usage: orca-bots gadfly-review print <sweep|daily|setup>

Print the steps that an automation follows, or how to make the bot

Options:
  --help  Show this help message

Notes:
  Each automation's prompt tells the bot to run this command and to follow what it prints.
  setup says how to make the bot in Orca. Each text holds the settings' values and this orca-bots' full path.

Examples:
  orca-bots gadfly-review print sweep
`

func TestTheHelpOfTheFirstCommandListsEveryCommandUnderItsGroup(t *testing.T) {
	// No command, --help and the help command all print the same page, on stdout, with status 0.
	for _, args := range [][]string{nil, {"--help"}, {"-h"}, {"help"}} {
		out, errOut, status := orcaBots(t, Deps{}, args...)
		if out != rootHelp || errOut != "" || status != 0 {
			t.Errorf("orca-bots %q: status %d, stderr %q\n%s", args, status, errOut, out)
		}
	}
}

func TestTheHelpOfACommandIsItsUsageItsListsAndItsNotes(t *testing.T) {
	for _, args := range [][]string{{"gadfly-review", "print", "--help"}, {"gadfly-review", "print", "-h"}, {"help", "gadfly-review", "print"}} {
		out, errOut, status := orcaBots(t, Deps{}, args...)
		if out != printHelp || errOut != "" || status != 0 {
			t.Errorf("orca-bots %q: status %d, stderr %q\n%s", args, status, errOut, out)
		}
	}
}

// everyCommand lists the first command and each command under it that a person can run.
func everyCommand(cmd *cobra.Command) []*cobra.Command {
	all := []*cobra.Command{cmd}
	for _, sub := range cmd.Commands() {
		if sub.IsAvailableCommand() && sub.Name() != "help" {
			all = append(all, everyCommand(sub)...)
		}
	}
	return all
}

func TestEveryCommandsHelpHasTheOneShape(t *testing.T) {
	commands := everyCommand(newRoot(Deps{}))
	if len(commands) < 15 {
		t.Fatalf("found %d commands, and orca-bots has more", len(commands))
	}
	for _, cmd := range commands {
		path := strings.Fields(cmd.CommandPath())[1:]
		t.Run(cmd.CommandPath(), func(t *testing.T) {
			out, errOut, status := orcaBots(t, Deps{}, append(path, "--help")...)
			if status != 0 || errOut != "" {
				t.Fatalf("status %d, stderr %q", status, errOut)
			}
			lines := strings.Split(out, "\n")
			// The command, a blank line, the usage, a blank line, and one sentence with no full stop.
			if lines[0] != cmd.CommandPath() || lines[1] != "" || !strings.HasPrefix(lines[2], "Usage: "+cmd.CommandPath()) {
				t.Errorf("the page starts:\n%s", strings.Join(lines[:4], "\n"))
			}
			if !strings.Contains(out, "\n\n"+cmd.Short+"\n\n") || strings.HasSuffix(cmd.Short, ".") || cmd.Short == "" {
				t.Errorf("the one sentence %q is not on a line of its own, or ends with a full stop", cmd.Short)
			}
			if !strings.Contains(out, "\nOptions:\n") || !strings.Contains(out, "  --help ") {
				t.Errorf("the page has no options, or no --help among them:\n%s", out)
			}
			// A page is made to be scanned in a terminal: no line runs past its edge, and none ends in a space.
			for _, line := range lines {
				if len(line) > 118 {
					t.Errorf("%d columns: %s", len(line), line)
				}
				if strings.HasSuffix(line, " ") {
					t.Errorf("the line %q ends with a space", line)
				}
			}
			// Each line under Options is a flag and what it does, which starts with a capital, as a sentence does.
			_, options, _ := strings.Cut(out, "\nOptions:\n")
			options, _, _ = strings.Cut(options, "\n\n")
			for _, line := range strings.Split(strings.TrimRight(options, "\n"), "\n") {
				if !strings.HasPrefix(line, "  --") {
					t.Errorf("the line %q under Options names no flag", line)
					continue
				}
				_, text, found := strings.Cut(strings.TrimSpace(line), "  ")
				text = strings.TrimSpace(text)
				if !found || text == "" || text[0] < 'A' || text[0] > 'Z' {
					t.Errorf("the option %q has no text that starts with a capital", line)
				}
			}
			// No word of cobra's own page is left.
			for _, old := range []string{"Available Commands:", "Flags:", "[flags]", "[command]", "help for "} {
				if strings.Contains(out, old) {
					t.Errorf("the page holds %q, which is cobra's wording", old)
				}
			}
			// Without a terminal the page is plain text.
			if strings.Contains(out, "\x1b") {
				t.Error("the page holds an escape sequence with no terminal")
			}
		})
	}
}

func TestTheHelpShowsAFlagsValueAndLeavesOutAHiddenFlag(t *testing.T) {
	out, _, _ := orcaBots(t, Deps{}, "doctor", "--help")
	for _, want := range []string{
		"Usage: orca-bots doctor [--for <bot>]\n",
		"  --for <bot>  Run only Orca's checks and one bot's\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the help of doctor lacks %q:\n%s", want, out)
		}
	}
	// The flag that only an update starts the new binary with is not for a person.
	if out, _, _ = orcaBots(t, Deps{}, "update", "--help"); strings.Contains(out, "finish") || !strings.Contains(out, "Usage: orca-bots update [--check] [--plugins]\n") {
		t.Errorf("the help of update:\n%s", out)
	}
	// A command with words of its own shows them in its usage, and a command with none under it has no
	// list of commands and no last line about them.
	out, _, _ = orcaBots(t, Deps{}, "settings", "set", "--help")
	if !strings.Contains(out, "Usage: orca-bots settings set <key> [value...]\n") || strings.Contains(out, "Commands:") || strings.Contains(out, "command-specific") {
		t.Errorf("the help of settings set:\n%s", out)
	}
}

func TestTheHelpsHeadingsAreBoldOnATerminal(t *testing.T) {
	deps := Deps{StdoutIsTerminal: onTerminal, LookupEnv: func(name string) (string, bool) {
		if name == "TERM" {
			return "xterm-256color", true
		}
		return "", false
	}}
	out, _, _ := orcaBots(t, deps, "gadfly-review", "print", "--help")
	if !strings.Contains(out, "\x1b[") {
		t.Fatalf("the page has no color on a terminal:\n%q", out)
	}
	// The color changes no text.
	if got := style.Strip(out); got != printHelp {
		t.Errorf("without its color the page differs:\n%s", got)
	}
}
