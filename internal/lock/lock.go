// Package lock is a lock of one file, which lets one process at a time do a step: one update of orca-bots at a
// time, and one look for a newer release. It is gadfly's lock, with the same text in the file.
package lock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Held reports that a process that is still alive holds the lock.
type Held struct {
	Path      string
	Pid       int
	StartedAt string
}

func (h *Held) Error() string {
	return fmt.Sprintf("another process (pid %d, started %s) holds %s", h.Pid, h.StartedAt, h.Path)
}

// Busy reports that the lock could not be taken for a reason other than a live holder: its file cannot be
// read, or another process is taking it over.
type Busy struct {
	Path   string
	Reason string
	// Fix says what a person can do when nothing is running.
	Fix string
	// Why says which case it is, for a caller that words the refusal itself.
	Why Why
}

// Why is the case of a busy lock.
type Why int

// The four cases.
const (
	// Unreadable is a lock whose file cannot be read as a holder.
	Unreadable Why = iota + 1
	// TakingOver is another process that is taking a stale lock over at this moment.
	TakingOver
	// TakenWhileChecked is another process that took the lock while this one checked a stale holder.
	TakenWhileChecked
	// TakenWhileCleared is another process that took the lock after this one cleared a stale one.
	TakenWhileCleared
)

func (b *Busy) Error() string { return b.Reason }

// Lock is a lock that this process holds.
type Lock struct {
	path string
	pid  int
}

// holder is what the lock's file holds.
type holder struct {
	Pid       int    `json:"pid"`
	StartedAt string `json:"started_at"`
}

// Options are what Take needs from the process. The zero value is the real process.
type Options struct {
	// Pid is this process's id. Zero means os.Getpid.
	Pid int
	// Now is the present time. Nil means time.Now.
	Now func() time.Time
	// Alive reports whether a process is still running. Nil means a signal 0 to it.
	Alive func(pid int) bool
	// Log receives the line that says that a lock was taken over. Nil means that the line is not written.
	Log io.Writer
}

func (o Options) pid() int {
	if o.Pid != 0 {
		return o.Pid
	}
	return os.Getpid()
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

func (o Options) alive(pid int) bool {
	if o.Alive != nil {
		return o.Alive(pid)
	}
	return pidAlive(pid)
}

// Take takes the lock at path, and creates its folder when that is missing. The file is created exclusively,
// and holds this process's id and the time. A lock whose holder is no longer running was left by a crash: it
// is taken over, with a line on Options.Log. The error is a *Held when a live process holds the lock, and a
// *Busy when the file cannot be read or another process is taking it over.
func Take(path string, o Options) (*Lock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("cannot create the folder of the lock at %s: %w", path, err)
	}
	// The process id, then the time with milliseconds, in UTC, as gadfly writes it.
	body, err := json.Marshal(holder{Pid: o.pid(), StartedAt: o.now().UTC().Format("2006-01-02T15:04:05.000Z")})
	if err != nil {
		return nil, err
	}
	for range 2 {
		err := create(path, append(body, '\n'))
		if err == nil {
			return &Lock{path: path, pid: o.pid()}, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		held, err := readWhole(path)
		if err != nil {
			return nil, &Busy{Path: path, Why: Unreadable, Reason: fmt.Sprintf("the lock at %s is unreadable (%v)", path, err), Fix: "if nothing is running, delete " + path}
		}
		if o.alive(held.Pid) {
			return nil, &Held{Path: path, Pid: held.Pid, StartedAt: held.StartedAt}
		}
		if err := takeOver(path, held, o); err != nil {
			return nil, err
		}
	}
	return nil, &Busy{Path: path, Why: TakenWhileCleared, Reason: "another process took " + path + " while this one cleared a stale lock"}
}

// create makes the lock's file with its whole text at once. The text goes into a file of its own first, which
// is then linked to the lock's name, and the link fails when the name is taken. A file that was created and
// then written could be read empty in between, by a process that would then call the lock unreadable.
func create(path string, text []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("cannot write the lock at %s: %w", path, err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, werr := tmp.Write(text)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return fmt.Errorf("cannot write the lock at %s: %w", path, werr)
	}
	if err := link(tmp.Name(), path); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return err
		}
		// A file system that refuses a hard link, such as exFAT or some network mounts, takes the lock as it
		// did before the link: created exclusively, then written.
		return createInPlace(path, text)
	}
	return nil
}

// link is os.Link, which a test replaces with a file system that refuses a hard link.
var link = os.Link

