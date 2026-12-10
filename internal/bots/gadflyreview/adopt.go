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

// carried are gadfly's settings of the bot, by their names after `bot.`. orca-bots names each the same after
// `gadfly-review.`.
var carried = []string{"name", "project", "projectFolder", "sweepName", "dailyName", "sweepSchedule", "dailySchedule", "precheckSeconds", "precheckPath", "statusRuns"}

// gadflyState is the path of gadfly's record of the bot.
func gadflyState(env settings.Env) string {
	return filepath.Join(settings.StateHome(env), "gadfly", "bot.json")
}

func adopt(ctx context.Context, env bot.Env) error {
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
