package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// The file is one JSON object. A key's path names its place in it: gadfly-review.name is the field name of the
// object gadfly-review. So the file reads like gadfly's.

// Settings is the file as one command reads it, with the table that names its keys.
type Settings struct {
	env      Env
	table    Table
	path     string
	raw      map[string]any
	defaults Defaults
}

// Defaults gives a key a value that is below the file's and above the built-in one: a default that a gadfly
// flavor sets, which another program resolves. raw is the value as JSON gives it, and source says where it
// came from, such as "flavor acme". ok is false for a key that it gives no value.
type Defaults func(path string) (raw any, source string, ok bool)

// Under puts defaults below the file: a key that the file does not set takes its value from them, and only a
// key that they do not give either takes the built-in value. It returns the settings, for a chain of calls.
func (s *Settings) Under(d Defaults) *Settings {
	s.defaults = d
	return s
}

// Value is a key's value and where it came from: the file, a default that another program gives, such as a
// flavor's, or the built-in value.
type Value struct {
	Path string
	// V is the value, of the Go type of the key's kind. It is nil for a key with no value.
	V any
	// Source is "file", "built-in", or the source that the defaults name, such as "flavor acme".
	Source string
}

// Invalid is a value in the file that a key does not take. Its message names the key and the file.
type Invalid struct {
	Path, File, Msg string
}

func (e *Invalid) Error() string {
	return "the setting " + e.Path + " in " + e.File + " " + e.Msg
}

// Refused is a change of the file that the settings will not make, such as a key that is not one. Fix, when it
// is set, says what to do instead.
type Refused struct{ Msg, Fix string }

func (e *Refused) Error() string { return e.Msg }

// BadUse is a command whose words do not fit the key, such as two values for a key that takes one.
type BadUse struct{ Msg string }

func (e *BadUse) Error() string { return e.Msg }

// listKeys is the fix of a refusal that names no key of the table.
const listKeys = "run `orca-bots settings` for the keys"

// Load reads the settings file. A file that is not there is no setting at all. A file that is not one JSON
// object is an error, which names the file.
func Load(env Env, table Table) (*Settings, error) {
	s := &Settings{env: env, table: table, path: FilePath(env)}
	raw, err := readRaw(s.path)
	if err != nil {
		return nil, err
	}
	s.raw = raw
	return s, nil
}

// Path is the settings file.
func (s *Settings) Path() string { return s.path }

func readRaw(path string) (map[string]any, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return map[string]any{}, nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil || raw == nil {
		if err == nil {
			err = errors.New("it is null")
		}
		return nil, &Invalid{Path: "file", File: path, Msg: "is not one JSON object: " + err.Error()}
	}
	return raw, nil
}

// get returns the raw value at a path of the file.
func get(raw map[string]any, path string) (any, bool) {
	group, name, nested := strings.Cut(path, ".")
	if !nested {
		v, ok := raw[group]
		return v, ok
	}
	inner, ok := raw[group].(map[string]any)
	if !ok {
		return nil, false
	}
	v, ok := inner[name]
	return v, ok
}

// put sets the raw value at a path of the file, and makes its group where it is missing.
func put(raw map[string]any, path string, v any) error {
	group, name, nested := strings.Cut(path, ".")
	if !nested {
		raw[group] = v
		return nil
	}
	inner, ok := raw[group].(map[string]any)
	if !ok {
		if _, there := raw[group]; there {
			return &Refused{Msg: "the settings file holds " + group + " as a value, and not as a group of keys"}
		}
		inner = map[string]any{}
		raw[group] = inner
	}
	inner[name] = v
	return nil
}

// remove takes the value at a path out of the file, and a group that is left empty with it.
func remove(raw map[string]any, path string) bool {
	group, name, nested := strings.Cut(path, ".")
	if !nested {
		_, ok := raw[group]
		delete(raw, group)
		return ok
	}
	inner, ok := raw[group].(map[string]any)
	if !ok {
		return false
	}
	_, there := inner[name]
	delete(inner, name)
	if len(inner) == 0 {
		delete(raw, group)
	}
	return there
}

