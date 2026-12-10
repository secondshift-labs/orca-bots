package bot

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/secondshift-labs/orca-bots/internal/settings"
)

// State is what a bot's state file, <bot>.json in the state folder, keeps between runs: which bot orca-bots set
// up, the id of each of its automations, and the folder where each program was found.
type State struct {
	// Version is the file's own version, which is 1.
	Version int `json:"version"`
	// Bot is the bot's name.
	Bot string `json:"bot"`
	// Automations holds the id of each automation, under its kind.
	Automations map[string]string `json:"automations"`
	// Tools holds, for each of the bot's programs that was found, the folder that held it. A precheck reads
	// them: the PATH that Orca gives a precheck does not hold every one of these programs.
	Tools map[string]string `json:"tools"`
}

// NewState is a state with nothing in it.
func NewState() State {
	return State{Version: 1, Automations: map[string]string{}, Tools: map[string]string{}}
}

// StatePath is the bot's state file.
func StatePath(s *Spec, env settings.Env) string {
	return filepath.Join(settings.StateDir(env), s.ID+".json")
}

// ReadState reads the bot's state file. A file that does not exist gives a new state, and found is false.
func ReadState(s *Spec, env settings.Env) (st State, found bool, err error) {
	st = NewState()
	path := StatePath(s, env)
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return st, false, nil
	}
	if err != nil {
		return st, false, fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return NewState(), false, fmt.Errorf("%s is not one JSON object: %w", path, err)
	}
	st.Version = 1
	if st.Automations == nil {
		st.Automations = map[string]string{}
	}
	if st.Tools == nil {
		st.Tools = map[string]string{}
	}
	return st, true, nil
}

// readState is the state that the commands which only read use: the bot's state file, or, while there is none,
// what another program recorded for the bot, which the first setup or update takes over. It writes nothing.
func readState(s *Spec, env Env) (State, error) {
	st, found, err := ReadState(s, env.Settings)
	if err != nil || found || s.Recorded == nil {
		return st, err
	}
	if other, there := s.Recorded(env); there {
		return other, nil
	}
	return st, nil
}

// WriteState replaces the bot's state file through a temporary file, so that a reader never sees half a file.
func WriteState(s *Spec, env settings.Env, st State) error {
	path := StatePath(s, env)
	st.Version = 1
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("make the state folder: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+s.ID+"-*.json")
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
