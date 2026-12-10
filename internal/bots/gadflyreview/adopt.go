package gadflyreview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/secondshift-labs/orca-bots/internal/bot"
	"github.com/secondshift-labs/orca-bots/internal/orca"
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
	if !hasRecord(env.Settings) {
		return nil
	}
	// The settings first, and the record after them. The record marks the takeover as done, so settings that
	// could not be copied stop the command, and the next setup or update tries the takeover again. A copy
	// that runs twice writes nothing twice: it fills only the keys that orca-bots' file lacks. The settings do
	// not depend on the record, so a record that cannot be read still brings them.
	wrote, err := copySettings(ctx, env)
	if err != nil {
		return err
	}
	if len(wrote) > 0 {
		say(env, "copied gadfly's settings of the bot into orca-bots: %s\n", strings.Join(wrote, ", "))
	}
	st, _, err := gadflyRecord(env.Settings)
	if err != nil {
		// A record that cannot be read brings no automation's id. The automations are still found by their names.
		say(env, "gadfly's record of the bot, %s, cannot be read, so orca-bots finds the automations by their names: %v\n", gadflyState(env.Settings), err)
		return nil
	}
	if err := bot.WriteState(Spec(), env.Settings, st); err != nil {
		return err
	}
	say(env, "took over gadfly's record of the bot from %s\n", gadflyState(env.Settings))
	return nil
}

// gadflyRecord reads gadfly's record of the bot. found is false when there is none, or when it cannot be read as
// a file; err then says why, and is nil for no file at all. A file that is not one JSON object is found, with
// its error.
func gadflyRecord(env settings.Env) (st bot.State, found bool, err error) {
	b, err := os.ReadFile(gadflyState(env))
	if errors.Is(err, fs.ErrNotExist) {
		return bot.State{}, false, nil
	}
	if err != nil {
		return bot.State{}, false, err
	}
	st = bot.NewState()
	if err := json.Unmarshal(b, &st); err != nil {
		return bot.State{}, true, err
	}
	if st.Automations == nil {
		st.Automations = map[string]string{}
	}
	if st.Tools == nil {
		st.Tools = map[string]string{}
	}
	return st, true, nil
}

// recorded is gadfly's record of the bot, while orca-bots has none: the commands that only read use it before
// the takeover. It writes nothing.
func recorded(env bot.Env) (bot.State, bool) {
	st, found, err := gadflyRecord(env.Settings)
	return st, found && err == nil
}

// takenOver reports whether orca-bots has its own state for the bot, which the takeover writes.
func takenOver(env bot.Env) bool {
	_, found, err := bot.ReadState(Spec(), env.Settings)
	return found || err != nil
}

// unknownBot is gadfly's own line, on stderr with the status 2, for a command that it does not have. A gadfly that
// dropped `gadfly bot` answers the probe so, and nothing else is taken as a sign that gadfly let the bot go.
const unknownBot = `error: unknown command "bot" for "gadfly"`

