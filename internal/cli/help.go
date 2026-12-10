package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Every command's help has one shape, which is the one that Orca's command-line program uses, and gadfly's: the
// command, a usage line, one sentence, and then short lists. It is made to be scanned. What a command does at
// length is in the guide of the skill orca-bots-cli, which `orca-bots skills get orca-bots-cli` prints.
//
//	orca-bots settings
//
//	Usage: orca-bots settings [--format <text|json>]
//	       orca-bots settings <command> [options]
//
//	Show each setting, its value and where the value came from
//
//	Commands:
//	  set    Set one key in the settings file
//	  unset  Remove one key from the settings file
//
//	Options:
//	  --format <text|json>  Print text to read, or JSON for another program (default: text)
//	  --help                Show this help message
//
//	Notes:
//	  A value comes from the settings file, then a default that a bot reads elsewhere, then the built-in value.
//
//	Run `orca-bots settings <command> --help` for command-specific usage.
//
// A command gives the lists their text: Short is the sentence, Long holds the notes, one to a line, and each
// flag's usage is its line under Options.

// placeholder is the annotation that names a flag's value in the help, as in --for <name>.
const placeholder = "orca_bots_placeholder"

// holdsCommands is the annotation of a command that only holds other commands. It can run, so that a word which
// names none of them is a usage error, and its help shows it as the commands that it holds.
const holdsCommands = "orca_bots_holds_commands"

// required is the annotation of a flag that a command cannot run without. The usage line shows such a flag
// with no brackets around it.
const required = "orca_bots_required"

// callable reports whether a command does something when it is called with no command under it.
func callable(cmd *cobra.Command) bool {
	return cmd.Runnable() && cmd.Annotations[holdsCommands] == ""
}

// names gives a flag's value a name for the help. A flag with no name there is shown as <value>.
func names(flags *pflag.FlagSet, flag, value string) {
	_ = flags.SetAnnotation(flag, placeholder, []string{value})
}

// flagForm writes a flag as the help shows it: --fix for one that is on or off, --for <name> for one that
// takes a value.
func flagForm(f *pflag.Flag) string {
	if f.Value.Type() == "bool" {
		return "--" + f.Name
	}
	value := "value"
	if named := f.Annotations[placeholder]; len(named) == 1 {
		value = named[0]
	}
	return "--" + f.Name + " <" + value + ">"
}

// shown lists a command's own flags that the help shows, in the order that they were added.
func shown(cmd *cobra.Command) []*pflag.Flag {
	var flags []*pflag.Flag
	cmd.Flags().SortFlags = false
	local := cmd.LocalFlags()
	local.SortFlags = false
	local.VisitAll(func(f *pflag.Flag) {
		if !f.Hidden && f.Name != "help" && f.Name != "version" {
			flags = append(flags, f)
		}
	})
	return flags
}

// subcommands lists the commands under one that the help shows, each with its own, by the words that follow
// the first command's name: preflight, or profile list.
func subcommands(cmd *cobra.Command, prefix string) [][2]string {
	var rows [][2]string
	for _, sub := range cmd.Commands() {
		if !sub.IsAvailableCommand() || sub.Name() == "help" {
			continue
		}
		name := prefix + sub.Name()
		if callable(sub) {
			rows = append(rows, [2]string{name, sub.Short})
		}
		rows = append(rows, subcommands(sub, name+" ")...)
	}
	return rows
}

// usageLines are the forms that a command is called in: its own, with its words and flags, and the form that
// names a command under it.
func usageLines(cmd *cobra.Command) []string {
	path := cmd.CommandPath()
	var lines []string
	if callable(cmd) && cmd.HasParent() {
		line := path + strings.TrimPrefix(cmd.Use, cmd.Name())
		for _, f := range shown(cmd) {
			form := flagForm(f)
			if len(f.Annotations[required]) == 0 {
				form = "[" + form + "]"
			}
			if strings.HasSuffix(f.Value.Type(), "Array") || strings.HasSuffix(f.Value.Type(), "Slice") {
				form += "..."
			}
			line += " " + form
		}
		lines = append(lines, line)
	}
	if cmd.HasAvailableSubCommands() {
		lines = append(lines, path+" <command> [options]")
	}
	return lines
}

// table writes rows of two columns, with the second one lined up.
func table(b *strings.Builder, rows [][2]string) {
	width := 0
	for _, r := range rows {
		width = max(width, len(r[0]))
	}
	for _, r := range rows {
		fmt.Fprintf(b, "  %-*s  %s\n", width, r[0], r[1])
	}
}

// help writes a command's help.
func (d Deps) help(cmd *cobra.Command) {
	st := d.styleFor(d.StdoutIsTerminal)
	heading := func(text string) string { return st.Paint(st.Bold, text) }
	var b strings.Builder
	path := cmd.CommandPath()

	b.WriteString(heading(path) + "\n\n")
	for i, line := range usageLines(cmd) {
		if i == 0 {
			b.WriteString(heading("Usage:") + " " + line + "\n")
		} else {
			b.WriteString("       " + line + "\n")
		}
	}
	b.WriteString("\n" + cmd.Short + "\n")

	// The first command lists every command under a heading for its group. Any other lists its own.
	if groups := cmd.Groups(); len(groups) > 0 {
		for _, g := range groups {
			var rows [][2]string
			for _, sub := range cmd.Commands() {
				if sub.GroupID != g.ID || !sub.IsAvailableCommand() {
					continue
				}
				if callable(sub) {
					rows = append(rows, [2]string{sub.Name(), sub.Short})
				}
				rows = append(rows, subcommands(sub, sub.Name()+" ")...)
			}
			if len(rows) > 0 {
				b.WriteString("\n" + heading(g.Title) + "\n")
				table(&b, rows)
			}
		}
	} else if rows := subcommands(cmd, ""); len(rows) > 0 {
		b.WriteString("\n" + heading("Commands:") + "\n")
		table(&b, rows)
	}

	var options [][2]string
	for _, f := range shown(cmd) {
		usage := f.Usage
		if len(f.Annotations[required]) > 0 {
			usage += " (required)"
		}
		// A value that a flag has when it is not given is worth a word. No value, and off, are not.
		if f.DefValue != "" && f.DefValue != "false" && f.DefValue != "[]" {
			usage += " (default: " + f.DefValue + ")"
		}
		options = append(options, [2]string{flagForm(f), usage})
	}
	if !cmd.HasParent() {
		options = append(options, [2]string{"--version", "Show orca-bots' version"})
	}
	options = append(options, [2]string{"--help", "Show this help message"})
	b.WriteString("\n" + heading("Options:") + "\n")
	table(&b, options)

	if notes := strings.TrimSpace(cmd.Long); notes != "" {
		b.WriteString("\n" + heading("Notes:") + "\n")
		for _, line := range strings.Split(notes, "\n") {
			b.WriteString(strings.TrimRight("  "+line, " ") + "\n")
		}
	}
	if examples := strings.TrimSpace(cmd.Example); examples != "" {
		b.WriteString("\n" + heading("Examples:") + "\n")
		for _, line := range strings.Split(examples, "\n") {
			b.WriteString(strings.TrimRight("  "+line, " ") + "\n")
		}
	}
	if cmd.HasAvailableSubCommands() {
		b.WriteString("\nRun `" + path + " <command> --help` for command-specific usage.\n")
	}
	_, _ = fmt.Fprint(cmd.OutOrStdout(), b.String())
}
