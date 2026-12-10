package cli

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"time"

	"github.com/spf13/cobra"

	"github.com/secondshift-labs/orca-bots/internal/bot"
	"github.com/secondshift-labs/orca-bots/internal/settings"
	"github.com/secondshift-labs/orca-bots/internal/update"
)

// noNotice marks a command that prints no notice of a newer release after its own output. noUpdate marks
// one after which orca-bots does not look for a release at all, and so starts no update in the background.
const (
	noNotice = "no-notice"
	noUpdate = "no-update"
)

func newUpdate(deps Deps) *cobra.Command {
	var check, plugins, finish bool
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Install the latest release of orca-bots and its plugin",
		Long: `The setting update.version holds this machine at one release.
A release is checked first: its checksum, on macOS its signer, and its attestation when it has one.
The binary before it is kept beside the new one as orca-bots.previous, and comes back when the new one fails.
Its last step installs the plugin in each harness, and brings the automations of each bot that orca-bots set up
to the new binary. A bot that orca-bots has not set up is left alone.
With nothing newer, update does only that last step.
--check exits 0 on an error too, so that a check that fails never holds an update back.
Exits 0 when done, 1 for a refusal, a plugin that was not installed or a bot left behind, and 3 for a fault.`,
		Args: cobra.NoArgs,
		// The command is the update. One that started another in the background would wait for itself.
		Annotations: map[string]string{noNotice: "true", noUpdate: "true"},
		RunE: run(func(cmd *cobra.Command, _ []string) error {
			if n := count(check, plugins, finish); n > 1 {
				return usage("--check and --plugins are each used alone")
			}
			env := deps.updateEnv()
			switch {
			case check:
				return deps.updateCheck(cmd.Context(), env)
			case plugins:
				behind, err := update.Plugins(cmd.Context(), env)
				if err != nil {
					return updateError(err)
				}
				if len(behind) > 0 {
					// Each harness that failed has printed its line, so the status alone says so.
					return &Error{Kind: Refused}
				}
				return nil
			case finish:
				return deps.updateFinish(cmd.Context(), env)
			}
			result, err := update.Install(cmd.Context(), env)
			if err != nil {
				return updateError(err)
			}
			if result.Installed {
				// The new binary did the steps that follow, and printed their lines.
				_, err = fmt.Fprintf(deps.Stdout, "updated orca-bots from %s to %s\n", result.From, result.To)
				return err
			}
			if result.Replaced {
				// The other update did the steps that follow too, with the binary that it installed. This
				// process is the older binary, and would put the automations back at its own wording.
				_, err = fmt.Fprintln(deps.Stdout, "another update replaced orca-bots while this one waited for the lock; nothing was installed")
				return err
			}
			if err := deps.updateFinish(cmd.Context(), env); err != nil {
				return err
			}
			_, err = fmt.Fprintf(deps.Stdout, "orca-bots %s is the release for this machine; no binary was installed\n", result.From)
			return err
		}),
	}
	cmd.Flags().BoolVar(&check, "check", false, "Exit 0 when a release is there to install, and 1 when there is nothing to do")
	cmd.Flags().BoolVar(&plugins, "plugins", false, "Install the plugin at this binary's version in each harness, and no binary")
	cmd.Flags().BoolVar(&finish, "finish", false, "do the steps that follow a new binary")
	// The binary that was just installed is started with it. A person has no use for it.
	_ = cmd.Flags().MarkHidden("finish")
	return cmd
}

func count(flags ...bool) int {
	n := 0
	for _, f := range flags {
		if f {
			n++
		}
	}
	return n
}

// updateEnv is what an update reads from this process.
func (d Deps) updateEnv() update.Env {
	goos, goarch := d.GOOS, d.GOARCH
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	return update.Env{Run: d.Run, Settings: d.settingsEnv(), Version: d.version(), GOOS: goos, GOARCH: goarch,
		Executable: d.Executable, Now: d.Now, Out: d.Stdout}
}

