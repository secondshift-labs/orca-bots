package proc

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestCaptureReturnsOutputAndStatus(t *testing.T) {
	res, err := OS{}.Capture(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "echo out; echo err >&2; exit 7"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(res.Stdout); got != "out\n" {
		t.Errorf("stdout = %q", got)
	}
	if got := string(res.Stderr); got != "err\n" {
		t.Errorf("stderr = %q", got)
	}
	if res.Status != 7 {
		t.Errorf("status = %d, want 7", res.Status)
	}
}

func TestCaptureReportsAMissingProgram(t *testing.T) {
	_, err := OS{}.Capture(context.Background(), Cmd{Name: "orca-bots-no-such-program"})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

// A caller's own deadline can end a child before the command's limit does, as a precheck's does. The error then
// says the time that the child had, and not the limit that it never reached.
func TestATimeoutSaysTheTimeThatPassed(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err := OS{}.Capture(ctx, Cmd{Name: "sh", Args: []string{"-c", "sleep 30"}, Limit: 20 * time.Second})
	// The time is said to a tenth of a second, and the call itself spends a little of it.
	if !errors.Is(err, ErrTimeout) || strings.Contains(err.Error(), "20s") || !regexp.MustCompile(`after [23]00ms$`).MatchString(err.Error()) {
		t.Errorf("err = %v, want a timeout after 300ms", err)
	}
	// The command's own limit is still said as it is.
	_, err = OS{}.Capture(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "sleep 30"}, Limit: 200 * time.Millisecond})
	if !errors.Is(err, ErrTimeout) || !strings.HasSuffix(err.Error(), "after 200ms") {
		t.Errorf("err = %v, want a timeout after 200ms", err)
	}
}

func TestCaptureStopsAChildPastItsLimit(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "survived")
	start := time.Now()
	// The grandchild would write the marker if the stop reached only the child.
	script := "(sleep 2; echo late > '" + marker + "') & sleep 30"
	_, err := OS{}.Capture(context.Background(), Cmd{Name: "sh", Args: []string{"-c", script}, Limit: 200 * time.Millisecond})
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v, want ErrTimeout", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the call took %s, so the child was not stopped", took)
	}
	time.Sleep(2500 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Error("a process that the child started outlived the stop")
	}
}

func TestCaptureStopsAChildThatPrintsMoreThanItMay(t *testing.T) {
	// A child that never stops printing would fill this process's memory long before its time limit.
	for name, script := range map[string]string{
		"on stdout": "while :; do echo aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa; done",
		"on stderr": "while :; do echo aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa >&2; done",
	} {
		start := time.Now()
		res, err := OS{}.Capture(context.Background(), Cmd{Name: "sh", Args: []string{"-c", script}, Limit: 20 * time.Second, MaxOutput: 4096})
		if !errors.Is(err, ErrOutput) || errors.Is(err, ErrTimeout) {
			t.Errorf("%s: err = %v, want ErrOutput", name, err)
		}
		if took := time.Since(start); took > 10*time.Second {
			t.Errorf("%s: the call took %s, so the child was not stopped when it printed too much", name, took)
		}
		if len(res.Stdout) > 4096 || len(res.Stderr) > 4096 {
			t.Errorf("%s: kept %d and %d bytes, want 4096 at most", name, len(res.Stdout), len(res.Stderr))
		}
	}
	// A child that prints as much as it may, and no more, is an answer.
	res, err := OS{}.Capture(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "printf abcdefgh; printf 12345678 >&2"}, MaxOutput: 8})
	if err != nil || string(res.Stdout) != "abcdefgh" || string(res.Stderr) != "12345678" {
		t.Errorf("at the limit: %q, %q, %v", res.Stdout, res.Stderr, err)
	}
	// With no limit, nothing is cut.
	res, err = OS{}.Capture(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "head -c 100000 /dev/zero"}})
	if err != nil || len(res.Stdout) != 100000 {
		t.Errorf("with no limit: %d bytes, %v", len(res.Stdout), err)
	}
}

