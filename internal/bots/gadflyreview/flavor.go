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

// row is one key of what `gadfly settings --format json` prints: its value and its source, such as "file",
// "variable", "built-in" or "flavor acme".
type row struct {
	Value  any    `json:"value"`
	Source string `json:"source"`
}

// asked keeps gadfly's answer for the length of the process, by the settings file that it was asked for: one
// command reads the bot's settings more than once, and the takeover reads them too. A gadfly that was not found is
// not kept: a precheck adds folders to its short PATH, and finds gadfly there after it looked once. Nor is a
// question that the caller's own time cut short: a later read with time of its own asks again.
var asked sync.Map

// gadflyAnswer is gadfly's answer: the bot.* rows of `gadfly settings --format json`, or why they cannot be read.
// missing says that there is no gadfly to ask.
// cut says that the caller's own time ended the question, such as a precheck's: the answer is no gadfly's.
type gadflyAnswer struct {
	rows    map[string]row
	missing bool
	cut     bool
	err     error
}

// flavorDefaults gives the bot's settings the defaults that gadfly's flavor sets. A machine with no gadfly gives
// none: the built-in values hold then. A gadfly that cannot read its flavor is an error, as it was for `gadfly
// bot`: the bot's commands would otherwise compare the automations with the built-in values, and an update would
// write those over the ones that the flavor sets.
//
// Before the takeover, while gadfly's record of the bot is there, readable or not, and orca-bots has none, the values that the
// owner set in gadfly's file or a variable count too, above the flavor's, with the source "gadfly file" or
// "gadfly variable": the takeover copies them into orca-bots' file, where they count so. A command that only
// reads then finds the bot by the name that the takeover will, and writes nothing.
func flavorDefaults(ctx context.Context, env bot.Env) (settings.Defaults, error) {
	answer := askGadfly(ctx, env)
	if answer.err != nil {
		return nil, answer.err
	}
	// The settings do not depend on gadfly's record: one that cannot be read still says that gadfly had the bot.
	owners := hasRecord(env.Settings) && !takenOver(env)
	return func(path string) (any, string, bool) {
		name, ours := strings.CutPrefix(path, ID+".")
		v, there := answer.rows["bot."+name]
		switch {
		case !ours || !there || v.Value == nil || v.Source == "built-in":
			return nil, "", false
		case strings.HasPrefix(v.Source, "flavor "):
			return v.Value, v.Source, true
		case owners:
			return v.Value, "gadfly " + v.Source, true
		}
		return nil, "", false
	}, nil
}

func askGadfly(ctx context.Context, env bot.Env) gadflyAnswer {
	key := settings.FilePath(env.Settings)
	if cached, ok := asked.Load(key); ok {
		return cached.(gadflyAnswer)
	}
	answer := readGadfly(ctx, env)
	if !answer.missing && !answer.cut {
		asked.Store(key, answer)
	}
	return answer
}

// readGadfly asks gadfly within flavorLimit, and within what is left of ctx: a precheck bounds it by its own time.
func readGadfly(ctx context.Context, env bot.Env) gadflyAnswer {
	caller := ctx
	const command = "`gadfly settings --format json`"
	// gadfly resolves each of its keys for that command, and prints nothing when any one of them cannot be read,
	// the bot's or another. So the error is gadfly's own first line, which names the key, and the fix is the
	// command that says it in full, which a flavor's check would not when the key is no flavor's.
	fail := func(why string) gadflyAnswer {
		return gadflyAnswer{err: &bot.DefaultsUnreadable{
			Msg: "gadfly's settings, which give this bot's defaults, cannot be read: " + command + " " + why,
			Fix: "run `gadfly settings`, which says what is wrong",
		}}
	}
	ctx, cancel := context.WithTimeout(ctx, flavorLimit)
	defer cancel()
	res, err := env.Run.Capture(ctx, proc.Cmd{Name: gadflyPath(env), Args: []string{"settings", "--format", "json"}, Limit: flavorLimit})
	switch {
	case errors.Is(err, proc.ErrNotFound):
		return gadflyAnswer{rows: map[string]row{}, missing: true}
	case err != nil:
		answer := fail("did not answer: " + err.Error())
		answer.cut = caller.Err() != nil
		return answer
	case res.Status != 0:
		why := fmt.Sprintf("exited with status %d", res.Status)
		if line, _, _ := strings.Cut(strings.TrimSpace(string(res.Stderr)), "\n"); line != "" {
			why += ": " + line
		}
		return fail(why)
	}
	var answer map[string]row
	if err := json.Unmarshal(res.Stdout, &answer); err != nil {
		return fail("printed no JSON object: " + err.Error())
	}
	rows := map[string]row{}
	for _, name := range carried {
		if v, there := answer["bot."+name]; there {
			rows["bot."+name] = v
		}
	}
	return gadflyAnswer{rows: rows}
}