// Resolve returns a key's value: the file's, or the built-in one. A value in the file that the key does not
// take is an *Invalid.
func (s *Settings) Resolve(path string) (Value, error) {
	key, known := s.table.Find(path)
	if !known {
		return Value{}, fmt.Errorf("%s is not a setting", path)
	}
	raw, inFile := get(s.raw, path)
	source, where := "file", s.path
	if !inFile && s.defaults != nil {
		raw, source, inFile = s.defaults(path)
		where = "the " + source
	}
	if !inFile {
		return Value{Path: path, V: key.Default, Source: "built-in"}, nil
	}
	v, err := fromJSON(key, raw)
	if err == nil && key.Check != nil {
		err = key.Check(v, s.env.Home)
	}
	if err != nil {
		return Value{}, &Invalid{Path: path, File: where, Msg: err.Error()}
	}
	return Value{Path: path, V: v, Source: source}, nil
}

// Text returns a text key's value, or no text for a key with none.
func (s *Settings) Text(path string) (string, error) {
	v, err := s.Resolve(path)
	if err != nil {
		return "", err
	}
	text, _ := v.V.(string)
	return text, nil
}

// Int returns a whole number key's value.
func (s *Settings) Int(path string) (int, error) {
	v, err := s.Resolve(path)
	if err != nil {
		return 0, err
	}
	n, ok := v.V.(int)
	if !ok {
		return 0, fmt.Errorf("the setting %s has no value", path)
	}
	return n, nil
}

// Bool returns a true or false key's value.
func (s *Settings) Bool(path string) (bool, error) {
	v, err := s.Resolve(path)
	if err != nil {
		return false, err
	}
	b, ok := v.V.(bool)
	if !ok {
		return false, fmt.Errorf("the setting %s has no value", path)
	}
	return b, nil
}

// List returns a list key's value, and whether it has one.
func (s *Settings) List(path string) (items []string, has bool, err error) {
	v, err := s.Resolve(path)
	if err != nil {
		return nil, false, err
	}
	items, has = v.V.([]string)
	return items, has, nil
}

// Unknown lists the keys of the file that the table does not hold, such as one that a newer orca-bots wrote,
// or one of a bot that this orca-bots does not have.
func (s *Settings) Unknown() []string {
	var out []string
	for group, v := range s.raw {
		inner, nested := v.(map[string]any)
		if !nested {
			if _, known := s.table.Find(group); !known {
				out = append(out, group)
			}
			continue
		}
		for name := range inner {
			if _, known := s.table.Find(group + "." + name); !known {
				out = append(out, group+"."+name)
			}
		}
	}
	sort.Strings(out)
	return out
}

// fromJSON reads a value of the file as the key's kind.
func fromJSON(key Key, raw any) (any, error) {
	wrong := fmt.Errorf("must be %s", key.Kind)
	switch key.Kind {
	case Text:
		s, ok := raw.(string)
		if !ok {
			return nil, wrong
		}
		return s, nil
	case Bool:
		b, ok := raw.(bool)
		if !ok {
			return nil, wrong
		}
		return b, nil
	case Whole:
		switch n := raw.(type) {
		case json.Number:
			i, err := strconv.ParseInt(string(n), 10, 64)
			if err != nil || i > math.MaxInt32 || i < math.MinInt32 {
				return nil, wrong
			}
			return int(i), nil
		case float64:
			if n != math.Trunc(n) || n > math.MaxInt32 || n < math.MinInt32 {
				return nil, wrong
			}
			return int(n), nil
		}
		return nil, wrong
	case List:
		items, ok := raw.([]any)
		if !ok {
			return nil, wrong
		}
		out := make([]string, 0, len(items))
		for _, item := range items {
			s, ok := item.(string)
			if !ok {
				return nil, wrong
			}
			out = append(out, s)
		}
		return out, nil
	}
	return nil, wrong
}

// fromWords reads the words of `orca-bots settings set` as the key's kind. A list takes one word for each item.
func fromWords(key Key, words []string) (any, error) {
	if key.Kind == List {
		return slices.Clone(words), nil
	}
	if len(words) != 1 {
		return nil, &BadUse{Msg: key.Path + " takes one value, and got " + strconv.Itoa(len(words))}
	}
	word := words[0]
	switch key.Kind {
	case Bool:
		switch word {
		case "true":
			return true, nil
		case "false":
			return false, nil
		}
		return nil, &Refused{Msg: key.Path + " takes true or false, and got " + strconv.Quote(word)}
	case Whole:
		n, err := strconv.Atoi(word)
		if err != nil {
			return nil, &Refused{Msg: key.Path + " takes a whole number, and got " + strconv.Quote(word)}
		}
		return n, nil
	}
	return word, nil
}

