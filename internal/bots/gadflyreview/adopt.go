package gadflyreview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/secondshift-labs/orca-bots/internal/bot"
	"github.com/secondshift-labs/orca-bots/internal/proc"
	"github.com/secondshift-labs/orca-bots/internal/settings"
)

// The bot was `gadfly bot` before it was orca-bots'. A machine that set it up there has gadfly's record of it,
// bot.json in gadfly's state folder, and may have set its names and schedules as gadfly's settings. adopt brings
// both into orca-bots once, on the first `orca-bots gadfly-review setup` or `update`, so that the bot and its
// automations are found where gadfly left them. A machine with no such record has nothing to bring.
//
// gadfly 4's `gadfly update` finds the bot's automations by their names, with or without its record, and
// rewrites them to gadfly's wording. So the first setup or update refuses while the installed gadfly still has
// `gadfly bot`: the two programs would rewrite each other's prompts at each daily run.

// carried are gadfly's settings of the bot, by their names after `bot.`. orca-bots names each the same after
// `gadfly-review.`.
var carried = []string{"name", "project", "projectFolder", "sweepName", "dailyName", "sweepSchedule", "dailySchedule", "precheckSeconds", "precheckPath", "statusRuns"}

// gadflyState is the path of gadfly's record of the bot.
func gadflyState(env settings.Env) string {
	return filepath.Join(settings.StateHome(env), "gadfly", "bot.json")
}

func adopt(ctx context.Context, env bot.Env) error {
	if err := letGo(ctx, env); err != nil {
		return err
	}
	b, err := os.ReadFile(gadflyState(env.Settings))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	st := bot.NewState()
	if err := json.Unmarshal(b, &st); err != nil {
		// A record that cannot be read brings nothing. The automations are still found by their names.
		say(env, "gadfly's record of the bot, %s, cannot be read, so orca-bots finds the automations by their names: %v\n", gadflyState(env.Settings), err)
		return nil
	}
	if st.Automations == nil {
		st.Automations = map[string]string{}
	}
	if st.Tools == nil {
		st.Tools = map[string]string{}
	}
	// The settings first: a setting that cannot be copied is said, and stops nothing.
	if wrote, err := copySettings(ctx, env); err != nil {
		say(env, "gadfly's settings of the bot were not copied (%v); set any that you changed with `orca-bots settings set gadfly-review.<name>`\n", err)
	} else if len(wrote) > 0 {
		say(env, "copied gadfly's settings of the bot into orca-bots: %s\n", strings.Join(wrote, ", "))
	}
	if err := bot.WriteState(Spec(), env.Settings, st); err != nil {
		return err
	}
	say(env, "took over gadfly's record of the bot from %s\n", gadflyState(env.Settings))
	return nil
}

// moved is what the stub of a gadfly that handed the bot to orca-bots prints, for each `gadfly bot` command.
const moved = "moved to orca-bots"

// letGo refuses while the installed gadfly still manages the bot. It asks `gadfly bot print sweep`, which a
// gadfly 4 answers with the sweep's steps, and which reads and writes nothing else there. A gadfly that handed
// the bot over answers with its stub, which says that the bot moved to orca-bots, or knows no `gadfly bot` at
// all, and exits 2 for that. A machine with no gadfly has nothing that manages the bot. gadfly's version is no
// sign: a build of gadfly from a clone says the version of the last tag, which is a 4 until the release that
// drops the bot.
func letGo(ctx context.Context, env bot.Env) error {
	const command = "`gadfly bot print sweep`"
	const fix = "update gadfly to a release that hands the bot to orca-bots, and run this again"
	res, err := env.Run.Capture(ctx, proc.Cmd{Name: gadflyPath(env), Args: []string{"bot", "print", Sweep}, Limit: flavorLimit})
	switch {
	case errors.Is(err, proc.ErrNotFound):
		return nil
	case err != nil:
		return &bot.Refusal{Msg: "orca-bots cannot tell whether gadfly still manages this bot: " + command + " did not answer: " + err.Error() + "; update gadfly first", Fix: fix}
	case strings.Contains(string(res.Stdout)+string(res.Stderr), moved), res.Status == 2:
		return nil
	case res.Status == 0:
		return &bot.Refusal{Msg: "gadfly still manages this bot with `gadfly bot`, and its update would rewrite what orca-bots writes; update gadfly first", Fix: fix}
	}
	why := fmt.Sprintf("exited with status %d", res.Status)
	if line := firstLine(string(res.Stderr)); line != "" {
		why += ": " + line
	}
	return &bot.Refusal{Msg: "orca-bots cannot tell whether gadfly still manages this bot: " + command + " " + why + "; update gadfly first", Fix: fix}
}

// copySettings asks gadfly for its settings of the bot, and writes each that its owner set, in gadfly's settings
// file or a variable, into orca-bots' settings file, where that file does not set it yet.
func copySettings(ctx context.Context, env bot.Env) ([]string, error) {
	res, err := env.Run.Capture(ctx, proc.Cmd{Name: gadflyPath(env), Args: []string{"settings", "--format", "json"}, Limit: time.Minute})
	if err != nil {
		return nil, err
	}
	if res.Status != 0 {
		return nil, fmt.Errorf("`gadfly settings --format json` exited with status %d: %s", res.Status, firstLine(string(res.Stderr)))
	}
	var answer map[string]struct {
		Value  any    `json:"value"`
		Source string `json:"source"`
	}
	if err := json.Unmarshal(res.Stdout, &answer); err != nil {
		return nil, errors.New("`gadfly settings --format json` printed no JSON")
	}
	values := map[string]any{}
	for _, name := range carried {
		v, there := answer["bot."+name]
		// A flavor's value is not copied: it stays the flavor's, below orca-bots' own file, and follows the
		// flavor when it changes.
		if !there || v.Source == "built-in" || strings.HasPrefix(v.Source, "flavor ") || v.Value == nil {
			continue
		}
		values[ID+"."+name] = v.Value
	}
	return settings.SetRaw(env.Settings, Spec().Keys(), values)
}

func say(env bot.Env, format string, args ...any) {
	if env.Out != nil {
		_, _ = fmt.Fprintf(env.Out, format, args...)
	}
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}
