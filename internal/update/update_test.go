package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/secondshift-labs/orca-bots/internal/lock"
	"github.com/secondshift-labs/orca-bots/internal/proc"
	"github.com/secondshift-labs/orca-bots/internal/settings"
	"github.com/secondshift-labs/orca-bots/internal/testutil/standin"
)

// machine is a home folder with an orca-bots installed in it, a stand-in gh, and a release for gh to serve.
type machine struct {
	t       *testing.T
	env     Env
	gh      *standin.Dir
	target  string
	release string
	marker  string
	out     *bytes.Buffer
	vars    map[string]string
	// sum is the SHA-256 of the archive that was published last.
	sum string
}

// binary is the text of a stand-in orca-bots: it prints its version, answers the precheck with a status, and
// leaves a marker when it is asked to finish.
func binary(version, marker string, check int) string {
	return "#!/bin/sh\ncase \"$1 $2\" in\n\"--version \") echo 'orca-bots " + version + "' ;;\n\"update --check\") exit " +
		string(rune('0'+check)) + " ;;\n\"update --finish\") echo finished >> '" + marker + "' ;;\nesac\n"
}

func newMachine(t *testing.T, running string) *machine {
	t.Helper()
	home := t.TempDir()
	m := &machine{t: t, out: &bytes.Buffer{}, vars: map[string]string{}, release: t.TempDir(), marker: filepath.Join(home, "finished")}
	m.target = filepath.Join(home, "bin", "orca-bots")
	if err := os.MkdirAll(filepath.Dir(m.target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.target, []byte(binary(running, m.marker, 1)), 0o755); err != nil {
		t.Fatal(err)
	}
	m.gh = standin.Only(t)
	m.env = Env{
		Run:      proc.OS{},
		Settings: settings.Env{Home: home, Lookup: func(name string) (string, bool) { v, ok := m.vars[name]; return v, ok }},
		Version:  running,
		GOOS:     "linux", GOARCH: "amd64",
		Executable: func() (string, error) { return m.target, nil },
		Now:        func() time.Time { return time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC) },
		Out:        m.out,
		Lock:       lock.Options{Pid: 777, Alive: func(int) bool { return false }},
		LockEvery:  10 * time.Millisecond,
	}
	return m
}

// publish makes a release that gh serves: its archive holds a orca-bots with the text, and its checksums file
// holds the archive's sum, or sum when that is given. latest says what `gh release view` answers.
func (m *machine) publish(version, text, sum string) {
	m.t.Helper()
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	for _, f := range []struct{ name, body string }{{"README.md", "not the binary"}, {"orca-bots", text}} {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o755, Size: int64(len(f.body)), Typeflag: tar.TypeReg}); err != nil {
			m.t.Fatal(err)
		}
		if _, err := tw.Write([]byte(f.body)); err != nil {
			m.t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		m.t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		m.t.Fatal(err)
	}
	name := archiveName(version, "linux", "amd64")
	h := sha256.Sum256(archive.Bytes())
	m.sum = hex.EncodeToString(h[:])
	if sum == "" {
		sum = m.sum
	}
	for file, body := range map[string][]byte{name: archive.Bytes(), "checksums.txt": []byte(sum + "  " + name + "\n")} {
		if err := os.WriteFile(filepath.Join(m.release, file), body, 0o644); err != nil {
			m.t.Fatal(err)
		}
	}
	// `gh release download <tag> --repo R --dir D ...`: the folder is the seventh argument.
	m.gh.Add("gh",
		standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v` + version + `"}`},
		standin.Answer{When: []string{"release", "download"}, Run: `/bin/cp '` + m.release + `'/* "$7"/`},
	)
}

// noAttestation makes gh answer as GitHub does for a digest that has none.
func (m *machine) noAttestation() {
	m.gh.Add("gh", standin.Answer{When: []string{"api"}, Stdout: `{"message":"Not Found"}`, Stderr: "gh: Not Found (HTTP 404)\n", Status: 1})
}

// called returns the calls to gh that start with the words.
func (m *machine) called(words ...string) [][]string {
	var calls [][]string
	for _, call := range m.gh.Calls("gh") {
		if len(call) >= len(words) && strings.Join(call[:len(words)], " ") == strings.Join(words, " ") {
			calls = append(calls, call)
		}
	}
	return calls
}

func (m *machine) settings(text string) {
	m.t.Helper()
	path := settings.FilePath(m.env.Settings)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		m.t.Fatal(err)
	}
}

func (m *machine) installed() string {
	m.t.Helper()
	b, err := os.ReadFile(m.target)
	if err != nil {
		m.t.Fatal(err)
	}
	return string(b)
}

// recorder is a runner that records each start in the background, and starts nothing for it.
type recorder struct {
	proc.OS
	mu      sync.Mutex
	started []proc.Cmd
	logs    []string
	fail    error
	// before runs at each start, before it is recorded.
	before func()
}

func (r *recorder) Detach(c proc.Cmd, logPath string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.before != nil {
		r.before()
	}
	if r.fail != nil {
		return r.fail
	}
	r.started, r.logs = append(r.started, c), append(r.logs, logPath)
	return nil
}

// background gives the machine a recorder as its runner.
func (m *machine) background() *recorder {
	r := &recorder{}
	m.env.Run = r
	return r
}

// after runs AfterCommand as a command at a terminal does, and joins its lines.
func after(m *machine) string {
	return strings.Join(AfterCommand(context.Background(), m.env, true), "\n")
}

func refusal(t *testing.T, err error) *Refusal {
	t.Helper()
	var r *Refusal
	if !errors.As(err, &r) {
		t.Fatalf("err = %v, want a refusal", err)
	}
	return r
}

func TestInstallPutsANewerReleaseInPlace(t *testing.T) {
	m := newMachine(t, "3.4.0")
	m.publish("3.5.0", binary("3.5.0", m.marker, 1), "")
	m.noAttestation()
	got, err := Install(context.Background(), m.env)
	if err != nil {
		t.Fatal(err)
	}
	if got != (Result{From: "3.4.0", To: "3.5.0", Installed: true}) {
		t.Errorf("result = %+v", got)
	}
	if !strings.Contains(m.installed(), "orca-bots 3.5.0") {
		t.Error("the new binary is not in place")
	}
	previous, err := os.ReadFile(filepath.Join(filepath.Dir(m.target), "orca-bots.previous"))
	if err != nil || !strings.Contains(string(previous), "orca-bots 3.4.0") {
		t.Errorf("orca-bots.previous holds %q, %v; want the binary that ran", previous, err)
	}
	// The new binary did the steps that follow, once.
	if b, err := os.ReadFile(m.marker); err != nil || string(b) != "finished\n" {
		t.Errorf("the new binary's finish: %q, %v", b, err)
	}
	// Nothing is left beside the binary, and the lock is free again.
	entries, _ := os.ReadDir(filepath.Dir(m.target))
	if len(entries) != 2 {
		t.Errorf("the install folder holds %d entries, want the binary and the previous one", len(entries))
	}
	if _, err := os.Stat(filepath.Join(settings.StateDir(m.env.Settings), installLock)); !os.IsNotExist(err) {
		t.Error("the sweep's lock was left behind")
	}
	for _, want := range []string{"v3.5.0 has no attestation\n", "installed orca-bots 3.5.0 over 3.4.0; the previous binary is "} {
		if !strings.Contains(m.out.String(), want) {
			t.Errorf("the output lacks %q:\n%s", want, m.out)
		}
	}
	// GitHub is asked about the archive's own digest, on the host that the repository names.
	if asked := m.called("api"); len(asked) != 1 || strings.Join(asked[0], " ") != "api --hostname github.com -X GET repos/secondshift-labs/orca-bots/attestations/sha256:"+m.sum+" -f predicate_type=https://slsa.dev/provenance/v1" {
		t.Errorf("the question about the attestation = %q, want the digest %s", asked, m.sum)
	}
	// The download names the tag, the host and the two files.
	var download []string
	for _, call := range m.gh.Calls("gh") {
		if len(call) > 1 && call[1] == "download" {
			download = call
		}
	}
	joined := strings.Join(download, " ")
	for _, want := range []string{"release download v3.5.0 --repo github.com/secondshift-labs/orca-bots --dir ", "--pattern orca-bots_3.5.0_linux_amd64.tar.gz --pattern checksums.txt"} {
		if !strings.Contains(joined, want) {
			t.Errorf("the download %q lacks %q", joined, want)
		}
	}
}

func TestInstallDoesNothingWhenNothingIsNewer(t *testing.T) {
	for _, latest := range []string{"3.4.0", "3.3.9"} {
		m := newMachine(t, "3.4.0")
		m.publish(latest, binary(latest, m.marker, 1), "")
		before := m.installed()
		got, err := Install(context.Background(), m.env)
		if err != nil || got.Installed || got.To != "3.4.0" {
			t.Errorf("latest %s: result %+v, err %v", latest, got, err)
		}
		if m.installed() != before {
			t.Errorf("latest %s: the binary changed", latest)
		}
		for _, call := range m.gh.Calls("gh") {
			if len(call) > 1 && call[1] == "download" {
				t.Errorf("latest %s: a release was downloaded", latest)
			}
		}
	}
}

func TestUpdateAndTheCheckObeyThePin(t *testing.T) {
	// The pin names an older release than the one that runs, and update goes back to it.
	m := newMachine(t, "3.5.0")
	m.settings(`{"update": {"version": "v3.4.0"}}`)
	m.publish("3.4.0", binary("3.4.0", m.marker, 1), "")
	m.noAttestation()
	due, err := Check(context.Background(), m.env)
	if err != nil || due != (Due{Tag: "v3.4.0", Pinned: true, Install: true}) {
		t.Fatalf("due = %+v, err %v", due, err)
	}
	// It asks for the pinned tag by name, and never for the latest.
	if calls := m.gh.Calls("gh"); len(calls) != 1 || strings.Join(calls[0][:3], " ") != "release view v3.4.0" {
		t.Errorf("calls = %q", calls)
	}
	if got, err := Install(context.Background(), m.env); err != nil || got.To != "3.4.0" || !got.Installed {
		t.Errorf("result %+v, err %v", got, err)
	}
	// At the pinned release, nothing is due, whatever is newer.
	m.env.Version = "3.4.0"
	if due, err = Check(context.Background(), m.env); err != nil || due.Install {
		t.Errorf("at the pin: due %+v, err %v", due, err)
	}
	// A pin that names no release is an error that says so.
	bad := newMachine(t, "3.5.0")
	bad.settings(`{"update": {"version": "9.9.9"}}`)
	bad.gh.Add("gh",
		standin.Answer{When: []string{"release", "view"}, Stderr: "release not found\n", Status: 1},
		standin.Answer{When: []string{"api"}, Stdout: "secondshift-labs/orca-bots\n"},
	)
	if _, err := Check(context.Background(), bad.env); err == nil || !strings.Contains(err.Error(), "the setting update.version names 9.9.9") {
		t.Errorf("err = %v", err)
	}
	// A login that cannot read the repository gets the same answer from GitHub, and is told the difference.
	blind := newMachine(t, "3.5.0")
	blind.gh.Add("gh",
		standin.Answer{When: []string{"release", "view"}, Stderr: "release not found\n", Status: 1},
		standin.Answer{When: []string{"api"}, Stderr: "gh: Not Found (HTTP 404)\n", Status: 1},
	)
	if _, err := Check(context.Background(), blind.env); err == nil || !strings.Contains(err.Error(), "gh cannot read github.com/secondshift-labs/orca-bots") {
		t.Errorf("err = %v", err)
	}
}

func TestAnArchiveThatFailsItsChecksumIsRefused(t *testing.T) {
	m := newMachine(t, "3.4.0")
	m.publish("3.5.0", binary("3.5.0", m.marker, 1), strings.Repeat("ab", 32))
	before := m.installed()
	_, err := Install(context.Background(), m.env)
	if r := refusal(t, err); !strings.Contains(r.Msg, "v3.5.0 was not installed") || !strings.Contains(r.Msg, "does not match checksums.txt") {
		t.Errorf("refusal = %+v", r)
	}
	if m.installed() != before {
		t.Error("the binary changed")
	}
	if _, err := os.Stat(m.marker); err == nil {
		t.Error("the new binary ran")
	}
}

func TestANewBinaryThatFailsIsNotInstalled(t *testing.T) {
	// Each case names the step that has to refuse it, so that one step cannot stand in for another.
	for name, c := range map[string]struct{ text, step string }{
		"--version fails":              {"#!/bin/sh\nexit 3\n", "`orca-bots --version` exited with status 3"},
		"--version names another one":  {binary("3.5.1", "/dev/null", 1), "`orca-bots --version` printed \"orca-bots 3.5.1\", want \"orca-bots 3.5.0\""},
		"the precheck fails":           {binary("3.5.0", "/dev/null", 3), "its `update --check` failed"},
		"the binary is not executable": {"not a program", "`orca-bots --version` failed"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t, "3.4.0")
			m.publish("3.5.0", c.text, "")
			m.noAttestation()
			before := m.installed()
			_, err := Install(context.Background(), m.env)
			if r := refusal(t, err); !strings.Contains(r.Msg, "v3.5.0 was not installed") || !strings.Contains(r.Msg, c.step) {
				t.Errorf("refusal = %+v, want the step %q", r, c.step)
			}
			if m.installed() != before {
				t.Error("the binary changed")
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(m.target), "orca-bots.previous")); err == nil {
				t.Error("a previous binary was kept for an install that did not happen")
			}
		})
	}
}

