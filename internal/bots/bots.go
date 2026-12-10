// Package bots is the registry: the one place that lists the bots of orca-bots. A new bot is a package of its own
// under internal/bots that returns a bot.Spec, and one line in All below. Nothing else changes: the commands,
// the settings, the update and the doctor read every bot from here.
package bots

import (
	"github.com/secondshift-labs/orca-bots/internal/bot"
	"github.com/secondshift-labs/orca-bots/internal/bots/gadflyreview"
)

// All lists every bot, in the order that the help and `orca-bots bots` show them.
func All() []*bot.Spec {
	return []*bot.Spec{
		gadflyreview.Spec(),
	}
}

// Find returns the bot with an id.
func Find(id string) (*bot.Spec, bool) {
	for _, s := range All() {
		if s.ID == id {
			return s, true
		}
	}
	return nil, false
}
