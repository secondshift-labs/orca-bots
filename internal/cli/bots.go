package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/secondshift-labs/orca-bots/internal/bot"
	"github.com/secondshift-labs/orca-bots/internal/update"
)

// botEnv is what the bot commands read from the process.
func (d Deps) botEnv() bot.Env {
	return bot.Env{
		Run: d.Run, Settings: d.settingsEnv(), Out: d.Stdout, Err: d.Stderr, Executable: d.Executable,
		Version: d.version(), IsRelease: update.IsRelease,
		// A daily precheck runs when a newer orca-bots is there to install. A build from a clone has none:
		// `orca-bots update` refuses it, so the run could only report that refusal, day after day.
		UpdateDue: func(ctx context.Context) (bool, error) {
			if !update.IsRelease(d.version()) {
				return false, nil
			}
			due, err := update.Check(ctx, d.updateEnv())
			return due.Install, err
		},
	}
}

// botError gives a kind to an error of the bot package: a refusal and defaults that cannot be read exit 1 with
// their two lines, a setting that cannot be read is the settings' own error, and anything else is a fault.
func botError(err error) error {
	var refusal *bot.Refusal
	if errors.As(err, &refusal) {
		return refused(refusal.Msg, refusal.Fix)
	}
	var unreadable *bot.DefaultsUnreadable
	if errors.As(err, &unreadable) {
		return refused(unreadable.Msg, unreadable.Fix)
	}
	return settingsError(err)
}

func newBots(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "bots",
		Short: "List the bots that this orca-bots manages",
		Long: `Each bot is a command of its own, under its id.
It only reads this binary: it asks Orca nothing.`,
		Args: cobra.NoArgs,
		RunE: run(func(*cobra.Command, []string) error {
			width := 0
			for _, s := range deps.bots() {
				width = max(width, len(s.ID))
			}
			for _, s := range deps.bots() {
				kinds := strings.Join(s.Kinds(), ", ")
				if _, err := fmt.Fprintf(deps.Stdout, "%-*s  %s (automations: %s)\n", width, s.ID, s.Summary, kinds); err != nil {
					return err
				}
			}
			return nil
		}),
	}
}

// botCommands makes one command for each bot, named by its id, with the commands that every bot has.
func botCommands(deps Deps) []*cobra.Command {
	var out []*cobra.Command
	for _, s := range deps.bots() {
		out = append(out, newBot(deps, s))
	}
	return out
}

func newBot(deps Deps, s *bot.Spec) *cobra.Command {
	id := s.ID
	kinds := s.Kinds()
	texts := s.Texts()
	notes := s.Notes + `
Orca makes a bot only from its own app, so that step is yours: orca-bots ` + id + ` print setup says how.
orca-bots never changes a schedule, turns an automation on or off, or touches the bot's own files.
Exits 0 when done, 1 for a refusal, such as a bot that is not there, 2 for wrong arguments, and 3 for a fault.`
	cmd := &cobra.Command{
		Use:     id,
		Short:   s.Summary,
		Long:    strings.TrimSpace(notes),
		Example: "orca-bots " + id + " print setup\norca-bots " + id + " setup\norca-bots " + id + " status",
		// The command holds the bot's commands and does nothing itself. With a rule for its words and a
		// function to run, a word that names no command is a usage error, and not a help page with status 0.
		Annotations: map[string]string{holdsCommands: "true"},
		Args:        cobra.NoArgs,
		RunE:        func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "status",
			Short: "Show the bot, its automations, and how often a precheck skipped a run",
			Long: `It only reads. For each automation it says whether it is on, and whether its prompt and precheck are current.
It names a program that is no longer where a precheck looks for it.`,
			Args: cobra.NoArgs,
			RunE: run(func(cmd *cobra.Command, _ []string) error {
				return botError(bot.Status(cmd.Context(), s, deps.botEnv()))
			}),
		},
		&cobra.Command{
			Use:   "setup",
			Short: "Create the bot's automations, turned off, and the Orca project that its work nests under",
			Long: `It finds the bot by the name of the setting ` + id + `.name.
With no such bot it prints how to make one, and exits 1.
It can run again: what it finds, it leaves as it is. You turn each automation on in Orca.`,
			Args: cobra.NoArgs,
			RunE: run(func(cmd *cobra.Command, _ []string) error {
				return botError(bot.Setup(cmd.Context(), s, deps.botEnv()))
			}),
		},
		&cobra.Command{
			Use:   "update",
			Short: "Rewrite an automation's prompt and precheck to what this orca-bots writes",
			Long: `It prints the old value of each one that it replaces, and keeps an old prompt of several lines in a file.
It rewrites the precheck's time limit too. orca-bots update runs it as its last step.
With no Orca, no bot or no automation it changes nothing, says which of them it is, and exits 0.`,
			Args: cobra.NoArgs,
			RunE: run(func(cmd *cobra.Command, _ []string) error {
				done, err := bot.Update(cmd.Context(), s, deps.botEnv())
				if err != nil {
					return botError(err)
				}
				return deps.saidUpdate(done)
			}),
		},
		&cobra.Command{
			Use:   "print <" + strings.Join(texts, "|") + ">",
			Short: "Print the steps that an automation follows, or how to make the bot",
			Long: `Each automation's prompt tells the bot to run this command and to follow what it prints.
setup says how to make the bot in Orca. Each text holds the settings' values and this orca-bots' full path.`,
			Example: "orca-bots " + id + " print " + kinds[0],
			// A bot reads the text at each run. A notice of a newer release would be one more thing in it, and
			// an update in the background beside a run would change the binary under it.
			Annotations:       map[string]string{noNotice: "true", noUpdate: "true"},
			ValidArgsFunction: words(texts...),
			Args: func(_ *cobra.Command, args []string) error {
				if len(args) != 1 || !slices.Contains(texts, args[0]) {
					return usage(id + " print takes the name of one text: " + strings.Join(texts, ", "))
				}
				return nil
			},
			RunE: run(func(cmd *cobra.Command, args []string) error {
				text, err := bot.Print(cmd.Context(), s, deps.botEnv(), args[0])
				if err != nil {
					return botError(err)
				}
				_, err = fmt.Fprint(deps.Stdout, text)
				return err
			}),
		},
		newPrecheck(deps, s),
	)
	if len(s.Image) > 0 {
		cmd.AddCommand(&cobra.Command{
			Use:   "image <file>",
			Short: "Write the bot's image to a file, to give your bot in Orca",
			Long: `It writes a PNG file, and leaves a file that is already there as it is.
Orca takes a bot's image in its own app, as it makes the bot there, so orca-bots sets nothing in Orca.`,
			Example: "orca-bots " + id + " image " + s.ImageName,
			// The file to write is a new one, in a folder that is there.
			ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
				if len(args) > 0 {
					return nil, cobra.ShellCompDirectiveNoFileComp
				}
				return nil, cobra.ShellCompDirectiveDefault
			},
			Args: func(_ *cobra.Command, args []string) error {
				if len(args) != 1 {
					return usage(id + " image takes the file to write, such as " + s.ImageName)
				}
				return nil
			},
			RunE: run(func(_ *cobra.Command, args []string) error {
				if err := bot.WriteImage(s, args[0]); err != nil {
					return botError(err)
				}
				_, err := fmt.Fprintf(deps.Stdout, "wrote %s\nchoose it as the bot's image in Orca\n", args[0])
				return err
			}),
		})
	}
	return cmd
}

