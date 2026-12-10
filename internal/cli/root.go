// Package cli holds orca-bots' commands, one file for each, and the rules that they share: how a command is
// wired to the process, and how an error becomes an exit status. It is the shape of gadfly's own package of
// the same name, so that the two programs read and fail alike.
package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	shipped "github.com/secondshift-labs/orca-bots"
	"github.com/secondshift-labs/orca-bots/internal/bot"
	"github.com/secondshift-labs/orca-bots/internal/bots"
	"github.com/secondshift-labs/orca-bots/internal/proc"
	"github.com/secondshift-labs/orca-bots/internal/settings"
)

// version is the binary's version. The build sets it from the tag, and a build that does not set it reports dev.
var version = "dev"

// pluginVersion is the plugin's version at build time, which the build reads from package.json.
var pluginVersion = ""

// Deps is what a command needs from the process that runs it. A test supplies its own.
type Deps struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	// Run starts every child process.
	Run proc.Runner
	// StdoutIsTerminal and StderrIsTerminal report whether each output is a terminal, which is when its lines
	// get color. Nil means that it is not.
	StdoutIsTerminal func() bool
	StderrIsTerminal func() bool
	// LookupEnv returns an environment variable's value and whether it is set. Nil means that none is set.
	LookupEnv func(name string) (string, bool)
	// Home is the user's home folder.
	Home string
	// Executable returns the path of the binary that runs, which an update replaces. Nil means os.Executable.
	Executable func() (string, error)
	// GOOS and GOARCH, when set, replace the platform that this binary was built for, so that a test can
	// act as another one.
	GOOS, GOARCH string
	// Now is the present time. Nil means time.Now.
	Now func() time.Time
	// Version and PluginVersion, when set, replace the values that the build stamped, so that a test can act as
	// a release.
	Version       string
	PluginVersion string
	// Bots replaces the registry's bots, so that a test can run the commands of a bot of its own. Nil means
	// bots.All().
	Bots []*bot.Spec
}

// Process wires the commands to this process.
func Process() Deps {
	// With no home folder, the settings and the state resolve under the working folder.
	home, _ := os.UserHomeDir()
	return Deps{
		Stdin:            os.Stdin,
		Stdout:           os.Stdout,
		Stderr:           os.Stderr,
		Run:              proc.OS{},
		LookupEnv:        os.LookupEnv,
		Home:             home,
		StdoutIsTerminal: func() bool { return term.IsTerminal(int(os.Stdout.Fd())) },
		StderrIsTerminal: func() bool { return term.IsTerminal(int(os.Stderr.Fd())) },
	}
}

func (d Deps) version() string {
	if d.Version != "" {
		return d.Version
	}
	return version
}

// pluginVersion is the version of the plugin that this binary was built with: the one that the build
// stamped, or else the one of the package.json that the binary carries.
func (d Deps) pluginVersion() string {
	if d.PluginVersion != "" {
		return d.PluginVersion
	}
	if pluginVersion != "" {
		return pluginVersion
	}
	return shipped.PluginVersion()
}

// bots is the bots that the commands manage.
func (d Deps) bots() []*bot.Spec {
	if d.Bots != nil {
		return d.Bots
	}
	return bots.All()
}

// settingsEnv is what the settings read from the process.
func (d Deps) settingsEnv() settings.Env {
	return settings.Env{Lookup: d.LookupEnv, Home: d.Home}
}

// Execute runs the command that args name and returns the exit status: 0 when the command did what was asked,
// 1 for a failed check or a refusal, 2 for wrong arguments and 3 for a fault.
func Execute(deps Deps, args []string) int {
	root := newRoot(deps)
	root.SetArgs(args)
	stderr, flush := painted(deps.Stderr, deps.styleFor(deps.StderrIsTerminal), paintLabel)
	ctx := context.Background()
	cmd, err := root.ExecuteContextC(ctx)
	status := report(stderr, err)
	// The error's lines go out whole before the notice, which is written to the same stream.
	flush()
	notice(ctx, deps, cmd)
	return status
}

// The groups that the first command's help lists the commands under.
const (
	setup       = "setup"
	botsGroup   = "bots"
	skillGuides = "skills"
)

// The help lists commands and flags in the order that the code adds them, which is the order to read them
// in, and not by the alphabet. cobra keeps that choice in one variable for the whole process, so it is set
// once, and not by each command line that is built.
func init() { cobra.EnableCommandSorting = false }

func newRoot(deps Deps) *cobra.Command {
	root := &cobra.Command{
		Use:   "orca-bots",
		Short: "Set up and keep the Orca bots of secondshift-labs",
		Long: `Run orca-bots doctor first. It says what this machine is missing, and how to mend each gap.
Each bot is a command of its own: orca-bots <bot> status, setup, update and print.
orca-bots skills get orca-bots-cli prints a guide that describes each command at length.`,
		Version: deps.version(),
		// Each error is printed once, by Execute, in orca-bots' own two lines.
		SilenceErrors: true,
		SilenceUsage:  true,
		// cobra's own completion command stays off: orca-bots has one of its own, with a help page in the
		// shape of every other.
		CompletionOptions: cobra.CompletionOptions{DisableDefaultCmd: true},
	}
	root.SetIn(deps.Stdin)
	root.SetOut(deps.Stdout)
	root.SetErr(deps.Stderr)
	root.SetVersionTemplate("orca-bots {{.Version}}\n")
	root.AddGroup(&cobra.Group{ID: setup, Title: "Setup:"}, &cobra.Group{ID: botsGroup, Title: "Bots:"},
		&cobra.Group{ID: skillGuides, Title: "Skills:"})
	commands := []struct {
		id       string
		commands []*cobra.Command
	}{
		{setup, []*cobra.Command{newDoctor(deps), newSettings(deps), newUpdate(deps), newCompletion(deps)}},
		{botsGroup, append([]*cobra.Command{newBots(deps)}, botCommands(deps)...)},
		{skillGuides, []*cobra.Command{newSkills(deps)}},
	}
	for _, group := range commands {
		for _, cmd := range group.commands {
			cmd.GroupID = group.id
			root.AddCommand(cmd)
		}
	}
	root.SetHelpFunc(func(cmd *cobra.Command, _ []string) { deps.help(cmd) })
	completes(root, deps)
	return root
}

// run wraps a command's function so that every error it returns has a kind. An error with none is a fault.
func run(f func(cmd *cobra.Command, args []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		err := f(cmd, args)
		if err == nil {
			return nil
		}
		var e *Error
		if errors.As(err, &e) {
			return e
		}
		return fault(err.Error(), "")
	}
}
