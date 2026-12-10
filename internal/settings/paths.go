// Package settings holds orca-bots' settings: the table of keys, the file that stores them, and the order in
// which a value is taken: the file, then a default that a bot reads elsewhere, such as a gadfly flavor's, then
// the built-in value. It is a smaller form of gadfly's: no variable gives a value here.
package settings

import (
	"path/filepath"
	"strings"
)

// Env is what the settings read from the process: its variables and the user's home folder. A test supplies its
// own.
type Env struct {
	// Lookup returns a variable's value and whether it is set. A variable can be set and empty.
	Lookup func(name string) (value string, set bool)
	// Home is the user's home folder.
	Home string
}

func (e Env) get(name string) string {
	if e.Lookup == nil {
		return ""
	}
	v, _ := e.Lookup(name)
	return v
}

// ConfigDir is the folder that holds the settings file: orca-bots under XDG_CONFIG_HOME, or under ~/.config when
// that variable is not set, is empty, or is no full path.
func ConfigDir(e Env) string {
	return filepath.Join(xdg(e, "XDG_CONFIG_HOME", ".config"), "orca-bots")
}

// StateDir is the folder for what orca-bots records between runs: orca-bots under XDG_STATE_HOME, or under
// ~/.local/state when that variable is not set or is empty.
func StateDir(e Env) string {
	return filepath.Join(StateHome(e), "orca-bots")
}

// StateHome is the folder that holds each program's state folder: XDG_STATE_HOME, or ~/.local/state. gadfly
// keeps its own state in the gadfly folder there.
func StateHome(e Env) string {
	return xdg(e, "XDG_STATE_HOME", filepath.Join(".local", "state"))
}

// FilePath is the settings file. It is read from this one place only.
func FilePath(e Env) string {
	return filepath.Join(ConfigDir(e), "settings.json")
}

// xdg returns the folder that an XDG variable names, or the fallback under the home folder. A value that is
// no full path is passed over, as the XDG specification says: it would be read from the working folder.
func xdg(e Env, name, fallback string) string {
	if dir := e.get(name); filepath.IsAbs(dir) {
		return dir
	}
	return filepath.Join(e.Home, fallback)
}

// ExpandHome turns a leading ~ into the home folder, as a shell would. A value in the settings file never
// passed through a shell.
func ExpandHome(path, home string) string {
	if path == "~" {
		return home
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return filepath.Join(home, rest)
	}
	return path
}
