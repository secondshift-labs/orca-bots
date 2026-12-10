package update

import (
	"context"
	"errors"

	"github.com/secondshift-labs/orca-bots/internal/harness"
	"github.com/secondshift-labs/orca-bots/internal/settings"
)

// Plugins installs the orca-bots plugin at this binary's version into each harness that the setting
// update.harnesses names, or into each one on PATH when the setting has no value. It prints one line for each
// harness, and that running sessions must be restarted. One harness that fails does not stop the others: it
// is named with the command that failed, and behind names it.
//
// It holds the update's lock while it changes a harness, so that two updates do not remove and add the same
// marketplace at once.
//
// It records nothing itself. The last step of an update records how it ended with FinishEnded, this step and
// the bots' together.
func Plugins(ctx context.Context, e Env) (behind []string, err error) {
	if !isRelease(e.Version) {
		return nil, &Refusal{Msg: "this orca-bots is a build from a clone (" + e.Version + "), and the plugin is installed at a release's tag", Fix: InstallCommand}
	}
	s, err := settings.Load(e.Settings, settings.Update)
	if err != nil {
		return nil, err
	}
	names, chosen, err := s.List("update.harnesses")
	if err != nil {
		return nil, err
	}
	if !chosen {
		names = e.onPath()
	}
	if len(names) == 0 {
		e.say("no harness to install the plugin into")
		return nil, nil
	}
	held, err := e.takeLock(ctx, s, "orca-bots update --plugins")
	if err != nil {
		return nil, err
	}
	defer func() { _ = held.Release() }()
	installed := false
	for _, name := range names {
		h, _ := harness.Named(name)
		if _, err := e.Run.LookPath(name); err != nil {
			e.say("%s: not on PATH, and the setting update.harnesses names it", name)
			behind = append(behind, name)
			continue
		}
		outcome, err := h.Install(ctx, e.Run, e.Version)
		switch {
		case err != nil:
			e.say("%s: the plugin was not installed: %v", name, err)
			// The rest of what the command printed goes below its line. In the background this log is
			// the one place that keeps it.
			var failure *harness.Failure
			if errors.As(err, &failure) {
				for _, line := range failure.More() {
					e.say("  %s", line)
				}
			}
			behind = append(behind, name)
		case outcome.LeftAlone != "":
			e.say("%s: left alone: %s", name, outcome.LeftAlone)
		case outcome.Already:
			e.say("%s: the plugin is at v%s", name, e.Version)
		default:
			e.say("%s: installed the plugin at v%s", name, e.Version)
			installed = true
		}
	}
	if installed {
		e.say("restart running sessions to load the plugin")
	}
	return behind, nil
}

// onPath lists the harnesses that this machine has on PATH.
func (e Env) onPath() []string {
	var names []string
	for _, h := range harness.All {
		if _, err := e.Run.LookPath(h.Name); err == nil {
			names = append(names, h.Name)
		}
	}
	return names
}
