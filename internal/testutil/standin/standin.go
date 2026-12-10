// Package standin gives a test small programs that stand in for the ones orca-bots calls, such as gh, orca and gadfly.
// Each is an sh script in a temporary folder that the test puts first on PATH. git is never stood in for: a test
// that needs git runs the real one in a temporary repository.
package standin

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// Answer is what a stand-in does for one call.
type Answer struct {
	// When holds the arguments that the call must start with. An empty list matches every call.
	When []string
	// Stdout and Stderr are printed as they are.
	Stdout string
	Stderr string
	// Status is the exit status.
	Status int
	// Run is sh text that the stand-in runs after it has printed, with the call's arguments as "$@". When Status is
	// 0, the status of this text becomes the stand-in's own.
	Run string
}

// Dir is the folder that holds a test's stand-ins.
type Dir struct {
	t    *testing.T
	path string
	n    map[string]int
}

// New makes the folder and puts it first on PATH for the length of the test. It also empties GH_HOST, as Only
// does: the variable names the host that gh uses, so one that is set on the machine that runs the tests would
// change what orca-bots reads from a stand-in gh.
func New(t *testing.T) *Dir {
	t.Helper()
	d := &Dir{t: t, path: t.TempDir(), n: map[string]int{}}
	t.Setenv("PATH", d.path+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GH_HOST", "")
	return d
}

// first is the PATH of the test process when it started, before any test changed it.
var first = os.Getenv("PATH")

// Only makes the folder the whole of PATH, so that a program with no stand-in is missing. Keep names the real
// programs that stay reachable, each through a link in the folder.
func Only(t *testing.T, keep ...string) *Dir {
	t.Helper()
	// A kept program is looked for on the PATH that the test process started with. An earlier call in the
	// same test made its own folder the whole of PATH, and that folder holds only what that call kept.
	t.Setenv("PATH", first)
	paths := make([]string, len(keep))
	for i, name := range keep {
		p, err := exec.LookPath(name)
		if err != nil {
			t.Fatalf("standin: the real %s is not on PATH: %v", name, err)
		}
		// The link points at the program itself, and never at another link to it.
		if real, err := filepath.EvalSymlinks(p); err == nil {
			p = real
		}
		paths[i] = p
	}
	d := &Dir{t: t, path: t.TempDir(), n: map[string]int{}}
	for i, name := range keep {
		if err := os.Symlink(paths[i], filepath.Join(d.path, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", d.path)
	t.Setenv("GH_HOST", "")
	return d
}

// Path returns the folder.
func (d *Dir) Path() string { return d.path }

// Add writes the stand-in for a program, or gives an existing one more answers. For each call the stand-in takes
// the first answer that matches and that no earlier call took. When every matching answer was taken, it repeats
// the last one. A call that matches no answer prints a line on stderr and exits 97.
func (d *Dir) Add(name string, answers ...Answer) {
	d.t.Helper()
	if name == "git" {
		d.t.Fatal("standin: git is never stood in for")
	}
	state := filepath.Join(d.path, ".standin", name)
	if err := os.MkdirAll(filepath.Join(state, "calls"), 0o700); err != nil {
		d.t.Fatal(err)
	}
	for _, a := range answers {
		d.n[name]++
		base := filepath.Join(state, "a"+strconv.Itoa(d.n[name]))
		d.write(base+".when", key(a.When))
		d.write(base+".out", a.Stdout)
		d.write(base+".err", a.Stderr)
		d.write(base+".status", strconv.Itoa(a.Status)+"\n")
		if a.Run != "" {
			d.write(base+".run", a.Run)
		}
	}
	d.write(filepath.Join(state, "count"), strconv.Itoa(d.n[name])+"\n")
	script := strings.ReplaceAll(program, "@STATE@", quote(state))
	script = strings.ReplaceAll(script, "@NAME@", quote(name))
	if err := os.WriteFile(filepath.Join(d.path, name), []byte(script), 0o700); err != nil {
		d.t.Fatal(err)
	}
}

// Calls returns the arguments of each call to a program, in the order that the calls were made. Two calls at
// one time can get one number, and are then both returned, in no order that means anything.
func (d *Dir) Calls(name string) [][]string {
	d.t.Helper()
	dir := filepath.Join(d.path, ".standin", name, "calls")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		d.t.Fatal(err)
	}
	// A record is named by its call's number and its process's id: <number>.<pid>.
	type record struct {
		number, pid int
		name        string
	}
	var records []record
	for _, e := range entries {
		number, pid, isRecord := strings.Cut(e.Name(), ".")
		n, nErr := strconv.Atoi(number)
		p, pErr := strconv.Atoi(pid)
		if isRecord && nErr == nil && pErr == nil {
			records = append(records, record{n, p, e.Name()})
		}
	}
	sort.Slice(records, func(a, b int) bool {
		if records[a].number != records[b].number {
			return records[a].number < records[b].number
		}
		return records[a].pid < records[b].pid
	})
	calls := make([][]string, 0, len(records))
	for _, r := range records {
		b, err := os.ReadFile(filepath.Join(dir, r.name))
		if err != nil {
			d.t.Fatal(err)
		}
		args := []string{}
		if len(b) > 0 {
			args = strings.Split(string(bytes.TrimSuffix(b, []byte{0})), "\x00")
		}
		calls = append(calls, args)
	}
	return calls
}

func (d *Dir) write(path, text string) {
	d.t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		d.t.Fatal(err)
	}
}

// key joins arguments with a separator that no argument of a test holds, so that one string compare matches a
// whole list.
func key(args []string) string {
	var b strings.Builder
	for _, a := range args {
		b.WriteString(a)
		b.WriteByte(0x1f)
	}
	return b.String()
}

// quote wraps a value in single quotes for sh.
func quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// program is the text of every stand-in. It names its tools by full path, because a test can make the stand-ins'
// folder the whole of PATH.
var program = fmt.Sprintf(`#!/bin/sh
d=@STATE@
name=@NAME@
sep=$(printf '\037')

# One call at a time takes a number and an answer.
until /bin/mkdir "$d/lock" 2>/dev/null; do :; done
n=0
[ -f "$d/n" ] && read -r n < "$d/n"
n=$((n + 1))
echo "$n" > "$d/n"
# The record's name holds this process's id beside the number, so that two calls which got one number
# are two records. That has happened on the Linux of CI, with two calls at one time.
for a in "$@"; do printf '%%s\0' "$a"; done > "$d/calls/$n.$$"

key=
for a in "$@"; do key="$key$a$sep"; done
read -r count < "$d/count"
pick=
last=
i=1
while [ "$i" -le "$count" ]; do
  when=$(/bin/cat "$d/a$i.when")
  case "$key" in
    "$when"*)
      last=$i
      if [ -z "$pick" ] && [ ! -e "$d/a$i.used" ]; then
        pick=$i
        : > "$d/a$i.used"
      fi
      ;;
  esac
  i=$((i + 1))
done
[ -z "$pick" ] && pick=$last
/bin/rmdir "$d/lock"

if [ -z "$pick" ]; then
  echo "standin: no answer for $name $*" >&2
  exit %d
fi
/bin/cat "$d/a$pick.out"
/bin/cat "$d/a$pick.err" >&2
read -r status < "$d/a$pick.status"
if [ -f "$d/a$pick.run" ]; then
  /bin/sh "$d/a$pick.run" "$@"
  ran=$?
  [ "$status" -eq 0 ] && status=$ran
fi
exit "$status"
`, NoAnswer)

// NoAnswer is the status of a stand-in that was called with arguments that no answer matches.
const NoAnswer = 97