// createInPlace makes the lock's file exclusively under its own name, and then writes it.
func createInPlace(path string, text []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return err
		}
		return fmt.Errorf("cannot create the lock at %s: %w", path, err)
	}
	_, werr := f.Write(text)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(path)
		return fmt.Errorf("cannot write the lock at %s: %w", path, werr)
	}
	return nil
}

// takeOver removes a lock whose holder is gone. Two processes that both read the same dead holder would each
// remove the file, and the second would remove the first's new lock. A folder beside the lock admits one.
func takeOver(path string, held holder, o Options) error {
	takeover := path + ".takeover"
	if err := os.Mkdir(takeover, 0o755); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return &Busy{Path: path, Why: TakingOver, Reason: "another process is taking over the stale lock at " + path, Fix: "if nothing is running, delete " + takeover}
		}
		return fmt.Errorf("cannot take over the lock at %s: %w", path, err)
	}
	defer func() { _ = os.RemoveAll(takeover) }()

	now, err := read(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// Gone already. The next attempt to create the file decides who gets it.
		return nil
	case err != nil:
		return fmt.Errorf("cannot take over the lock at %s: %w", path, err)
	case now.Pid != held.Pid:
		return &Busy{Path: path, Why: TakenWhileChecked, Reason: "another process took " + path + " while this one checked a stale lock"}
	}
	if o.Log != nil {
		_, _ = fmt.Fprintf(o.Log, "taking over the lock at %s from pid %d (started %s), which is no longer running\n", path, held.Pid, held.StartedAt)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("cannot take over the lock at %s: %w", path, err)
	}
	return nil
}

// Wait takes the lock, and tries again while a live process holds it, until limit has passed. It then returns
// the *Held of the last try. Any other error ends the wait at once.
func Wait(ctx context.Context, path string, limit, every time.Duration, o Options) (*Lock, error) {
	deadline := time.Now().Add(limit)
	for {
		l, err := Take(path, o)
		var held *Held
		if err == nil || !errors.As(err, &held) || !time.Now().Add(every).Before(deadline) {
			return l, err
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(every):
		}
	}
}

// Clear removes a lock's file that cannot be read as a holder, as one that a process left empty when it died
// as it made it. It goes through the takeover's folder and reads the file again inside it, as a takeover
// does: two processes that both found the file would each remove it, and the second would remove the lock
// that the first has made since. A file that holds a lock by then, or that is gone, is left as it is.
func Clear(path string) error {
	takeover := path + ".takeover"
	if err := os.Mkdir(takeover, 0o755); err != nil {
		if errors.Is(err, fs.ErrExist) {
			// Another process is at it.
			return nil
		}
		return fmt.Errorf("cannot clear the lock at %s: %w", path, err)
	}
	defer func() { _ = os.RemoveAll(takeover) }()
	if _, err := read(path); err == nil || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("cannot clear the lock at %s: %w", path, err)
	}
	return nil
}

// Mine reports whether the lock's file still holds this process's id. A lock that was taken over from under
// a process is no longer that process's, and neither is one whose file is gone.
func (l *Lock) Mine() bool {
	held, err := read(l.path)
	return err == nil && held.Pid == l.pid
}

// Release removes the lock, when the file still holds this process's id. A lock that was taken over from
// under a process that hung is not that process's to remove.
func (l *Lock) Release() error {
	held, err := read(l.path)
	if err != nil {
		return fmt.Errorf("could not release the lock at %s: %w", l.path, err)
	}
	if held.Pid != l.pid {
		return nil
	}
	if err := os.Remove(l.path); err != nil {
		return fmt.Errorf("could not release the lock at %s: %w", l.path, err)
	}
	return nil
}

func read(path string) (holder, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return holder{}, err
	}
	var h holder
	if err := json.Unmarshal(b, &h); err != nil {
		return holder{}, err
	}
	return h, nil
}

// Running reports whether a process exists, as Take asks it of a lock's holder. It is for a caller that
// gives Options an Alive of its own, with one more condition.
func Running(pid int) bool { return pidAlive(pid) }

// pidAlive reports whether a process exists. A process that this one may not signal still exists.
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// wholeTries and wholeWait bound how long a taker waits for a lock that holds no whole holder yet.
const (
	wholeTries = 10
	wholeWait  = 20 * time.Millisecond
)

// readWhole reads the lock, and reads it again for a moment while its text is not a whole holder. A lock that
// was created in place, on a file system that refuses a hard link, is empty until its taker writes it.
func readWhole(path string) (holder, error) {
	for try := 1; ; try++ {
		held, err := read(path)
		var syntax *json.SyntaxError
		if err == nil || try == wholeTries || !errors.As(err, &syntax) {
			return held, err
		}
		time.Sleep(wholeWait)
	}
}
