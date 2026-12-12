package lock

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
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

// Two processes take the lock at one time. The one that loses reads a whole lock, and is told who holds it: a
// lock that was created first and written after could be read empty in between, and called unreadable.
func TestALockIsNeverReadHalfWritten(t *testing.T) {
	for round := range 300 {
		dir := t.TempDir()
		path := filepath.Join(dir, "update.lock")
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i := range errs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, errs[i] = Take(path, options(100+i, 100, 101))
			}()
		}
		wg.Wait()
		// One takes the lock, and the other is told that the winner holds it.
		won, lost := errs[0], errs[1]
		if won != nil {
			won, lost = lost, won
		}
		var held *Held
		if won != nil || !errors.As(lost, &held) || (held.Pid != 100 && held.Pid != 101) {
			t.Fatalf("round %d: the two takes gave %v and %v, want one lock and one Held", round, errs[0], errs[1])
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
			t.Fatalf("round %d: the folder holds %v, %v, want the lock alone", round, entries, err)
		}
	}
}

// A file system that refuses a hard link, such as exFAT, still takes the lock: created exclusively, then written.
func TestALockIsTakenWhereAHardLinkIsRefused(t *testing.T) {
	link = func(string, string) error { return &os.LinkError{Op: "link", Err: syscall.EPERM} }
	t.Cleanup(func() { link = os.Link })
	dir := t.TempDir()
	path := filepath.Join(dir, "update.lock")
	if _, err := Take(path, options(100)); err != nil {
		t.Fatalf("Take = %v", err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != `{"pid":100,"started_at":"2026-11-21T09:30:00.123Z"}`+"\n" {
		t.Errorf("the lock holds %q, %v", b, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Errorf("the folder holds %v, %v, want the lock alone", entries, err)
	}
	var held *Held
	if _, err := Take(path, options(101, 100)); !errors.As(err, &held) || held.Pid != 100 {
		t.Errorf("a second Take = %v, want the first one's Held", err)
	}
}

// A lock that was created in place is empty until its taker writes it. Another taker reads it again for a
// moment, and is told who holds it, and not that it is unreadable.
func TestALockThatIsWrittenAMomentLaterIsReadWhole(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update.lock")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	written := make(chan error, 1)
	go func() {
		time.Sleep(wholeWait)
		written <- os.WriteFile(path, []byte(`{"pid":100,"started_at":"2026-11-21T09:30:00.123Z"}`+"\n"), 0o644)
	}()
	_, err := Take(path, options(101, 100))
	if werr := <-written; werr != nil {
		t.Fatal(werr)
	}
	var held *Held
	if !errors.As(err, &held) || held.Pid != 100 {
		t.Errorf("Take = %#v, want the Held of pid 100", err)
	}
}

// A process that reads the lock while another takes it, as lock.Clear does, never finds it empty: the file appears
// under its name whole. An empty one would read as no lock, and Clear would remove the taker's lock.
func TestALockIsNeverSeenEmpty(t *testing.T) {
	for round := range 300 {
		path := filepath.Join(t.TempDir(), "update.lock")
		done := make(chan struct{})
		empty := make(chan bool, 1)
		go func() {
			for {
				select {
				case <-done:
					empty <- false
					return
				default:
				}
				if b, err := os.ReadFile(path); err == nil && len(b) == 0 {
					empty <- true
					return
				}
			}
		}()
		_, err := Take(path, options(100))
		close(done)
		if err != nil {
			t.Fatalf("round %d: Take = %v", round, err)
		}
		if <-empty {
			t.Fatalf("round %d: the lock was read empty while it was taken", round)
		}
	}
}
