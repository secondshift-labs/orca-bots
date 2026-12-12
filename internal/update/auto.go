package update

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/secondshift-labs/orca-bots/internal/lock"
	"github.com/secondshift-labs/orca-bots/internal/proc"
	"github.com/secondshift-labs/orca-bots/internal/settings"
)

// autoFlight is how long an update that a command started may still be at work. Within it, no command starts
// a second one, and none says that the first did not finish. An update waits a minute for the update's lock
// by default, downloads one archive, and rewrites each bot's automations, so it ends well inside this.
const autoFlight = 30 * time.Minute

// LogPath is the file that takes the output of an update that a command started.
func LogPath(env settings.Env) string { return filepath.Join(settings.StateDir(env), "update.log") }

// lookLock is the lock of the commands' look, in the state folder. It is held for one read and one write of
// update.json, and never while GitHub is asked. lookLockAge is longer than any command holds it: a lock that
// has been there for that long was left behind.
const (
	lookLock    = "update.lock"
	lookLockAge = time.Minute
)

// AfterCommand does what follows a command's own work, and returns the lines for stderr. It looks for a
// release to install at most once in the hours that the setting update.noticeHours gives. It records the
// look before it makes it, so that a machine with no network does not wait at every command, and so that a
// machine whose state folder cannot be written, such as a harness's sandbox, makes no look at all. The look
// gives up after the seconds that update.noticeSeconds gives. Of the commands that end at one time, one
// makes the look, so one update starts.
//
// With the setting update.auto, a release to install is installed: `orca-bots update` is started in the
// background, with its output in a log, and the command does not wait for it. Without the setting, or where
// update would refuse the binary's place, the line says that a newer release exists.
//
// tell says that a person reads stderr. Without it the function returns no line. It still looks and starts
// an update, and it leaves the word about an update that an earlier command started for a command that can
// say it. It is silent on every failure.
func AfterCommand(ctx context.Context, e Env, tell bool) []string {
	if !isRelease(e.Version) {
		return nil
	}
	s, err := settings.Load(e.Settings, settings.Update)
	if err != nil {
		return nil
	}
	auto, err := s.Bool("update.auto")
	if err != nil {
		return nil
	}
	notice, err := s.Bool("update.notice")
	if err != nil {
		return nil
	}
	hours, err := s.Int("update.noticeHours")
	if err != nil {
		return nil
	}
	seconds, err := s.Int("update.noticeSeconds")
	if err != nil {
		return nil
	}
	pin, err := s.Text("update.version")
	if err != nil {
		return nil
	}
	// A machine that is held at one release is not told about another. With no update of its own to start,
	// it has nothing to look for.
	wants := auto || (notice && pin == "")
	lines, look := e.claim(tell, wants, time.Duration(hours)*time.Hour)
	if !look {
		return lines
	}

	lookCtx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()
	tag, pinned, err := wanted(lookCtx, e.gh(), pin)
	if err != nil {
		return lines
	}
	// The state is read again for each write. The look took its seconds, and an update can have written the
	// file meanwhile.
	st, err := ReadState(e.Settings)
	if err != nil {
		return lines
	}
	if !pinned && st.Latest != tag {
		st.Latest = tag
		if err := WriteState(e.Settings, st); err != nil {
			return lines
		}
	}
	if !st.installs(tag, pinned, e.Version) {
		return lines
	}
	out := "orca-bots " + versionOf(tag) + " is out, and this is " + e.Version
	if pinned {
		// A pin can name an earlier release, which is not out in any sense that a person means.
		out = "the setting update.version names " + versionOf(tag) + ", and this is " + e.Version
	}
	if auto {
		switch e.start(tag) {
		case started:
			if tell {
				lines = append(lines, out+"; it is being installed in the background")
			}
			return lines
		case inFlight:
			return lines
		}
	}
	if tell && notice && !pinned {
		// A mise install whose release mise still holds back gets no line: mise's guide says not to install
		// that release another way. mise is asked within the look's own deadline, so that a command waits no
		// longer for both than for the look.
		if say := e.updateAdvice(lookCtx); say != "" {
			lines = append(lines, out+"; "+say)
		}
	}
	return lines
}

// updateAdvice says what installs the latest release over the binary that runs: `orca-bots update`, or for a
// binary that mise or Homebrew installed, which update refuses and which therefore never updates itself, that
// tool's own command, as mise answers it for a mise install. It has no text where mise has nothing to
// install.
func (e Env) updateAdvice(ctx context.Context) string {
	if path, err := e.running(); err == nil {
		if tool, mc := installedBy(path); tool != "" {
			if a := e.advice(ctx, tool, mc, path); !a.held {
				return a.notice()
			}
			return ""
		}
	}
	return "run `orca-bots update`"
}