func TestAnInstalledBinaryThatFailsIsTakenOutAndSkipped(t *testing.T) {
	m := newMachine(t, "3.4.0")
	// It answers --version beside the binary, and fails once it has the binary's own name.
	text := "#!/bin/sh\ncase \"$0\" in\n*.orca-bots-update-*/orca-bots) ;;\n*) exit 9 ;;\nesac\n" +
		"case \"$1 $2\" in\n\"--version \") echo 'orca-bots 3.5.0' ;;\n\"update --check\") exit 1 ;;\nesac\n"
	m.publish("3.5.0", text, "")
	m.noAttestation()
	before := m.installed()
	_, err := Install(context.Background(), m.env)
	if err == nil || !strings.Contains(err.Error(), "v3.5.0 failed where it was installed") || !strings.Contains(err.Error(), "orca-bots 3.4.0 is back in its place") {
		t.Fatalf("err = %v", err)
	}
	var r *Refusal
	if errors.As(err, &r) {
		t.Error("a binary that failed in its place is a refusal, want a fault")
	}
	if m.installed() != before {
		t.Error("the previous binary is not back in its place")
	}
	st, err := ReadState(m.env.Settings)
	if err != nil || len(st.BadTags) != 1 || st.BadTags[0] != "v3.5.0" {
		t.Errorf("state = %+v, %v; want the tag recorded as one to skip", st, err)
	}
	// From now on that release is not due, for update and for the notice alike.
	if due, err := Check(context.Background(), m.env); err != nil || due.Install {
		t.Errorf("due = %+v, err %v", due, err)
	}
	if got, err := Install(context.Background(), m.env); err != nil || got.Installed {
		t.Errorf("a second update: %+v, %v", got, err)
	}
	back := m.background()
	if line := after(m); line != "" || len(back.started) != 0 {
		t.Errorf("a command after it: %q, and %d updates started; want none for a release that is skipped", line, len(back.started))
	}
	// Only that release is skipped. The next one is due again.
	m.publish("3.6.0", binary("3.6.0", m.marker, 1), "")
	if due, err := Check(context.Background(), m.env); err != nil || due != (Due{Tag: "v3.6.0", Install: true}) {
		t.Errorf("after a later release: due = %+v, err %v", due, err)
	}
}

func TestUpdateWaitsForAnotherUpdatesLockAndThenStops(t *testing.T) {
	m := newMachine(t, "3.4.0")
	m.publish("3.5.0", binary("3.5.0", m.marker, 1), "")
	m.noAttestation()
	m.settings(`{"update": {"lockWaitSeconds": 0}}`)
	path := filepath.Join(settings.StateDir(m.env.Settings), installLock)
	if _, err := lock.Take(path, lock.Options{Pid: 100, Now: m.env.Now}); err != nil {
		t.Fatal(err)
	}
	// Another update that is alive keeps this one out.
	m.env.Lock.Alive = func(pid int) bool { return pid == 100 }
	before := m.installed()
	_, err := Install(context.Background(), m.env)
	if r := refusal(t, err); !strings.Contains(r.Msg, "another update (pid 100, started 2026-11-21T09:00:00.000Z) holds the lock, and this one waited 0 seconds") ||
		r.Fix != "run `orca-bots update` again when that one has ended" {
		t.Errorf("refusal = %+v", r)
	}
	if m.installed() != before {
		t.Error("the binary changed while another update held the lock")
	}
	// A lock that a sweep left behind when it died is taken over, and the update goes on.
	m.env.Lock.Alive = func(int) bool { return false }
	if got, err := Install(context.Background(), m.env); err != nil || !got.Installed {
		t.Errorf("after the holder died: %+v, %v", got, err)
	}
}

func TestUpdateWaitsAsLongAsTheSettingGives(t *testing.T) {
	m := newMachine(t, "3.4.0")
	m.publish("3.5.0", binary("3.5.0", m.marker, 1), "")
	m.noAttestation()
	m.settings(`{"update": {"lockWaitSeconds": 5}}`)
	path := filepath.Join(settings.StateDir(m.env.Settings), installLock)
	if _, err := lock.Take(path, lock.Options{Pid: 100, Now: m.env.Now}); err != nil {
		t.Fatal(err)
	}
	// The sweep is alive for the first three looks, and has ended at the fourth.
	looks := 0
	m.env.Lock.Alive = func(pid int) bool { looks++; return pid == 100 && looks <= 3 }
	got, err := Install(context.Background(), m.env)
	if err != nil || !got.Installed {
		t.Fatalf("result %+v, err %v; want the install after the sweep ended", got, err)
	}
	if looks != 4 {
		t.Errorf("update looked %d times at the holder, want 4", looks)
	}
}

func TestAnUpdateThatWaitedLooksAgain(t *testing.T) {
	// Another update holds the lock. What it does while this one waits is done here in the test for whether
	// the holder is alive, which runs once the wait is over.
	waited := func(t *testing.T, meanwhile func(m *machine)) (*machine, Result, error) {
		m := newMachine(t, "3.4.0")
		m.publish("3.5.0", binary("3.5.0", m.marker, 1), "")
		m.noAttestation()
		path := filepath.Join(settings.StateDir(m.env.Settings), installLock)
		if _, err := lock.Take(path, lock.Options{Pid: 100, Now: m.env.Now}); err != nil {
			t.Fatal(err)
		}
		m.env.Lock.Alive = func(int) bool { meanwhile(m); return false }
		got, err := Install(context.Background(), m.env)
		return m, got, err
	}
	t.Run("the other update replaced the binary", func(t *testing.T) {
		m, got, err := waited(t, func(m *machine) {
			if err := os.WriteFile(m.target, []byte(binary("3.5.0", m.marker, 1)), 0o755); err != nil {
				t.Fatal(err)
			}
		})
		if err != nil || got != (Result{From: "3.4.0", To: "3.4.0", Replaced: true}) {
			t.Fatalf("result %+v, err %v", got, err)
		}
		if len(m.called("release", "download")) != 0 {
			t.Error("the release was downloaded a second time")
		}
		// The way back still leads to what was there before the other update, and not to the new release.
		if _, err := os.Stat(filepath.Join(filepath.Dir(m.target), "orca-bots.previous")); err == nil {
			t.Error("this update wrote orca-bots.previous over the other one's")
		}
		if _, err := os.Stat(m.marker); err == nil {
			t.Error("this update started the steps that follow a second time")
		}
	})
	t.Run("the other update took the release out again", func(t *testing.T) {
		m, got, err := waited(t, func(m *machine) {
			if err := WriteState(m.env.Settings, State{BadTags: []string{"v3.5.0"}}); err != nil {
				t.Fatal(err)
			}
		})
		if err != nil || got != (Result{From: "3.4.0", To: "3.4.0"}) {
			t.Fatalf("result %+v, err %v", got, err)
		}
		if len(m.called("release", "download")) != 0 {
			t.Error("a release that was just recorded as one to skip was downloaded")
		}
		if st, _ := ReadState(m.env.Settings); len(st.BadTags) != 1 {
			t.Errorf("the tags to skip = %q, want the one", st.BadTags)
		}
	})
}

func TestAMachineThatHasSeenAnAttestationRefusesAReleaseWithout(t *testing.T) {
	publish := func(t *testing.T, file string) *machine {
		m := newMachine(t, "3.4.0")
		if file != "" {
			m.settings(file)
		}
		m.publish("3.5.0", binary("3.5.0", m.marker, 1), "")
		return m
	}
	attested := []standin.Answer{
		{When: []string{"api"}, Stdout: `{"attestations":[{"bundle":{}}]}`},
		{When: []string{"attestation", "verify"}},
	}
	// seen makes a machine that has installed 3.5.0 with an attestation, and now meets another release.
	seen := func(t *testing.T, running, file, release string) *machine {
		m := newMachine(t, running)
		if file != "" {
			m.settings(file)
		}
		if err := WriteState(m.env.Settings, State{AttestedFrom: "3.5.0"}); err != nil {
			t.Fatal(err)
		}
		m.publish(release, binary(release, m.marker, 1), "")
		return m
	}
	t.Run("a pass is recorded, and the next release must have one", func(t *testing.T) {
		m := publish(t, "")
		m.gh.Add("gh", attested...)
		if got, err := Install(context.Background(), m.env); err != nil || !got.Installed {
			t.Fatalf("result %+v, err %v", got, err)
		}
		if st, _ := ReadState(m.env.Settings); st.AttestedFrom != "3.5.0" {
			t.Errorf("the pass was recorded as %q, want the version", st.AttestedFrom)
		}
		// The check is given the archive that was downloaded, on the host that the repository names.
		verified := m.called("attestation", "verify")
		if len(verified) != 1 || len(verified[0]) != 9 || !strings.HasSuffix(verified[0][2], "/orca-bots_3.5.0_linux_amd64.tar.gz") ||
			!strings.Contains(verified[0][2], "/.orca-bots-update-") ||
			strings.Join(verified[0][3:], " ") != "--repo secondshift-labs/orca-bots --predicate-type https://slsa.dev/provenance/v1 --hostname github.com" {
			t.Errorf("the check of the attestation = %q", verified)
		}
		// The next release has none.
		next := seen(t, "3.5.0", "", "3.6.0")
		next.noAttestation()
		before := next.installed()
		_, err := Install(context.Background(), next.env)
		r := refusal(t, err)
		if r.Msg != "v3.6.0 has no attestation, and this machine has installed a release that had one (3.5.0)" {
			t.Errorf("refusal = %+v", r)
		}
		// The way past the rule is not what the refusal offers.
		if strings.Contains(r.Fix, "update.version") || strings.Contains(r.Fix, "settings set") || !strings.Contains(r.Fix, "do not install that release") {
			t.Errorf("the fix = %q", r.Fix)
		}
		if next.installed() != before {
			t.Error("the binary changed")
		}
	})
	t.Run("a later pass does not move the first one", func(t *testing.T) {
		m := seen(t, "3.5.0", "", "3.6.0")
		m.gh.Add("gh", attested...)
		if got, err := Install(context.Background(), m.env); err != nil || !got.Installed {
			t.Fatalf("result %+v, err %v", got, err)
		}
		if st, _ := ReadState(m.env.Settings); st.AttestedFrom != "3.5.0" {
			t.Errorf("the first pass is now %q", st.AttestedFrom)
		}
	})
	t.Run("an attestation that does not pass is refused", func(t *testing.T) {
		m := publish(t, "")
		m.gh.Add("gh",
			standin.Answer{When: []string{"api"}, Stdout: `{"attestations":[{}]}`},
			standin.Answer{When: []string{"attestation", "verify"}, Stderr: "verification failed\n", Status: 1},
		)
		_, err := Install(context.Background(), m.env)
		if r := refusal(t, err); !strings.Contains(r.Msg, "the attestation of v3.5.0 did not pass") {
			t.Errorf("refusal = %+v", r)
		}
		if st, _ := ReadState(m.env.Settings); st.AttestedFrom != "" {
			t.Errorf("a pass was recorded for an attestation that did not pass: %q", st.AttestedFrom)
		}
	})
	t.Run("the setting can require one from the start", func(t *testing.T) {
		m := publish(t, `{"update": {"attestation": "required"}}`)
		m.noAttestation()
		_, err := Install(context.Background(), m.env)
		if r := refusal(t, err); r.Msg != "v3.5.0 has no attestation, and the setting update.attestation is required" || r.Fix != "orca-bots settings set update.attestation when-present" {
			t.Errorf("refusal = %+v", r)
		}
	})
	t.Run("the pin goes back past the first attestation", func(t *testing.T) {
		m := seen(t, "3.5.0", `{"update": {"version": "3.4.0", "attestation": "required"}}`, "3.4.0")
		m.noAttestation()
		if got, err := Install(context.Background(), m.env); err != nil || !got.Installed {
			t.Errorf("result %+v, err %v", got, err)
		}
	})
	t.Run("the pin does not go past the rule for a release from after it", func(t *testing.T) {
		for _, release := range []string{"3.5.0", "3.6.0"} {
			m := seen(t, "3.4.0", `{"update": {"version": "`+release+`"}}`, release)
			m.noAttestation()
			before := m.installed()
			_, err := Install(context.Background(), m.env)
			if r := refusal(t, err); !strings.Contains(r.Msg, "v"+release+" has no attestation, and this machine has installed a release that had one") {
				t.Errorf("pinned to %s: refusal = %+v", release, r)
			}
			if m.installed() != before {
				t.Errorf("pinned to %s: the binary changed", release)
			}
		}
	})
	t.Run("a question that cannot be asked counts as none, and says so", func(t *testing.T) {
		m := publish(t, "")
		m.gh.Add("gh", standin.Answer{When: []string{"api"}, Stderr: "gh: Service Unavailable (HTTP 503)\n", Status: 1})
		if got, err := Install(context.Background(), m.env); err != nil || !got.Installed {
			t.Fatalf("result %+v, err %v", got, err)
		}
		if !strings.Contains(m.out.String(), "could not ask GitHub whether v3.5.0 has an attestation, so it counts as having none") {
			t.Errorf("the output does not say so:\n%s", m.out)
		}
	})
	t.Run("on a machine that needs one, a question that cannot be asked is refused as that", func(t *testing.T) {
		m := seen(t, "3.5.0", "", "3.6.0")
		m.gh.Add("gh", standin.Answer{When: []string{"api"}, Stderr: "gh: Service Unavailable (HTTP 503)\n", Status: 1})
		_, err := Install(context.Background(), m.env)
		r := refusal(t, err)
		if !strings.Contains(r.Msg, "could not ask GitHub whether v3.6.0 has an attestation, and this machine has installed a release that had one (3.5.0)") ||
			!strings.Contains(r.Msg, "HTTP 503") || r.Fix != "check `gh auth status` and the network, and run `orca-bots update` again" {
			t.Errorf("refusal = %+v", r)
		}
	})
}

