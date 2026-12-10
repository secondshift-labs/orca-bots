package lock

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func at() time.Time { return time.Date(2026, 11, 21, 9, 30, 0, 123_000_000, time.UTC) }

func options(pid int, alive ...int) Options {
	return Options{Pid: pid, Now: at, Alive: func(p int) bool {
		for _, a := range alive {
			if a == p {
				return true
			}
		}
		return false
	}}
}

func TestTakeWritesWhatTheScriptWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "test.lock")
	l, err := Take(path, options(4242))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// The file holds {pid, started_at} and a newline, with the time in UTC and milliseconds, as gadfly writes it.
	if want := `{"pid":4242,"started_at":"2026-11-21T09:30:00.123Z"}` + "\n"; string(b) != want {
		t.Errorf("the lock holds %q, want %q", b, want)
	}
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the lock is still there after its release: %v", err)
	}
}

func TestALiveHolderKeepsTheLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.lock")
	if _, err := Take(path, options(100)); err != nil {
		t.Fatal(err)
	}
	_, err := Take(path, options(200, 100))
	var held *Held
	if !errors.As(err, &held) || held.Pid != 100 || held.StartedAt != "2026-11-21T09:30:00.123Z" || held.Path != path {
		t.Fatalf("err = %v, want the holder", err)
	}
	if !strings.Contains(err.Error(), "pid 100") {
		t.Errorf("the error does not name the holder: %v", err)
	}
}

func TestADeadHoldersLockIsTakenOver(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.lock")
	if _, err := Take(path, options(100)); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	o := options(200)
	o.Log = &log
	l, err := Take(path, o)
	if err != nil {
		t.Fatal(err)
	}
	if want := "taking over the lock at " + path + " from pid 100 (started 2026-11-21T09:30:00.123Z), which is no longer running\n"; log.String() != want {
		t.Errorf("log = %q, want %q", log.String(), want)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), `"pid":200`) {
		t.Errorf("the lock holds %q, want the new holder", b)
	}
	if _, err := os.Stat(path + ".takeover"); !os.IsNotExist(err) {
		t.Error("the takeover folder was left behind")
	}
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
}

func TestOneProcessTakesOverAtATime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.lock")
	if _, err := Take(path, options(100)); err != nil {
		t.Fatal(err)
	}
	// Another process is in the middle of a takeover.
	if err := os.Mkdir(path+".takeover", 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := Take(path, options(200))
	var busy *Busy
	if !errors.As(err, &busy) || busy.Why != TakingOver || !strings.Contains(busy.Reason, "is taking over the stale lock") || !strings.HasSuffix(busy.Fix, ".takeover") {
		t.Fatalf("err = %#v, want a busy lock with the folder to delete", err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), `"pid":100`) {
		t.Errorf("the lock changed: %q", b)
	}
}

func TestATakeoverLeavesALockThatAnotherProcessTookMeanwhile(t *testing.T) {
	// This process read a dead holder, pid 100. Before it got to the takeover, another process cleared that
	// lock and took a new one, as pid 300. Removing the file now would remove a lock that is held.
	path := filepath.Join(t.TempDir(), "test.lock")
	if _, err := Take(path, options(300)); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	err := takeOver(path, holder{Pid: 100, StartedAt: "2026-11-21T08:00:00.000Z"}, options(200))
	var busy *Busy
	if !errors.As(err, &busy) || busy.Why != TakenWhileChecked || !strings.Contains(busy.Reason, "another process took") {
		t.Fatalf("err = %#v, want a busy lock", err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf("the other process's lock changed: %q", after)
	}
	// The folder that admits one process at a time is gone again.
	if _, err := os.Stat(path + ".takeover"); !os.IsNotExist(err) {
		t.Error("the takeover folder was left behind")
	}
	// A lock that went away meanwhile is nobody's, and the next try to create it decides.
	gone := filepath.Join(t.TempDir(), "test.lock")
	if err := takeOver(gone, holder{Pid: 100}, options(200)); err != nil {
		t.Errorf("a lock that is gone: %v", err)
	}
}

func TestAnUnreadableLockIsNotTaken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.lock")
	if err := os.WriteFile(path, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Take(path, options(200))
	var busy *Busy
	if !errors.As(err, &busy) || busy.Why != Unreadable || !strings.Contains(busy.Reason, "is unreadable") || busy.Fix != "if nothing is running, delete "+path {
		t.Fatalf("err = %#v", err)
	}
}

func TestReleaseLeavesALockThatWasTakenOver(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.lock")
	first, err := Take(path, options(100))
	if err != nil {
		t.Fatal(err)
	}
	// The first holder hung, and a second process took the lock over.
	if _, err := Take(path, options(200)); err != nil {
		t.Fatal(err)
	}
	if err := first.Release(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), `"pid":200`) {
		t.Errorf("the first holder removed a lock that was not its own: %q, %v", b, err)
	}
	// A lock whose file is gone cannot be released, and says so.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := first.Release(); err == nil || !strings.Contains(err.Error(), "could not release the lock") {
		t.Errorf("err = %v", err)
	}
}

