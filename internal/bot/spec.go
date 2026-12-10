// Package bot is the engine that every bot of orca-bots runs on. A bot is an Orca bot that orca-bots manages for
// its owner: its automations, the Orca project that its work nests under, and the steps that each automation
// follows. What is one bot's own is its Spec. Everything else is here, once, for every bot.
//
// Orca keeps two short strings for each automation, its prompt and its precheck. The prompt is one fixed
// sentence, which tells the bot to run `orca-bots <bot> print <kind>` and to follow what that prints. So the
// steps are text inside the binary, and change with an update of orca-bots. The precheck is
// `orca-bots <bot> precheck <kind>`. The schedule, whether an automation is on, and where its results go are
// the owner's, and nothing here changes them.
package bot

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/secondshift-labs/orca-bots/internal/orca"
	"github.com/secondshift-labs/orca-bots/internal/settings"
)

// Spec is one bot: what is its own. A new bot is a package that returns one, listed in the registry.
type Spec struct {
	// ID names the bot's command, the group of its settings and its state file, such as gadfly-review. It is
	// lower-case letters, digits and dashes.
	ID string
	// Summary says in one line what the bot does, for the help and for `orca-bots bots`.
	Summary string
	// Notes are the bot's own lines of the help of its command. The lines that every bot shares follow them.
	Notes string
	// Name is the default name of the bot in Orca.
	Name string
	// Project is the default name of the Orca project that the bot's work nests under, and ProjectFolder the
	// default folder that it is made in. A bot with no project leaves both empty: setup then makes none.
	Project, ProjectFolder string
	// Automations are the bot's automations, in the order that they are made and shown.
	Automations []Automation
	// Describe is what the owner gives the bot as its description in Orca.
	Describe string
	// SetupSteps says how to make the bot in Orca, which only Orca's own app can do. `print setup` gives it,
	// and setup prints it when there is no bot.
	SetupSteps string
	// Image is the bot's picture, a PNG, and ImageName the file name that the texts suggest for it. A bot
	// with no image has neither, and no image command.
	Image     []byte
	ImageName string
	// Tools are the programs whose folders the state records for the prechecks. Orca gives a precheck a
	// short PATH.
	Tools []string
	// Precheck decides whether a scheduled run of a kind of automation goes ahead. The engine has put the
	// recorded folders on PATH, and gives it the time that it has.
	Precheck func(ctx context.Context, p Precheck) (due bool, err error)
	// Words gives the texts more words to fill in, each as {{name}}, beside the ones that the engine fills.
	// It may be nil.
	Words func(env Env, c Config) map[string]string
	// Defaults gives the bot's settings values below the settings file's and above the built-in ones, with the
	// source of each: the defaults that a gadfly flavor sets, for the gadfly review bot. An error says that the
	// source is there and cannot be read, and is a *DefaultsUnreadable, which Settings makes of any other: the
	// bot's commands then stop, so that none of them writes the built-in values over the ones that the source
	// sets. ctx bounds the time that reading them takes: a precheck gives them part of its own. It may be nil.
	Defaults func(ctx context.Context, env Env) (settings.Defaults, error)
	// Adopts reports whether a prompt is one that another program wrote for a kind of this bot's
	// automations, which this bot takes over. It may be nil.
	Adopts func(kind, prompt string) bool
	// Recorded gives what another program recorded for the bot, which Adopt takes over, and reports whether it
	// is there. While orca-bots has no state for the bot, the commands that only read, status and the precheck
	// among them, use it as the state, so that they find the automations that the takeover will. It writes
	// nothing. It may be nil.
	Recorded func(env Env) (State, bool)
	// Adopt brings what another program recorded for the bot into orca-bots, once: on the first setup or
	// update, when orca-bots has no state for the bot. An error stops that setup or update before it asks Orca
	// anything, and the next one runs Adopt again: a bot that another program still manages is refused so. It
	// may be nil.
	Adopt func(ctx context.Context, env Env) error
	// StepUses lists the Orca commands that the bot's steps tell the bot to run, so that `orca-bots doctor`
	// can tell when Orca took one away.
	StepUses []orca.Use
	// Doctor checks what the bot needs beyond Orca, for `orca-bots doctor`. It may be nil.
	Doctor func(ctx context.Context, env Env) []Row
	// Guide is the text of the bot's own skill, orca-bots-<id>.md in its package, which the package embeds.
	// `orca-bots skills get orca-bots-<id>` prints it, and the plugin's stub of that skill asks for it. A bot
	// with no skill of its own leaves it empty.
	Guide string
}

// Automation is one kind of a bot's automations.
type Automation struct {
	// Kind names the automation in its commands and its settings, such as sweep.
	Kind string
	// About says in a few words what it does, for the settings' help: "the review sweep".
	About string
	// Name and Schedule are its default name in Orca, and its default schedule as five cron fields.
	Name, Schedule string
	// Steps is the text that `print <kind>` gives: what the bot does at each run.
	Steps string
}

// Row is one row of `orca-bots doctor`.
type Row struct {
	// ID names the row after the bot's id, and Summary says what it checks.
	ID, Summary string
	// OK says that the check passed. Detail then says what it found, and otherwise Error and Fix say what
	// is wrong and what mends it.
	OK                 bool
	Detail, Error, Fix string
}

// Precheck is what a bot's precheck is given.
type Precheck struct {
	// Kind is the automation's kind.
	Kind string
	Env  Env
	// Config is the bot's settings.
	Config Config
	// Limit is the time that the precheck has, which is less than the time that Orca gives it.
	Limit time.Duration
	// Stale reports whether an automation of the bot differs from what this orca-bots writes.
	Stale func(ctx context.Context) (bool, error)
}

