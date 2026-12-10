package gadflyreview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/secondshift-labs/orca-bots/internal/bot"
	"github.com/secondshift-labs/orca-bots/internal/proc"
	"github.com/secondshift-labs/orca-bots/internal/settings"
)

// A gadfly flavor can set defaults for the bot: its name, its project, its automations' names and schedules,
// and the rest of `gadfly settings`' bot.* keys. orca-bots keeps them, below its own settings file and above
// its built-in values, as gadfly kept them. gadfly resolves the flavor: orca-bots asks `gadfly settings --format
// json` and takes each bot.* value whose source is a flavor. A value from gadfly's own settings file or a
// variable is no flavor's, and is not taken here: the first setup or update copied those once, and orca-bots'
// own file holds them.

// flavorLimit is the longest that the question to gadfly may take.
const flavorLimit = 20 * time.Second

// flavorDefault is one value that a flavor gives, with its source, such as "flavor acme".
type flavorDefault struct {
	raw    any
	source string
}

// asked keeps gadfly's answer for the length of the process, by the settings file that it was asked for: one
// command reads the bot's settings more than once.
var asked sync.Map

// flavorAnswer is gadfly's answer: the flavor's defaults, or why they cannot be read.
type flavorAnswer struct {
	values map[string]flavorDefault
	err    error
}

// flavorDefaults gives the bot's settings the defaults that gadfly's flavor sets. A machine with no gadfly gives
// none: the built-in values hold then. A gadfly that cannot read its flavor is an error, as it was for `gadfly
// bot`: the bot's commands would otherwise compare the automations with the built-in values, and an update would
// write those over the ones that the flavor sets.
func flavorDefaults(ctx context.Context, env bot.Env) (settings.Defaults, error) {
	answer := askFlavor(ctx, env)
	if answer.err != nil {
		return nil, answer.err
	}
	return func(path string) (any, string, bool) {
		v, ok := answer.values[path]
		return v.raw, v.source, ok
	}, nil
}

func askFlavor(ctx context.Context, env bot.Env) flavorAnswer {
	key := settings.FilePath(env.Settings)
	if cached, ok := asked.Load(key); ok {
		return cached.(flavorAnswer)
	}
	answer := readFlavor(ctx, env)
	asked.Store(key, answer)
	return answer
}

// readFlavor asks gadfly within flavorLimit, and within what is left of ctx: a precheck bounds it by its own time.
func readFlavor(ctx context.Context, env bot.Env) flavorAnswer {
	const command = "`gadfly settings --format json`"
	fail := func(why string) flavorAnswer {
		return flavorAnswer{err: &bot.DefaultsUnreadable{
			Msg: "gadfly's flavor gives this bot's defaults, and cannot be read: " + command + " " + why,
			Fix: "run `gadfly flavor check`, which says what is wrong",
		}}
	}
	ctx, cancel := context.WithTimeout(ctx, flavorLimit)
	defer cancel()
	res, err := env.Run.Capture(ctx, proc.Cmd{Name: gadflyPath(env), Args: []string{"settings", "--format", "json"}, Limit: flavorLimit})
	switch {
	case errors.Is(err, proc.ErrNotFound):
		return flavorAnswer{values: map[string]flavorDefault{}}
	case err != nil:
		return fail("did not answer: " + err.Error())
	case res.Status != 0:
		why := fmt.Sprintf("exited with status %d", res.Status)
		if line, _, _ := strings.Cut(strings.TrimSpace(string(res.Stderr)), "\n"); line != "" {
			why += ": " + line
		}
		return fail(why)
	}
	var answer map[string]struct {
		Value  any    `json:"value"`
		Source string `json:"source"`
	}
	if err := json.Unmarshal(res.Stdout, &answer); err != nil {
		return fail("printed no JSON object: " + err.Error())
	}
	values := map[string]flavorDefault{}
	for _, name := range carried {
		v, there := answer["bot."+name]
		if there && v.Value != nil && strings.HasPrefix(v.Source, "flavor ") {
			values[ID+"."+name] = flavorDefault{raw: v.Value, source: v.Source}
		}
	}
	return flavorAnswer{values: values}
}