func TestWaitTriesAgainUntilTheHolderIsGone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.lock")
	holder, err := Take(path, options(100))
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(150 * time.Millisecond)
		_ = holder.Release()
	}()
	l, err := Wait(context.Background(), path, 5*time.Second, 20*time.Millisecond, options(200, 100))
	if err != nil {
		t.Fatalf("the wait did not get the lock: %v", err)
	}
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
}

func TestWaitGivesUpAtItsLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.lock")
	if _, err := Take(path, options(100)); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err := Wait(context.Background(), path, 200*time.Millisecond, 20*time.Millisecond, options(200, 100))
	var held *Held
	if !errors.As(err, &held) {
		t.Fatalf("err = %v, want the holder", err)
	}
	if took := time.Since(start); took < 100*time.Millisecond || took > 3*time.Second {
		t.Errorf("the wait took %s, want about its limit", took)
	}
	// A limit of nothing is one try.
	start = time.Now()
	if _, err := Wait(context.Background(), path, 0, time.Second, options(200, 100)); !errors.As(err, &held) || time.Since(start) > 500*time.Millisecond {
		t.Errorf("a wait of nothing: %v after %s", err, time.Since(start))
	}
	// Any other error ends the wait at once.
	if err := os.WriteFile(path, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	var busy *Busy
	if _, err := Wait(context.Background(), path, 5*time.Second, 20*time.Millisecond, options(200)); !errors.As(err, &busy) {
		t.Errorf("err = %v, want a busy lock", err)
	}
}

func TestTheRealProcessTest(t *testing.T) {
	if !pidAlive(os.Getpid()) {
		t.Error("this process is reported as not running")
	}
	for _, pid := range []int{0, -1} {
		if pidAlive(pid) {
			t.Errorf("pid %d is reported as running", pid)
		}
	}
	// With no options, the lock holds this process's id.
	path := filepath.Join(t.TempDir(), "test.lock")
	l, err := Take(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Take(path, Options{}); err == nil {
		t.Error("this process took its own lock twice")
	}
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
}

func TestClearRemovesAFileThatHoldsNoLockAndLeavesALock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "test.lock")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	// A file that a process left empty when it died as it made the lock.
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Clear(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the empty file is still there: %v", err)
	}
	// A file that is gone is no fault.
	if err := Clear(path); err != nil {
		t.Errorf("a file that is gone: %v", err)
	}
	// A lock that another process has made since is left as it is: the caller found the file empty, and
	// by the time it clears, the file holds a lock.
	held, err := Take(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Clear(path); err != nil || !held.Mine() {
		t.Errorf("a lock was cleared: %v, mine %v", err, held.Mine())
	}
	// While another process is clearing or taking over, nothing is removed.
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path+".takeover", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Clear(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the file was removed while another process was at it: %v", err)
	}
}

func TestMineSaysWhetherTheLockIsStillThisProcesss(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.lock")
	held, err := Take(path, Options{})
	if err != nil || !held.Mine() {
		t.Fatalf("a lock that was just taken: %v, mine %v", err, held != nil && held.Mine())
	}
	// Another process took the lock over.
	if err := os.WriteFile(path, []byte(`{"pid": 1, "started_at": "2026-11-22T10:00:00.000Z"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if held.Mine() {
		t.Error("a lock that holds another process id counts as this one's")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if held.Mine() {
		t.Error("a lock whose file is gone counts as this one's")
	}
}
