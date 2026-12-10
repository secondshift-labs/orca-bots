package orca

import (
	"reflect"
	"testing"
)

func TestCompareFindsNothingInASchemaThatHasEveryUse(t *testing.T) {
	var s Schema
	for _, u := range Uses {
		s.Commands = append(s.Commands, Command{Command: u.Command, Flags: append([]string{"help"}, u.Flags...)})
	}
	if gone := Compare(s, Uses); gone != nil {
		t.Errorf("gone = %q, want none", gone)
	}
}

func TestCompareNamesACommandAndAFlagThatWentAway(t *testing.T) {
	// An Orca from before bots: it has the status commands, and none of the bot's.
	s := Schema{Commands: []Command{
		{Command: "status", Flags: []string{"json"}},
		{Command: "agent-context", Flags: []string{"json"}},
		{Command: "automations edit", Flags: []string{"id", "prompt", "json"}},
	}}
	uses := []Use{
		{Command: "status", Flags: []string{"json"}},
		{Command: "bot list", Flags: []string{"json"}},
		{Command: "automations edit", Flags: []string{"id", "prompt", "precheck", "json"}},
	}
	want := []string{"orca bot list", "orca automations edit --precheck"}
	if gone := Compare(s, uses); !reflect.DeepEqual(gone, want) {
		t.Errorf("gone = %q, want %q", gone, want)
	}
}

func TestEveryCallOfThePackageIsInTheTable(t *testing.T) {
	// The commands that the bot commands call. A call that the table lacks is refused before Orca is asked.
	for _, command := range []string{"status", "agent-context", "bot list", "repo list", "repo add", "automations list", "automations create", "automations edit", "automations runs"} {
		if _, known := find(command); !known {
			t.Errorf("%s is not in the table", command)
		}
	}
}
