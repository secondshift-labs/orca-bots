package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/secondshift-labs/orca-bots/internal/ghcli"
	"github.com/secondshift-labs/orca-bots/internal/lock"
	"github.com/secondshift-labs/orca-bots/internal/proc"
	"github.com/secondshift-labs/orca-bots/internal/settings"
)

// InstallCommand is how orca-bots is installed from a release, which is what a refusal prints. GitHub Pages
// serves the installer of the main branch there, as it does gadfly's and loupe's.
const InstallCommand = "curl -fsSL https://secondshift-labs.github.io/orca-bots/install.sh | sh"

// Env is what an update needs from the process. A test supplies its own.
type Env struct {
	Run      proc.Runner
	Settings settings.Env
	// Version is this binary's version.
	Version string
	// GOOS and GOARCH name the platform, as Go names it.
	GOOS, GOARCH string
	// Executable returns the path of the binary that runs. Nil means os.Executable.
	Executable func() (string, error)
	// Now is the present time. Nil means time.Now.
	Now func() time.Time
	// Out receives the lines that say what an update does.
	Out io.Writer
	// Lock is what the locks need from the process.
	Lock lock.Options
	// LockEvery is how long the wait for a lock rests between tries. Zero means one second for the update's
	// lock, and 200 milliseconds for the look's lock when the last step records how it ended.
	LockEvery time.Duration
}

func (e Env) say(format string, args ...any) {
	if e.Out != nil {
		_, _ = fmt.Fprintf(e.Out, format+"\n", args...)
	}
}

func (e Env) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e Env) gh() ghcli.Client { return ghcli.Client{Run: e.Run} }

// Refusal is an update that orca-bots will not make, with the command to run instead.
type Refusal struct {
	Msg string
	Fix string
	// Managed says that mise or Homebrew installed the binary, and replaces it. Held says that mise has nothing
	// newer to install for the config that asks for it, as for a release that its minimum_release_age holds back.
	Managed, Held bool
}

func (r *Refusal) Error() string { return r.Msg }

// Exit is the status of a step that has already printed what went wrong.
type Exit struct{ Status int }

func (e *Exit) Error() string { return fmt.Sprintf("exit status %d", e.Status) }

// Due is the answer of a look for a release to install.
type Due struct {
	// Tag is the release that this machine should be at, and Pinned says that the setting update.version
	// names it.
	Tag    string
	Pinned bool
	// Install says that the release differs from the one that runs, in the direction that counts: any other
	// version for a pin, and a later one otherwise.
	Install bool
}

// Check looks for a release to install. A build that is not a release has none, and neither has a machine on
// which the release's binary failed before.
func Check(ctx context.Context, e Env) (Due, error) {
	if !isRelease(e.Version) {
		return Due{}, nil
	}
	s, err := settings.Load(e.Settings, settings.Update)
	if err != nil {
		return Due{}, err
	}
	pin, err := s.Text("update.version")
	if err != nil {
		return Due{}, err
	}
	tag, pinned, err := wanted(ctx, e.gh(), pin)
	if err != nil {
		return Due{}, err
	}
	due := Due{Tag: tag, Pinned: pinned}
	st, err := ReadState(e.Settings)
	if err != nil {
		return Due{}, err
	}
	due.Install = st.installs(tag, pinned, e.Version)
	return due, nil
}

// target returns the path of the binary that runs, through its links, after the refusals that depend on
// where it is: a binary that another tool installed, and a folder that cannot be written. With ask, the
// refusal of a mise install names the command that mise answers, and without it the command that orca-bots
// guesses, which is for a caller that only needs to know that update would refuse.
func (e Env) target(ctx context.Context, ask bool) (string, error) {
	path, err := e.running()
	if err != nil {
		return "", err
	}
	if tool, mc := installedBy(path); tool != "" {
		advice := mc.guess()
		switch {
		case tool == "Homebrew":
			advice = miseAdvice{command: "brew upgrade orca-bots"}
		case ask:
			advice = e.advice(ctx, tool, mc, path)
		}
		return "", &Refusal{Msg: "orca-bots at " + path + " was installed by " + tool, Fix: advice.fix(), Managed: true, Held: advice.held}
	}
	if err := unix.Access(filepath.Dir(path), unix.W_OK); err != nil {
		return "", &Refusal{Msg: "the folder " + filepath.Dir(path) + " cannot be written, so orca-bots cannot be replaced there",
			Fix: "install into a folder of your own: ORCA_BOTS_INSTALL_DIR=\"$HOME/.local/bin\"; export ORCA_BOTS_INSTALL_DIR; " + InstallCommand}
	}
	return path, nil
}

// running returns the path of the binary that runs, through its links.
func (e Env) running() (string, error) {
	executable := e.Executable
	if executable == nil {
		executable = os.Executable
	}
	path, err := executable()
	if err != nil {
		return "", fmt.Errorf("find the running orca-bots: %w", err)
	}
	if path, err = filepath.EvalSymlinks(path); err != nil {
		return "", fmt.Errorf("resolve the running orca-bots: %w", err)
	}
	return path, nil
}