// saidUpdate prints what a bot's update did when it printed nothing itself.
func (d Deps) saidUpdate(done bot.Outcome) error {
	var err error
	switch {
	case done.Nothing != "":
		// Nothing was compared, so nothing is known to be current.
		_, err = fmt.Fprintln(d.Stdout, "nothing was updated: "+done.Nothing)
	case done.Edited == 0:
		_, err = fmt.Fprintln(d.Stdout, "the bot's automations are current")
	}
	return err
}

// newPrecheck is a bot's precheck command, which Orca runs before each scheduled run.
func newPrecheck(deps Deps, s *bot.Spec) *cobra.Command {
	id, kinds := s.ID, s.Kinds()
	var seconds int
	cmd := &cobra.Command{
		Use:   "precheck <" + strings.Join(kinds, "|") + ">",
		Short: "Decide whether a scheduled run of an automation goes ahead",
		Long: `It is the precheck that Orca runs before each run. Exit 0 runs it, and exit 1 skips it.
A fault exits 0 too, after an error line, so that a fault never skips a run.
It gives itself less time than Orca gives it, which --seconds says, from 1 to 600.
orca-bots writes --seconds into the automation with Orca's limit.
Without it, the setting ` + id + `.precheckSeconds counts.`,
		Example: "orca-bots " + id + " precheck " + kinds[0] + " --seconds 60",
		// Orca runs it at each scheduled time, and reads its status. A look for a newer release would
		// spend the precheck's time, and an update beside it would change the binary of the run.
		Annotations:       map[string]string{noNotice: "true", noUpdate: "true"},
		ValidArgsFunction: words(kinds...),
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 || !slices.Contains(kinds, args[0]) {
				return usage(id + " precheck takes the kind of one automation: " + strings.Join(kinds, ", "))
			}
			// Orca takes a precheck's time limit from 1 to 600 seconds.
			if cmd.Flags().Changed("seconds") && (seconds < 1 || seconds > 600) {
				return usage("--seconds takes a whole number from 1 to 600, the time that Orca gives the precheck")
			}
			return nil
		},
		RunE: run(func(cmd *cobra.Command, args []string) error {
			if bot.RunPrecheck(cmd.Context(), s, deps.botEnv(), args[0], seconds) {
				return nil
			}
			return &Error{Kind: Refused}
		}),
	}
	cmd.Flags().IntVar(&seconds, "seconds", 0, "The time that Orca gives the precheck, which orca-bots writes beside it")
	return cmd
}