func TestTheRefusalsNameTheCommandToRun(t *testing.T) {
	m := newMachine(t, "v3.4.0-12-gabc1234")
	_, err := Install(context.Background(), m.env)
	if r := refusal(t, err); !strings.Contains(r.Msg, "a build from a clone") || r.Fix != InstallCommand {
		t.Errorf("a build from a clone: %+v", r)
	}
	if calls := m.gh.Calls("gh"); len(calls) != 0 {
		t.Errorf("gh was called: %q", calls)
	}
	for path, fix := range map[string]string{
		"mise/installs/orca-bots/3.4.0/orca-bots":                         "mise upgrade --bump github:secondshift-labs/orca-bots, or mise use -g github:secondshift-labs/orca-bots@latest where no mise config names orca-bots",
		"data/installs/github-secondshift-labs-orca-bots/3.4.0/orca-bots": "mise upgrade --bump github:secondshift-labs/orca-bots, or mise use -g github:secondshift-labs/orca-bots@latest where no mise config names orca-bots",
		"usr/local/Cellar/orca-bots/3.4.0/bin/orca-bots":                  "brew upgrade orca-bots",
		"opt/homebrew/Cellar/orca-bots/3.4.0/bin/orca-bots":               "brew upgrade orca-bots",
		"linuxbrew/.linuxbrew/Cellar/orca-bots/3.4.0/bin":                 "brew upgrade orca-bots",
	} {
		m = newMachine(t, "3.4.0")
		managed := filepath.Join(t.TempDir(), path)
		if err := os.MkdirAll(filepath.Dir(managed), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(managed, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		m.env.Executable = func() (string, error) { return managed, nil }
		_, err = Install(context.Background(), m.env)
		if r := refusal(t, err); r.Fix != fix+", then "+finish {
			t.Errorf("%s: %+v, want the fix %q", path, r, fix)
		}
	}
	// mise's marker in the tool's folder makes any layout and any folder mise's, and names orca-bots as mise's
	// config does: an alias, or another backend. A marker that names no tool, or a name that is no tool's,
	// leaves mise's own name.
	for _, c := range []struct{ tool, bin, marker, fix string }{
		{"opt/tools/orca-bots-1a2b3c", "4.1.0/orca-bots", "short = \"orca-bots\"\nfull = \"github:secondshift-labs/orca-bots\"\n", "mise upgrade --bump orca-bots, or mise use -g github:secondshift-labs/orca-bots@latest where no mise config names orca-bots"},
		{"x/installs/aqua-secondshift-labs-orca-bots", "4.1.0/bin/orca-bots", "short = \"aqua:secondshift-labs/orca-bots\"\nfull = \"aqua:secondshift-labs/orca-bots\"\n", "mise upgrade --bump aqua:secondshift-labs/orca-bots, or mise use -g aqua:secondshift-labs/orca-bots@latest where no mise config names orca-bots"},
		{"y/orca-bots", "4.1.0/orca-bots", "full = \"github:secondshift-labs/orca-bots\"\n", "mise upgrade --bump github:secondshift-labs/orca-bots, or mise use -g github:secondshift-labs/orca-bots@latest where no mise config names orca-bots"},
		{"w/orca-bots", "4.1.0/orca-bots", "short = \"orca-bots; touch pwned\"\nfull = \"github:secondshift-labs/orca-bots\"\n", "mise upgrade --bump github:secondshift-labs/orca-bots, or mise use -g github:secondshift-labs/orca-bots@latest where no mise config names orca-bots"},
		// GitHub reads a repository's name in any case, and mise keeps the case it was given.
		{"v/orca-bots", "4.1.0/orca-bots", "short = \"orca-bots\"\nfull = \"github:SecondShift-Labs/Orca-Bots\"\n", "mise upgrade --bump orca-bots, or mise use -g github:SecondShift-Labs/Orca-Bots@latest where no mise config names orca-bots"},
		// A marker with no backend, or one that identifies no tool, says nothing, and the path, which says mise,
		// decides: a GitHub backend with no repository, an empty one, a name with a space, or no backend's kind.
		{"u/mise/installs/orca-bots", "3.4.0/orca-bots", "short = \"orca-bots\"\n", "mise upgrade --bump github:secondshift-labs/orca-bots, or mise use -g github:secondshift-labs/orca-bots@latest where no mise config names orca-bots"},
		{"t/mise/installs/orca-bots", "3.4.0/orca-bots", "short = \"orca-bots\"\nfull = \"github:nobody\"\n", "mise upgrade --bump github:secondshift-labs/orca-bots, or mise use -g github:secondshift-labs/orca-bots@latest where no mise config names orca-bots"},
		{"s/mise/installs/orca-bots", "3.4.0/orca-bots", "short = \"orca-bots\"\nfull = \"github:\"\n", "mise upgrade --bump github:secondshift-labs/orca-bots, or mise use -g github:secondshift-labs/orca-bots@latest where no mise config names orca-bots"},
		{"r/mise/installs/orca-bots", "3.4.0/orca-bots", "short = \"orca-bots\"\nfull = \"core:no de\"\n", "mise upgrade --bump github:secondshift-labs/orca-bots, or mise use -g github:secondshift-labs/orca-bots@latest where no mise config names orca-bots"},
		{"q/mise/installs/orca-bots", "3.4.0/orca-bots", "short = \"orca-bots\"\nfull = \"Git Hub:secondshift-labs/node\"\n", "mise upgrade --bump github:secondshift-labs/orca-bots, or mise use -g github:secondshift-labs/orca-bots@latest where no mise config names orca-bots"},
		// The identity layout keeps the name in .mise-install.toml, in the install's own folder, which below
		// is the tool's.
		{"z/installs/orca-bots-hlencrst", "orca-bots", "", "mise upgrade --bump orca-bots, or mise use -g github:secondshift-labs/orca-bots@latest where no mise config names orca-bots"},
	} {
		m = newMachine(t, "3.4.0")
		root := filepath.Join(t.TempDir(), c.tool)
		managed := filepath.Join(root, c.bin)
		if err := os.MkdirAll(filepath.Dir(managed), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(managed, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		marker, data := ".mise.backend.toml", c.marker
		if c.marker == "" {
			marker, data = ".mise-install.toml", "digest = \"hlencrst\"\ndir = \"orca-bots-hlencrst\"\nrequested_as = \"orca-bots\"\n\n[identity]\nbackend = \"github:secondshift-labs/orca-bots\"\nversion = \"4.1.0\"\n"
		}
		if err := os.WriteFile(filepath.Join(root, marker), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		m.env.Executable = func() (string, error) { return managed, nil }
		_, err = Install(context.Background(), m.env)
		if r := refusal(t, err); r.Fix != c.fix+", then "+finish || !strings.Contains(r.Msg, "was installed by mise") {
			t.Errorf("%s with a marker: %+v, want the fix %q", c.tool, r, c.fix)
		}
	}
	// Another tool's marker never lifts the refusal of a path that says mise: one inside another tool's mise
	// install, or one that somebody put in a shared folder above mise's installs folder, whose own tool folder
	// holds no marker.
	for _, c := range []struct{ path, marker string }{
		{"mise/installs/node/22.1.0/bin/orca-bots", "mise/installs/node/.mise.backend.toml"},
		{"shared/mise/installs/orca-bots/3.4.0/orca-bots", "shared/.mise.backend.toml"},
	} {
		m = newMachine(t, "3.4.0")
		top := t.TempDir()
		managed := filepath.Join(top, c.path)
		if err := os.MkdirAll(filepath.Dir(managed), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(managed, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(top, c.marker), []byte("short = \"node\"\nfull = \"core:node\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		m.env.Executable = func() (string, error) { return managed, nil }
		_, err = Install(context.Background(), m.env)
		if r := refusal(t, err); r.Fix != "mise upgrade --bump github:secondshift-labs/orca-bots, or mise use -g github:secondshift-labs/orca-bots@latest where no mise config names orca-bots, then orca-bots update" {
			t.Errorf("%s below another tool's marker: %+v", c.path, r)
		}
	}
	// Homebrew's Cellar is Homebrew's whatever marker sits above it.
	m = newMachine(t, "3.4.0")
	cellarTop := t.TempDir()
	cellar := filepath.Join(cellarTop, "opt/homebrew/Cellar/orca-bots/3.4.0/bin/orca-bots")
	if err := os.MkdirAll(filepath.Dir(cellar), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cellar, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cellarTop, "opt/homebrew/.mise.backend.toml"), []byte("full = \"core:node\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.env.Executable = func() (string, error) { return cellar, nil }
	_, err = Install(context.Background(), m.env)
	if r := refusal(t, err); r.Fix != "brew upgrade orca-bots, then orca-bots update" {
		t.Errorf("Homebrew's Cellar below another tool's marker: %+v", r)
	}
	// A binary that somebody put into Homebrew's bin folder is not Homebrew's, and is updated like any other.
	// So is one in a folder of one's own whose name ends as mise's folder for orca-bots does, one below another
	// tool's marker away from mise's installs folder, and one below a pipe in a marker's place, which the look
	// must not wait on.
	for _, path := range []string{"opt/homebrew/bin/orca-bots", "bin/vendor-secondshift-labs-orca-bots/orca-bots", "tools/orca-bots-helper/1.0.0/orca-bots", "piped/4.1.0/orca-bots"} {
		m = newMachine(t, "3.4.0")
		top := t.TempDir()
		byHand := filepath.Join(top, path)
		if err := os.MkdirAll(filepath.Dir(byHand), 0o755); err != nil {
			t.Fatal(err)
		}
		switch {
		case strings.HasPrefix(path, "tools/orca-bots-helper/"):
			// A repository whose name starts as orca-bots' is another tool.
			if err := os.WriteFile(filepath.Join(top, "tools/orca-bots-helper/.mise.backend.toml"), []byte("full = \"github:secondshift-labs/orca-bots-helper\"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		case strings.HasPrefix(path, "piped/"):
			if err := unix.Mkfifo(filepath.Join(top, "piped/.mise.backend.toml"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(byHand, []byte(binary("3.4.0", m.marker, 1)), 0o755); err != nil {
			t.Fatal(err)
		}
		m.env.Executable = func() (string, error) { return byHand, nil }
		m.publish("3.5.0", binary("3.5.0", m.marker, 1), "")
		m.noAttestation()
		if got, err := Install(context.Background(), m.env); err != nil || !got.Installed {
			t.Errorf("a binary in %s: %+v, %v", path, got, err)
		}
	}
	// A folder that cannot be written.
	m = newMachine(t, "3.4.0")
	if err := os.Chmod(filepath.Dir(m.target), 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Dir(m.target), 0o755) })
	if os.Geteuid() != 0 {
		_, err = Install(context.Background(), m.env)
		if r := refusal(t, err); !strings.Contains(r.Msg, "cannot be written") || !strings.Contains(r.Fix, "ORCA_BOTS_INSTALL_DIR") {
			t.Errorf("a folder that cannot be written: %+v", r)
		}
	}
}

// signature is what the stand-in codesign knows about one binary.
type signature struct {
	// shown is what `codesign -dv` prints for it, and status is that call's exit status.
	shown  string
	status int
	// team is the Developer ID team whose requirement the binary meets. With no text it meets none.
	team string
}

// developerID is a binary that a Developer ID of the team signed.
func developerID(team string) signature {
	return signature{shown: "Executable=/x\nIdentifier=orca-bots\nTeamIdentifier=" + team + "\n", team: team}
}

// forged is a binary with an ad-hoc signature whose text names the team. codesign shows the team, and the
// binary meets no team's requirement.
func forged(team string) signature {
	return signature{shown: "Executable=/x\nIdentifier=x\nTeamIdentifier=" + team + "\nSignature=adhoc\nTeamIdentifier=not set\n"}
}

var unsigned = signature{shown: "code object is not signed at all\n", status: 1}

// codesign makes a stand-in that tells the two binaries apart by their path, as the real one reads the file
// that it is given: the new binary is in the folder that update makes beside the running one.
func (m *machine) codesign(running, fresh signature) {
	quote := func(s string) string { return "'" + s + "'" }
	set := func(s signature) string {
		return "shown=" + quote(s.shown) + "; status=" + string(rune('0'+s.status)) + "; team=" + quote(s.team)
	}
	m.gh.Add("codesign", standin.Answer{Run: `for path in "$@"; do :; done
case "$path" in
*/.orca-bots-update-*/orca-bots) ` + set(fresh) + ` ;;
*) ` + set(running) + ` ;;
esac
case "$1" in
-dv)
  printf '%s' "$shown" >&2
  exit "$status" ;;
--verify)
  if [ -n "$team" ]; then
    case "$3" in
    *'certificate leaf[subject.OU] = "'"$team"'"') exit 0 ;;
    esac
  fi
  echo 'test-requirement: code failed to satisfy specified code requirement(s)' >&2
  exit 3 ;;
esac
exit 64
`})
}

func TestOnMacOSTheNewBinaryCarriesTheSameDeveloperID(t *testing.T) {
	const team, other = "ABCDE12345", "ZZZZZ99999"
	refused := "the new binary carries no valid signature of the Developer ID team " + team + ", which signed this orca-bots"
	skipped := "this orca-bots carries no Developer ID signature, so the signer of the new binary is not checked\n"
	for name, c := range map[string]struct {
		running, fresh signature
		refused, says  string
	}{
		"the same team":         {developerID(team), developerID(team), "", ""},
		"another team":          {developerID(team), developerID(other), refused, ""},
		"a new binary unsigned": {developerID(team), unsigned, refused, ""},
		// What codesign shows for the new binary is never read. Only its signature counts.
		"a new binary that only names the team": {developerID(team), forged(team), refused, ""},
		// A running binary that no Developer ID signed asks nothing of the new one, and the output says so.
		"the running one unsigned":            {unsigned, developerID(other), "", skipped},
		"the running one only names the team": {forged(team), developerID(other), "", skipped},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t, "3.4.0")
			// publish names the archive for Linux, and this machine is a Mac.
			m.publish("3.5.0", binary("3.5.0", m.marker, 1), "")
			if err := os.Rename(filepath.Join(m.release, archiveName("3.5.0", "linux", "amd64")), filepath.Join(m.release, archiveName("3.5.0", "darwin", "arm64"))); err != nil {
				t.Fatal(err)
			}
			sums, _ := os.ReadFile(filepath.Join(m.release, "checksums.txt"))
			if err := os.WriteFile(filepath.Join(m.release, "checksums.txt"), []byte(strings.ReplaceAll(string(sums), "linux_amd64", "darwin_arm64")), 0o644); err != nil {
				t.Fatal(err)
			}
			m.env.GOOS, m.env.GOARCH = "darwin", "arm64"
			m.noAttestation()
			m.codesign(c.running, c.fresh)
			before := m.installed()
			got, err := Install(context.Background(), m.env)
			if c.refused == "" {
				if err != nil || !got.Installed {
					t.Fatalf("result %+v, err %v", got, err)
				}
			} else {
				if r := refusal(t, err); r.Msg != c.refused {
					t.Errorf("refusal = %+v, want %q", r, c.refused)
				}
				if m.installed() != before {
					t.Error("the binary changed")
				}
				if _, err := os.Stat(m.marker); err == nil {
					t.Error("the new binary ran")
				}
			}
			if c.says != "" && !strings.Contains(m.out.String(), c.says) {
				t.Errorf("the output lacks %q:\n%s", c.says, m.out)
			}
		})
	}
}

func TestTheSignerCheckAsksAboutEachBinaryByItsPath(t *testing.T) {
	m := newMachine(t, "3.4.0")
	m.env.GOOS = "darwin"
	m.codesign(developerID("ABCDE12345"), developerID("ABCDE12345"))
	fresh := filepath.Join(filepath.Dir(m.target), ".orca-bots-update-1", "orca-bots")
	if err := sameSigner(context.Background(), m.env, fresh, m.target); err != nil {
		t.Fatal(err)
	}
	// The team is read from the running binary and checked there, and then the new binary is held to it.
	must := "-R=" + requirement("ABCDE12345")
	want := [][]string{
		{"-dv", "--verbose=4", m.target},
		{"--verify", "--strict", must, m.target},
		{"--verify", "--strict", must, fresh},
	}
	got := m.gh.Calls("codesign")
	if len(got) != len(want) {
		t.Fatalf("calls = %q, want %q", got, want)
	}
	for i := range want {
		if strings.Join(got[i], "\x00") != strings.Join(want[i], "\x00") {
			t.Errorf("call %d = %q, want %q", i+1, got[i], want[i])
		}
	}
	// The requirement asks for Apple's root, the Developer ID certificates and the team, and not for the
	// team alone.
	for _, part := range []string{"anchor apple generic", "certificate 1[field.1.2.840.113635.100.6.2.6] exists", "certificate leaf[field.1.2.840.113635.100.6.1.13] exists", `certificate leaf[subject.OU] = "ABCDE12345"`} {
		if !strings.Contains(must, part) {
			t.Errorf("the requirement lacks %q", part)
		}
	}
	// On another system nothing is asked.
	m.env.GOOS = "linux"
	if err := sameSigner(context.Background(), m.env, fresh, m.target); err != nil || len(m.gh.Calls("codesign")) != len(want) {
		t.Errorf("on Linux: err %v, calls %q", err, m.gh.Calls("codesign"))
	}
	// A codesign that fails for a reason of its own is a fault, and not a binary that is not signed.
	broken := newMachine(t, "3.4.0")
	broken.env.GOOS = "darwin"
	broken.gh.Add("codesign", standin.Answer{Stderr: "/x: No such file or directory\n", Status: 1})
	err := sameSigner(context.Background(), broken.env, fresh, broken.target)
	var r *Refusal
	if err == nil || errors.As(err, &r) || !strings.Contains(err.Error(), "exited with status 1") {
		t.Errorf("err = %v, want a fault", err)
	}
}

func TestTheNoticeAppearsAtMostOnceInTheSetHours(t *testing.T) {
	m := newMachine(t, "3.4.0")
	m.settings(`{"update": {"auto": false}}`)
	m.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
	now := m.env.Now()
	m.env.Now = func() time.Time { return now }
	if got := after(m); got != "orca-bots 3.5.0 is out, and this is 3.4.0; run `orca-bots update`" {
		t.Errorf("the first notice = %q", got)
	}
	// Within the hours, there is no second look and no second line.
	now = now.Add(23 * time.Hour)
	if got := after(m); got != "" {
		t.Errorf("a notice within the hours = %q", got)
	}
	if calls := m.gh.Calls("gh"); len(calls) != 1 {
		t.Errorf("gh was called %d times, want once", len(calls))
	}
	now = now.Add(2 * time.Hour)
	if got := after(m); got == "" {
		t.Error("no notice after the hours")
	}
	st, _ := ReadState(m.env.Settings)
	if st.Latest != "v3.5.0" || st.CheckedAt != now.UTC().Format(time.RFC3339) || st.Auto != nil {
		t.Errorf("state = %+v", st)
	}
}

func TestTheNoticeObeysItsSettings(t *testing.T) {
	// The hours between two looks.
	m := newMachine(t, "3.4.0")
	m.settings(`{"update": {"auto": false, "noticeHours": 2}}`)
	m.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
	now := m.env.Now()
	m.env.Now = func() time.Time { return now }
	if got := after(m); got == "" {
		t.Fatal("no first notice")
	}
	now = now.Add(time.Hour)
	if got := after(m); got != "" {
		t.Errorf("a notice after one hour of two = %q", got)
	}
	now = now.Add(2 * time.Hour)
	if got := after(m); got == "" {
		t.Error("no notice after the two hours")
	}

	// The seconds that a look may take. A gh that hangs is given up on, and the look is recorded.
	slow := newMachine(t, "3.4.0")
	slow.settings(`{"update": {"noticeSeconds": 1}}`)
	slow.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Run: "/bin/sleep 20"})
	back := slow.background()
	started := time.Now()
	if got := after(slow); got != "" || len(back.started) != 0 {
		t.Errorf("from a gh that hangs: %q, and %d updates started", got, len(back.started))
	}
	if took := time.Since(started); took > 10*time.Second {
		t.Errorf("the look took %s, and the setting gives it one second", took)
	}
	if st, _ := ReadState(slow.env.Settings); st.CheckedAt == "" {
		t.Error("a look that was given up on was not recorded")
	}
}

func TestACommandIsSilentAndStartsNoUpdate(t *testing.T) {
	for name, c := range map[string]struct {
		running, file string
		gh            standin.Answer
		// looks is how often gh is asked.
		looks int
	}{
		"nothing newer":                       {"3.5.0", "", standin.Answer{Stdout: `{"tagName":"v3.5.0"}`}, 1},
		"a failure":                           {"3.4.0", "", standin.Answer{Stderr: "no network\n", Status: 1}, 1},
		"both turned off":                     {"3.4.0", `{"update": {"auto": false, "notice": false}}`, standin.Answer{Stdout: `{"tagName":"v3.5.0"}`}, 0},
		"a machine at its pin":                {"3.4.0", `{"update": {"version": "3.4.0"}}`, standin.Answer{Stdout: `{"tagName":"v3.4.0"}`}, 1},
		"a pin, and no update of its own":     {"3.4.0", `{"update": {"auto": false, "version": "3.3.0"}}`, standin.Answer{Stdout: `{"tagName":"v3.3.0"}`}, 0},
		"a build from a clone":                {"dev", "", standin.Answer{Stdout: `{"tagName":"v3.5.0"}`}, 0},
		"settings that cannot be read":        {"3.4.0", `{"update": `, standin.Answer{Stdout: `{"tagName":"v3.5.0"}`}, 0},
		"a setting of the wrong kind":         {"3.4.0", `{"update": {"auto": "yes"}}`, standin.Answer{Stdout: `{"tagName":"v3.5.0"}`}, 0},
		"a release that names no tag":         {"3.4.0", "", standin.Answer{Stdout: `{}`}, 1},
		"a release that is not three numbers": {"3.4.0", "", standin.Answer{Stdout: `{"tagName":"v3.5.0-rc.1"}`}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t, c.running)
			if c.file != "" {
				m.settings(c.file)
			}
			m.gh.Add("gh", c.gh)
			back := m.background()
			if got := after(m); got != "" || len(back.started) != 0 {
				t.Errorf("lines %q, and %d updates started", got, len(back.started))
			}
			if calls := m.gh.Calls("gh"); len(calls) != c.looks {
				t.Errorf("gh was asked %d times, want %d: %q", len(calls), c.looks, calls)
			}
			if st, _ := ReadState(m.env.Settings); st.Auto != nil {
				t.Errorf("the state records an update: %+v", st.Auto)
			}
		})
	}
	// A look that failed is recorded too, so that a machine with no network does not wait at every command.
	m := newMachine(t, "3.4.0")
	m.gh.Add("gh", standin.Answer{Stderr: "no network\n", Status: 1})
	m.background()
	after(m)
	after(m)
	if calls := m.gh.Calls("gh"); len(calls) != 1 {
		t.Errorf("gh was called %d times after a failure, want once", len(calls))
	}
}

func TestAMachineThatCannotRecordALookMakesNone(t *testing.T) {
	// A harness's sandbox can keep the state folder from being written. The look is recorded before it is
	// made, so such a machine asks GitHub nothing, at this command and at every later one.
	m := newMachine(t, "3.4.0")
	m.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
	back := m.background()
	// The folder above the state folder takes no new entry, so the state reads as new and cannot be written.
	above := filepath.Dir(settings.StateDir(m.env.Settings))
	if err := os.MkdirAll(above, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(above, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(above, 0o755) })
	if os.Geteuid() == 0 {
		t.Skip("the superuser writes into a folder of any mode")
	}
	if _, err := ReadState(m.env.Settings); err != nil {
		t.Fatalf("the state does not read as new: %v", err)
	}
	for range 2 {
		if got := after(m); got != "" || len(back.started) != 0 || len(m.gh.Calls("gh")) != 0 {
			t.Errorf("lines %q, %d updates started, gh asked %d times", got, len(back.started), len(m.gh.Calls("gh")))
		}
	}
}

func TestACommandStartsTheUpdateInTheBackground(t *testing.T) {
	m := newMachine(t, "3.4.0")
	m.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
	back := m.background()
	now := m.env.Now()
	m.env.Now = func() time.Time { return now }
	// The update reads the state and writes it again, so the record is in the file before the process starts.
	onRecord := false
	back.before = func() {
		st, err := ReadState(m.env.Settings)
		onRecord = err == nil && st.Auto != nil && st.Auto.Tag == "v3.5.0"
	}
	if got := after(m); got != "orca-bots 3.5.0 is out, and this is 3.4.0; it is being installed in the background" {
		t.Errorf("the line = %q", got)
	}
	if !onRecord {
		t.Error("the update was started before the state recorded it")
	}
	// It starts the binary that runs, by its real path, with the one word, in the state folder, and with
	// its output in the log.
	target, err := filepath.EvalSymlinks(m.target)
	if err != nil {
		t.Fatal(err)
	}
	state := settings.StateDir(m.env.Settings)
	if len(back.started) != 1 || back.started[0].Name != target || strings.Join(back.started[0].Args, " ") != "update" ||
		back.started[0].Dir != state || back.started[0].Env != nil || back.logs[0] != filepath.Join(state, "update.log") {
		t.Fatalf("started %+v, with the logs %q", back.started, back.logs)
	}
	st, _ := ReadState(m.env.Settings)
	at := now.UTC().Format(time.RFC3339)
	if st.Auto == nil || *st.Auto != (Auto{StartedAt: at, From: "3.4.0", Tag: "v3.5.0"}) || st.CheckedAt != at {
		t.Errorf("state = %+v, auto %+v", st, st.Auto)
	}
	// The log's first line says when, by which version and for which release.
	if text, _ := os.ReadFile(LogPath(m.env.Settings)); string(text) != at+" orca-bots 3.4.0 starts `orca-bots update` for v3.5.0\n" {
		t.Errorf("the log = %q", text)
	}
	// Within the hours no command looks again, so none starts a second update.
	now = now.Add(23 * time.Hour)
	if got := AfterCommand(context.Background(), m.env, false); len(got) != 0 || len(back.started) != 1 || len(m.gh.Calls("gh")) != 1 {
		t.Errorf("within the hours: lines %q, %d updates, %d looks", got, len(back.started), len(m.gh.Calls("gh")))
	}

	// With nobody to read stderr, the update starts all the same, and no line is returned.
	quiet := newMachine(t, "3.4.0")
	quiet.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
	back = quiet.background()
	if got := AfterCommand(context.Background(), quiet.env, false); len(got) != 0 || len(back.started) != 1 {
		t.Errorf("with no terminal: lines %q, %d updates started", got, len(back.started))
	}

	// An update that an earlier command started may still be at work. No second one starts beside it, and
	// nothing is said, although the look is due.
	busy := newMachine(t, "3.4.0")
	busy.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
	back = busy.background()
	earlier := Auto{StartedAt: busy.env.Now().Add(-29 * time.Minute).UTC().Format(time.RFC3339), From: "3.4.0", Tag: "v3.5.0"}
	if err := WriteState(busy.env.Settings, State{Auto: &earlier}); err != nil {
		t.Fatal(err)
	}
	if got := after(busy); got != "" || len(back.started) != 0 {
		t.Errorf("beside an update at work: %q, %d updates started", got, len(back.started))
	}
	if st, _ := ReadState(busy.env.Settings); st.Auto == nil || *st.Auto != earlier {
		t.Errorf("the record of the update at work = %+v", st.Auto)
	}
}

func TestCommandsThatEndAtOneTimeStartOneUpdate(t *testing.T) {
	// Reviews that start together each run a command at the same moment. One of them makes the look, so gh
	// is asked once and one update starts.
	for round := range 10 {
		m := newMachine(t, "3.4.0")
		m.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
		back := m.background()
		// The lock of the real process: a holder that is this process counts as alive.
		m.env.Lock = lock.Options{}
		var wg sync.WaitGroup
		gate := make(chan struct{})
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-gate
				AfterCommand(context.Background(), m.env, false)
			}()
		}
		close(gate)
		wg.Wait()
		if len(back.started) != 1 || len(m.gh.Calls("gh")) != 1 {
			t.Fatalf("round %d: %d updates started and gh asked %d times, want one of each", round, len(back.started), len(m.gh.Calls("gh")))
		}
		// The lock is gone once the commands have ended.
		if _, err := os.Stat(filepath.Join(settings.StateDir(m.env.Settings), "update.lock")); err == nil {
			t.Fatalf("round %d: the lock of the look was left behind", round)
		}
	}
}

func TestALockOfTheLookThatWasLeftBehindIsTakenOver(t *testing.T) {
	// The lock is held for one read and one write. One that a command left as it died would stop every later
	// look, and no line would say so. After a minute it is cleared, whatever it holds.
	alive := `{"pid":` + strconv.Itoa(os.Getpid()) + `,"started_at":"2026-11-21T08:00:00.000Z"}` + "\n"
	scene := func(t *testing.T, lockText string, age time.Duration, takeover bool) (*machine, *recorder, string) {
		m := newMachine(t, "3.4.0")
		m.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
		back := m.background()
		// The lock of the real process, so that a holder with this process's id counts as alive.
		m.env.Lock = lock.Options{}
		state := settings.StateDir(m.env.Settings)
		if err := os.MkdirAll(state, 0o755); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(state, "update.lock")
		if err := os.WriteFile(path, []byte(lockText), 0o644); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-age)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
		if takeover {
			if err := os.Mkdir(path+".takeover", 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path+".takeover", old, old); err != nil {
				t.Fatal(err)
			}
		}
		return m, back, path
	}
	for name, c := range map[string]struct {
		text     string
		takeover bool
		age      time.Duration
	}{
		"an empty file":               {"", false, 2 * time.Minute},
		"a file that names no holder": {"not a lock\n", false, 2 * time.Minute},
		// A file from a clock that ran ahead is nobody's either.
		"an empty file from an hour ahead":            {"", false, -time.Hour},
		"a live holder from an hour ahead":            {alive, false, -time.Hour},
		"a holder whose id a live process has":        {alive, false, 2 * time.Minute},
		"a holder that is gone, and a takeover":       {`{"pid":999999,"started_at":"2026-11-21T08:00:00.000Z"}` + "\n", true, 2 * time.Minute},
		"a file that names no holder, and a takeover": {"", true, 2 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			m, back, path := scene(t, c.text, c.age, c.takeover)
			AfterCommand(context.Background(), m.env, false)
			if len(back.started) != 1 || len(m.gh.Calls("gh")) != 1 {
				t.Errorf("%d updates started and gh asked %d times, want one of each", len(back.started), len(m.gh.Calls("gh")))
			}
			for _, left := range []string{path, path + ".takeover"} {
				if _, err := os.Stat(left); err == nil {
					t.Errorf("%s is still there", left)
				}
			}
		})
	}

	// A lock that another command holds at this moment is left alone. This command makes no look and records
	// none, so the next command makes it.
	m, back, path := scene(t, alive, 0, false)
	AfterCommand(context.Background(), m.env, false)
	if st, _ := ReadState(m.env.Settings); len(back.started) != 0 || len(m.gh.Calls("gh")) != 0 || st.CheckedAt != "" {
		t.Errorf("beside a held lock: %d updates started, gh asked %d times, a look on record at %q", len(back.started), len(m.gh.Calls("gh")), st.CheckedAt)
	}
	if text, err := os.ReadFile(path); err != nil || string(text) != alive {
		t.Errorf("the held lock: %q, %v", text, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	AfterCommand(context.Background(), m.env, false)
	if len(back.started) != 1 || len(m.gh.Calls("gh")) != 1 {
		t.Errorf("once the lock is free: %d updates started and gh asked %d times, want one of each", len(back.started), len(m.gh.Calls("gh")))
	}

	// The folder of a takeover that never ended, beside a lock that a command holds at this moment. The
	// folder goes, and the lock stays its holder's: the second try distrusts only a holder that it found in
	// an old file.
	m, back, path = scene(t, alive, 0, false)
	if err := os.Mkdir(path+".takeover", 0o755); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Minute)
	if err := os.Chtimes(path+".takeover", old, old); err != nil {
		t.Fatal(err)
	}
	AfterCommand(context.Background(), m.env, false)
	if len(back.started) != 0 || len(m.gh.Calls("gh")) != 0 {
		t.Errorf("beside a held lock and an old takeover: %d updates started, gh asked %d times", len(back.started), len(m.gh.Calls("gh")))
	}
	if text, err := os.ReadFile(path); err != nil || string(text) != alive {
		t.Errorf("the held lock, beside an old takeover: %q, %v", text, err)
	}
	if _, err := os.Stat(path + ".takeover"); err == nil {
		t.Error("the old takeover's folder is still there")
	}
}

func TestCommandsThatFindOneLockLeftBehindStartOneUpdate(t *testing.T) {
	// Each of the commands that end at one time finds the same old lock. One of them ends with the lock.
	for round := range 10 {
		m := newMachine(t, "3.4.0")
		m.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
		back := m.background()
		m.env.Lock = lock.Options{}
		state := settings.StateDir(m.env.Settings)
		if err := os.MkdirAll(state, 0o755); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(state, "update.lock")
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-2 * time.Minute)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		gate := make(chan struct{})
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-gate
				AfterCommand(context.Background(), m.env, false)
			}()
		}
		close(gate)
		wg.Wait()
		if len(back.started) > 1 || len(m.gh.Calls("gh")) > 1 {
			t.Fatalf("round %d: %d updates started and gh asked %d times, want one of each at most", round, len(back.started), len(m.gh.Calls("gh")))
		}
	}
}

