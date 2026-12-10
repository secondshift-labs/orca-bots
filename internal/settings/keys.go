package settings

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
)

// Kind is the type of a key's value.
type Kind int

// The kinds, with the Go type that holds a value of each.
const (
	Text  Kind = iota // string
	List              // []string
	Whole             // int
	Bool              // bool
)

func (k Kind) String() string {
	return [...]string{"text", "list of text", "whole number", "true or false"}[k]
}

// Key is one row of the settings table.
type Key struct {
	// Path is the key's name: names joined by dots. The part before the first dot is its group.
	Path string
	Kind Kind
	// Help says in one sentence what the key is for.
	Help string
	// Choices lists every value that the key takes, for a key that takes only named ones.
	Choices []string
	// Default is the built-in value. Nil means that the key has none.
	Default any
	// Folder says that the value names a folder, or that each item of a list does.
	Folder bool
	// Check returns what is wrong with a value, or nil. Nil takes any value of the kind.
	Check func(v any, home string) error
}

// Table is a list of keys. The commands read the table of every key: the update's and each bot's. A package
// that reads its own keys loads the settings with its own table, and the file's other keys are left alone.
type Table []Key

// Find returns the row for a key's path.
func (t Table) Find(path string) (Key, bool) {
	i := slices.IndexFunc(t, func(k Key) bool { return k.Path == path })
	if i < 0 {
		return Key{}, false
	}
	return t[i], true
}

var (
	release   = regexp.MustCompile(`^v?\d+\.\d+\.\d+$`)
	cronField = regexp.MustCompile(`^[0-9A-Za-z*,/-]+$`)
)

// Attestations are the values of update.attestation.
var Attestations = []string{"when-present", "required"}

// Harnesses are the values of update.harnesses: the harnesses that the harness package installs the plugin
// in. A test holds the two lists the same.
var Harnesses = []string{"claude", "codex", "pi"}

// Update is the table of the update's keys.
var Update = Table{
	{Path: "update.version", Kind: Text, Help: "A release to hold this machine at.",
		Check: Matches(release, "X.Y.Z, with or without a leading v")},
	{Path: "update.auto", Kind: Bool, Default: true, Help: "Whether a command installs a newer release in the background."},
	{Path: "update.notice", Kind: Bool, Default: true, Help: "Whether a command says that a newer release exists."},
	{Path: "update.noticeHours", Kind: Whole, Default: 24, Check: AtLeast(1), Help: "How often a command looks for a newer release."},
	{Path: "update.noticeSeconds", Kind: Whole, Default: 2, Check: AtLeast(1), Help: "How long that look may take."},
	{Path: "update.lockWaitSeconds", Kind: Whole, Default: 60, Check: AtLeast(0), Help: "How long an update waits for another update to finish."},
	{Path: "update.checkSeconds", Kind: Whole, Default: 45, Check: AtLeast(1), Help: "When `orca-bots update --check` gives up and lets the update run."},
	{Path: "update.attestation", Kind: Text, Default: "when-present", Choices: Attestations, Check: OneOf(Attestations...),
		Help: "Whether an update needs the release to carry an attestation."},
	{Path: "update.harnesses", Kind: List, Choices: Harnesses, Check: Each(OneOf(Harnesses...)),
		Help: "The harnesses whose orca-bots plugin an update installs. With no value, each one on PATH."},
}

// AtLeast is the check of a whole number that has a floor.
func AtLeast(n int) func(any, string) error {
	return func(v any, _ string) error {
		if v.(int) < n {
			return fmt.Errorf("must be at least %d", n)
		}
		return nil
	}
}

// Between is the check of a whole number that has a floor and a ceiling.
func Between(lo, hi int) func(any, string) error {
	return func(v any, _ string) error {
		if n := v.(int); n < lo || n > hi {
			return fmt.Errorf("must be from %d to %d", lo, hi)
		}
		return nil
	}
}

// NotEmpty is the check of a text that has to have one.
func NotEmpty(v any, _ string) error {
	if v.(string) == "" {
		return fmt.Errorf("must not be empty")
	}
	return nil
}

// OneOf is the check of a text that takes only named values.
func OneOf(allowed ...string) func(any, string) error {
	return func(v any, _ string) error {
		if !slices.Contains(allowed, v.(string)) {
			return fmt.Errorf("%q is not one of %s", v, strings.Join(allowed, ", "))
		}
		return nil
	}
}

// Matches is the check of a text of one form, which form describes.
func Matches(re *regexp.Regexp, form string) func(any, string) error {
	return func(v any, _ string) error {
		if !re.MatchString(v.(string)) {
			return fmt.Errorf("%q is not %s", v, form)
		}
		return nil
	}
}

// Each applies a check of one text to every item of a list.
func Each(check func(any, string) error) func(any, string) error {
	return func(v any, home string) error {
		for _, item := range v.([]string) {
			if err := check(item, home); err != nil {
				return err
			}
		}
		return nil
	}
}

// Folder is the check of a text that names a folder that is there. A leading ~ is the home folder.
func Folder(v any, home string) error {
	info, err := os.Stat(ExpandHome(v.(string), home))
	if err != nil || !info.IsDir() {
		return fmt.Errorf("%q is not a folder", v)
	}
	return nil
}

// Cron accepts five fields. Orca reads the schedule, and this only catches a value of the wrong shape.
func Cron(v any, _ string) error {
	parts := strings.Fields(v.(string))
	if len(parts) != 5 {
		return fmt.Errorf("%q is not five cron fields", v)
	}
	for _, p := range parts {
		if !cronField.MatchString(p) {
			return fmt.Errorf("%q is not five cron fields", v)
		}
	}
	return nil
}