// Result says what Install did.
type Result struct {
	// From and To are the versions before and after. They are equal when nothing was installed.
	From, To string
	// Installed says that the binary was replaced. The new binary has then done the steps that follow.
	Installed bool
	// Replaced says that another update replaced the binary while this one waited for the lock. This one
	// then installed nothing, and the other one did the steps that follow.
	Replaced bool
}

// installLock is the update's lock, in the state folder. It lets one update at a time replace the binary and
// rewrite the bots' automations.
const installLock = "install.lock"

// takeLock takes the update's lock, and waits for it as long as the setting update.lockWaitSeconds gives. Two
// updates keep each other out: the second would install over the first's binary, and keep the first's as the
// way back. again is the command to run once the holder has ended.
func (e Env) takeLock(ctx context.Context, s *settings.Settings, again string) (*lock.Lock, error) {
	wait, err := s.Int("update.lockWaitSeconds")
	if err != nil {
		return nil, err
	}
	every := e.LockEvery
	if every == 0 {
		every = time.Second
	}
	held, err := lock.Wait(ctx, filepath.Join(settings.StateDir(e.Settings), installLock), time.Duration(wait)*time.Second, every, e.Lock)
	if err == nil {
		return held, nil
	}
	var holder *lock.Held
	if errors.As(err, &holder) {
		return nil, &Refusal{Msg: fmt.Sprintf("another update (pid %d, started %s) holds the lock, and this one waited %d seconds for it", holder.Pid, holder.StartedAt, wait),
			Fix: "run `" + again + "` again when that one has ended"}
	}
	var busy *lock.Busy
	if errors.As(err, &busy) {
		return nil, &Refusal{Msg: busy.Reason, Fix: busy.Fix}
	}
	return nil, err
}