func TestACommandWithNothingToDoTakesNoLock(t *testing.T) {
	// An update is on record and may still be at work, and the look is not due. A command at a terminal has
	// no word to say yet. It takes no lock, which a folder that takes no new entry shows, and it changes
	// nothing.
	m := newMachine(t, "3.4.0")
	m.background()
	at := m.env.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	if err := WriteState(m.env.Settings, State{CheckedAt: at, Auto: &Auto{StartedAt: at, From: "3.4.0", Tag: "v3.5.0"}}); err != nil {
		t.Fatal(err)
	}
	state := settings.StateDir(m.env.Settings)
	before, err := os.ReadFile(filepath.Join(state, "update.json"))
	if err != nil {
		t.Fatal(err)
	}
	locks := 0
	m.env.Lock = lock.Options{Now: func() time.Time { locks++; return time.Now() }}
	if got := after(m); got != "" || locks != 0 {
		t.Errorf("lines %q, and the lock was taken %d times", got, locks)
	}
	if now, _ := os.ReadFile(filepath.Join(state, "update.json")); string(now) != string(before) {
		t.Errorf("update.json changed:\n%s", now)
	}
}

func TestTheUpdateInTheBackgroundObeysItsSettings(t *testing.T) {
	latest := standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`}
	// Turned off, a command says that a release is out, and starts nothing.
	off := newMachine(t, "3.4.0")
	off.settings(`{"update": {"auto": false}}`)
	off.gh.Add("gh", latest)
	back := off.background()
	if got := after(off); got != "orca-bots 3.5.0 is out, and this is 3.4.0; run `orca-bots update`" || len(back.started) != 0 {
		t.Errorf("turned off: %q, %d updates started", got, len(back.started))
	}
	// With the notice turned off, the update starts with no line that would follow it elsewhere.
	silent := newMachine(t, "3.4.0")
	silent.settings(`{"update": {"notice": false}}`)
	silent.gh.Add("gh", latest)
	back = silent.background()
	if got := after(silent); got != "orca-bots 3.5.0 is out, and this is 3.4.0; it is being installed in the background" || len(back.started) != 1 {
		t.Errorf("with the notice off: %q, %d updates started", got, len(back.started))
	}

	// A pin that names another release than the one that runs is installed too, an earlier one as well. gh
	// is asked for that release, and the line does not call it out.
	pinned := newMachine(t, "3.4.0")
	pinned.settings(`{"update": {"version": "3.3.0"}}`)
	pinned.gh.Add("gh", standin.Answer{When: []string{"release", "view", "v3.3.0"}, Stdout: `{"tagName":"v3.3.0"}`})
	back = pinned.background()
	if got := after(pinned); got != "the setting update.version names 3.3.0, and this is 3.4.0; it is being installed in the background" || len(back.started) != 1 {
		t.Errorf("a pin: %q, %d updates started", got, len(back.started))
	}
	if st, _ := ReadState(pinned.env.Settings); st.Latest != "" || st.Auto == nil || st.Auto.Tag != "v3.3.0" {
		t.Errorf("a pin: state = %+v, auto %+v; the pinned release is not the latest one", st, st.Auto)
	}

	// Where update would refuse the binary's place, a command starts none, and names what a person can run:
	// the command of the tool that installed the binary, which update would name too. A MISE_DATA_DIR of
	// one's own keeps mise's name for orca-bots' folder.
	for tool, run := range map[string]string{
		"mise/installs/orca-bots/3.4.0":                         "run `mise upgrade --bump github:secondshift-labs/orca-bots`, or `mise use -g github:secondshift-labs/orca-bots@latest` where no mise config names orca-bots",
		"data/installs/github-secondshift-labs-orca-bots/3.4.0": "run `mise upgrade --bump github:secondshift-labs/orca-bots`, or `mise use -g github:secondshift-labs/orca-bots@latest` where no mise config names orca-bots",
		"Cellar/orca-bots/3.4.0/bin":                            "run `brew upgrade orca-bots`",
		"tools/aliased/3.4.0":                                   "run `mise upgrade --bump orca-bots`, or `mise use -g github:secondshift-labs/orca-bots@latest` where no mise config names orca-bots",
	} {
		kept := newMachine(t, "3.4.0")
		kept.gh.Add("gh", latest)
		back = kept.background()
		dir := filepath.Join(filepath.Dir(kept.target), tool)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(tool, "tools/aliased/") {
			// mise's marker, in the tool's folder, names orca-bots by the config's alias.
			if err := os.WriteFile(filepath.Join(filepath.Dir(dir), ".mise.backend.toml"), []byte("short = \"orca-bots\"\nfull = \"github:secondshift-labs/orca-bots\"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		elsewhere := filepath.Join(dir, "orca-bots")
		if err := os.WriteFile(elsewhere, []byte(binary("3.4.0", kept.marker, 1)), 0o755); err != nil {
			t.Fatal(err)
		}
		kept.env.Executable = func() (string, error) { return elsewhere, nil }
		if got := after(kept); got != "orca-bots 3.5.0 is out, and this is 3.4.0; "+run+", then `"+finish+"`" || len(back.started) != 0 {
			t.Errorf("under %s: %q, %d updates started", tool, got, len(back.started))
		}
		if st, _ := ReadState(kept.env.Settings); st.Auto != nil {
			t.Errorf("under %s: the state records an update: %+v", tool, st.Auto)
		}
	}

	// A process that cannot be started leaves no record behind, and the line is the notice.
	broken := newMachine(t, "3.4.0")
	broken.gh.Add("gh", latest)
	back = broken.background()
	back.fail = errors.New("no more processes")
	if got := after(broken); got != "orca-bots 3.5.0 is out, and this is 3.4.0; run `orca-bots update`" {
		t.Errorf("a start that failed: %q", got)
	}
	if st, _ := ReadState(broken.env.Settings); st.Auto != nil || st.CheckedAt == "" {
		t.Errorf("a start that failed: state = %+v, auto %+v", st, st.Auto)
	}
}

// For its own install, mise answers which config asks for the running orca-bots, from the home folder for the
// global config and from the working folder for a project's, and whether it has a newer release for it. The
// notice and update's refusal say what mise answers, and the notice says nothing where mise holds the release
// back, as mise's guide for tools that update themselves says.
func TestAMiseInstallIsToldWhatMiseAnswers(t *testing.T) {
	latest := standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`}
	for name, c := range map[string]struct {
		// global, project and home are the config that mise ls names from each view, or no text: the home
		// folder with --global, the working folder, and the home folder without it, which finds its own
		// mise.toml.
		global, project, home string
		// outdated says whether mise outdated lists the tool, bump is the release that it would install, and
		// stderr is what mise says beside its answer.
		outdated     bool
		bump, stderr string
		notice, fix  string
	}{
		"the global config":  {"/home/u/.config/mise/config.toml", "", "", true, "3.5.0", "", "run `mise upgrade --global --bump orca-bots`, which installs 3.5.0", "mise upgrade --global --bump orca-bots, which installs 3.5.0"},
		"a project's config": {"", "/proj/mise.toml", "", true, "3.4.2", "", "run `mise upgrade --bump orca-bots`, which installs 3.4.2 and edits /proj/mise.toml", "mise upgrade --bump orca-bots, which installs 3.4.2 and edits /proj/mise.toml"},
		// A held release gets no notice, and update is not refused: mise has nothing newer to install, and update
		// does its last step, as for a current binary.
		"a held release": {"/home/u/.config/mise/config.toml", "", "", false, "", "", "", ""},
		"no config":      {"", "", "", false, "", "", "run `mise use -g github:secondshift-labs/orca-bots@latest`", "mise use -g github:secondshift-labs/orca-bots@latest"},
		// bump is the request at the config's precision, and latest the release, which the line names.
		"a request of a minor": {"/home/u/.config/mise/config.toml", "", "", true, "3.5", "", "run `mise upgrade --global --bump orca-bots`, which installs 3.5.2", "mise upgrade --global --bump orca-bots, which installs 3.5.2"},
		// A request of latest has no bump, and mise names the release in latest.
		"a request of latest": {"/home/u/.config/mise/config.toml", "", "", true, "", "", "run `mise upgrade --global --bump orca-bots`, which installs 3.4.7", "mise upgrade --global --bump orca-bots, which installs 3.4.7"},
		// mise prints {} and exits 0 when it could not look the tool up, and says so on stderr, in either of
		// two ways. The config that it named still stands, with no release.
		"a lookup that mise could not make": {"/home/u/.config/mise/config.toml", "", "", false, "", "mise WARN  Could not check 1 tool for updates: orca-bots\n",
			"run `mise upgrade --global --bump orca-bots`", "mise upgrade --global --bump orca-bots"},
		"a lookup that failed for the latest version": {"/home/u/.config/mise/config.toml", "", "", false, "", "mise WARN  Error getting latest version for orca-bots: offline\n",
			"run `mise upgrade --global --bump orca-bots`", "mise upgrade --global --bump orca-bots"},
		// The home folder's own mise.toml, for a working folder outside the home folder, is upgraded there.
		"a mise.toml in the home folder": {"", "", "HOME/mise.toml", true, "3.5.0", "", "run `mise -C HOME upgrade --bump orca-bots`, which installs 3.5.0 and edits HOME/mise.toml", "mise -C HOME upgrade --bump orca-bots, which installs 3.5.0 and edits HOME/mise.toml"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t, "3.4.0")
			m.gh.Add("gh", latest)
			tool, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			install := filepath.Join(tool, "installs", "orca-bots", "3.4.0")
			if err := os.MkdirAll(install, 0o755); err != nil {
				t.Fatal(err)
			}
			binaryPath := filepath.Join(install, "orca-bots")
			if err := os.WriteFile(binaryPath, []byte(binary("3.4.0", m.marker, 1)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(filepath.Dir(install), ".mise.backend.toml"), []byte("short = \"orca-bots\"\nfull = \"github:secondshift-labs/orca-bots\"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			m.env.Executable = func() (string, error) { return binaryPath, nil }
			home, err := filepath.EvalSymlinks(m.env.Settings.Home)
			if err != nil {
				t.Fatal(err)
			}
			c.home = strings.ReplaceAll(c.home, "HOME", m.env.Settings.Home)
			c.notice = strings.ReplaceAll(c.notice, "HOME", m.env.Settings.Home)
			c.fix = strings.ReplaceAll(c.fix, "HOME", m.env.Settings.Home)
			ls := func(source string) string {
				if source == "" {
					return `[{"version":"3.4.0","install_path":"` + install + `"}]`
				}
				return `[{"version":"3.4.0","install_path":"` + install + `","source":{"path":"` + source + `"}}]`
			}
			outdated := `{}`
			if c.outdated {
				bump := `"` + c.bump + `"`
				switch c.bump {
				case "":
					bump = `null,"latest":"3.4.7"`
				case "3.5":
					bump = `"3.5","latest":"3.5.2"`
				}
				outdated = `{"node":{"source":{"path":"/other/mise.toml"}},"orca-bots":{"bump":` + bump + `,"source":{"path":"` + c.global + c.project + c.home + `"}}}`
			}
			m.gh.Add("mise",
				standin.Answer{When: []string{"ls"}, Run: `case " $* " in *" --global "*) g=1;; *) g=0;; esac; ` +
					`if [ "$(pwd -P)" != "` + home + `" ]; then printf '%s' '` + ls(c.project) + `'; ` +
					`elif [ $g = 1 ]; then printf '%s' '` + ls(c.global) + `'; else printf '%s' '` + ls(c.home) + `'; fi`},
				standin.Answer{When: []string{"outdated"}, Stdout: outdated, Stderr: c.stderr},
			)
			back := m.background()
			want := ""
			if c.notice != "" {
				want = "orca-bots 3.5.0 is out, and this is 3.4.0; " + c.notice + ", then `" + finish + "`"
			}
			if got := after(m); got != want || len(back.started) != 0 {
				t.Errorf("the notice = %q, with %d updates started; want %q", got, len(back.started), want)
			}
			m.env.Run = proc.OS{}
			_, err = Install(context.Background(), m.env)
			if c.fix == "" {
				if err != nil {
					t.Errorf("update = %v, want no refusal where mise has nothing newer", err)
				}
			} else if r := refusal(t, err); r.Fix != c.fix+", then "+finish {
				t.Errorf("update's refusal: %+v, want the fix %q", r, c.fix)
			}
		})
	}
}

