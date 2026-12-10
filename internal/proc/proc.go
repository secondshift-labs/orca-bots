// Package proc starts child processes. It is the one package in orca-bots that does, and it always starts a program
// from a list of arguments, never from a line that a shell would parse.
package proc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"
)

// DefaultLimit is the time that Capture gives a child when the command names none.
const DefaultLimit = 30 * time.Second

// ErrNotFound reports that the program is not on PATH.
var ErrNotFound = errors.New("program not found")

// ErrTimeout reports that a captured child ran past its limit and was stopped.
var ErrTimeout = errors.New("timed out")

// ErrOutput reports that a captured child printed more than the command lets it, and was stopped.
var ErrOutput = errors.New("printed too much")

// Cmd names one child process.
type Cmd struct {
	Name string
	Args []string
	// Dir is the child's working folder. Empty means this process's own.
	Dir string
	// Env holds NAME=value entries. Capture and Pass add them to this process's environment. Detach uses them as
	// the whole environment when the list is not nil.
	Env []string
	// Limit is the longest that Capture waits. Zero means DefaultLimit.
	Limit time.Duration
	// MaxOutput is the most bytes that Capture keeps of the child's stdout, and of its stderr. A child that
	// prints more on either is stopped. Zero means no limit, which is for a program that orca-bots itself
	// chose to call. A program that somebody registered gets a limit, because Capture holds the output
	// in memory. One stderr has a limit with no MaxOutput: the one that ErrFile sends to a file, of which
	// Capture keeps errFileMax bytes and stops nothing.
	MaxOutput int
	// ErrFile gives the child a file for its stderr, and not a pipe, and Capture reads the file when the
	// child has ended. A program of Node that dies writes its last words without waiting, and a pipe takes
	// 64 KB at once: what comes after that is lost, and the error itself comes last. A file takes all of
	// it, and Capture keeps the first errFileMax bytes.
	//
	// The file has no name from the moment it is made, so nothing is left behind where orca-bots is stopped
	// in the middle of the call. Where no file can be made, the child gets a pipe. So does a command with
	// MaxOutput: a file would take what the child prints without end, and nothing would stop the child.
	ErrFile bool
}

// errFileMax is the most that Capture keeps of a stderr that went to a file.
const errFileMax = 1 << 20

// Result is what a captured child printed and the status that it exited with.
type Result struct {
	Stdout []byte
	Stderr []byte
	Status int
}

// Runner starts child processes. A test can supply its own, with recorded answers.
type Runner interface {
	// LookPath returns the program's path, or an error that wraps ErrNotFound.
	LookPath(name string) (string, error)
	// Capture runs the child to its end with no input and returns its output. A status other than 0 is an answer
	// and not an error. The error wraps ErrNotFound for a missing program and ErrTimeout for a child that was
	// stopped at its limit, and ErrOutput for one that was stopped because it printed more than MaxOutput.
	Capture(ctx context.Context, c Cmd) (Result, error)
	// Pass runs the child with this process's input and output and returns its status. A child that a signal
	// ended gives 128 and the signal's number.
	Pass(ctx context.Context, c Cmd) (int, error)
	// Detach starts the child in its own session, with its output added to the log file, and returns at once.
	Detach(c Cmd, logPath string) error
}

// OS is the Runner that starts real processes.
type OS struct{}

// LookPath implements Runner.
func (OS) LookPath(name string) (string, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, ErrNotFound)
	}
	return path, nil
}

