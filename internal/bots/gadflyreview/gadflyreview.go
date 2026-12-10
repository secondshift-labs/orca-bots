// Package gadflyreview is the gadfly review bot: an Orca bot that runs gadfly's review sweep for its owner every
// hour, and updates gadfly and orca-bots once a day. It was `gadfly bot`. The review, the sweep and the queue stay
// in gadfly: the bot's steps and prechecks call the gadfly command, and this package copies none of gadfly's code.
package gadflyreview

import (
	"context"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/secondshift-labs/orca-bots/internal/bot"
	"github.com/secondshift-labs/orca-bots/internal/orca"
	"github.com/secondshift-labs/orca-bots/internal/proc"
	"github.com/secondshift-labs/orca-bots/internal/settings"
)

// The shipped texts. describe.md is what the owner gives the bot as its description. The others are what
// `orca-bots gadfly-review print` gives.
var (
	//go:embed describe.md
	describeText string
	//go:embed steps_sweep.md
	sweepText string
	//go:embed steps_daily.md
	dailyText string
	//go:embed steps_setup.md
	setupText string
	// The image of gadfly's own bot: the mascot, as a PNG of 512 by 512 pixels.
	//go:embed avatar.png
	imageBytes []byte
	// The bot's own skill, which `orca-bots skills get orca-bots-gadfly-review` prints.
	//go:embed orca-bots-gadfly-review.md
	guideText string
)

// The kinds of the bot's two automations.
const (
	Sweep = "sweep"
	Daily = "daily"
)

// ID is the bot's id: its command, `orca-bots gadfly-review`, and the group of its settings.
const ID = "gadfly-review"

// Spec returns the gadfly review bot.
func Spec() *bot.Spec {
	return &bot.Spec{
		ID:      ID,
		Summary: "Run gadfly's review sweep every hour, and update gadfly and orca-bots once a day",
		Notes: `The bot runs the review sweep every hour, and gadfly update and orca-bots update once a day.
It needs the gadfly command: the sweep and the prechecks call it.
Its first setup or update takes over what gadfly bot recorded, and gadfly's flavor gives its defaults.`,
		Name:          "Gadfly Reviewer",
		Project:       "code-reviews",
		ProjectFolder: "~/orca/projects",
		Automations: []bot.Automation{
			{Kind: Sweep, About: "the review sweep", Name: "gadfly review sweep", Schedule: "0 9-17 * * 1-5", Steps: sweepText},
			{Kind: Daily, About: "the daily update", Name: "gadfly daily update", Schedule: "30 8 * * 1-5", Steps: dailyText},
		},
		Describe:   describeText,
		SetupSteps: setupText,
		Image:      imageBytes,
		ImageName:  "gadfly-reviewer.png",
		Tools:      []string{"orca", "gh", "git", "loupe", "gadfly"},
		Precheck:   precheck,
		Words: func(env bot.Env, _ bot.Config) map[string]string {
			return map[string]string{"gadfly": bot.ShellWord(gadflyPath(env))}
		},
		Defaults: flavorDefaults,
		Adopts:   func(kind, prompt string) bool { return bot.Sentence(prompt, " bot print "+kind) },
		Recorded: recorded,
		Adopt:    adopt,
		StepUses: []orca.Use{
			{Command: "repo list", Flags: []string{"json"}},
			{Command: "orchestration worker-start", Flags: []string{"worktree", "agent", "task-title", "spec-file"}},
		},
		Doctor: doctor,
		Guide:  guideText,
	}
}

// gadflyPath is the gadfly that the texts name and that orca-bots asks, as findGadfly finds it, else the bare
// name. A bot types the command into a shell whose PATH is not its owner's.
func gadflyPath(env bot.Env) string {
	path, _ := findGadfly(env)
	return path
}

// findGadfly finds gadfly: on PATH, else in the folder that the state records, else where gadfly's installer
// puts it, the folder of the variable GADFLY_INSTALL_DIR or ~/.local/bin. found is false when it is in none of
// them, and the path is then the bare name.
func findGadfly(env bot.Env) (path string, found bool) {
	if path, err := env.Run.LookPath("gadfly"); err == nil {
		if abs, err := filepath.Abs(path); err == nil {
			return abs, true
		}
		return path, true
	}
	var places []string
	if st, found, err := bot.ReadState(Spec(), env.Settings); err == nil && found && st.Tools["gadfly"] != "" {
		places = append(places, filepath.Join(st.Tools["gadfly"], "gadfly"))
	}
	if env.Settings.Lookup != nil {
		if dir, set := env.Settings.Lookup("GADFLY_INSTALL_DIR"); set && dir != "" {
			places = append(places, filepath.Join(settings.ExpandHome(dir, env.Settings.Home), "gadfly"))
		}
	}
	if env.Settings.Home != "" {
		places = append(places, filepath.Join(env.Settings.Home, ".local", "bin", "gadfly"))
	}
	for _, place := range places {
		if program(place) {
			return place, true
		}
	}
	return "gadfly", false
}

// program reports whether a path is a file that can be run.
func program(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Mode()&0o111 != 0
}

// precheck is the precheck of each automation. The sweep's is gadfly's own: `gadfly sweep --check` says
// whether a sweep would have anything to do. The daily one lets the run go ahead when orca-bots has a release to
// install, when an automation of the bot differs from what this orca-bots writes, or when `gadfly update
// --check` says that gadfly has something to do.
func precheck(ctx context.Context, p bot.Precheck) (bool, error) {
	switch p.Kind {
	case Sweep:
		return gadflyCheck(ctx, p, "sweep", "--check")
	case Daily:
		if p.Env.UpdateDue != nil {
			if due, err := p.Env.UpdateDue(ctx); err != nil || due {
				return true, err
			}
		}
		if stale, err := p.Stale(ctx); err != nil || stale {
			return true, err
		}
		return gadflyCheck(ctx, p, "update", "--check")
	}
	return true, fmt.Errorf("the gadfly review bot has no automation of the kind %q", p.Kind)
}

// gadflyCheck runs one of gadfly's checks with the time that the precheck has, and passes on what it printed.
// Status 0 is a run to go ahead, and 1 is nothing to do. Any other end is a fault, which lets the run go ahead.
func gadflyCheck(ctx context.Context, p bot.Precheck, args ...string) (bool, error) {
	command := "gadfly " + strings.Join(args, " ")
	res, err := p.Env.Run.Capture(ctx, proc.Cmd{Name: "gadfly", Args: args, Limit: p.Limit})
	if p.Env.Out != nil {
		_, _ = p.Env.Out.Write(res.Stdout)
	}
	if p.Env.Err != nil {
		_, _ = p.Env.Err.Write(res.Stderr)
	}
	if err != nil {
		return true, fmt.Errorf("`%s` did not answer: %w", command, err)
	}
	switch res.Status {
	case 0:
		return true, nil
	case 1:
		return false, nil
	}
	return true, fmt.Errorf("`%s` exited with status %d", command, res.Status)
}
