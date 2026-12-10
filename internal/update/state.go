// Package update installs a release of orca-bots over the one that runs: the binary first, with three checks and
// a way back, and then the automations of each bot. It also holds the look for a newer release that follows a
// command, and the update in the background that the look can start. It is gadfly's update, for this binary.
package update

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/secondshift-labs/orca-bots/internal/settings"
)

// Repo is where orca-bots' releases are. It names the host, so that gh does not take the repository from
// another host that the user is logged in to.
const Repo = "github.com/secondshift-labs/orca-bots"

// binaryName is the name of the binary, in a release's archive and on disk.
const binaryName = "orca-bots"

// State is what update.json keeps between runs.
type State struct {
	// Version is the file's own version, which is 1.
	Version int `json:"version"`
	// AttestedFrom is the lowest version whose attestation passed on this machine. It has no text until one
	// has. From then on the machine refuses a release that has none, except one from before that version
	// that the pin names.
	AttestedFrom string `json:"attestedFrom,omitempty"`
	// BadTags lists each release whose binary failed after it was installed. Later runs skip them.
	BadTags []string `json:"badTags"`
	// CheckedAt is when a command last looked for a newer release, and Latest is the tag that it saw.
	CheckedAt string `json:"checkedAt,omitempty"`
	Latest    string `json:"latest,omitempty"`
	// Auto is the update that a command started in the background. It stays until a command has said how
	// the update ended.
	Auto *Auto `json:"auto,omitempty"`
}

// Auto is an update that a command started in the background: when, by which version, and for which release.
type Auto struct {
	StartedAt string `json:"startedAt"`
	From      string `json:"from"`
	Tag       string `json:"tag"`
	// Finish is how the update's last step ended, which installs the plugin in each harness and brings each
	// bot's automations to the new binary. It is nil until that step has ended and has said so.
	Finish *FinishStep `json:"finish,omitempty"`
}

// FinishStep is how the last step of an update ended.
type FinishStep struct {
	// Behind names each bot whose automations were not brought up to date.
	Behind []string `json:"behind"`
	// Harnesses names each harness that the plugin was not installed in.
	Harnesses []string `json:"harnesses,omitempty"`
	// Unread names each bot whose defaults could not be read, so that its automations were not looked at. That
	// is no failure of the step, and is said all the same.
	Unread []string `json:"unread,omitempty"`
}

func statePath(env settings.Env) string {
	return filepath.Join(settings.StateDir(env), "update.json")
}

// ReadState reads update.json. A file that does not exist gives a new state.
func ReadState(env settings.Env) (State, error) {
	st := State{Version: 1}
	b, err := os.ReadFile(statePath(env))
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, fmt.Errorf("read %s: %w", statePath(env), err)
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return State{Version: 1}, fmt.Errorf("%s is not one JSON object: %w", statePath(env), err)
	}
	st.Version = 1
	return st, nil
}

// WriteState replaces update.json through a temporary file, so that a reader never sees half a file.
func WriteState(env settings.Env, st State) error {
	path := statePath(env)
	st.Version = 1
	if st.BadTags == nil {
		st.BadTags = []string{}
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("make the state folder: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".update-*.json")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	_, werr := tmp.Write(append(b, '\n'))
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

// bad reports whether a release's binary failed on this machine after it was installed.
func (st State) bad(tag string) bool { return slices.Contains(st.BadTags, tag) }

// installs reports whether a machine at version installs the release: any other version for a pin, and a
// later one otherwise. A release whose binary failed here is never installed again.
func (st State) installs(tag string, pinned bool, version string) bool {
	switch {
	case st.bad(tag):
		return false
	case pinned:
		return versionOf(tag) != version
	}
	return newer(versionOf(tag), version)
}
