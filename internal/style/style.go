// Package style is the one place where orca-bots' appearance on a terminal is decided, so that every
// editor and the one-shot commands look like one program. It follows loupe's: the same palette, the same roles,
// and the same rule for when color is on.
package style

import (
	"image/color"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

// Style renders text for one output. Color is false when the output is not a terminal, under NO_COLOR, and on a
// terminal that has no color. Then no escape sequence is written at all, and the words carry every state.
//
// A caller names a role and never a color: Good, Warn and Bad for a state, Accent for what is selected, Dim for
// what recedes, Brand for the program's name, and Match for the part of a line that a search found.
type Style struct {
	Color bool
	// Dark says that the terminal's background is dark, which picks the half of the palette.
	Dark    bool
	profile colorprofile.Profile

	Bold, Dim, Accent, Good, Warn, Bad, Brand, Match lipgloss.Style
}

// New builds the styles for one output. terminal says whether the output is a terminal, and lookup reads an
// environment variable. A nil lookup means that none is set.
func New(terminal bool, lookup func(name string) (string, bool)) Style {
	if !terminal {
		return Plain()
	}
	get := func(name string) string {
		if lookup == nil {
			return ""
		}
		v, _ := lookup(name)
		return v
	}
	// Every value of NO_COLOR that is not empty turns all color off, as in loupe.
	if get("NO_COLOR") != "" {
		return Plain()
	}
	var env []string
	for _, name := range []string{"TERM", "COLORTERM", "TERM_PROGRAM", "TMUX", "CLICOLOR", "CLICOLOR_FORCE"} {
		if v := get(name); v != "" {
			env = append(env, name+"="+v)
		}
	}
	dark := true
	if parts := strings.Split(get("COLORFGBG"), ";"); len(parts) > 1 {
		if bg, err := strconv.Atoi(parts[len(parts)-1]); err == nil {
			dark = bg < 7 || bg == 8
		}
	}
	return ForProfile(colorprofile.Env(env), dark)
}

// Plain is the style with no color: every role renders its text as it is.
func Plain() Style {
	return ForProfile(colorprofile.NoTTY, true)
}

// ForProfile builds the styles for what a terminal can show and for its background. New calls it. A test calls
// it to get color without a terminal.
func ForProfile(profile colorprofile.Profile, dark bool) Style {
	s := Style{profile: profile, Dark: dark, Color: profile > colorprofile.ASCII}
	plain := lipgloss.NewStyle()
	if !s.Color {
		s.Bold, s.Dim, s.Accent, s.Good, s.Warn, s.Bad, s.Brand, s.Match = plain, plain, plain, plain, plain, plain, plain, plain
		return s
	}
	s.Bold = plain.Bold(true)
	// The logo's amber, for the program's name only.
	s.Brand = s.Bold.Foreground(s.catppuccin(swatch{"#edb447", 11, 215}, swatch{"#b57d26", 3, 136}))
	// Dim is a color and not the faint attribute, which some terminals draw unevenly.
	s.Dim = plain.Foreground(s.catppuccin(swatch{"#7f839c", 12, 103}, swatch{"#8c8fa1", 12, 103}))
	s.Accent = plain.Foreground(s.catppuccin(swatch{"#89b3fa", 12, 111}, swatch{"#1e66f5", 12, 27}))
	s.Good = plain.Foreground(s.catppuccin(swatch{"#a6e3a1", 10, 151}, swatch{"#40a02b", 2, 70}))
	s.Warn = plain.Foreground(s.catppuccin(swatch{"#f9e2af", 11, 223}, swatch{"#df8e1d", 9, 172}))
	s.Bad = plain.Foreground(s.catppuccin(swatch{"#f38ba8", 13, 211}, swatch{"#d20f38", 0, 232}))
	s.Match = s.Warn.Bold(true)
	return s
}

// swatch is one color of the Catppuccin palette, with the two colors that stand in for it on a terminal with
// fewer of them. They are loupe's values, pinned so that a converter's rounding cannot change them.
type swatch struct {
	rgb           string
	ansi, ansi256 uint8
}

// catppuccin picks the Mocha color on a dark background and the Latte color on a light one.
func (s Style) catppuccin(mocha, latte swatch) color.Color {
	c := latte
	if s.Dark {
		c = mocha
	}
	return lipgloss.Complete(s.profile)(ansi.BasicColor(c.ansi), ansi.IndexedColor(c.ansi256), lipgloss.Color(c.rgb))
}

// Paint renders text in a role. With color off, or for no text, it returns the text as it is.
func (s Style) Paint(role lipgloss.Style, text string) string {
	if !s.Color || text == "" {
		return text
	}
	return role.Render(text)
}

// Box draws a rounded border around one line of text, as wide as width with the border. Text that is longer
// than the room inside is cut, so the box is always three lines. With color off it returns the text with no
// border, so that plain output has no drawing characters.
func (s Style) Box(text string, width int) string {
	if !s.Color {
		return text
	}
	// Two columns of border and two of padding.
	inside := max(1, width-4)
	text = ansi.Truncate(text, inside, "…")
	text += strings.Repeat(" ", inside-ansi.StringWidth(text))
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(s.Dim.GetForeground()).
		Padding(0, 1).
		Render(text)
}

// Strip removes every escape sequence from text. A test compares what is left with the plain output.
func Strip(text string) string { return ansi.Strip(text) }
