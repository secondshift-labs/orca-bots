package settings

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// table is the update's keys and a bot's few, as the command line joins them.
var table = append(slices.Clone(Update),
	Key{Path: "bot.name", Kind: Text, Default: "Reviewer", Check: NotEmpty},
	Key{Path: "bot.precheckSeconds", Kind: Whole, Default: 60, Check: Between(1, 600)},
	Key{Path: "bot.folder", Kind: Text, Folder: true, Check: Folder},
)

// env is a home folder of its own, with these variables.
func env(t *testing.T, vars map[string]string) Env {
	t.Helper()
	return Env{Home: t.TempDir(), Lookup: func(name string) (string, bool) { v, ok := vars[name]; return v, ok }}
}

func writeFile(t *testing.T, e Env, text string) {
	t.Helper()
	path := FilePath(e)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTheFoldersFollowXDG(t *testing.T) {
	e := env(t, nil)
	if got := FilePath(e); got != filepath.Join(e.Home, ".config", "orca-bots", "settings.json") {
		t.Errorf("FilePath = %s", got)
	}
	if got := StateDir(e); got != filepath.Join(e.Home, ".local", "state", "orca-bots") {
		t.Errorf("StateDir = %s", got)
	}
	// gadfly keeps its own state beside orca-bots', in the same state home.
	if got := StateHome(e); got != filepath.Join(e.Home, ".local", "state") {
		t.Errorf("StateHome = %s", got)
	}
	e = env(t, map[string]string{"XDG_CONFIG_HOME": "/xdg/config", "XDG_STATE_HOME": "/xdg/state"})
	if FilePath(e) != "/xdg/config/orca-bots/settings.json" || StateDir(e) != "/xdg/state/orca-bots" {
		t.Errorf("with XDG: %s, %s", FilePath(e), StateDir(e))
	}
	// A value that is no full path is passed over, as the specification says.
	e = env(t, map[string]string{"XDG_CONFIG_HOME": "relative"})
	if got := FilePath(e); got != filepath.Join(e.Home, ".config", "orca-bots", "settings.json") {
		t.Errorf("with a relative XDG_CONFIG_HOME: %s", got)
	}
	for path, want := range map[string]string{"~": "/home/me", "~/orca": "/home/me/orca", "/abs": "/abs", "~other": "~other"} {
		if got := ExpandHome(path, "/home/me"); got != want {
			t.Errorf("ExpandHome(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestAValueComesFromTheFileThenTheDefaultsThenTheBuiltInValue(t *testing.T) {
	e := env(t, nil)
	writeFile(t, e, `{"update": {"auto": false}, "bot": {"name": "From File"}}`)
	s, err := Load(e, table)
	if err != nil {
		t.Fatal(err)
	}
	s.Under(func(path string) (any, string, bool) {
		switch path {
		case "bot.name":
			return "From Flavor", "flavor acme", true
		case "bot.precheckSeconds":
			return 90.0, "flavor acme", true
		}
		return nil, "", false
	})
	for path, want := range map[string]Value{
		"update.auto":         {Path: "update.auto", V: false, Source: "file"},
		"bot.name":            {Path: "bot.name", V: "From File", Source: "file"},
		"bot.precheckSeconds": {Path: "bot.precheckSeconds", V: 90, Source: "flavor acme"},
		"update.noticeHours":  {Path: "update.noticeHours", V: 24, Source: "built-in"},
	} {
		if got, err := s.Resolve(path); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %+v, %v; want %+v", path, got, err, want)
		}
	}
	if _, err := s.Resolve("bot.nothing"); err == nil {
		t.Error("a key that the table lacks resolved")
	}
	// The typed readers.
	if n, err := s.Int("bot.precheckSeconds"); n != 90 || err != nil {
		t.Errorf("Int = %d, %v", n, err)
	}
	if b, err := s.Bool("update.auto"); b || err != nil {
		t.Errorf("Bool = %v, %v", b, err)
	}
	if items, has, err := s.List("update.harnesses"); items != nil || has || err != nil {
		t.Errorf("List of a key with no value = %v, %v, %v", items, has, err)
	}
}

func TestAValueThatFailsItsCheckNamesWhereItCameFrom(t *testing.T) {
	e := env(t, nil)
	writeFile(t, e, `{"update": {"noticeHours": 0, "auto": "yes", "harnesses": ["vim"]}}`)
	s, err := Load(e, table)
	if err != nil {
		t.Fatal(err)
	}
	for path, msg := range map[string]string{
		"update.noticeHours": "must be at least 1",
		"update.auto":        "must be true or false",
		"update.harnesses":   `"vim" is not one of claude, codex, pi`,
	} {
		_, err := s.Resolve(path)
		var invalid *Invalid
		if !errors.As(err, &invalid) || invalid.Path != path || invalid.File != FilePath(e) || invalid.Msg != msg {
			t.Errorf("%s: %v, want %q from the file", path, err, msg)
		}
	}
	s.Under(func(path string) (any, string, bool) { return 0.0, "flavor acme", path == "bot.precheckSeconds" })
	if _, err := s.Resolve("bot.precheckSeconds"); err == nil || err.Error() != "the setting bot.precheckSeconds in the flavor acme must be from 1 to 600" {
		t.Errorf("a default's value: %v", err)
	}
}

func TestAFileThatIsNotThereIsNoSettingAndOneThatIsNotAnObjectIsAnError(t *testing.T) {
	e := env(t, nil)
	s, err := Load(e, table)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Resolve("update.auto"); v.Source != "built-in" {
		t.Errorf("with no file: %+v", v)
	}
	for _, text := range []string{`{"update": `, `[]`, `"text"`} {
		writeFile(t, e, text)
		if _, err := Load(e, table); err == nil || !strings.Contains(err.Error(), FilePath(e)) || !strings.Contains(err.Error(), "is not one JSON object") {
			t.Errorf("%s: %v", text, err)
		}
	}
}

func TestUnknownNamesTheKeysThatTheTableLacks(t *testing.T) {
	e := env(t, nil)
	writeFile(t, e, `{"future": 1, "update": {"auto": true, "later": 2}, "otherbot": {"name": "x"}}`)
	s, err := Load(e, table)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Unknown(); !reflect.DeepEqual(got, []string{"future", "otherbot.name", "update.later"}) {
		t.Errorf("Unknown = %q", got)
	}
}

func TestSetChecksTheValueAndKeepsTheRestOfTheFile(t *testing.T) {
	e := env(t, nil)
	writeFile(t, e, `{"future": {"kept": true}}`)
	if v, err := Set(e, table, "update.harnesses", []string{"claude", "pi"}); err != nil || !reflect.DeepEqual(v, []string{"claude", "pi"}) {
		t.Errorf("a list: %v, %v", v, err)
	}
	if v, err := Set(e, table, "update.noticeHours", []string{"6"}); err != nil || v != 6 {
		t.Errorf("a number: %v, %v", v, err)
	}
	// A folder from the working folder is written as its full path.
	folder := t.TempDir()
	t.Chdir(filepath.Dir(folder))
	if v, err := Set(e, table, "bot.folder", []string{filepath.Base(folder)}); err != nil || v != folder {
		t.Errorf("a folder: %v, %v, want %s", v, err, folder)
	}
	b, _ := os.ReadFile(FilePath(e))
	for _, want := range []string{`"kept": true`, `"noticeHours": 6`, `"claude"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the file lacks %s:\n%s", want, b)
		}
	}
	for _, c := range []struct {
		path  string
		words []string
		want  string
		bad   bool
	}{
		{"update.nothing", []string{"1"}, "update.nothing is not a setting", false},
		{"update.noticeHours", []string{"soon"}, `the value for update.noticeHours is not valid: takes a whole number, and got "soon"`, false},
		{"update.noticeHours", []string{"0"}, "the value for update.noticeHours is not valid: must be at least 1", false},
		{"update.auto", []string{"yes"}, `the value for update.auto is not valid: takes true or false, and got "yes"`, false},
		{"update.version", []string{"latest"}, "", false},
		{"bot.name", []string{""}, "the value for bot.name is not valid: must not be empty", false},
		{"update.noticeHours", nil, "update.noticeHours takes one value, and got 0", true},
	} {
		_, err := Set(e, table, c.path, c.words)
		var refused *Refused
		var bad *BadUse
		switch {
		case c.bad && !errors.As(err, &bad):
			t.Errorf("%s %q: %v, want a bad use", c.path, c.words, err)
		case !c.bad && !errors.As(err, &refused):
			t.Errorf("%s %q: %v, want a refusal", c.path, c.words, err)
		case c.want != "" && err.Error() != c.want:
			t.Errorf("%s %q: %q, want %q", c.path, c.words, err, c.want)
		}
	}
}

func TestUnsetRemovesOneKey(t *testing.T) {
	e := env(t, nil)
	writeFile(t, e, `{"update": {"auto": false, "noticeHours": 2}, "gone": {"old": 1}}`)
	if removed, err := Unset(e, table, "update.auto"); !removed || err != nil {
		t.Errorf("update.auto: %v, %v", removed, err)
	}
	if removed, err := Unset(e, table, "update.auto"); removed || err != nil {
		t.Errorf("a second time: %v, %v", removed, err)
	}
	// A key that only a newer orca-bots knows is removed too, and so is a group that the table lacks.
	if removed, err := Unset(e, table, "gone"); !removed || err != nil {
		t.Errorf("a group that the table lacks: %v, %v", removed, err)
	}
	// A group of the table's keys is refused: one command removes one key.
	var refused *Refused
	if _, err := Unset(e, table, "update"); !errors.As(err, &refused) || refused.Fix == "" {
		t.Errorf("a group of keys: %v", err)
	}
	b, _ := os.ReadFile(FilePath(e))
	if !strings.Contains(string(b), `"noticeHours": 2`) || strings.Contains(string(b), "auto") || strings.Contains(string(b), "gone") {
		t.Errorf("the file:\n%s", b)
	}
}

func TestSetRawWritesOnlyTheKeysThatTheFileLacks(t *testing.T) {
	e := env(t, nil)
	writeFile(t, e, `{"bot": {"name": "Mine"}}`)
	wrote, err := SetRaw(e, table, map[string]any{"bot.name": "Theirs", "bot.precheckSeconds": 90.0})
	if err != nil || !reflect.DeepEqual(wrote, []string{"bot.precheckSeconds"}) {
		t.Errorf("wrote %q, %v", wrote, err)
	}
	s, _ := Load(e, table)
	if name, _ := s.Text("bot.name"); name != "Mine" {
		t.Errorf("bot.name = %q, want the file's own", name)
	}
	if n, _ := s.Int("bot.precheckSeconds"); n != 90 {
		t.Errorf("bot.precheckSeconds = %d", n)
	}
	// With nothing to write, the file is not written.
	before, _ := os.Stat(FilePath(e))
	if wrote, err := SetRaw(e, table, map[string]any{"bot.name": "Again"}); wrote != nil || err != nil {
		t.Errorf("nothing to write: %q, %v", wrote, err)
	}
	if after, _ := os.Stat(FilePath(e)); !after.ModTime().Equal(before.ModTime()) {
		t.Error("the file was written with nothing to write")
	}
}

func TestTheChecks(t *testing.T) {
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, "orca"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		check func(any, string) error
		v     any
		ok    bool
	}{
		{Cron, "0 9-17 * * 1-5", true},
		{Cron, "*/5 * * * *", true},
		{Cron, "0 9 * *", false},
		{Cron, "0 9 * * mon;rm", false},
		{Folder, "~/orca", true},
		{Folder, filepath.Join(home, "orca"), true},
		{Folder, "~/nothing", false},
		{Between(1, 600), 600, true},
		{Between(1, 600), 601, false},
		{AtLeast(1), 0, false},
		{OneOf("a", "b"), "b", true},
		{OneOf("a", "b"), "c", false},
		{Each(OneOf("a")), []string{"a", "a"}, true},
		{Each(OneOf("a")), []string{"a", "b"}, false},
		{NotEmpty, "", false},
	} {
		if err := c.check(c.v, home); (err == nil) != c.ok {
			t.Errorf("%v: %v, want ok %v", c.v, err, c.ok)
		}
	}
	// The pin takes a release, with or without its v.
	key, _ := Update.Find("update.version")
	for v, ok := range map[string]bool{"1.2.3": true, "v1.2.3": true, "latest": false, "1.2": false} {
		if err := key.Check(v, home); (err == nil) != ok {
			t.Errorf("update.version %q: %v", v, err)
		}
	}
}

func TestFormat(t *testing.T) {
	for want, v := range map[string]any{"none": nil, `""`: "", "text": "text", `["a","b"]`: []string{"a", "b"}, "[]": []string{}, "60": 60, "true": true} {
		if got := Format(v); got != want {
			t.Errorf("Format(%#v) = %q, want %q", v, got, want)
		}
	}
	if got := Format([]string(nil)); got != "none" {
		t.Errorf("Format(nil list) = %q", got)
	}
}