// Set writes one key into the file, after the key's check. A folder that is given from the working folder is
// written as its full path, because the file is read from every folder.
func Set(env Env, table Table, path string, words []string) (any, error) {
	key, known := table.Find(path)
	if !known {
		return nil, &Refused{Msg: path + " is not a setting", Fix: listKeys}
	}
	v, err := fromWords(key, words)
	var refused *Refused
	if errors.As(err, &refused) {
		return nil, &Refused{Msg: "the value for " + path + " is not valid: " + strings.TrimPrefix(refused.Msg, path+" ")}
	}
	if err != nil {
		return nil, err
	}
	v = absolute(key, v)
	if key.Check != nil {
		if err := key.Check(v, env.Home); err != nil {
			return nil, &Refused{Msg: "the value for " + path + " is not valid: " + err.Error()}
		}
	}
	s, err := Load(env, table)
	if err != nil {
		return nil, err
	}
	if err := put(s.raw, path, v); err != nil {
		return nil, err
	}
	return v, write(s.path, s.raw)
}

// Unset removes one key from the file. It removes a key that the table does not know too.
func Unset(env Env, table Table, path string) (bool, error) {
	s, err := Load(env, table)
	if err != nil {
		return false, err
	}
	// The first part of a key's path names a group of keys, and one command removes one. A group that only a
	// newer orca-bots knows can be removed whole.
	if _, known := table.Find(path); !known && !strings.Contains(path, ".") && slices.ContainsFunc(table, func(k Key) bool {
		return strings.HasPrefix(k.Path, path+".")
	}) {
		return false, &Refused{Msg: path + " is a group of keys, and unset removes one key", Fix: listKeys}
	}
	if !remove(s.raw, path) {
		return false, nil
	}
	return true, write(s.path, s.raw)
}

// SetRaw writes keys into the file as they are, with no check, and only those that the file does not hold yet.
// It is for a copy of values that another program already checked. It returns the keys that it wrote.
func SetRaw(env Env, table Table, values map[string]any) ([]string, error) {
	s, err := Load(env, table)
	if err != nil {
		return nil, err
	}
	var wrote []string
	for path, v := range values {
		if _, there := get(s.raw, path); there {
			continue
		}
		if err := put(s.raw, path, v); err != nil {
			return nil, err
		}
		wrote = append(wrote, path)
	}
	if len(wrote) == 0 {
		return nil, nil
	}
	sort.Strings(wrote)
	return wrote, write(s.path, s.raw)
}

// absolute turns a folder that is given from the working folder into its full path. A value that starts with ~
// stays as it is.
func absolute(key Key, v any) any {
	if !key.Folder {
		return v
	}
	one := func(s string) string {
		if s == "" || filepath.IsAbs(s) || strings.HasPrefix(s, "~") {
			return s
		}
		if abs, err := filepath.Abs(s); err == nil {
			return abs
		}
		return s
	}
	switch t := v.(type) {
	case string:
		return one(t)
	case []string:
		out := make([]string, len(t))
		for i, item := range t {
			out[i] = one(item)
		}
		return out
	}
	return v
}

// write replaces the file through a temporary file in its folder, so that a reader never sees half a file. A
// file that is a link is written where the link points.
func write(path string, raw map[string]any) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	b, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("make the folder of %s: %w", path, err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".settings-*.json")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	_, werr := tmp.Write(append(b, '\n'))
	if cerr := tmp.Chmod(0o644); werr == nil {
		werr = cerr
	}
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), path)
	}
	if werr != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write %s: %w", path, werr)
	}
	return nil
}

// Format writes a value as the settings commands print it: a text as it is, a list as JSON, and none as none.
func Format(v any) string {
	switch t := v.(type) {
	case nil:
		return "none"
	case string:
		if t == "" {
			return `""`
		}
		return t
	case []string:
		if t == nil {
			return "none"
		}
		b, _ := json.Marshal(t)
		return string(b)
	}
	return fmt.Sprint(v)
}