// SetupText is the name of the text that says how to make the bot, beside the automations' kinds.
const SetupText = "setup"

var idForm = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// Commands are the names of orca-bots' own commands, beside which each bot's command sits: a bot's id is none of
// them. The test of the commands checks that the list holds each one.
var Commands = []string{"bots", "completion", "doctor", "help", "settings", "skills", "update"}

// noKind are the words that no automation's kind may be: setup is the text that says how to make the bot, and
// the kind bot would give its automation the word {{botName}}, which is the engine's word for the bot's name.
var noKind = []string{SetupText, "bot"}

// Check reports what is wrong with a spec, or nil. The registry's test runs it for every bot.
func (s *Spec) Check() error {
	switch {
	case !idForm.MatchString(s.ID):
		return fmt.Errorf("the id %q is not lower-case letters, digits and dashes", s.ID)
	case slices.Contains(Commands, s.ID):
		return fmt.Errorf("the id %q names a command of orca-bots", s.ID)
	case s.Summary == "" || s.Name == "" || s.Describe == "" || s.SetupSteps == "":
		return fmt.Errorf("%s lacks a summary, a name, a description or its setup steps", s.ID)
	case len(s.Automations) == 0:
		return fmt.Errorf("%s has no automation", s.ID)
	case s.Precheck == nil:
		return fmt.Errorf("%s has no precheck", s.ID)
	case (s.Project == "") != (s.ProjectFolder == ""):
		return fmt.Errorf("%s has a project with no folder, or a folder with no project", s.ID)
	case (len(s.Image) == 0) != (s.ImageName == ""):
		return fmt.Errorf("%s has an image with no name, or a name with no image", s.ID)
	}
	seen := map[string]bool{}
	for _, word := range noKind {
		seen[word] = true
	}
	for _, a := range s.Automations {
		if !idForm.MatchString(a.Kind) || seen[a.Kind] {
			return fmt.Errorf("%s: the kind %q is not lower-case letters, digits and dashes, or is there twice, or is %s", s.ID, a.Kind, strings.Join(noKind, " or is "))
		}
		seen[a.Kind] = true
		if a.Name == "" || a.Steps == "" || a.About == "" {
			return fmt.Errorf("%s: the automation %s lacks a name, steps or an about", s.ID, a.Kind)
		}
		if err := settings.Cron(a.Schedule, ""); err != nil {
			return fmt.Errorf("%s: the automation %s: %w", s.ID, a.Kind, err)
		}
	}
	return nil
}

// Kinds lists the kinds of the bot's automations, in their order.
func (s *Spec) Kinds() []string {
	kinds := make([]string, len(s.Automations))
	for i, a := range s.Automations {
		kinds[i] = a.Kind
	}
	return kinds
}

// Texts lists the names that print takes: each kind, and setup.
func (s *Spec) Texts() []string { return append(s.Kinds(), SetupText) }

// HasKind reports whether the bot has an automation of a kind.
func (s *Spec) HasKind(kind string) bool { return slices.Contains(s.Kinds(), kind) }

// key is the path of one of the bot's settings.
func (s *Spec) key(name string) string { return s.ID + "." + name }

// Keys is the bot's rows of the settings table.
func (s *Spec) Keys() settings.Table {
	t := settings.Table{
		{Path: s.key("name"), Kind: settings.Text, Default: s.Name, Check: settings.NotEmpty, Help: "The name of the Orca bot."},
	}
	if s.Project != "" {
		t = append(t,
			settings.Key{Path: s.key("project"), Kind: settings.Text, Default: s.Project, Check: settings.NotEmpty, Help: "The Orca project that the bot's work nests under."},
			settings.Key{Path: s.key("projectFolder"), Kind: settings.Text, Default: s.ProjectFolder, Folder: true, Check: settings.Folder, Help: "The folder in which that Orca project is created."},
		)
	}
	for _, a := range s.Automations {
		t = append(t,
			settings.Key{Path: s.key(a.Kind + "Name"), Kind: settings.Text, Default: a.Name, Check: settings.NotEmpty, Help: "The name of the automation that runs " + a.About + "."},
			settings.Key{Path: s.key(a.Kind + "Schedule"), Kind: settings.Text, Default: a.Schedule, Check: settings.Cron, Help: "When " + a.About + " runs, as five cron fields."},
		)
	}
	return append(t,
		// Orca takes a precheck's time limit from 1 to 600 seconds, and refuses any other.
		settings.Key{Path: s.key("precheckSeconds"), Kind: settings.Whole, Default: 60, Check: settings.Between(1, 600), Help: "The time that Orca gives a precheck before it stops it."},
		settings.Key{Path: s.key("precheckPath"), Kind: settings.List, Folder: true, Check: settings.Each(settings.Folder), Help: "The folders where a precheck looks for programs, after its own PATH."},
		settings.Key{Path: s.key("statusRuns"), Kind: settings.Whole, Default: 50, Check: settings.AtLeast(1), Help: "How many past runs the bot's status counts."},
	)
}

// Unfilled returns each {{word}} of a text that the engine and the bot's Words leave as it is. The registry's
// test asks it of every text of every bot.
func Unfilled(text string, s *Spec, env Env, c Config) []string {
	filled := c.fill(s, env, text)
	var out []string
	for _, m := range regexp.MustCompile(`\{\{[A-Za-z0-9]+\}\}`).FindAllString(filled, -1) {
		if !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
}