// Install installs the release that this machine should be at, when it differs from the one that runs. The
// steps, in order: take the update's lock, look again at what the wait may have changed, download beside the
// binary, make the three checks, run the new binary, keep the present one as orca-bots.previous, put the new
// one in its place, run it there, and start it to do the steps that follow. A release whose binary fails in its
// place is taken out again, and is skipped from then on.
//
// The error is a *Refusal for what update will not do, an *Exit for a step that printed its own lines, and a
// fault otherwise.
func Install(ctx context.Context, e Env) (Result, error) {
	if !isRelease(e.Version) {
		return Result{}, &Refusal{Msg: "this orca-bots is a build from a clone (" + e.Version + "), and update installs a release over a release", Fix: InstallCommand}
	}
	target, err := e.target(ctx, true)
	if err != nil {
		// A binary that mise or Homebrew installed is that tool's to replace. With nothing newer than it, as after
		// that tool installed the release, update is not refused: it does its last step all the same, and brings
		// the plugin and the bots to this binary's release.
		var managed *Refusal
		if errors.As(err, &managed) && managed.Managed {
			// Where mise has nothing newer to install, its command would install nothing, and a refusal that named
			// it would come back after it.
			if managed.Held {
				return Result{From: e.Version, To: e.Version}, nil
			}
			if due, cerr := Check(ctx, e); cerr == nil && !due.Install {
				return Result{From: e.Version, To: e.Version}, nil
			}
		}
		return Result{}, err
	}
	due, err := Check(ctx, e)
	if err != nil {
		return Result{}, err
	}
	result := Result{From: e.Version, To: e.Version}
	if !due.Install {
		return result, nil
	}
	s, err := settings.Load(e.Settings, settings.Update)
	if err != nil {
		return result, err
	}
	mode, err := s.Text("update.attestation")
	if err != nil {
		return result, err
	}
	held, err := e.takeLock(ctx, s, "orca-bots update")
	if err != nil {
		return result, err
	}
	defer func() { _ = held.Release() }()

	// What was true before the wait may not be true after it. Another update that held the lock has put a
	// new binary at this path, or has taken one out and recorded its release as one to skip. Going on would
	// install the same release again, with that release kept as the way back.
	if e.reports(ctx, target, e.Version) != nil {
		result.Replaced = true
		return result, nil
	}
	st, err := ReadState(e.Settings)
	if err != nil {
		return result, err
	}
	if st.bad(due.Tag) {
		return result, nil
	}

	version := versionOf(due.Tag)
	// Beside the binary, so that the rename into place stays inside one file system.
	tmp, err := os.MkdirTemp(filepath.Dir(target), ".orca-bots-update-")
	if err != nil {
		return result, fmt.Errorf("make a folder beside %s: %w", target, err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	archive := filepath.Join(tmp, archiveName(version, e.GOOS, e.GOARCH))
	if err := e.gh().ReleaseDownload(ctx, Repo, due.Tag, []string{filepath.Base(archive), "checksums.txt"}, tmp); err != nil {
		return result, err
	}
	// The first check: the archive is the one that the release lists.
	digest, err := ghcli.Checksum(archive, filepath.Join(tmp, "checksums.txt"))
	if err != nil {
		return result, &Refusal{Msg: due.Tag + " was not installed: " + err.Error(), Fix: "run `orca-bots update` again, and report it at https://" + Repo + "/issues if it fails again"}
	}
	fresh, err := extract(archive, tmp)
	if err != nil {
		return result, err
	}
	if err := sameSigner(ctx, e, fresh, target); err != nil {
		return result, err
	}
	if err := attestation(ctx, e, e.gh(), &st, mode, due.Pinned, due.Tag, archive, digest); err != nil {
		return result, err
	}

	// The new binary runs twice before it replaces anything.
	if err := e.reports(ctx, fresh, version); err != nil {
		return result, &Refusal{Msg: due.Tag + " was not installed: " + err.Error(), Fix: "report it at https://" + Repo + "/issues"}
	}
	// That check has a limit of its own, which the setting update.checkSeconds gives, so it gets more room here.
	check, err := e.Run.Capture(ctx, proc.Cmd{Name: fresh, Args: []string{"update", "--check"}, Limit: 3 * time.Minute})
	if err != nil || (check.Status != 0 && check.Status != 1) {
		return result, &Refusal{Msg: fmt.Sprintf("%s was not installed: its `update --check` failed (%v, status %d)", due.Tag, err, check.Status),
			Fix: "report it at https://" + Repo + "/issues"}
	}

	previous := filepath.Join(filepath.Dir(target), binaryName+".previous")
	if err := copyFile(target, previous); err != nil {
		return result, fmt.Errorf("keep the present binary as %s: %w", previous, err)
	}
	if err := os.Rename(fresh, target); err != nil {
		return result, fmt.Errorf("put the new binary at %s: %w", target, err)
	}
	if err := e.reports(ctx, target, version); err != nil {
		// The way back. The release is skipped from now on, so that the next run does not install it again.
		st.BadTags = append(st.BadTags, due.Tag)
		if werr := WriteState(e.Settings, st); werr != nil {
			e.say("could not record %s as a release to skip: %v", due.Tag, werr)
		}
		if rerr := os.Rename(previous, target); rerr != nil {
			return result, fmt.Errorf("%s failed where it was installed (%v), and the previous binary could not be put back: %w; it is at %s", due.Tag, err, rerr, previous)
		}
		return result, fmt.Errorf("%s failed where it was installed (%v); orca-bots %s is back in its place, and %s is skipped from now on", due.Tag, err, e.Version, due.Tag)
	}
	if err := WriteState(e.Settings, st); err != nil {
		return result, err
	}
	result.To, result.Installed = version, true
	e.say("installed orca-bots %s over %s; the previous binary is %s", version, e.Version, previous)

	// The new binary does the rest, with the new release's text and tag. The lock goes first, because that
	// binary is another process, and it takes the lock again for the steps that need it. The hand-over is
	// this command and nothing else, in every release: an older binary starts a newer one with it, so a
	// later release MUST keep `update --finish` and MUST NOT need anything more from the process that
	// starts it.
	_ = held.Release()
	status, err := e.Run.Pass(ctx, proc.Cmd{Name: target, Args: []string{"update", "--finish"}})
	if err != nil {
		return result, err
	}
	// A status above 128 is the one of a binary that a signal ended, such as an interrupt from the keyboard.
	// That binary printed no line about it, so this one says what was left undone.
	if status > 128 {
		return result, fmt.Errorf("the new binary was stopped by a signal (status %d) before it finished the steps that follow: run `orca-bots update` again, which does them", status)
	}
	if status != 0 {
		return result, &Exit{Status: status}
	}
	return result, nil
}

// reports runs a binary with --version and requires the line that a release of that version prints.
func (e Env) reports(ctx context.Context, binary, version string) error {
	res, err := e.Run.Capture(ctx, proc.Cmd{Name: binary, Args: []string{"--version"}})
	if err != nil {
		return fmt.Errorf("`%s --version` failed: %w", filepath.Base(binary), err)
	}
	if res.Status != 0 {
		return fmt.Errorf("`%s --version` exited with status %d", filepath.Base(binary), res.Status)
	}
	if got, want := strings.TrimSpace(string(res.Stdout)), binaryName+" "+version; got != want {
		return fmt.Errorf("`%s --version` printed %q, want %q", filepath.Base(binary), got, want)
	}
	return nil
}

// copyFile copies a file with its mode, through a temporary file, so that the copy is whole or not there.
func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.CreateTemp(filepath.Dir(to), ".orca-bots-previous-")
	if err != nil {
		return err
	}
	_, cerr := io.Copy(out, in)
	if err := out.Chmod(info.Mode().Perm()); cerr == nil {
		cerr = err
	}
	if err := out.Close(); cerr == nil {
		cerr = err
	}
	if cerr == nil {
		cerr = os.Rename(out.Name(), to)
	}
	if cerr != nil {
		_ = os.Remove(out.Name())
	}
	return cerr
}