// A program of Node that dies writes its last words without waiting for a pipe that is full, and the error
// itself comes last, after a line of its code that can be longer than the pipe takes. A file takes all of it.
func TestCaptureGivesTheChildAFileForItsStderrWhereTheCommandAsks(t *testing.T) {
	// The child says what its stderr is, prints more than a pipe holds, and then its last line.
	const script = `if [ -f /dev/stderr ]; then echo "a file" >&2; elif [ -p /dev/stderr ]; then echo "a pipe" >&2; else echo "neither" >&2; fi
head -c 200000 /dev/zero | tr '\0' x >&2
echo >&2
echo "the last line" >&2
exit 3`
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	left := func() []string {
		t.Helper()
		entries, err := os.ReadDir(tmp)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return names
	}
	sh := func(c Cmd) (string, int) {
		t.Helper()
		c.Name, c.Args = "sh", []string{"-c", script}
		res, err := OS{}.Capture(context.Background(), c)
		if err != nil {
			t.Fatal(err)
		}
		return string(res.Stderr), res.Status
	}

	got, status := sh(Cmd{ErrFile: true})
	if want := "a file\n" + strings.Repeat("x", 200000) + "\nthe last line\n"; got != want || status != 3 {
		t.Errorf("to a file: %d bytes that start %q and end %q, status %d", len(got), got[:min(len(got), 10)], got[max(len(got)-20, 0):], status)
	}
	if names := left(); len(names) != 0 {
		t.Errorf("the file of the stderr was left behind: %q", names)
	}
	// The file has no name while the child runs, so an orca-bots that is stopped then leaves nothing.
	c := Cmd{Name: "sh", Args: []string{"-c", `ls "$TMPDIR" >&2`}, ErrFile: true}
	if res, err := (OS{}).Capture(context.Background(), c); err != nil || string(res.Stderr) != "" {
		t.Errorf("while the child runs, the folder for temporary files holds %q (%v)", res.Stderr, err)
	}
	// With no word of it, the child has a pipe, as before.
	if got, _ := sh(Cmd{}); !strings.HasPrefix(got, "a pipe\n") {
		t.Errorf("with no ErrFile, the stderr starts %q", got[:min(len(got), 10)])
	}
	// A command with a limit on its output keeps the pipe: a child that prints without end is stopped
	// there, and a file would take all that it prints.
	if got, status := sh(Cmd{ErrFile: true, MaxOutput: 300000}); !strings.HasPrefix(got, "a pipe\n") || status != 3 {
		t.Errorf("with a limit on the output, the stderr starts %q, status %d", got[:min(len(got), 10)], status)
	}
	// Where no file can be made, the child gets a pipe, and the call goes on.
	t.Setenv("TMPDIR", filepath.Join(tmp, "no-such-folder"))
	if got, status := sh(Cmd{ErrFile: true}); !strings.HasPrefix(got, "a pipe\n") || !strings.HasSuffix(got, "the last line\n") || status != 3 {
		t.Errorf("with no folder for the file: starts %q, status %d", got[:min(len(got), 10)], status)
	}
}

func TestPassWaitsForAChildThatAnInterruptDidNotEnd(t *testing.T) {
	// The terminal sends an interrupt to this process and to the child. The child here catches it and goes
	// on, as a program that cleans up would. The interrupt of this process is sent by the child itself.
	status, err := OS{}.Pass(context.Background(), Cmd{Name: "sh", Args: []string{"-c", `trap : INT; kill -INT "$PPID"; sleep 1; exit 7`}})
	if err != nil || status != 7 {
		t.Errorf("status = %d, %v, want the child's own 7", status, err)
	}
}

func TestPassGivesAChildThatASignalEndedAStatus(t *testing.T) {
	// The person pressed Ctrl-C, and the command ended on it. That is the command's end, with the status
	// that a shell gives for it, and no error of this process.
	for script, want := range map[string]int{`kill -INT $$; sleep 5`: 130, `kill -TERM $$; sleep 5`: 143} {
		status, err := OS{}.Pass(context.Background(), Cmd{Name: "sh", Args: []string{"-c", script}})
		if err != nil || status != want {
			t.Errorf("%s: status = %d, %v, want %d", script, status, err, want)
		}
	}
	// A captured child that a signal ended is still an error: nothing of what it printed is an answer.
	if _, err := (OS{}).Capture(context.Background(), Cmd{Name: "sh", Args: []string{"-c", `kill -TERM $$; sleep 5`}}); err == nil || !strings.Contains(err.Error(), "ended by a signal") {
		t.Errorf("a captured child that a signal ended: err = %v", err)
	}
}

func TestHostileArgumentsReachAChildWhole(t *testing.T) {
	hostile := []string{
		"plain",
		"two words",
		"$(touch /tmp/orca-bots-proc-test)",
		"`id`",
		"a;b|c&d",
		"quote'single",
		`quote"double`,
		"line\nbreak",
		"*",
		"",
		"--flag=$HOME",
	}
	args := append([]string{"-c", `for a in "$@"; do printf '%s\0' "$a"; done`, "sh"}, hostile...)
	res, err := OS{}.Capture(context.Background(), Cmd{Name: "sh", Args: args})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(string(res.Stdout), "\x00"), "\x00")
	if len(got) != len(hostile) {
		t.Fatalf("the child saw %d arguments, want %d: %q", len(got), len(hostile), got)
	}
	for i := range hostile {
		if got[i] != hostile[i] {
			t.Errorf("argument %d = %q, want %q", i, got[i], hostile[i])
		}
	}
}