// letGo refuses while the installed gadfly still manages the bot. It asks `gadfly bot print sweep`, which a
// gadfly 4 answers with the sweep's steps, and which reads and writes nothing else there. A gadfly that dropped
// the bot knows no `gadfly bot`: it exits 2, with gadfly's own line for an unknown command on stderr. Only that
// answer goes on, and any other refuses. gadfly's version is no sign: a build of gadfly from a clone says the
// version of the last tag, which is a 4 until the release that drops the bot.
//
// gadfly is looked for on PATH, where its installer puts it, and in the prechecks of its own automations: a
// gadfly 4 off the PATH of this shell still rewrites the automations from the shell of the daily run. With
// none found, only a machine with no record of gadfly's bot goes on.
func letGo(ctx context.Context, env bot.Env) error {
	const command = "`gadfly bot print sweep`"
	path, found := findGadfly(env)
	if !found {
		path, found = gadflyOfAutomations(ctx, env)
	}
	if !found {
		// A gadfly that is installed and is not found here would still rewrite the automations at each `gadfly
		// update`. Only a machine with no record of gadfly's bot has nothing that says that one manages it.
		if !hasRecord(env.Settings) {
			return nil
		}
		return &bot.Refusal{
			Msg: "gadfly's record of this bot is at " + gadflyState(env.Settings) + ", and no gadfly was found on PATH, in $GADFLY_INSTALL_DIR, in ~/.local/bin or in the prechecks of gadfly's automations, so orca-bots cannot tell whether gadfly still manages the bot",
			Fix: "put gadfly on PATH, or install it, since the bot's sweep runs it, and run this again",
		}
	}
	// An answer that orca-bots cannot read is gadfly's to explain: the same command, run by hand, says why.
	cannotTell := func(why string) error {
		return &bot.Refusal{
			Msg: "orca-bots cannot tell whether gadfly still manages this bot: " + command + " " + why,
			Fix: "run `" + bot.ShellWord(path) + " bot print sweep` to see why, and run this again once it says that it has no `bot` command",
		}
	}
	res, err := env.Run.Capture(ctx, proc.Cmd{Name: path, Args: []string{"bot", "print", Sweep}, Limit: flavorLimit})
	switch {
	case err != nil:
		return cannotTell("did not answer: " + err.Error())
	case res.Status == 2 && slices.Contains(strings.Split(strings.ReplaceAll(string(res.Stderr), "\r\n", "\n"), "\n"), unknownBot):
		return nil
	case res.Status == 0:
		return &bot.Refusal{
			Msg: "gadfly 4 still has `gadfly bot`, whose `gadfly update` would rewrite this bot's automations back to gadfly's wording; update gadfly first",
			Fix: "update gadfly to a release without `gadfly bot`, and run this again",
		}
	}
	why := fmt.Sprintf("exited with status %d", res.Status)
	if line := firstLine(string(res.Stderr)); line != "" {
		why += ": " + line
	}
	return cannotTell(why)
}

// hasRecord reports whether gadfly's record of the bot is there, readable or not.
func hasRecord(env settings.Env) bool {
	_, err := os.Lstat(gadflyState(env))
	return !errors.Is(err, fs.ErrNotExist)
}

// gadflyOfAutomations finds the gadfly that gadfly's own automations run: each precheck that `gadfly bot` wrote is
// "<path>/gadfly sweep --check" or "<path>/gadfly update --check". It asks Orca, and only reads. found is false
// when no such gadfly is there.
func gadflyOfAutomations(ctx context.Context, env bot.Env) (path string, found bool) {
	autos, err := (orca.Client{Run: env.Run}).Automations(ctx, time.Minute)
	if err != nil {
		return "", false
	}
	for _, a := range autos {
		for _, check := range []string{" sweep --check", " update --check"} {
			word, ok := strings.CutSuffix(strings.TrimSpace(a.Precheck), check)
			if !ok {
				continue
			}
			// A path with a character that a shell reads is one quoted word.
			if unquoted, ok := strings.CutPrefix(word, "'"); ok {
				word = strings.ReplaceAll(strings.TrimSuffix(unquoted, "'"), `'\''`, "'")
			}
			if filepath.IsAbs(word) && filepath.Base(word) == "gadfly" && program(word) {
				return word, true
			}
		}
	}
	return "", false
}

// copySettings asks gadfly for its settings of the bot, and writes each that its owner set, in gadfly's settings
// file or a variable, into orca-bots' settings file, where that file does not set it yet. A machine with no gadfly
// has nothing to copy. A gadfly whose settings cannot be read is an error.
func copySettings(ctx context.Context, env bot.Env) ([]string, error) {
	answer := askGadfly(ctx, env)
	switch {
	case answer.missing:
		return nil, nil
	case answer.err != nil:
		return nil, answer.err
	}
	values := map[string]any{}
	for _, name := range carried {
		v, there := answer.rows["bot."+name]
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