// claim does what one command at a time may do: it says how an update that an earlier command started has
// ended, and it records the look that this command is about to make. look says that the look is this
// command's to make. Two commands that end at one moment would else both find the look due, and each would
// start an update.
//
// The lock is taken only when there is something to do, which the state says without it, so a command with
// nothing to do takes no lock and writes no file. A lock that another command holds, and a state folder
// that cannot be written, both leave the look to another time.
func (e Env) claim(tell, wants bool, every time.Duration) (lines []string, look bool) {
	due := func(st State) bool {
		last, err := time.Parse(time.RFC3339, st.CheckedAt)
		return wants && (err != nil || e.now().Sub(last) >= every)
	}
	// over says that an update is on record and has ended, so that there is a word to say about it.
	over := func(st State) bool {
		if !tell || st.Auto == nil {
			return false
		}
		_, ended := e.ended(st)
		return ended
	}
	st, err := ReadState(e.Settings)
	if err != nil || (!due(st) && !over(st)) {
		return nil, false
	}
	held, err := takeLook(filepath.Join(settings.StateDir(e.Settings), lookLock), e.Lock)
	if err != nil {
		return nil, false
	}
	defer func() { _ = held.Release() }()
	// What was read without the lock may be old by now.
	if st, err = ReadState(e.Settings); err != nil {
		return nil, false
	}
	changed := false
	if over(st) {
		line, _ := e.ended(st)
		st.Auto, changed = nil, true
		if line != "" {
			lines = append(lines, line)
		}
	}
	if due(st) {
		st.CheckedAt, changed, look = e.now().UTC().Format(time.RFC3339), true, true
	}
	if changed {
		if err := WriteState(e.Settings, st); err != nil {
			return nil, false
		}
	}
	return lines, look
}

// takeLook takes the lock of the look. A lock that has been there for longer than any command holds it is
// taken as left behind, by a command that died or that has stood still that long, whatever it holds: a file
// that names no holder, the id of a process that is alive because another program has that id now, or the
// folder of a takeover that never ended. Such a lock would stop every later look, and no line would say so.
// It is cleared through the lock's own code, which lets one process at a time do that, and the lock is tried
// once more.
//
// The second try distrusts one holder only: the one that the first try found in the old file. Another
// command can have cleared the same lock and taken it since, and its holder is alive.
func takeLook(path string, o lock.Options) (*lock.Lock, error) {
	held, err := lock.Take(path, o)
	if err == nil {
		return held, nil
	}
	takeover := path + ".takeover"
	old := left(path)
	if !old && !left(takeover) {
		return nil, err
	}
	if left(takeover) {
		_ = os.Remove(takeover)
	}
	// A file that names no holder goes here. One that names a holder goes in the take below.
	_ = lock.Clear(path)
	var live *lock.Held
	if old && errors.As(err, &live) {
		alive := o.Alive
		if alive == nil {
			alive = lock.Running
		}
		stale := live.Pid
		o.Alive = func(pid int) bool { return pid != stale && alive(pid) }
	}
	return lock.Take(path, o)
}

// left reports whether a file of the look's lock has been there for longer than any command holds the lock.
// The time is the file's own, against the clock of the machine. A file from more than that long ahead was
// written under another clock, and no command holds it either.
func left(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	age := time.Since(info.ModTime())
	return age > lookLockAge || age < -lookLockAge
}

// What became of the try to start an update in the background.
const (
	// started: `orca-bots update` runs, and the state says so.
	started = iota
	// inFlight: an update that an earlier command started may still be at work.
	inFlight
	// cannot: update would refuse this binary's place, or the process could not be started.
	cannot
)

// start starts `orca-bots update` in the background and records it. It starts none while an earlier one may
// still be at work, and none where update would refuse the binary's place: a binary that mise or Homebrew
// installed, and a folder that cannot be written.
func (e Env) start(tag string) int {
	st, err := ReadState(e.Settings)
	if err != nil {
		return cannot
	}
	if st.Auto != nil {
		if at, err := time.Parse(time.RFC3339, st.Auto.StartedAt); err == nil && e.now().Sub(at) < autoFlight {
			return inFlight
		}
	}
	target, err := e.target(context.Background(), false)
	if err != nil {
		return cannot
	}
	now := e.now().UTC().Format(time.RFC3339)
	log := LogPath(e.Settings)
	// A line of the log's own first, so that the update's lines have a time and a reason above them.
	if f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		_, _ = fmt.Fprintf(f, "%s orca-bots %s starts `orca-bots update` for %s\n", now, e.Version, tag)
		_ = f.Close()
	}
	// The record goes first. The update reads the state and writes it again, and a record that came after
	// its read would be lost with that write.
	before := st.Auto
	st.Auto = &Auto{StartedAt: now, From: e.Version, Tag: tag}
	if err := WriteState(e.Settings, st); err != nil {
		return cannot
	}
	// The state folder is the update's working folder. The command's own can be a review's worktree, which
	// a sweep removes.
	if err := e.Run.Detach(proc.Cmd{Name: target, Args: []string{"update"}, Dir: settings.StateDir(e.Settings)}, log); err != nil {
		st.Auto = before
		_ = WriteState(e.Settings, st)
		return cannot
	}
	return started
}