func TestCaptureAddsEnvAndUsesDir(t *testing.T) {
	dir := t.TempDir()
	// The child sees the variable that the call adds and one that only this process has.
	t.Setenv("GADFLY_PROC_PARENT", "kept")
	script := `echo "$GADFLY_PROC_TEST/${GADFLY_PROC_PARENT-lost}"; pwd -P`
	res, err := OS{}.Capture(context.Background(), Cmd{Name: "sh", Args: []string{"-c", script}, Dir: dir, Env: []string{"GADFLY_PROC_TEST=set"}})
	if err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(res.Stdout), "set/kept\n"+real+"\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

func TestPassHandsInputAndOutputThrough(t *testing.T) {
	// The child reads this process's input and writes to its two outputs, so each is swapped for a file.
	dir := t.TempDir()
	in := filepath.Join(dir, "in")
	if err := os.WriteFile(in, []byte("typed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	open := func(name string, flag int) *os.File {
		t.Helper()
		f, err := os.OpenFile(filepath.Join(dir, name), flag, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		return f
	}
	stdin, stdout, stderr := os.Stdin, os.Stdout, os.Stderr
	t.Cleanup(func() { os.Stdin, os.Stdout, os.Stderr = stdin, stdout, stderr })
	os.Stdin = open("in", os.O_RDONLY)
	os.Stdout = open("out", os.O_CREATE|os.O_WRONLY)
	os.Stderr = open("err", os.O_CREATE|os.O_WRONLY)

	status, err := OS{}.Pass(context.Background(), Cmd{Name: "sh", Args: []string{"-c", `read -r line; echo "got $line"; echo "warned" >&2`}})
	os.Stdin, os.Stdout, os.Stderr = stdin, stdout, stderr
	if err != nil || status != 0 {
		t.Fatalf("status %d, err %v", status, err)
	}
	for name, want := range map[string]string{"out": "got typed\n", "err": "warned\n"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != want {
			t.Errorf("the child's %s reached this process as %q, want %q", name, b, want)
		}
	}
}

func TestPassReturnsTheStatus(t *testing.T) {
	status, err := OS{}.Pass(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "exit 5"}})
	if err != nil {
		t.Fatal(err)
	}
	if status != 5 {
		t.Errorf("status = %d, want 5", status)
	}
	if _, err := (OS{}).Pass(context.Background(), Cmd{Name: "orca-bots-no-such-program"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

// waitFor reads a file that a detached child writes, once it has text.
func waitFor(t *testing.T, path string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if b, err := os.ReadFile(path); err == nil && len(b) > 0 && b[len(b)-1] == '\n' {
			return string(b)
		}
		if time.Now().After(deadline) {
			t.Fatalf("the detached child never wrote %s", path)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestADetachedChildOutlivesTheCall(t *testing.T) {
	dir := t.TempDir()
	pid := filepath.Join(dir, "pid")
	done := filepath.Join(dir, "done")
	log := filepath.Join(dir, "child.log")
	// A variable of this process MUST NOT reach a child that was given an environment of its own.
	t.Setenv("GADFLY_PROC_PARENT", "leaked")
	script := "echo started; echo $$ > '" + pid + "'; sleep 0.5; echo \"$ONLY/${GADFLY_PROC_PARENT-absent}\" > '" + done + "'"
	err := OS{}.Detach(Cmd{Name: "sh", Args: []string{"-c", script}, Env: []string{"ONLY=mine", "PATH=" + os.Getenv("PATH")}}, log)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(done); err == nil {
		t.Fatal("the child had finished before Detach returned, so the test shows nothing")
	}
	// The child leads a session of its own, so the end of this process's terminal does not end it.
	child, err := strconv.Atoi(strings.TrimSpace(waitFor(t, pid)))
	if err != nil {
		t.Fatal(err)
	}
	session, err := unix.Getsid(child)
	if err != nil {
		t.Fatal(err)
	}
	if own, _ := unix.Getsid(0); session != child || session == own {
		t.Errorf("the child %d is in session %d and this process in %d, want the child to lead its own", child, session, own)
	}
	if got := waitFor(t, done); got != "mine/absent\n" {
		t.Errorf("the child's environment gave %q, want its own alone", got)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "started\n" {
		t.Errorf("log = %q, want the child's output", b)
	}
}

func TestADetachedChildWithNoEnvironmentOfItsOwnHasThisProcesss(t *testing.T) {
	dir := t.TempDir()
	done := filepath.Join(dir, "done")
	t.Setenv("GADFLY_PROC_PARENT", "kept")
	script := "echo \"${GADFLY_PROC_PARENT-absent}\" > '" + done + "'"
	if err := (OS{}).Detach(Cmd{Name: "sh", Args: []string{"-c", script}}, filepath.Join(dir, "child.log")); err != nil {
		t.Fatal(err)
	}
	if got := waitFor(t, done); got != "kept\n" {
		t.Errorf("the child saw %q, want this process's variable", got)
	}
}

func TestDetachAddsToAnExistingLog(t *testing.T) {
	log := filepath.Join(t.TempDir(), "child.log")
	if err := os.WriteFile(log, []byte("before\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (OS{}).Detach(Cmd{Name: "sh", Args: []string{"-c", "echo after"}}, log); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		b, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		if string(b) == "before\nafter\n" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("log = %q", b)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
