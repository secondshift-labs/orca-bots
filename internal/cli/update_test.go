package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/secondshift-labs/orca-bots/internal/proc"
	"github.com/secondshift-labs/orca-bots/internal/settings"
	"github.com/secondshift-labs/orca-bots/internal/testutil/standin"
)

// The update command, as gadfly's tests of `gadfly update` test it. internal/update holds the tests of each
// step against a stand-in gh. Here the stand-ins are the whole of PATH: no test reaches the real gh, the real
// Orca, or a real harness.

// background is a runner that records each start in the background, and starts nothing for it.
type background struct {
	proc.OS
	started []proc.Cmd
}

func (b *background) Detach(c proc.Cmd, _ string) error {
	b.started = append(b.started, c)
	return nil
}

// updateMachine is a home folder with an orca-bots of one version installed, and a stand-in gh whose latest
// release is another. PATH holds the stand-ins alone, so the machine has no Orca, no gadfly and no harness
// until a test gives it one.
func updateMachine(t *testing.T, running, latest string) (Deps, *standin.Dir, string) {
	t.Helper()
	m := newMachine(t).noOrca()
	deps := m.deps
	target := filepath.Join(deps.Home, "bin", "orca-bots")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("#!/bin/sh\necho 'orca-bots "+running+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	deps.Version, deps.GOOS, deps.GOARCH = running, "linux", "amd64"
	deps.Executable = func() (string, error) { return target, nil }
	if latest != "" {
		m.d.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v` + latest + `"}`})
	}
	return deps, m.d, target
}

// lookMachine is updateMachine with a runner that records an update's start, and the settings file that the
// look reads.
func lookMachine(t *testing.T, running, latest, more string) (Deps, *standin.Dir, *background) {
	t.Helper()
	deps, d, _ := updateMachine(t, running, latest)
	back := &background{}
	deps.Run = back
	writeSettings(t, deps, `{"update": {"noticeSeconds": 30`+more+`}}`)
	return deps, d, back
}

func writeSettings(t *testing.T, deps Deps, text string) {
	t.Helper()
	path := settings.FilePath(deps.settingsEnv())
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// publishRelease gives the stand-in gh a release to download, whose binary prints its version, answers the
// check with 1, and leaves a marker and exits with the status finish when it is started to finish.
func publishRelease(t *testing.T, d *standin.Dir, version, marker string, finish int) {
	t.Helper()
	text := "#!/bin/sh\ncase \"$1 $2\" in\n\"--version \") echo 'orca-bots " + version + "' ;;\n\"update --check\") exit 1 ;;\n\"update --finish\") echo done > '" + marker + "'; exit " + strconv.Itoa(finish) + " ;;\nesac\n"
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "orca-bots", Mode: 0o755, Size: int64(len(text)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gz.Close()
	files := t.TempDir()
	name := "orca-bots_" + version + "_linux_amd64.tar.gz"
	sum := sha256.Sum256(archive.Bytes())
	for file, body := range map[string][]byte{name: archive.Bytes(), "checksums.txt": []byte(hex.EncodeToString(sum[:]) + "  " + name + "\n")} {
		if err := os.WriteFile(filepath.Join(files, file), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	d.Add("gh",
		standin.Answer{When: []string{"release", "download"}, Run: `/bin/cp '` + files + `'/* "$7"/`},
		standin.Answer{When: []string{"api"}, Stderr: "gh: Not Found (HTTP 404)\n", Status: 1},
	)
}

func TestUpdateInstallsARelease(t *testing.T) {
	deps, d, target := updateMachine(t, "0.4.0", "0.5.0")
	marker := filepath.Join(deps.Home, "finished")
	publishRelease(t, d, "0.5.0", marker, 0)
	out, errOut, status := orcaBots(t, deps, "update")
	if status != 0 || errOut != "" {
		t.Fatalf("status %d, stderr %q\n%s", status, errOut, out)
	}
	for _, want := range []string{"v0.5.0 has no attestation\n", "installed orca-bots 0.5.0 over 0.4.0", "updated orca-bots from 0.4.0 to 0.5.0\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("the output lacks %q:\n%s", want, out)
		}
	}
	if b, _ := os.ReadFile(target); !strings.Contains(string(b), "orca-bots 0.5.0") {
		t.Error("the new binary is not in place")
	}
	if b, _ := os.ReadFile(target + ".previous"); !strings.Contains(string(b), "orca-bots 0.4.0") {
		t.Error("the binary before it is not kept as orca-bots.previous")
	}
	// The new binary did the steps that follow.
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("the new binary was not started to finish: %v", err)
	}
}

func TestUpdateKeepsTheBinaryWhenTheStepsThatFollowFail(t *testing.T) {
	// The new binary is started to finish, and a harness's plugin or a bot fails there: status 1. A fault
	// there is a fault here. The binary stays in both cases. A status above 128 is a signal's, and this binary
	// says so, with the command that does the steps again.
	stopped := "error: the new binary was stopped by a signal (status 130) before it finished the steps that follow: run `orca-bots update` again, which does them\n"
	for finish, want := range map[int]int{1: 1, 3: 3, 130: 3} {
		deps, d, target := updateMachine(t, "0.4.0", "0.5.0")
		marker := filepath.Join(deps.Home, "finished")
		publishRelease(t, d, "0.5.0", marker, finish)
		out, errOut, status := orcaBots(t, deps, "update")
		said := ""
		if finish > 128 {
			said = stopped
		}
		if status != want || errOut != said {
			t.Errorf("the new binary's finish exits %d: status %d, want %d; stderr %q, want %q\n%s", finish, status, want, errOut, said, out)
		}
		if b, _ := os.ReadFile(target); !strings.Contains(string(b), "orca-bots 0.5.0") {
			t.Error("the new binary is not in place")
		}
	}
}

func TestUpdateLeavesTheStepsToAnUpdateThatGotThereFirst(t *testing.T) {
	// This process is 0.4.0, and the binary at its path already says 0.5.0: another update replaced it.
	deps, d, target := updateMachine(t, "0.4.0", "0.5.0")
	if err := os.WriteFile(target, []byte("#!/bin/sh\necho 'orca-bots 0.5.0'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	d.Add("pi", standin.Answer{})
	out, errOut, status := orcaBots(t, deps, "update")
	if out != "another update replaced orca-bots while this one waited for the lock; nothing was installed\n" || errOut != "" || status != 0 {
		t.Errorf("out %q, stderr %q, status %d", out, errOut, status)
	}
	// The older binary does not put the plugin back at its own version.
	if calls := d.Calls("pi"); len(calls) != 0 {
		t.Errorf("pi was called: %q", calls)
	}
	for _, call := range d.Calls("gh") {
		if len(call) > 1 && call[1] == "download" {
			t.Error("the release was downloaded")
		}
	}
}

func TestUpdateWithNothingNewerDoesTheStepsThatFollow(t *testing.T) {
	deps, d, target := updateMachine(t, "0.5.0", "0.5.0")
	managed(t, deps)
	d.Add("pi", standin.Answer{When: []string{"list"}, Stdout: "  git:github.com/secondshift-labs/orca-bots@v0.4.0\n"}, standin.Answer{})
	before, _ := os.ReadFile(target)
	out, errOut, status := orcaBots(t, deps, "update")
	// The plugin, and then each bot that orca-bots set up: this machine has no Orca, so the bot's update looked
	// at nothing, and says why. That is no failure.
	if status != 0 || errOut != "" ||
		!strings.HasPrefix(out, "pi: installed the plugin at v0.5.0\nrestart running sessions to load the plugin\ngadfly-review: nothing was updated: Orca does not answer (") ||
		!strings.HasSuffix(out, "orca-bots 0.5.0 is the release for this machine; no binary was installed\n") {
		t.Errorf("out %q, stderr %q, status %d", out, errOut, status)
	}
	if after, _ := os.ReadFile(target); string(after) != string(before) {
		t.Error("the binary changed")
	}
}

func TestUpdatePluginsExitsOneForAHarnessThatFails(t *testing.T) {
	deps, d, target := updateMachine(t, "0.5.0", "")
	d.Add("pi",
		standin.Answer{When: []string{"list"}, Stdout: "  npm:something-else\n"},
		standin.Answer{When: []string{"install"}, Stderr: "could not clone\n", Status: 1},
	)
	before, _ := os.ReadFile(target)
	out, errOut, status := orcaBots(t, deps, "update", "--plugins")
	want := "pi: the plugin was not installed: `pi install git:github.com/secondshift-labs/orca-bots@v0.5.0` exited with status 1: could not clone\n"
	if out != want || errOut != "" || status != 1 {
		t.Errorf("--plugins: out %q, stderr %q, status %d", out, errOut, status)
	}
	// --finish does the same step, and then the bots'.
	managed(t, deps)
	out, errOut, status = orcaBots(t, deps, "update", "--finish")
	if !strings.HasPrefix(out, want) || !strings.Contains(out, "gadfly-review: nothing was updated: ") || errOut != "" || status != 1 {
		t.Errorf("--finish: out %q, stderr %q, status %d", out, errOut, status)
	}
	// It downloads no binary, and the binary stays.
	for _, call := range d.Calls("gh") {
		t.Errorf("gh was called: %q", call)
	}
	if after, _ := os.ReadFile(target); string(after) != string(before) {
		t.Error("the binary changed")
	}
}

func TestUpdateRefusesABuildFromAClone(t *testing.T) {
	for _, version := range []string{"v0.4.0-3-gabc1234", "dev"} {
		deps, _, _ := updateMachine(t, version, "0.5.0")
		for _, args := range [][]string{{"update"}, {"update", "--plugins"}} {
			out, errOut, status := orcaBots(t, deps, args...)
			if status != 1 || out != "" || !strings.Contains(errOut, "is a build from a clone ("+version+")") ||
				!strings.HasSuffix(errOut, "fix: curl -fsSL https://secondshift-labs.github.io/orca-bots/install.sh | sh\n") {
				t.Errorf("%s: orca-bots %s: out %q, stderr %q, status %d", version, strings.Join(args, " "), out, errOut, status)
			}
		}
		// A check on a build from a clone has nothing to install, and asks gh nothing.
		deps, d, _ := updateMachine(t, version, "0.5.0")
		if out, errOut, status := orcaBots(t, deps, "update", "--check"); status != 1 || out != "" || errOut != "" || len(d.Calls("gh")) != 0 {
			t.Errorf("%s: update --check: out %q, stderr %q, status %d, gh %q", version, out, errOut, status, d.Calls("gh"))
		}
	}
}

func TestUpdateCheckSaysWhetherAReleaseIsThereToInstall(t *testing.T) {
	deps, _, _ := updateMachine(t, "0.4.0", "0.5.0")
	if out, errOut, status := orcaBots(t, deps, "update", "--check"); status != 0 || out != "" || errOut != "" {
		t.Errorf("a newer release: out %q, stderr %q, status %d, want 0", out, errOut, status)
	}
	deps, _, _ = updateMachine(t, "0.5.0", "0.5.0")
	if out, errOut, status := orcaBots(t, deps, "update", "--check"); status != 1 || out != "" || errOut != "" {
		t.Errorf("nothing newer: out %q, stderr %q, status %d, want 1", out, errOut, status)
	}
	// A gh that fails never holds an update back: the check says the error and exits 0.
	deps, d, _ := updateMachine(t, "0.5.0", "")
	d.Add("gh", standin.Answer{Stderr: "gh: could not resolve host\n", Status: 1})
	if out, errOut, status := orcaBots(t, deps, "update", "--check"); status != 0 || out != "" || !strings.HasPrefix(errOut, "error: ") {
		t.Errorf("a gh that fails: out %q, stderr %q, status %d, want 0", out, errOut, status)
	}
}

func TestUpdateFlags(t *testing.T) {
	deps, _, _ := updateMachine(t, "0.5.0", "0.5.0")
	for _, args := range [][]string{{"update", "--check", "--plugins"}, {"update", "--check", "--finish"}, {"update", "--plugins", "--finish"}} {
		if _, errOut, status := orcaBots(t, deps, args...); status != 2 || errOut != "error: --check and --plugins are each used alone\n" {
			t.Errorf("%q: stderr %q, status %d", args, errOut, status)
		}
	}
	if _, errOut, status := orcaBots(t, deps, "update", "now"); status != 2 || !strings.HasPrefix(errOut, "error: ") {
		t.Errorf("a word: stderr %q, status %d", errOut, status)
	}
	// The flag that the new binary is started with is not for a person.
	help, _, _ := orcaBots(t, deps, "update", "--help")
	if strings.Contains(help, "--finish") || !strings.Contains(help, "--plugins") || !strings.Contains(help, "--check") {
		t.Errorf("the help:\n%s", help)
	}
}

func TestFinishRecordsWhatItLeftBehind(t *testing.T) {
	// The harness that update.harnesses names is not on PATH. A command starts the update in the background.
	deps, _, back := lookMachine(t, "0.4.0", "0.5.0", "")
	writeSettings(t, deps, `{"update": {"noticeSeconds": 30, "harnesses": ["claude"]}}`)
	if _, _, status := orcaBots(t, deps, "settings", "--format", "json"); status != 0 || len(back.started) != 1 {
		t.Fatalf("status %d, %d updates started", status, len(back.started))
	}
	// The new release does the steps that follow. They say what they left behind, exit 1, and record it.
	deps.Version = "0.5.0"
	out, errOut, status := orcaBots(t, deps, "update", "--finish")
	if status != 1 || errOut != "" || !strings.HasPrefix(out, "claude: not on PATH, and the setting update.harnesses names it\n") {
		t.Fatalf("out %q, stderr %q, status %d", out, errOut, status)
	}
	// A later command in a terminal says that the update did not install the plugin there, and what to run.
	deps.StderrIsTerminal = onTerminal
	_, errOut, _ = orcaBots(t, deps, "settings", "--format", "json")
	if !strings.HasPrefix(errOut, "notice: orca-bots updated itself from 0.4.0 to 0.5.0, but did not install the plugin in claude; run `orca-bots update --plugins`, which says why, or read ") {
		t.Errorf("the next command: stderr %q", errOut)
	}

	// Steps that a person ran record nothing: that person read their lines.
	deps, _, _ = lookMachine(t, "0.5.0", "0.5.0", "")
	writeSettings(t, deps, `{"update": {"noticeSeconds": 30, "harnesses": ["claude"]}}`)
	if _, _, status := orcaBots(t, deps, "update", "--finish"); status != 1 {
		t.Errorf("a person's finish: status %d, want 1", status)
	}
	if st, err := os.ReadFile(filepath.Join(deps.Home, ".local", "state", "orca-bots", "update.json")); err == nil && strings.Contains(string(st), "harnesses") {
		t.Errorf("a person's finish was recorded: %s", st)
	}
}

func TestACommandStartsTheUpdateAndALaterOneSaysHowItEnded(t *testing.T) {
	deps, d, back := lookMachine(t, "0.4.0", "0.5.0", "")
	deps.StderrIsTerminal = onTerminal
	// After a command's own output, on stderr.
	out, errOut, status := orcaBots(t, deps, "settings", "--format", "json")
	if status != 0 || !strings.HasPrefix(out, "{") || errOut != "notice: orca-bots 0.5.0 is out, and this is 0.4.0; it is being installed in the background\n" {
		t.Errorf("out %q, stderr %q, status %d", out, errOut, status)
	}
	if len(back.started) != 1 || filepath.Base(back.started[0].Name) != "orca-bots" || strings.Join(back.started[0].Args, " ") != "update" {
		t.Fatalf("started in the background: %+v", back.started)
	}
	// At most once in the hours: the next command has no line, and starts nothing.
	if _, errOut, _ = orcaBots(t, deps, "settings", "--format", "json"); errOut != "" || len(back.started) != 1 {
		t.Errorf("a second command: stderr %q, %d updates started", errOut, len(back.started))
	}
	// The new release runs. Its steps that follow have not said how they ended, so nothing is said.
	deps.Version = "0.5.0"
	if _, errOut, _ = orcaBots(t, deps, "settings", "--format", "json"); errOut != "" {
		t.Errorf("before the steps have ended: stderr %q", errOut)
	}
	// The steps end. This machine has no harness and no Orca, so nothing is left behind.
	if out, errOut, status := orcaBots(t, deps, "update", "--finish"); status != 0 || !strings.HasPrefix(out, "no harness to install the plugin into\n") || errOut != "" {
		t.Fatalf("the steps that follow: out %q, stderr %q, status %d", out, errOut, status)
	}
	// The next command at a terminal says that orca-bots updated itself, and one time only.
	if _, errOut, _ = orcaBots(t, deps, "settings", "--format", "json"); errOut != "notice: orca-bots updated itself from 0.4.0 to 0.5.0\n" {
		t.Errorf("after the update: stderr %q", errOut)
	}
	if _, errOut, _ = orcaBots(t, deps, "settings", "--format", "json"); errOut != "" {
		t.Errorf("a second time: stderr %q", errOut)
	}
	if looks := len(d.Calls("gh")); looks != 1 {
		t.Errorf("gh was asked %d times, want once", looks)
	}

	// With the setting turned off, the line names the command to run, and nothing starts.
	deps, _, back = lookMachine(t, "0.4.0", "0.5.0", `, "auto": false`)
	deps.StderrIsTerminal = onTerminal
	if _, errOut, _ = orcaBots(t, deps, "settings", "--format", "json"); errOut != "notice: orca-bots 0.5.0 is out, and this is 0.4.0; run `orca-bots update`\n" || len(back.started) != 0 {
		t.Errorf("turned off: stderr %q, %d updates started", errOut, len(back.started))
	}
}

func TestWhichCommandsLookForARelease(t *testing.T) {
	// A command that an agent runs has no terminal. It starts the update all the same, and prints nothing
	// about it.
	deps, _, back := lookMachine(t, "0.4.0", "0.5.0", "")
	if _, errOut, status := orcaBots(t, deps, "settings", "--format", "json"); status != 0 || errOut != "" || len(back.started) != 1 {
		t.Errorf("with no terminal: status %d, stderr %q, %d updates started", status, errOut, len(back.started))
	}

	// These never look. Each is a command that a program runs by a rule of its own: the update itself, a
	// precheck, the text that a bot reads at each run, the commands that read the binary alone, and a shell's
	// script. orca-bots with no command is among them: an update runs the binary with --version, the old one
	// too.
	for _, args := range [][]string{
		{"--version"},
		{"--help"},
		{"update", "--check"},
		{"gadfly-review", "print", "sweep"},
		{"gadfly-review", "precheck", "daily"},
		{"skills", "list"},
		{"skills", "get", "orca-bots-cli"},
		{"completion", "zsh"},
	} {
		deps, d, back := lookMachine(t, "0.4.0", "0.5.0", "")
		deps.StderrIsTerminal = onTerminal
		_, errOut, _ := orcaBots(t, deps, args...)
		if strings.Contains(errOut, "notice:") || len(back.started) != 0 {
			t.Errorf("orca-bots %q: stderr %q, %d updates started", args, errOut, len(back.started))
		}
		// `update --check` and the daily precheck ask gh themselves. No other of them asks at all, and none
		// writes the record of a look.
		if args[0] != "update" && args[len(args)-1] != "daily" && len(d.Calls("gh")) != 0 {
			t.Errorf("orca-bots %q asked gh: %q", args, d.Calls("gh"))
		}
		if st, err := os.ReadFile(filepath.Join(deps.Home, ".local", "state", "orca-bots", "update.json")); err == nil && strings.Contains(string(st), "checkedAt") {
			t.Errorf("orca-bots %q recorded a look: %s", args, st)
		}
	}
}