// Capture implements Runner.
func (o OS) Capture(ctx context.Context, c Cmd) (Result, error) {
	path, err := o.LookPath(c.Name)
	if err != nil {
		return Result{}, err
	}
	limit := c.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	// The time that the child has is its limit, or less where the caller's own deadline comes first. A timeout
	// says that time, and not a limit that the child never reached.
	had := limit
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < limit {
		had = max(time.Until(deadline), 0).Round(100 * time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	cmd := exec.CommandContext(ctx, path, c.Args...)
	cmd.Dir = c.Dir
	cmd.Env = append(os.Environ(), c.Env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	var flooded atomic.Bool
	if c.MaxOutput > 0 {
		// The stop is the one of the time limit: the context ends, and the group is killed.
		stop := func() { flooded.Store(true); cancel() }
		cmd.Stdout = &capped{into: &stdout, left: c.MaxOutput, over: stop}
		cmd.Stderr = &capped{into: &stderr, left: c.MaxOutput, over: stop}
	}
	var errFile *os.File
	if c.ErrFile && c.MaxOutput == 0 {
		// A folder for temporary files that cannot be written, as in a harness's sandbox, leaves the pipe.
		if f, err := os.CreateTemp("", "orca-bots-stderr-"); err == nil {
			// The name goes at once. The child writes through the open file, and this process reads
			// through it. An orca-bots that a signal ends has no moment to remove a file in.
			_ = os.Remove(f.Name())
			defer func() { _ = f.Close() }()
			errFile, cmd.Stderr = f, f
		}
	}
	// The child leads its own process group, so that the stop below reaches what it started too.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	// A grandchild that survives could hold the output pipes open. Wait gives up on them after this long.
	cmd.WaitDelay = time.Second

	err = cmd.Run()
	res := Result{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	if errFile != nil {
		// The child wrote through its own copy of the file, so the read starts at the file's start.
		res.Stderr, _ = io.ReadAll(io.NewSectionReader(errFile, 0, errFileMax))
	}
	if flooded.Load() {
		return res, fmt.Errorf("%s: %w: more than %d bytes", c.Name, ErrOutput, c.MaxOutput)
	}
	if ctx.Err() == context.DeadlineExceeded {
		return res, fmt.Errorf("%s: %w after %s", c.Name, ErrTimeout, had)
	}
	status, err := exitStatus(err)
	if err != nil {
		return res, fmt.Errorf("%s: %w", c.Name, err)
	}
	res.Status = status
	return res, nil
}

// capped keeps the first bytes that a child prints, up to a number, and calls over at the first byte past
// it. It goes on taking what is written and keeps none of it, so that the child is never left blocked on a
// full pipe while the stop reaches it.
type capped struct {
	into *bytes.Buffer
	left int
	over func()
}

func (w *capped) Write(p []byte) (int, error) {
	if len(p) <= w.left {
		w.left -= len(p)
		return w.into.Write(p)
	}
	w.into.Write(p[:w.left])
	w.left = 0
	w.over()
	return len(p), nil
}

// Pass implements Runner.
func (o OS) Pass(ctx context.Context, c Cmd) (int, error) {
	path, err := o.LookPath(c.Name)
	if err != nil {
		return 0, err
	}
	// The child shares the terminal, so the terminal sends an interrupt to this process and to the child.
	// It is the child's to answer: this process waits for it, and gives its status. With no handler here,
	// Ctrl-C would end this process at once, leave a child that catches the signal running with nobody
	// waiting for it, and lose its status.
	held := make(chan os.Signal, 1)
	signal.Notify(held, syscall.SIGINT, syscall.SIGQUIT)
	defer signal.Stop(held)
	// No process group of its own: a child that reads the terminal from a background group is stopped by it.
	cmd := exec.CommandContext(ctx, path, c.Args...)
	cmd.Dir = c.Dir
	cmd.Env = append(os.Environ(), c.Env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err = cmd.Run()
	// A child that a signal ended gives the status that a shell gives for it: 128 and the signal's number,
	// so 130 for an interrupt. The person who pressed Ctrl-C ended the command. That is no failure of this
	// process to run it, and it has no message of its own.
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if ended, known := exit.Sys().(syscall.WaitStatus); known && ended.Signaled() {
			return 128 + int(ended.Signal()), nil
		}
	}
	status, err := exitStatus(err)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", c.Name, err)
	}
	return status, nil
}

// Detach implements Runner.
func (o OS) Detach(c Cmd, logPath string) error {
	path, err := o.LookPath(c.Name)
	if err != nil {
		return err
	}
	log, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open the log of %s: %w", c.Name, err)
	}
	// The child holds its own copy of the file once it has started.
	defer func() { _ = log.Close() }()

	cmd := exec.Command(path, c.Args...)
	cmd.Dir = c.Dir
	if c.Env != nil {
		cmd.Env = c.Env
	}
	cmd.Stdout, cmd.Stderr = log, log
	// Its own session, so that the end of this process or of its terminal does not end the child.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", c.Name, err)
	}
	return cmd.Process.Release()
}

// exitStatus turns the error of a finished child into its status. Any other error stays an error.
func exitStatus(err error) (int, error) {
	if err == nil {
		return 0, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if code := exit.ExitCode(); code >= 0 {
			return code, nil
		}
		return 0, fmt.Errorf("ended by a signal: %w", err)
	}
	return 0, err
}
