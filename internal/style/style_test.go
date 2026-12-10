package style

import (
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
)

func env(set map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		v, ok := set[name]
		return v, ok
	}
}

func TestColorIsOnlyForATerminalThatHasIt(t *testing.T) {
	for name, c := range map[string]struct {
		terminal bool
		set      map[string]string
		want     bool
	}{
		"a terminal with colors":     {true, map[string]string{"TERM": "xterm-256color"}, true},
		"a truecolor terminal":       {true, map[string]string{"TERM": "xterm", "COLORTERM": "truecolor"}, true},
		"not a terminal":             {false, map[string]string{"TERM": "xterm-256color"}, false},
		"NO_COLOR is set":            {true, map[string]string{"TERM": "xterm-256color", "NO_COLOR": "1"}, false},
		"NO_COLOR with any value":    {true, map[string]string{"TERM": "xterm-256color", "NO_COLOR": "false"}, false},
		"NO_COLOR is empty":          {true, map[string]string{"TERM": "xterm-256color", "NO_COLOR": ""}, true},
		"a dumb terminal":            {true, map[string]string{"TERM": "dumb"}, false},
		"no TERM at all":             {true, nil, false},
		"NO_COLOR wins over a force": {true, map[string]string{"TERM": "xterm", "NO_COLOR": "1", "CLICOLOR_FORCE": "1"}, false},
	} {
		if got := New(c.terminal, env(c.set)).Color; got != c.want {
			t.Errorf("%s: Color = %v, want %v", name, got, c.want)
		}
	}
	if New(true, nil).Color {
		t.Error("a nil lookup gave color")
	}
}

func TestTheBackgroundPicksTheHalfOfThePalette(t *testing.T) {
	base := map[string]string{"TERM": "xterm-256color", "COLORTERM": "truecolor"}
	for fgbg, dark := range map[string]bool{"": true, "15;0": true, "0;15": false, "7;8": true, "0;7": false, "nonsense": true} {
		set := map[string]string{"COLORFGBG": fgbg}
		for k, v := range base {
			set[k] = v
		}
		if got := New(true, env(set)).Dark; got != dark {
			t.Errorf("COLORFGBG=%q: Dark = %v, want %v", fgbg, got, dark)
		}
	}
	dark, light := ForProfile(colorprofile.TrueColor, true), ForProfile(colorprofile.TrueColor, false)
	if dark.Paint(dark.Good, "ok") == light.Paint(light.Good, "ok") {
		t.Error("the good color is the same on a dark and a light background")
	}
}

func TestPaintAddsOnlyColor(t *testing.T) {
	s := ForProfile(colorprofile.TrueColor, true)
	for name, role := range map[string]interface{ Render(...string) string }{
		"bold": s.Bold, "dim": s.Dim, "accent": s.Accent, "good": s.Good, "warn": s.Warn, "bad": s.Bad, "brand": s.Brand, "match": s.Match,
	} {
		got := role.Render("some text")
		if !strings.Contains(got, "\x1b[") {
			t.Errorf("%s adds no escape sequence: %q", name, got)
		}
		if Strip(got) != "some text" {
			t.Errorf("%s changed the text: %q", name, Strip(got))
		}
	}
	if got := s.Paint(s.Good, ""); got != "" {
		t.Errorf("painting no text gave %q", got)
	}
	// Each lower profile still gives color, from the pinned stand-ins.
	for _, profile := range []colorprofile.Profile{colorprofile.ANSI256, colorprofile.ANSI} {
		lower := ForProfile(profile, true)
		if got := lower.Paint(lower.Bad, "x"); !strings.Contains(got, "\x1b[") || Strip(got) != "x" {
			t.Errorf("%v: %q", profile, got)
		}
	}
}

func TestPlainWritesNoEscapeSequence(t *testing.T) {
	s := Plain()
	if s.Color {
		t.Fatal("the plain style has color")
	}
	for _, got := range []string{s.Paint(s.Bad, "text"), s.Paint(s.Brand, "orca-bots"), s.Box("a line", 40)} {
		if strings.Contains(got, "\x1b") || strings.ContainsAny(got, "╭╮╰╯│─") {
			t.Errorf("plain output has drawing in it: %q", got)
		}
	}
	if got := s.Box("a line", 40); got != "a line" {
		t.Errorf("a plain box = %q", got)
	}
}

func TestBoxDrawsARoundedBorder(t *testing.T) {
	s := ForProfile(colorprofile.TrueColor, true)
	lines := strings.Split(Strip(s.Box("a line", 30)), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "╭") || !strings.HasPrefix(lines[2], "╰") || !strings.Contains(lines[1], "│ a line") {
		t.Errorf("box = %q", lines)
	}
	for i, line := range lines {
		if got := len([]rune(line)); got != 30 {
			t.Errorf("line %d of the box is %d columns wide, want 30: %q", i, got, line)
		}
	}
	// Text that is too long is cut, and the box stays three lines of the same width.
	long := Strip(s.Box(strings.Repeat("a long line ", 20), 30))
	lines = strings.Split(long, "\n")
	if len(lines) != 3 || len([]rune(lines[1])) != 30 || !strings.Contains(lines[1], "…") {
		t.Errorf("a box of long text = %q", lines)
	}
}
