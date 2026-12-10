package update

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/secondshift-labs/orca-bots/internal/harness"
	"github.com/secondshift-labs/orca-bots/internal/lock"
	"github.com/secondshift-labs/orca-bots/internal/settings"
	"github.com/secondshift-labs/orca-bots/internal/testutil/standin"
)

func TestPlugins(t *testing.T) {
	claudeOld := []standin.Answer{
		{When: []string{"plugin", "marketplace", "list"}, Stdout: `[{"name":"orca-bots","source":"github","repo":"secondshift-labs/orca-bots"}]`},
		{When: []string{"plugin", "list"}, Stdout: `[{"id":"orca-bots@orca-bots","version":"3.4.0","scope":"user"}]`},
		{When: []string{"plugin"}},
	}
	t.Run("each harness on PATH, and one that fails does not stop the others", func(t *testing.T) {
		m := newMachine(t, "3.5.0")
		m.gh.Add("claude", claudeOld...)
		m.gh.Add("codex",
			standin.Answer{When: []string{"plugin", "marketplace", "list"}, Stdout: `{"marketplaces":[]}`},
			standin.Answer{When: []string{"plugin", "list"}, Stdout: `{"installed":[]}`},
			standin.Answer{When: []string{"plugin", "marketplace", "add"}, Stderr: "could not clone\n", Status: 1},
		)
		m.gh.Add("pi", standin.Answer{When: []string{"list"}, Stdout: "  git:github.com/secondshift-labs/orca-bots@v3.5.0\n"})
		behind, err := Plugins(context.Background(), m.env)
		if err != nil || !reflect.DeepEqual(behind, []string{"codex"}) {
			t.Fatalf("behind %q, err %v", behind, err)
		}
		want := "claude: installed the plugin at v3.5.0\n" +
			"codex: the plugin was not installed: `codex plugin marketplace add secondshift-labs/orca-bots --ref v3.5.0` exited with status 1: could not clone\n" +
			"pi: the plugin is at v3.5.0\n" +
			"restart running sessions to load the plugin\n"
		if m.out.String() != want {
			t.Errorf("output:\n%s\nwant:\n%s", m.out, want)
		}
	})
	t.Run("what a failed command printed after its first line goes below the harness's line", func(t *testing.T) {
		// A program that died prints the place in its code first. In the background the log is the one
		// place that keeps the rest.
		m := newMachine(t, "3.5.0")
		m.gh.Add("pi", standin.Answer{When: []string{"list"}, Status: 1,
			Stderr: "file:///opt/pi/chunk.js:47\n\nError: the registry answered 503\n    at list (file:///opt/pi/chunk.js:47:9)\n"})
		behind, err := Plugins(context.Background(), m.env)
		if err != nil || len(behind) != 1 {
			t.Fatalf("behind %q, err %v", behind, err)
		}
		want := "pi: the plugin was not installed: `pi list` exited with status 1: file:///opt/pi/chunk.js:47\n" +
			"  Error: the registry answered 503\n" +
			"      at list (file:///opt/pi/chunk.js:47:9)\n"
		if m.out.String() != want {
			t.Errorf("output:\n%s\nwant:\n%s", m.out, want)
		}
	})
	t.Run("the setting names the harnesses", func(t *testing.T) {
		m := newMachine(t, "3.5.0")
		m.settings(`{"update": {"harnesses": ["pi", "codex"]}}`)
		m.gh.Add("claude", claudeOld...)
		m.gh.Add("pi", standin.Answer{When: []string{"list"}, Stdout: "  /home/u/orca-bots\n"})
		behind, err := Plugins(context.Background(), m.env)
		if err != nil || !reflect.DeepEqual(behind, []string{"codex"}) {
			t.Fatalf("behind %q, err %v", behind, err)
		}
		want := "pi: left alone: the package comes from the folder /home/u/orca-bots\ncodex: not on PATH, and the setting update.harnesses names it\n"
		if m.out.String() != want {
			t.Errorf("output:\n%s\nwant:\n%s", m.out, want)
		}
		if calls := m.gh.Calls("claude"); len(calls) != 0 {
			t.Errorf("claude was called, and the setting does not name it: %q", calls)
		}
	})
	t.Run("an empty list installs into none", func(t *testing.T) {
		m := newMachine(t, "3.5.0")
		m.settings(`{"update": {"harnesses": []}}`)
		m.gh.Add("claude", claudeOld...)
		if behind, err := Plugins(context.Background(), m.env); err != nil || behind != nil || m.out.String() != "no harness to install the plugin into\n" {
			t.Errorf("behind %q, err %v, output %q", behind, err, m.out)
		}
	})
	t.Run("the update's lock is held while a harness is changed", func(t *testing.T) {
		m := newMachine(t, "3.5.0")
		m.settings(`{"update": {"lockWaitSeconds": 0}}`)
		path := filepath.Join(settings.StateDir(m.env.Settings), installLock)
		// The harness sees the lock while its command runs.
		m.gh.Add("claude", claudeOld[0], claudeOld[1],
			standin.Answer{When: []string{"plugin", "marketplace", "add"}, Run: `[ -f '` + path + `' ] || { echo 'no lock is held' >&2; exit 1; }`},
			standin.Answer{When: []string{"plugin"}},
		)
		if behind, err := Plugins(context.Background(), m.env); err != nil || len(behind) != 0 {
			t.Fatalf("behind %q, err %v, output:\n%s", behind, err, m.out)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Error("the update's lock was left behind")
		}
		// Another update that runs keeps the plugins as they are.
		if _, err := lock.Take(path, lock.Options{Pid: 100, Now: m.env.Now}); err != nil {
			t.Fatal(err)
		}
		m.env.Lock.Alive = func(pid int) bool { return pid == 100 }
		calls := len(m.gh.Calls("claude"))
		_, err := Plugins(context.Background(), m.env)
		if r := refusal(t, err); !strings.Contains(r.Msg, "another update (pid 100, ") || r.Fix != "run `orca-bots update --plugins` again when that one has ended" {
			t.Errorf("refusal = %+v", r)
		}
		if len(m.gh.Calls("claude")) != calls {
			t.Error("a harness was called while another update held the lock")
		}
	})
	t.Run("a build from a clone has no tag to install at", func(t *testing.T) {
		m := newMachine(t, "dev")
		_, err := Plugins(context.Background(), m.env)
		if r := refusal(t, err); !strings.Contains(r.Msg, "a build from a clone") || r.Fix != InstallCommand {
			t.Errorf("refusal = %+v", r)
		}
	})
}

// The setting's choices are the harnesses that the harness package knows, in the same order.
func TestTheSettingNamesEachHarness(t *testing.T) {
	var names []string
	for _, h := range harness.All {
		names = append(names, h.Name)
	}
	if !reflect.DeepEqual(names, settings.Harnesses) {
		t.Errorf("harness.All = %q, settings.Harnesses = %q", names, settings.Harnesses)
	}
}