// mise is asked within the look's own deadline, update.noticeSeconds, so a mise that hangs holds a command no
// longer than the look does, and the notice names the command that orca-bots guesses.
func TestAMiseThatHangsHoldsTheCommandNoLongerThanTheLook(t *testing.T) {
	m := newMachine(t, "3.4.0")
	m.settings(`{"update": {"noticeSeconds": 1}}`)
	m.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
	m.gh.Add("mise", standin.Answer{Run: "/bin/sleep 30"})
	install := filepath.Join(t.TempDir(), "installs", "orca-bots", "3.4.0")
	if err := os.MkdirAll(install, 0o755); err != nil {
		t.Fatal(err)
	}
	binaryPath := filepath.Join(install, "orca-bots")
	if err := os.WriteFile(binaryPath, []byte(binary("3.4.0", m.marker, 1)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(install), ".mise.backend.toml"), []byte("short = \"orca-bots\"\nfull = \"github:secondshift-labs/orca-bots\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.env.Executable = func() (string, error) { return binaryPath, nil }
	m.background()
	start := time.Now()
	got := after(m)
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the command waited %v for mise, want about the look's second", took)
	}
	if want := "orca-bots 3.5.0 is out, and this is 3.4.0; run `mise upgrade --bump orca-bots`, or `mise use -g github:secondshift-labs/orca-bots@latest` where no mise config names orca-bots, then `orca-bots update`"; got != want {
		t.Errorf("the notice = %q, want %q", got, want)
	}
}

func TestALaterCommandSaysHowTheUpdateEnded(t *testing.T) {
	// started is how long ago the earlier command started the update.
	scene := func(running string, started time.Duration) (*machine, *recorder) {
		m := newMachine(t, running)
		m.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
		back := m.background()
		at := m.env.Now().Add(-started).UTC().Format(time.RFC3339)
		// The look is not due, so the command only reports.
		st := State{CheckedAt: at, Latest: "v3.5.0", Auto: &Auto{StartedAt: at, From: "3.4.0", Tag: "v3.5.0"}}
		if err := WriteState(m.env.Settings, st); err != nil {
			t.Fatal(err)
		}
		return m, back
	}
	pending := func(m *machine) bool {
		st, err := ReadState(m.env.Settings)
		if err != nil {
			t.Fatal(err)
		}
		return st.Auto != nil
	}

	// step records how the update's last step ended.
	step := func(m *machine, how FinishStep) *machine {
		st, err := ReadState(m.env.Settings)
		if err != nil {
			t.Fatal(err)
		}
		st.Auto.Finish = &how
		if err := WriteState(m.env.Settings, st); err != nil {
			t.Fatal(err)
		}
		return m
	}

	// The new release runs, and its last step left no bot behind: the update went through. It is said once.
	m, _ := scene("3.5.0", time.Minute)
	step(m, FinishStep{})
	if got := after(m); got != "orca-bots updated itself from 3.4.0 to 3.5.0" || pending(m) {
		t.Errorf("after the update: %q, still on record: %v", got, pending(m))
	}
	if got := after(m); got != "" {
		t.Errorf("a second time: %q", got)
	}
	// The new release runs, and its last step has not said how it ended. It can be at work still, on an Orca
	// that is slow, so nothing is said yet, and the word is not spent.
	m, _ = scene("3.5.0", time.Minute)
	if got := after(m); got != "" || !pending(m) {
		t.Errorf("while the last step may be at work: %q, still on record: %v", got, pending(m))
	}
	// A step that left a bot's automations behind is said with the update, with what mends it and where its
	// lines are.
	step(m, FinishStep{Behind: []string{"gadfly-review"}})
	want := "orca-bots updated itself from 3.4.0 to 3.5.0, but did not bring the automations of gadfly-review up to date; run `orca-bots gadfly-review update`, which says why, or read " + LogPath(m.env.Settings)
	if got := after(m); got != want || pending(m) {
		t.Errorf("after a step that left a bot behind: %q, still on record: %v", got, pending(m))
	}
	m, _ = scene("3.5.0", time.Minute)
	step(m, FinishStep{Behind: []string{"one", "two"}})
	want = "orca-bots updated itself from 3.4.0 to 3.5.0, but did not bring the automations of one, two up to date; run `orca-bots one update` and `orca-bots two update`, which says why, or read " + LogPath(m.env.Settings)
	if got := after(m); got != want {
		t.Errorf("after a step that left two behind: %q", got)
	}
	// A bot whose defaults could not be read was not looked at, and is no failure of the step. It is said all the
	// same, with the command that says why, so that a person who reads no daily report learns of it.
	m, _ = scene("3.5.0", time.Minute)
	step(m, FinishStep{Unread: []string{"gadfly-review"}})
	want = "orca-bots updated itself from 3.4.0 to 3.5.0, but did not look at the automations of gadfly-review, whose defaults cannot be read; run `orca-bots gadfly-review status`, which says why, or read " + LogPath(m.env.Settings)
	if got := after(m); got != want {
		t.Errorf("after a step that could not read a bot's defaults: %q", got)
	}
	// A harness that the plugin was not installed in is said the same way, before a bot that was left behind.
	m, _ = scene("3.5.0", time.Minute)
	step(m, FinishStep{Harnesses: []string{"codex"}})
	want = "orca-bots updated itself from 3.4.0 to 3.5.0, but did not install the plugin in codex; run `orca-bots update --plugins`, which says why, or read " + LogPath(m.env.Settings)
	if got := after(m); got != want {
		t.Errorf("after a step that left a harness behind: %q", got)
	}
	m, _ = scene("3.5.0", time.Minute)
	step(m, FinishStep{Harnesses: []string{"claude", "pi"}, Behind: []string{"gadfly-review"}})
	want = "orca-bots updated itself from 3.4.0 to 3.5.0, but did not install the plugin in claude, pi, and did not bring the automations of gadfly-review up to date; run `orca-bots update --plugins` and `orca-bots gadfly-review update`, which says why, or read " + LogPath(m.env.Settings)
	if got := after(m); got != want {
		t.Errorf("after a step that left a harness and a bot behind: %q", got)
	}
	// A step that never says how it ended is waited for as long as an update is, and no longer. The binary
	// is in its place, so the update is said, and so is that an automation may be behind.
	m, _ = scene("3.5.0", 31*time.Minute)
	want = "orca-bots updated itself from 3.4.0 to 3.5.0, but its last step did not say how it ended; run `orca-bots update`, which does that step again, or read " + LogPath(m.env.Settings)
	if got := after(m); got != want || pending(m) {
		t.Errorf("after a step that never said how it ended: %q, still on record: %v", got, pending(m))
	}
	// With nobody to read it, the word waits for a command that can say it.
	m, _ = scene("3.5.0", time.Minute)
	step(m, FinishStep{})
	if got := AfterCommand(context.Background(), m.env, false); len(got) != 0 || !pending(m) {
		t.Errorf("with no terminal: %q, still on record: %v", got, pending(m))
	}
	if got := after(m); got != "orca-bots updated itself from 3.4.0 to 3.5.0" {
		t.Errorf("at the next terminal: %q", got)
	}

	// The old release still runs. While the update may be at work, nothing is said.
	m, _ = scene("3.4.0", 29*time.Minute)
	if got := after(m); got != "" || !pending(m) {
		t.Errorf("while the update may be at work: %q, still on record: %v", got, pending(m))
	}
	// After that, it did not go through. The line names the command that says why, and the log.
	m, back := scene("3.4.0", 31*time.Minute)
	want = "orca-bots could not update itself to 3.5.0; run `orca-bots update`, which says why, or read " + LogPath(m.env.Settings)
	if got := after(m); got != want || pending(m) {
		t.Errorf("after an update that did not finish: %q, still on record: %v", got, pending(m))
	}
	if len(back.started) != 0 || len(m.gh.Calls("gh")) != 0 {
		t.Errorf("the report started %d updates and asked gh %d times; the next look does that", len(back.started), len(m.gh.Calls("gh")))
	}
	// The next look, a day later, starts the update again.
	day := m.env.Now().Add(24 * time.Hour)
	m.env.Now = func() time.Time { return day }
	if got := after(m); got != "orca-bots 3.5.0 is out, and this is 3.4.0; it is being installed in the background" || len(back.started) != 1 {
		t.Errorf("a day later: %q, %d updates started", got, len(back.started))
	}

	// The update put the release in place and took it out again, and recorded it as one to skip. `orca-bots
	// update` now finds nothing to install, so the line names the log alone, and it does not wait for the
	// 30 minutes: the record of the release says that the update is over.
	m, _ = scene("3.4.0", time.Minute)
	st, _ := ReadState(m.env.Settings)
	st.BadTags = []string{"v3.5.0"}
	if err := WriteState(m.env.Settings, st); err != nil {
		t.Fatal(err)
	}
	want = "orca-bots could not update itself to 3.5.0: that release failed where it was installed, and is skipped from now on; read " + LogPath(m.env.Settings)
	if got := after(m); got != want || pending(m) {
		t.Errorf("after a release that failed in its place: %q, still on record: %v", got, pending(m))
	}

	// Another release runs than the two that the record names: a person or the daily automation installed
	// it. Nothing is left to say, and the record goes.
	m, _ = scene("3.6.0", time.Minute)
	if got := after(m); got != "" || pending(m) {
		t.Errorf("after another release was installed: %q, still on record: %v", got, pending(m))
	}
}

func TestTheState(t *testing.T) {
	env := settings.Env{Home: t.TempDir()}
	if st, err := ReadState(env); err != nil || st.Version != 1 || st.AttestedFrom != "" || len(st.BadTags) != 0 {
		t.Errorf("a new state = %+v, %v", st, err)
	}
	if err := WriteState(env, State{AttestedFrom: "3.5.0", BadTags: []string{"v3.5.0"}, Latest: "v3.6.0"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(statePath(env))
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"version\": 1,\n  \"attestedFrom\": \"3.5.0\",\n  \"badTags\": [\n    \"v3.5.0\"\n  ],\n  \"latest\": \"v3.6.0\"\n}\n"
	if string(b) != want {
		t.Errorf("update.json:\n%s\nwant:\n%s", b, want)
	}
	if st, err := ReadState(env); err != nil || st.AttestedFrom != "3.5.0" || !st.bad("v3.5.0") || st.bad("v3.6.0") || st.Auto != nil {
		t.Errorf("state = %+v, %v", st, err)
	}
	// An update that a command started is kept, and read back.
	started := Auto{StartedAt: "2026-11-21T09:00:00Z", From: "3.5.0", Tag: "v3.6.0"}
	if err := WriteState(env, State{Auto: &started}); err != nil {
		t.Fatal(err)
	}
	if st, err := ReadState(env); err != nil || st.Auto == nil || *st.Auto != started {
		t.Errorf("state = %+v, %v", st, err)
	}
	// A file that a newer orca-bots wrote, with a key that this one does not know, is read.
	if err := os.WriteFile(statePath(env), []byte(`{"version": 2, "attestedFrom": "3.5.0", "later": 1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if st, err := ReadState(env); err != nil || st.AttestedFrom != "3.5.0" {
		t.Errorf("state = %+v, %v", st, err)
	}
	if err := os.WriteFile(statePath(env), []byte(`not json`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadState(env); err == nil {
		t.Error("a file that is not JSON gave no error")
	}
}

func TestNewerAndTheNames(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"3.5.0", "3.4.0", true}, {"3.4.1", "3.4.0", true}, {"4.0.0", "3.9.9", true}, {"3.10.0", "3.9.0", true},
		{"3.4.0", "3.4.0", false}, {"3.3.9", "3.4.0", false}, {"dev", "3.4.0", false}, {"3.5.0", "v3.4.0-1-gabc", false},
	} {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%s, %s) = %v", c.a, c.b, got)
		}
	}
	if got := archiveName("3.5.0", "darwin", "arm64"); got != "orca-bots_3.5.0_darwin_arm64.tar.gz" {
		t.Errorf("archiveName = %q", got)
	}
	if versionOf("v3.5.0") != "3.5.0" || versionOf("3.5.0") != "3.5.0" || !isRelease("3.5.0") || isRelease("v3.5.0") {
		t.Error("the version helpers are wrong")
	}
}

func TestExtractTakesOnlyTheBinary(t *testing.T) {
	dir := t.TempDir()
	if _, err := extract(filepath.Join(dir, "absent.tar.gz"), dir); err == nil {
		t.Error("an archive that is not there gave no error")
	}
	bad := filepath.Join(dir, "bad.tar.gz")
	if err := os.WriteFile(bad, []byte("not gzip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := extract(bad, dir); err == nil || !strings.Contains(err.Error(), "is not a gzip archive") {
		t.Errorf("err = %v", err)
	}
	// An archive whose only entries name other paths holds no binary, and nothing is written.
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	for _, name := range []string{"../orca-bots", "bin/orca-bots", "orca-bots.txt"} {
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: 1, Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte("x"))
	}
	_ = tw.Close()
	_ = gz.Close()
	other := filepath.Join(dir, "other.tar.gz")
	if err := os.WriteFile(other, archive.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if _, err := extract(other, out); err == nil || !strings.Contains(err.Error(), "holds no file named orca-bots") {
		t.Errorf("err = %v", err)
	}
	if entries, _ := os.ReadDir(out); len(entries) != 0 {
		t.Errorf("extract wrote %d files", len(entries))
	}
}

// The lines of an update in the background go to update.log, where nobody looks. So the last step records how
// it ended, and a later command says it.
func TestTheLastStepRecordsHowItEndedForAnUpdateInTheBackground(t *testing.T) {
	// The new release runs its last step. recorded says that a command started an update to it.
	scene := func(recorded *Auto) *machine {
		m := newMachine(t, "3.5.0")
		if recorded != nil {
			at := m.env.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
			recorded.StartedAt = at
			if err := WriteState(m.env.Settings, State{CheckedAt: at, Latest: "v3.5.0", Auto: recorded}); err != nil {
				t.Fatal(err)
			}
		}
		return m
	}
	state := func(m *machine) State {
		st, err := ReadState(m.env.Settings)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}

	// One bot's automations were left behind. The record names it, and the later command says it.
	m := scene(&Auto{From: "3.4.0", Tag: "v3.5.0"})
	FinishEnded(context.Background(), m.env, FinishStep{Behind: []string{"gadfly-review"}})
	if got := state(m).Auto.Finish; got == nil || len(got.Behind) != 1 || got.Behind[0] != "gadfly-review" {
		t.Fatalf("the record of the step = %+v, want gadfly-review behind", got)
	}
	want := "orca-bots updated itself from 3.4.0 to 3.5.0, but did not bring the automations of gadfly-review up to date; run `orca-bots gadfly-review update`, which says why, or read " + LogPath(m.env.Settings)
	if got := after(m); got != want {
		t.Errorf("the later command: %q, want %q", got, want)
	}

	// No bot was left behind. The record says that the step ended, so the later command need not wait.
	m = scene(&Auto{From: "3.4.0", Tag: "v3.5.0"})
	FinishEnded(context.Background(), m.env, FinishStep{})
	if got := state(m).Auto.Finish; got == nil || len(got.Behind) != 0 {
		t.Fatalf("the record of the step = %+v, want none behind", got)
	}
	if got := after(m); got != "orca-bots updated itself from 3.4.0 to 3.5.0" {
		t.Errorf("the later command: %q", got)
	}

	// A person runs the step, with no update on record. They read its lines, and nothing is recorded: not
	// even the file of the state is made.
	m = scene(nil)
	FinishEnded(context.Background(), m.env, FinishStep{Behind: []string{"gadfly-review"}})
	if _, err := os.Stat(statePath(m.env.Settings)); !os.IsNotExist(err) {
		t.Errorf("the step of a person wrote the state: %v", err)
	}

	// An update to another release is on record. This step is not that update's, and leaves it alone.
	m = scene(&Auto{From: "3.5.0", Tag: "v3.6.0"})
	FinishEnded(context.Background(), m.env, FinishStep{Behind: []string{"gadfly-review"}})
	if got := state(m).Auto; got == nil || got.Finish != nil || got.Tag != "v3.6.0" {
		t.Errorf("the record of another update = %+v, want it as it was", got)
	}

	// Another command holds the look's lock, which guards the state. The step tries again, and records once
	// that command has let go: here its process ends after the second question about it.
	holder := func(m *machine, alive func() bool) {
		path := filepath.Join(settings.StateDir(m.env.Settings), lookLock)
		if _, err := lock.Take(path, lock.Options{Pid: 4242}); err != nil {
			t.Fatal(err)
		}
		m.env.Lock.Alive = func(pid int) bool { return pid == 4242 && alive() }
	}
	m = scene(&Auto{From: "3.4.0", Tag: "v3.5.0"})
	asked := 0
	holder(m, func() bool { asked++; return asked <= 2 })
	FinishEnded(context.Background(), m.env, FinishStep{})
	if got := state(m).Auto.Finish; got == nil || asked <= 2 {
		t.Errorf("the record of the step = %+v after %d questions, want it written once the lock was free", got, asked)
	}
	// A command that holds the lock for all of the step's tries keeps the state to itself: the step writes
	// nothing, and the update is waited for as one whose step never ended.
	m = scene(&Auto{From: "3.4.0", Tag: "v3.5.0"})
	holder(m, func() bool { return true })
	FinishEnded(context.Background(), m.env, FinishStep{})
	if got := state(m).Auto; got == nil || got.Finish != nil {
		t.Errorf("the record = %+v, want no word of the step under another command's lock", got)
	}
	if got := after(m); got != "" {
		t.Errorf("the later command: %q, want nothing while the update may be at work", got)
	}
}

// miseAt is a Runner whose one program is a mise that answers from what it is asked and the folder that it runs
// in.
type miseAt func(dir string, args []string) string

func (miseAt) LookPath(name string) (string, error) {
	if name != "mise" {
		return "", proc.ErrNotFound
	}
	// A program that root owns, which trustedProgram lets run.
	return "/bin/sh", nil
}

func (f miseAt) Capture(_ context.Context, c proc.Cmd) (proc.Result, error) {
	return proc.Result{Stdout: []byte(f(c.Dir, c.Args))}, nil
}

func (miseAt) Pass(context.Context, proc.Cmd) (int, error) {
	return 0, errors.New("mise is only asked")
}

func (miseAt) Detach(proc.Cmd, string) error { return errors.New("mise is only asked") }

// The home folder's own mise.toml, for a working folder outside the home folder, is upgraded with mise -C and the
// home folder as one word that a shell reads whole. Where no word carries it, mise is still asked there, and a
// config that it names there is advice that askMise cannot give, so orca-bots guesses.
func TestTheHomeFolderGoesIntoMisesCommandAsOneWord(t *testing.T) {
	for name, c := range map[string]struct {
		home, command string
		ok            bool
	}{
		"a plain home folder":    {"/home/u", "mise -C /home/u upgrade --bump orca-bots", true},
		"a space":                {"/home/A B", "mise -C '/home/A B' upgrade --bump orca-bots", true},
		"a letter outside ASCII": {"/home/Zo\u00eb", "mise -C '/home/Zo\u00eb' upgrade --bump orca-bots", true},
		"a quote":                {"/home/it's", "", false},
		"a backslash":            {`/home/a\b`, "", false},
		"a format character":     {"/home/a\u202eb", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			const install = "/data/mise/installs/orca-bots/3.4.0"
			config := strconv.Quote(c.home + "/mise.toml")
			e := Env{Settings: settings.Env{Home: c.home}, Run: miseAt(func(dir string, args []string) string {
				own := dir == c.home && !slices.Contains(args, "--global")
				switch {
				case own && args[0] == "ls":
					return `[{"version":"3.4.0","install_path":"` + install + `","source":{"path":` + config + `}}]`
				case args[0] == "ls":
					return `[]`
				case own && args[0] == "outdated":
					return `{"orca-bots":{"latest":"3.5.0","source":{"path":` + config + `}}}`
				}
				return ""
			})}

			a, ok := e.askMise(context.Background(), miseCopy{name: "orca-bots", backend: miseName}, install+"/orca-bots")
			if ok != c.ok || a.command != c.command {
				t.Errorf("askMise = %+v, %v; want the command %q, %v", a, ok, c.command, c.ok)
			}
		})
	}
}

// mise lists orca-bots from another config than the one that ls named, as where the config changed between the two
// calls. That is no answer: the command for the config that ls named stands, with no release, and the release is
// not taken for held.
func TestAnotherConfigInMiseOutdatedIsNoAnswer(t *testing.T) {
	const install = "/data/mise/installs/orca-bots/3.4.0"
	e := Env{Settings: settings.Env{Home: "/home/u"}, Run: miseAt(func(dir string, args []string) string {
		switch {
		case args[0] == "ls" && slices.Contains(args, "--global"):
			return `[{"version":"3.4.0","install_path":"` + install + `","source":{"path":"/home/u/.config/mise/config.toml"}}]`
		case args[0] == "outdated":
			return `{"orca-bots":{"latest":"3.5.0","source":{"path":"/proj/mise.toml"}}}`
		}
		return `[]`
	})}

	a, ok := e.askMise(context.Background(), miseCopy{name: "orca-bots", backend: miseName}, install+"/orca-bots")
	if want := (miseAdvice{command: "mise upgrade --global --bump orca-bots"}); !ok || a != want {
		t.Errorf("askMise = %+v, %v; want %+v, true", a, ok, want)
	}
}

// A session's MISE_<NAME>_VERSION takes the place of every config in mise's answers, so mise cannot name the
// config that asks for orca-bots, and orca-bots guesses. So it does where a config asks for orca-bots, and for another copy
// than the one that runs: that no config asks for orca-bots would not be so.
func TestAMiseAnswerThatCannotNameTheConfigLeavesTheGuess(t *testing.T) {
	const install = "/data/mise/installs/orca-bots/3.4.0"
	for name, c := range map[string]struct {
		variable, installed string
		ok                  bool
	}{
		"mise's answer":                  {"", install, true},
		"the session's version":          {"MISE_ORCA_BOTS_VERSION", install, false},
		"the session's version, dashed":  {"MISE_ORCA-BOTS_VERSION", install, false},
		"a config that asks for another": {"", "/data/mise/installs/orca-bots/3.5.0", false},
		// The copy that runs, which no config asks for, listed before one that a config asks for.
		"a config that asks for another, listed second": {"", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			lookup := func(v string) (string, bool) {
				if v != c.variable {
					return "", false
				}
				return "3.4.0", true
			}
			e := Env{Settings: settings.Env{Home: "/home/u", Lookup: lookup}, Run: miseAt(func(dir string, args []string) string {
				switch {
				case args[0] == "ls" && slices.Contains(args, "--global") && c.installed == "":
					return `[{"version":"3.4.0","install_path":"` + install + `"},` +
						`{"version":"3.5.0","install_path":"/data/mise/installs/orca-bots/3.5.0","source":{"path":"/home/u/.config/mise/config.toml"}}]`
				case args[0] == "ls" && slices.Contains(args, "--global"):
					return `[{"version":"3.4.0","install_path":"` + c.installed + `","source":{"path":"/home/u/.config/mise/config.toml"}}]`
				case args[0] == "outdated":
					return `{"orca-bots":{"latest":"3.5.0","source":{"path":"/home/u/.config/mise/config.toml"}}}`
				}
				return `[]`
			})}

			_, ok := e.askMise(context.Background(), miseCopy{name: "orca-bots", backend: miseName}, install+"/orca-bots")
			if ok != c.ok {
				t.Errorf("askMise answered %v, want %v", ok, c.ok)
			}
		})
	}
}

// A marker counts only where the binary's owner, or root, owns it: another user who can write a shared folder
// above the binary cannot stop orca-bots from updating it.
func TestReadMarkerReadsOnlyTheOwnersMarker(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root owns every marker that it writes, and root's markers count")
	}
	path := filepath.Join(t.TempDir(), ".mise.backend.toml")
	if err := os.WriteFile(path, []byte("full = \"github:secondshift-labs/orca-bots\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	me := uint32(os.Getuid()) //nolint:gosec // G115: a user id fits.
	if _, ok := readMarker(path, me); !ok {
		t.Error("readMarker skipped a marker that the binary's owner owns")
	}
	if _, ok := readMarker(path, me+1); ok {
		t.Error("readMarker read a marker that another user owns")
	}
	// A link to the owner's own marker, which anybody who can write a shared folder above the binary can put
	// there, is not read.
	link := filepath.Join(t.TempDir(), ".mise.backend.toml")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, ok := readMarker(link, me); ok {
		t.Error("readMarker read a marker through a link")
	}
	// Nor is one that a group can write, whose owner says nothing of who changed it.
	if err := os.Chmod(path, 0o664); err != nil {
		t.Fatal(err)
	}
	if _, ok := readMarker(path, me); ok {
		t.Error("readMarker read a marker that a group can write")
	}
}

// orca-bots runs only a mise that this user or root owns, and that no group and nobody else can write, nor its folder.
func TestOnlyATrustedMiseIsRun(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	mise := filepath.Join(dir, "mise")
	if err := os.WriteFile(mise, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "mise")
	if err := os.Symlink(mise, link); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(mise)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := trustedProgram(link); !ok || got != resolved {
		t.Errorf("trustedProgram(a link to the user's mise) = %q, %v; want the resolved %q, which the caller runs", got, ok, resolved)
	}
	if _, ok := trustedProgram("/bin/sh"); !ok {
		t.Error("trustedProgram refused root's /bin/sh")
	}
	if err := os.Chmod(mise, 0o775); err != nil {
		t.Fatal(err)
	}
	if _, ok := trustedProgram(mise); ok {
		t.Error("trustedProgram took a mise that a group can write")
	}
	if err := os.Chmod(mise, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, ok := trustedProgram(mise); ok {
		t.Error("trustedProgram took a mise in a folder that anybody can write")
	}
	// Nor one below a folder that anybody can write, higher up, which could rename the one that holds mise. A sticky
	// one lets nobody rename what another user owns.
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	above := t.TempDir()
	inner := filepath.Join(above, "bin")
	if err := os.Mkdir(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	high := filepath.Join(inner, "mise")
	if err := os.WriteFile(high, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(above, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, ok := trustedProgram(high); ok {
		t.Error("trustedProgram took a mise below a folder that anybody can write")
	}
	if err := os.Chmod(above, 0o777|os.ModeSticky); err != nil {
		t.Fatal(err)
	}
	if _, ok := trustedProgram(high); !ok {
		t.Error("trustedProgram refused a mise below a sticky folder")
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, ok := trustedProgram(filepath.Join(dir, "missing")); ok {
		t.Error("trustedProgram took a mise that is not there")
	}
	// askMise runs the mise that it checked by its resolved path, so that a link changed after the check runs
	// nothing else.
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(mise, 0o755); err != nil {
		t.Fatal(err)
	}
	ran := &linkedMise{path: link}
	e := Env{Settings: settings.Env{Home: "/home/u"}, Run: ran}
	e.askMise(context.Background(), miseCopy{name: "orca-bots", backend: miseName}, "/data/mise/installs/orca-bots/3.4.0/orca-bots")
	if len(ran.names) == 0 || slices.IndexFunc(ran.names, func(n string) bool { return n != resolved }) >= 0 {
		t.Errorf("askMise ran %q, want only the resolved %q", ran.names, resolved)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	// askMise asks no mise that it does not trust, and the caller guesses.
	e = Env{Settings: settings.Env{Home: "/home/u"}, Run: untrustedMise{path: mise}}
	if a, ok := e.askMise(context.Background(), miseCopy{name: "orca-bots", backend: miseName}, "/data/mise/installs/orca-bots/3.4.0/orca-bots"); ok {
		t.Errorf("askMise = %+v, true; want no answer from a mise that it does not trust", a)
	}
}

// untrustedMise is a Runner whose mise is at path, and which answers every call with a config that asks for orca-bots.
type untrustedMise struct {
	miseAt
	path string
}

func (u untrustedMise) LookPath(string) (string, error) { return u.path, nil }

func (untrustedMise) Capture(context.Context, proc.Cmd) (proc.Result, error) {
	return proc.Result{Stdout: []byte(`[{"version":"3.4.0","install_path":"/data/mise/installs/orca-bots/3.4.0","source":{"path":"/home/u/.config/mise/config.toml"}}]`)}, nil
}

// A marker of a kind that is none of mise's backends identifies no tool, and the look goes on above it to orca-bots'
// own marker.
func TestAMarkerOfNoBackendsKindSaysNothing(t *testing.T) {
	top := t.TempDir()
	binary := filepath.Join(top, "sub", "4.1.0", "orca-bots")
	if err := os.MkdirAll(filepath.Dir(binary), 0o755); err != nil {
		t.Fatal(err)
	}
	for path, marker := range map[string]string{
		filepath.Join(top, ".mise.backend.toml"):        "short = \"orca-bots\"\nfull = \"github:secondshift-labs/orca-bots\"\n",
		filepath.Join(top, "sub", ".mise.backend.toml"): "full = \"nonsense:node\"\n",
		binary: "#!/bin/sh\n",
	} {
		if err := os.WriteFile(path, []byte(marker), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if mc, found := miseInstall(binary); found != ownMarker || mc.name != "orca-bots" {
		t.Errorf("miseInstall = %+v, %d; want orca-bots's own marker above the other kind's", mc, found)
	}
}

// Where mise outdated lists orca-bots from another config than the one that mise ls named for a project, the advice
// names neither a release nor the config that ls named, which the command may not edit.
func TestAnotherConfigInMiseOutdatedNamesNoConfig(t *testing.T) {
	const install = "/data/mise/installs/orca-bots/3.4.0"
	e := Env{Settings: settings.Env{Home: "/home/u"}, Run: miseAt(func(dir string, args []string) string {
		switch {
		case args[0] == "ls" && dir == "":
			return `[{"version":"3.4.0","install_path":"` + install + `","source":{"path":"/proj/mise.toml"}}]`
		case args[0] == "outdated" && dir == "":
			return `{"orca-bots":{"latest":"3.5.0","source":{"path":"/other/mise.toml"}}}`
		}
		return `[]`
	})}

	a, ok := e.askMise(context.Background(), miseCopy{name: "orca-bots", backend: miseName}, install+"/orca-bots")
	if want := (miseAdvice{command: "mise upgrade --bump orca-bots"}); !ok || a != want {
		t.Errorf("askMise = %+v, %v; want %+v, true", a, ok, want)
	}
}

// Where the global config and a project's config both ask for the copy that runs, orca-bots does not say which config
// the command should edit, and guesses. Where the working folder sees the global config itself, the global command
// stands.
func TestTheSameCopyInTwoConfigsLeavesTheGuess(t *testing.T) {
	const install = "/data/mise/installs/orca-bots/3.4.0"
	const global = "/home/u/.config/mise/config.toml"
	for name, c := range map[string]struct {
		here string
		ok   bool
	}{
		"the global config, seen from the working folder": {global, true},
		"no config, seen from the working folder":         {"", true},
		"a project's config for the same copy":            {"/proj/mise.toml", false},
	} {
		t.Run(name, func(t *testing.T) {
			e := Env{Settings: settings.Env{Home: "/home/u"}, Run: miseAt(func(dir string, args []string) string {
				switch {
				case args[0] == "ls" && slices.Contains(args, "--global"):
					return `[{"version":"3.4.0","install_path":"` + install + `","source":{"path":"` + global + `"}}]`
				case args[0] == "ls" && dir == "" && c.here != "":
					return `[{"version":"3.4.0","install_path":"` + install + `","source":{"path":"` + c.here + `"}}]`
				case args[0] == "outdated":
					return `{"orca-bots":{"latest":"3.5.0","source":{"path":"` + global + `"}}}`
				}
				return `[]`
			})}

			a, ok := e.askMise(context.Background(), miseCopy{name: "orca-bots", backend: miseName}, install+"/orca-bots")
			if ok != c.ok || (ok && a.command != "mise upgrade --global --bump orca-bots") {
				t.Errorf("askMise = %+v, %v; want %v", a, ok, c.ok)
			}
		})
	}
}

// A binary that mise or Homebrew installed, with nothing newer than it, as after that tool installed the release, is
// not refused: update does its last step, which brings the plugin and the bots to this release. With a newer release,
// update refuses and names the tool's command, then update.
func TestAManagedCopyWithNothingNewerIsNotRefused(t *testing.T) {
	for latest, refused := range map[string]bool{"v3.5.0": false, "v3.6.0": true} {
		m := newMachine(t, "3.5.0")
		m.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"` + latest + `"}`})
		cellar := filepath.Join(t.TempDir(), "opt/homebrew/Cellar/orca-bots/3.5.0/bin/orca-bots")
		if err := os.MkdirAll(filepath.Dir(cellar), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cellar, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		m.env.Executable = func() (string, error) { return cellar, nil }
		got, err := Install(context.Background(), m.env)
		if refused {
			if r := refusal(t, err); r.Fix != "brew upgrade orca-bots, then orca-bots update" || !r.Managed {
				t.Errorf("with %s out: %+v, want Homebrew's command, then update", latest, r)
			}
			continue
		}
		if err != nil || got.Installed || got.From != "3.5.0" || got.To != "3.5.0" {
			t.Errorf("with %s out: %+v, %v; want nothing installed and no refusal", latest, got, err)
		}
	}
}

// linkedMise is a Runner whose mise is a link at path, and which records the program that each call runs.
type linkedMise struct {
	miseAt
	path  string
	names []string
}

func (l *linkedMise) LookPath(string) (string, error) { return l.path, nil }

func (l *linkedMise) Capture(_ context.Context, c proc.Cmd) (proc.Result, error) {
	l.names = append(l.names, c.Name)
	return proc.Result{Stdout: []byte(`[]`)}, nil
}
