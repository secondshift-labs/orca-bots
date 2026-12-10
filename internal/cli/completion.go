package cli

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/secondshift-labs/orca-bots/internal/settings"
	"github.com/secondshift-labs/orca-bots/internal/skills"
)

// Shell completion. `orca-bots completion <shell>` prints a script that cobra writes. Once a shell has loaded
// it, the shell asks this binary what can follow the words that are typed, through cobra's own hidden
// command, `orca-bots __complete`. So the script holds no list of commands, and it stays right when orca-bots
// gets a new command or a new bot.

// shells are the shells that cobra writes a script for.
var shells = []string{"bash", "zsh", "fish", "powershell"}

const completionNotes = `Load the script when your shell starts. It asks this orca-bots what can follow, so it needs no update.
bash: source <(orca-bots completion bash), with the bash-completion package installed
bash 3.2, which macOS ships: eval "$(orca-bots completion bash)", with the same package
zsh: source <(orca-bots completion zsh), after compinit has run
fish: orca-bots completion fish | source
powershell: orca-bots completion powershell | Out-String | Invoke-Expression`

func newCompletion(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:     "completion <" + strings.Join(shells, "|") + ">",
		Short:   "Print the script that completes orca-bots' commands in your shell",
		Long:    completionNotes,
		Example: "orca-bots completion zsh\nsource <(orca-bots completion zsh)",
		// A shell reads the script each time it starts. A look for a newer release there would read the
		// settings and could call GitHub, once for every new terminal.
		Annotations:       map[string]string{noNotice: "true", noUpdate: "true"},
		ValidArgsFunction: words(shells...),
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 || !slices.Contains(shells, args[0]) {
				return usage("completion takes the name of one shell: " + strings.Join(shells, ", "))
			}
			return nil
		},
		RunE: run(func(cmd *cobra.Command, args []string) error {
			root := cmd.Root()
			switch args[0] {
			case "bash":
				return root.GenBashCompletionV2(deps.Stdout, true)
			case "zsh":
				return root.GenZshCompletion(deps.Stdout)
			case "fish":
				return root.GenFishCompletion(deps.Stdout, true)
			}
			return root.GenPowerShellCompletionWithDesc(deps.Stdout)
		}),
	}
}

// completing reports whether a command is one of the two that cobra adds to answer a shell. Neither is a
// command that a person runs, and a shell calls one at each press of the tab key.
func completing(cmd *cobra.Command) bool {
	return cmd.Name() == cobra.ShellCompRequestCmd || cmd.Name() == cobra.ShellCompNoDescRequestCmd
}

// complete is what a command offers after its own name: the candidates, each as a word, or as a word, a tab
// and what the word means.
type complete = func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective)

// starting keeps the candidates that start with what is typed so far.
func starting(candidates []string, typed string) []string {
	var kept []string
	for _, c := range candidates {
		if strings.HasPrefix(c, typed) {
			kept = append(kept, c)
		}
	}
	return kept
}

// words offers a fixed list for a command's first word, and nothing after it. No file is ever offered.
func words(list ...string) complete {
	return func(_ *cobra.Command, args []string, typed string) ([]string, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return starting(list, typed), cobra.ShellCompDirectiveNoFileComp
	}
}

// skillNames offers the name of each guide that the binary carries, with its summary.
func skillNames(_ *cobra.Command, args []string, typed string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	guides, err := skills.All()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	names := make([]string, 0, len(guides))
	for _, g := range guides {
		names = append(names, g.Name+"\t"+g.Summary)
	}
	return starting(names, typed), cobra.ShellCompDirectiveNoFileComp
}

// settingKeys offers each setting's path for a command's first word, with what the setting is. The words
// after the key are its value: one of its choices, true or false, a folder, or else anything, so no file.
func (d Deps) settingKeys(cmd *cobra.Command, args []string, typed string) ([]string, cobra.ShellCompDirective) {
	table := d.table()
	if len(args) > 0 {
		key, known := table.Find(args[0])
		// unset takes the key alone, and a list key takes each choice once.
		switch {
		case !known || cmd.Name() == "unset":
			return nil, cobra.ShellCompDirectiveNoFileComp
		case len(key.Choices) > 0 && key.Kind == settings.List:
			left := slices.DeleteFunc(slices.Clone(key.Choices), func(c string) bool { return slices.Contains(args[1:], c) })
			return starting(left, typed), cobra.ShellCompDirectiveNoFileComp
		case len(args) > 1 && key.Kind != settings.List:
			return nil, cobra.ShellCompDirectiveNoFileComp
		case len(key.Choices) > 0:
			return starting(key.Choices, typed), cobra.ShellCompDirectiveNoFileComp
		case key.Kind == settings.Bool:
			return starting([]string{"true", "false"}, typed), cobra.ShellCompDirectiveNoFileComp
		case key.Folder:
			return nil, cobra.ShellCompDirectiveFilterDirs
		}
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	keys := make([]string, 0, len(table))
	for _, k := range table {
		keys = append(keys, k.Path+"\t"+k.Help)
	}
	return starting(keys, typed), cobra.ShellCompDirectiveNoFileComp
}

// completes gives every command of the tree an answer for the shell. A command that sets none gets the one
// that offers nothing, where cobra's own would offer the files of the working folder to a command that
// takes no file. The values of the flags that are one of a fixed few are set here too, beside each other.
func completes(root *cobra.Command, deps Deps) {
	fixed := map[string]map[string][]string{
		"orca-bots doctor":   {"for": botIDs(deps.bots())},
		"orca-bots settings": {"format": settingsFormats},
	}
	var walk func(cmd *cobra.Command)
	walk = func(cmd *cobra.Command) {
		if cmd.ValidArgsFunction == nil && len(cmd.ValidArgs) == 0 {
			cmd.ValidArgsFunction = cobra.NoFileCompletions
		}
		for flag, values := range fixed[cmd.CommandPath()] {
			_ = cmd.RegisterFlagCompletionFunc(flag, cobra.FixedCompletions(values, cobra.ShellCompDirectiveNoFileComp))
		}
		for _, sub := range cmd.Commands() {
			walk(sub)
		}
	}
	walk(root)
}
