package bots

import (
	"strings"
	"testing"

	"github.com/secondshift-labs/orca-bots/internal/bot"
	"github.com/secondshift-labs/orca-bots/internal/proc"
	"github.com/secondshift-labs/orca-bots/internal/settings"
	"github.com/secondshift-labs/orca-bots/internal/testutil/standin"
)

// The registry is the one place that lists the bots. These tests hold every bot that it lists to what the
// engine and the command line need of a bot, so that a new bot's package fails here, and not on a machine.

func TestEachBotsSpecIsWhole(t *testing.T) {
	if len(All()) == 0 {
		t.Fatal("the registry lists no bot")
	}
	for _, s := range All() {
		if err := s.Check(); err != nil {
			t.Errorf("%s: %v", s.ID, err)
		}
		// Each bot has a guide of its own, which is its skill. The plugin's stub of that skill names it.
		if !strings.Contains(s.Guide, "name: orca-bots-"+s.ID+"\n") {
			t.Errorf("%s: the guide does not name the skill orca-bots-%s", s.ID, s.ID)
		}
	}
}

func TestEachBotHasAnIdOfItsOwn(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range All() {
		if seen[s.ID] {
			t.Errorf("two bots have the id %s", s.ID)
		}
		seen[s.ID] = true
	}
	// A bot's keys are under its id, so no two bots and no bot and the update share a key.
	keys := map[string]string{}
	for _, k := range settings.Update {
		keys[k.Path] = "the update"
	}
	for _, s := range All() {
		for _, k := range s.Keys() {
			if owner, there := keys[k.Path]; there {
				t.Errorf("the key %s is %s's and %s's", k.Path, owner, s.ID)
			}
			if !strings.HasPrefix(k.Path, s.ID+".") {
				t.Errorf("the key %s of %s is not under its id", k.Path, s.ID)
			}
			keys[k.Path] = s.ID
		}
	}
}

func TestFindGivesTheBotOfAnID(t *testing.T) {
	for _, s := range All() {
		if found, ok := Find(s.ID); !ok || found.ID != s.ID {
			t.Errorf("Find(%q) = %v, %v", s.ID, found, ok)
		}
	}
	if found, ok := Find("nobody"); ok || found != nil {
		t.Errorf("Find(nobody) = %v, %v", found, ok)
	}
}

// Every word of every text is filled: a {{word}} that the engine and the bot's Words do not know would reach
// the bot as it is.
func TestEveryTextOfEveryBotIsFilled(t *testing.T) {
	standin.Only(t)
	env := bot.Env{Run: proc.OS{}, Settings: settings.Env{Home: t.TempDir()}}
	for _, s := range All() {
		c := bot.Config{Name: "N", Project: "P", ProjectFolder: "/p", Names: map[string]string{}, Schedules: map[string]string{}, Binary: "/opt/orca-bots/bin/orca-bots"}
		for _, a := range s.Automations {
			c.Names[a.Kind], c.Schedules[a.Kind] = a.Name, a.Schedule
		}
		texts := map[string]string{bot.SetupText: s.SetupSteps, "describe": s.Describe}
		for _, a := range s.Automations {
			texts[a.Kind] = a.Steps
		}
		for name, text := range texts {
			if left := bot.Unfilled(text, s, env, c); len(left) > 0 {
				t.Errorf("%s: the text %s leaves %v as it is", s.ID, name, left)
			}
		}
	}
}