// updateCheck says whether a release is there to install: exit 0 when one is, and 1 when there is nothing to
// do. It exits 0 on an error too, as gadfly's does, so that a check which fails never holds an update back:
// the update meets the same error, and says it where a person reads it. An update runs it on a new binary
// before it puts that binary in place. Each bot's own precheck asks the same question, with the time that Orca
// gives it.
func (d Deps) updateCheck(ctx context.Context, env update.Env) error {
	seconds := 45
	if s, err := settings.Load(env.Settings, settings.Update); err == nil {
		if n, err := s.Int("update.checkSeconds"); err == nil {
			seconds = n
		}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()
	due, err := update.Check(ctx, env)
	if err != nil {
		stderr, flush := painted(d.Stderr, d.styleFor(d.StderrIsTerminal), paintLabel)
		_, _ = fmt.Fprintf(stderr, "error: %s\n", err)
		flush()
		return nil
	}
	if due.Install {
		return nil
	}
	return &Error{Kind: Refused}
}

// updateFinish does the steps that follow a binary: the plugin in each harness, and then the automations of
// each bot that orca-bots has state for, as `orca-bots <bot> update` does. A step that failed does not stop the others. Where the update
// runs in the background, how the steps ended is recorded, and a later command says it.
func (d Deps) updateFinish(ctx context.Context, env update.Env) error {
	var step update.FinishStep
	harnesses, err := update.Plugins(ctx, env)
	var refusal *update.Refusal
	switch {
	case errors.As(err, &refusal):
		// A build from a clone has no tag to install the plugin at. That is said, and is no failure of the
		// bots' step.
		d.warn("the plugin was not installed: %s", refusal.Msg)
	case err != nil:
		d.warn("the plugin was not installed: %s", err)
		step.Harnesses = []string{"each harness"}
	default:
		step.Harnesses = harnesses
	}
	for _, s := range d.bots() {
		// A bot that orca-bots has not set up is left alone. Only its own setup or update starts to manage it,
		// and takes it over from another program, when its owner asks.
		if _, found, err := bot.ReadState(s, d.settingsEnv()); err == nil && !found {
			continue
		}
		done, err := bot.Update(ctx, s, d.botEnv())
		var unreadable *bot.DefaultsUnreadable
		if errors.As(err, &unreadable) {
			// As gadfly's own update does, this warns and goes on: the binary and the plugin did install, and
			// the fault is in the source of the defaults. The bot's step is skipped all the same, so that the
			// built-in values never take the place of the ones that the source sets. It is not counted as left
			// behind, and is recorded on its own.
			d.warn("the automations of %s were not looked at, because its defaults cannot be read: %s", s.ID, unreadable.Msg)
			if unreadable.Fix != "" {
				d.fix(unreadable.Fix)
			}
			// An update in the background has no reader: the record lets a later command say it.
			step.Unread = append(step.Unread, s.ID)
			continue
		}
		if err != nil {
			d.warn("the automations of %s were not brought up to date: %s", s.ID, err)
			step.Behind = append(step.Behind, s.ID)
			continue
		}
		if done.Nothing != "" {
			_, _ = fmt.Fprintf(d.Stdout, "%s: nothing was updated: %s\n", s.ID, done.Nothing)
		} else if done.Edited == 0 {
			_, _ = fmt.Fprintf(d.Stdout, "%s: the bot's automations are current\n", s.ID)
		}
	}
	update.FinishEnded(ctx, env, step)
	if len(step.Harnesses) > 0 || len(step.Behind) > 0 {
		// Each step that failed has printed its line, so the status alone says so.
		return &Error{Kind: Refused}
	}
	return nil
}

// updateError gives a kind to an error of the update package: a refusal exits 1 with its two lines, a step
// that printed its own lines keeps its status, and anything else is a fault.
func updateError(err error) error {
	var refusal *update.Refusal
	if errors.As(err, &refusal) {
		return refused(refusal.Msg, refusal.Fix)
	}
	var exit *update.Exit
	if errors.As(err, &exit) {
		if exit.Status == int(Refused) || exit.Status == int(Usage) {
			return &Error{Kind: Kind(exit.Status)}
		}
		return &Error{Kind: Fault}
	}
	return settingsError(err)
}

// notice does what follows a command about releases, after the command's own output. It looks for a newer
// release, and with the setting update.auto it starts the update in the background. It prints its lines on
// stderr only when stderr is a terminal, and never after a command that is marked as printing none. After
// a command that is marked noUpdate it does nothing at all.
func notice(ctx context.Context, deps Deps, cmd *cobra.Command) {
	// A shell asks what can follow at each press of the tab key. That is no command that a person ran.
	if cmd == nil || cmd.Annotations[noUpdate] != "" || completing(cmd) {
		return
	}
	// orca-bots with no command is `orca-bots --version` and `orca-bots --help`. An update runs the binary
	// with --version, the old one too, to see that it works. A look there would start a second update inside
	// the first.
	if !cmd.HasParent() {
		return
	}
	tell := cmd.Annotations[noNotice] == "" && deps.StderrIsTerminal != nil && deps.StderrIsTerminal()
	env := deps.updateEnv()
	env.Out = nil
	st := deps.styleFor(deps.StderrIsTerminal)
	for _, line := range update.AfterCommand(ctx, env, tell) {
		_, _ = fmt.Fprintf(deps.Stderr, "%s %s\n", st.Paint(st.Accent, "notice:"), line)
	}
}