// ended says how the update that a command started came out, and whether it is over. The binary that runs
// is the evidence: the release that the update was to install, the one that started it, or another.
//
// A binary that is in its place is not the end of an update: the step that brings each bot's automations up to
// date follows. Until that step has said how it ended, the update is not over. A step that never says it,
// because it was killed or could not write the state, is waited for as long as an update that did not go
// through. The line then says that the step did not say how it ended: an automation may be behind.
func (e Env) ended(st State) (line string, over bool) {
	a := *st.Auto
	version := versionOf(a.Tag)
	atWork := func() bool {
		at, err := time.Parse(time.RFC3339, a.StartedAt)
		return err == nil && e.now().Sub(at) < autoFlight
	}
	switch {
	case e.Version == version:
		line = "orca-bots updated itself from " + a.From + " to " + version
		switch step := a.Finish; {
		case step == nil && atWork():
			return "", false
		case step == nil:
			return line + ", but its last step did not say how it ended; run `orca-bots update`, which does that step again, or read " + LogPath(e.Settings), true
		case len(step.Behind) > 0 || len(step.Harnesses) > 0 || len(step.Unread) > 0:
			var what, fixes []string
			if len(step.Harnesses) > 0 {
				what = append(what, "did not install the plugin in "+strings.Join(step.Harnesses, ", "))
				fixes = append(fixes, "`orca-bots update --plugins`")
			}
			if len(step.Behind) > 0 {
				what = append(what, "did not bring the automations of "+strings.Join(step.Behind, ", ")+" up to date")
				for _, id := range step.Behind {
					fixes = append(fixes, "`orca-bots "+id+" update`")
				}
			}
			if len(step.Unread) > 0 {
				what = append(what, "did not look at the automations of "+strings.Join(step.Unread, ", ")+", whose defaults cannot be read")
				for _, id := range step.Unread {
					fixes = append(fixes, "`orca-bots "+id+" status`")
				}
			}
			return line + ", but " + strings.Join(what, ", and ") + "; run " + strings.Join(fixes, " and ") + ", which says why, or read " + LogPath(e.Settings), true
		}
		return line, true
	case e.Version != a.From:
		// A person or the daily automation installed another release since. Nothing is left to say.
		return "", true
	case st.bad(a.Tag):
		// The update put the release in place, and took it out again. `orca-bots update` would now say that
		// there is nothing to install, so the log is the one place that says why.
		return "orca-bots could not update itself to " + version + ": that release failed where it was installed, and is skipped from now on; read " + LogPath(e.Settings), true
	}
	if atWork() {
		return "", false
	}
	return "orca-bots could not update itself to " + version + "; run `orca-bots update`, which says why, or read " + LogPath(e.Settings), true
}

// lookTries is how often the last step tries for the look's lock, and lookTryEvery is how long it rests
// between two tries where the environment names no time. A command holds that lock for one read and one
// write of the state.
const (
	lookTries    = 10
	lookTryEvery = 200 * time.Millisecond
)

// FinishEnded records how the last step of an update ended, for the update that a command started in the
// background: which harness the plugin was not installed in, and which bot's automations were not brought up
// to date. A later command reads the record, and says so. The step's own lines went to update.log, where nobody looks unless a line says to.
//
// It records nothing where no update to this version is on record: the step then ran for a person, who read
// its lines. It is silent on every failure, as the look is. The update is then waited for as one whose step
// never ended.
//
// It tries again only for a lock that another command holds or is taking over, which a rest can outlast. A
// state folder that cannot be written stays so, and is given up at once.
func FinishEnded(ctx context.Context, e Env, step FinishStep) {
	mine := func(st State) bool { return st.Auto != nil && versionOf(st.Auto.Tag) == e.Version }
	if st, err := ReadState(e.Settings); err != nil || !mine(st) {
		return
	}
	every := e.LockEvery
	if every == 0 {
		every = lookTryEvery
	}
	path := filepath.Join(settings.StateDir(e.Settings), lookLock)
	held, err := takeLook(path, e.Lock)
	for try := 1; try < lookTries && passes(err); try++ {
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
		held, err = takeLook(path, e.Lock)
	}
	if err != nil {
		return
	}
	defer func() { _ = held.Release() }()
	// What was read without the lock may be old by now.
	st, err := ReadState(e.Settings)
	if err != nil || !mine(st) {
		return
	}
	if step.Behind == nil {
		step.Behind = []string{}
	}
	st.Auto.Finish = &step
	_ = WriteState(e.Settings, st)
}

// passes reports whether a lock that was not taken can be free after a rest: another process holds it, or is
// taking it over.
func passes(err error) bool {
	var held *lock.Held
	var busy *lock.Busy
	return errors.As(err, &held) || errors.As(err, &busy)
}
