package bot

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

// The engine's own tests are of the spec: what Check refuses, and the keys and texts that a spec gives. The
// tests of each command run against a real bot's spec in that bot's package, with a stand-in Orca.

func echo() *Spec {
	return &Spec{
		ID:          "echo",
		Summary:     "Say hello",
		Name:        "Echo",
		Describe:    "I say hello.",
		SetupSteps:  "Make {{botName}}.",
		Automations: []Automation{{Kind: "hello", About: "the greeting", Name: "echo hello", Schedule: "0 9 * * *", Steps: "Say hello."}},
		Precheck:    func(context.Context, Precheck) (bool, error) { return true, nil },
	}
}

func TestCheckRefusesASpecThatLacksAPart(t *testing.T) {
	if err := echo().Check(); err != nil {
		t.Fatalf("a whole spec: %v", err)
	}
	for want, change := range map[string]func(s *Spec){
		"is not lower-case letters":       func(s *Spec) { s.ID = "Echo" },
		"lacks a summary":                 func(s *Spec) { s.Summary = "" },
		"has no automation":               func(s *Spec) { s.Automations = nil },
		"has no precheck":                 func(s *Spec) { s.Precheck = nil },
		"a project with no folder":        func(s *Spec) { s.Project = "p" },
		"an image with no name":           func(s *Spec) { s.Image = []byte{1} },
		"or is there twice":               func(s *Spec) { s.Automations = append(s.Automations, s.Automations[0]) },
		"or is setup":                     func(s *Spec) { s.Automations[0].Kind = SetupText },
		"lacks a name, steps or an about": func(s *Spec) { s.Automations[0].Steps = "" },
		"is not five cron fields":         func(s *Spec) { s.Automations[0].Schedule = "daily" },
		// A bot's command sits beside orca-bots' own, and one of the same name would hide it.
		`the id "update" names a command of orca-bots`:   func(s *Spec) { s.ID = "update" },
		`the id "settings" names a command of orca-bots`: func(s *Spec) { s.ID = "settings" },
		`the id "help" names a command of orca-bots`:     func(s *Spec) { s.ID = "help" },
		// {{botName}} is the engine's word for the bot's name, and the kind bot would give its automation the
		// same word.
		"or is bot": func(s *Spec) { s.Automations[0].Kind = "bot" },
	} {
		s := echo()
		change(s)
		if err := s.Check(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestASpecGivesItsKeysUnderItsID(t *testing.T) {
	var paths []string
	for _, k := range echo().Keys() {
		paths = append(paths, k.Path)
	}
	// A bot with no project has no project keys.
	want := []string{"echo.name", "echo.helloName", "echo.helloSchedule", "echo.precheckSeconds", "echo.precheckPath", "echo.statusRuns"}
	if !reflect.DeepEqual(paths, want) {
		t.Errorf("keys %q, want %q", paths, want)
	}
	s := echo()
	s.Project, s.ProjectFolder = "p", "~/p"
	if keys := s.Keys(); keys[1].Path != "echo.project" || keys[2].Path != "echo.projectFolder" || keys[2].Default != "~/p" {
		t.Errorf("with a project: %+v", keys[:3])
	}
	if texts := echo().Texts(); !reflect.DeepEqual(texts, []string{"hello", "setup"}) {
		t.Errorf("texts %q", texts)
	}
}

func TestTheTextsHoldTheBinaryAsOneWord(t *testing.T) {
	c := Config{Name: "Echo", Binary: "/Users/me/my tools/orca-bots", Names: map[string]string{}, Schedules: map[string]string{}}
	prompt, check := c.Wanted(echo(), "hello")
	if prompt != "Run `'/Users/me/my tools/orca-bots' echo print hello` and follow what it prints." || check != "'/Users/me/my tools/orca-bots' echo precheck hello --seconds 0" {
		t.Errorf("prompt %q, precheck %q", prompt, check)
	}
	if got := Unfilled("{{botName}} {{helloCheck}} {{nothing}}", echo(), Env{}, c); !reflect.DeepEqual(got, []string{"{{nothing}}"}) {
		t.Errorf("Unfilled = %q", got)
	}
	// A prompt that another program wrote is ours when it is the one sentence with this bot's command.
	if !Sentence("Run `/opt/gadfly bot print sweep` and follow what it prints.", " bot print sweep") || Sentence("Do it.", " bot print sweep") {
		t.Error("Sentence")
	}
}
