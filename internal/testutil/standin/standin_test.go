package standin

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func run(t *testing.T, name string, args ...string) (stdout, stderr string, status int) {
	t.Helper()
	cmd := exec.Command(name, args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if exit, ok := err.(*exec.ExitError); ok {
		status = exit.ExitCode()
	} else if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return out.String(), errb.String(), status
}

func TestAStandInAnswersByItsArguments(t *testing.T) {
	d := New(t)
	d.Add("gh",
		Answer{When: []string{"auth", "status"}, Stdout: "logged in\n"},
		Answer{When: []string{"api"}, Stderr: "no network\n", Status: 4},
	)
	if out, _, status := run(t, "gh", "auth", "status", "--json", "hosts"); out != "logged in\n" || status != 0 {
		t.Errorf("auth status: out %q, status %d", out, status)
	}
	if _, errOut, status := run(t, "gh", "api", "user"); errOut != "no network\n" || status != 4 {
		t.Errorf("api: stderr %q, status %d", errOut, status)
	}
	if _, errOut, status := run(t, "gh", "pr", "view"); status != NoAnswer || errOut != "standin: no answer for gh pr view\n" {
		t.Errorf("no answer: stderr %q, status %d", errOut, status)
	}
}

func TestAnswersForTheSameCallAreGivenInTurn(t *testing.T) {
	d := New(t)
	d.Add("orca",
		Answer{When: []string{"status"}, Stdout: "first\n"},
		Answer{When: []string{"status"}, Stdout: "second\n"},
	)
	var got []string
	for range 3 {
		out, _, _ := run(t, "orca", "status")
		got = append(got, out)
	}
	if want := []string{"first\n", "second\n", "second\n"}; !reflect.DeepEqual(got, want) {
		t.Errorf("answers = %q, want %q", got, want)
	}
}

func TestAStandInRecordsItsCalls(t *testing.T) {
	d := New(t)
	d.Add("loupe", Answer{})
	hostile := []string{"two words", "line\nbreak", "$(id)", "quote'd", ""}
	run(t, "loupe", hostile...)
	run(t, "loupe")
	run(t, "loupe", "--version")
	want := [][]string{hostile, {}, {"--version"}}
	if got := d.Calls("loupe"); !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}
	if got := d.Calls("gh"); got != nil {
		t.Errorf("calls of a program with no stand-in = %q", got)
	}
}

func TestAStandInCanRunACommandOfItsOwn(t *testing.T) {
	d := New(t)
	made := filepath.Join(t.TempDir(), "made")
	d.Add("orca", Answer{When: []string{"worktree", "create"}, Stdout: "{}\n", Run: `mkdir "$3"`})
	if out, _, status := run(t, "orca", "worktree", "create", made); out != "{}\n" || status != 0 {
		t.Errorf("out %q, status %d", out, status)
	}
	if info, err := os.Stat(made); err != nil || !info.IsDir() {
		t.Errorf("the stand-in's own command did not run: %v", err)
	}
	// The command's failure is the stand-in's status.
	if _, _, status := run(t, "orca", "worktree", "create", made); status == 0 {
		t.Error("a failed command of its own left the status at 0")
	}
}

func TestAddGivesAnExistingStandInMoreAnswers(t *testing.T) {
	d := New(t)
	d.Add("gh", Answer{When: []string{"one"}, Stdout: "1\n"})
	d.Add("gh", Answer{When: []string{"two"}, Stdout: "2\n"})
	if out, _, _ := run(t, "gh", "one"); out != "1\n" {
		t.Errorf("one = %q", out)
	}
	if out, _, _ := run(t, "gh", "two"); out != "2\n" {
		t.Errorf("two = %q", out)
	}
}

func TestOnlyLeavesOtherProgramsMissing(t *testing.T) {
	d := Only(t, "git")
	d.Add("gh", Answer{Stdout: "ok\n"})
	if out, _, _ := run(t, "gh"); out != "ok\n" {
		t.Errorf("gh = %q", out)
	}
	if _, err := exec.LookPath("node"); err == nil {
		t.Error("node is still on PATH")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Errorf("the kept git is missing: %v", err)
	}
	if out, _, status := run(t, "git", "--version"); status != 0 || out == "" {
		t.Errorf("the kept git does not run: %q, status %d", out, status)
	}
}

func TestOnlyCanBeCalledManyTimesInOneTest(t *testing.T) {
	// Each call looks for the kept program on the PATH that the test started with. Found through the folder
	// of the call before it, the link would point at a link, and that chain runs out of levels.
	for i := range 40 {
		Only(t, "git")
		if out, _, status := run(t, "git", "--version"); status != 0 || out == "" {
			t.Fatalf("call %d: the kept git does not run: %q, status %d", i, out, status)
		}
	}
	// A later call can keep a program that an earlier one did not.
	Only(t)
	if _, err := exec.LookPath("git"); err == nil {
		t.Fatal("git is on PATH after a call that kept nothing")
	}
	Only(t, "git", "sh")
	if out, _, status := run(t, "git", "--version"); status != 0 || out == "" {
		t.Errorf("git was not found again: %q, status %d", out, status)
	}
}

func TestTwoCallsThatGotOneNumberAreBothKept(t *testing.T) {
	// On the Linux of CI, two calls at one time have got one number, and the record of the second took the
	// place of the first. Here the counter is taken away between two calls, so the second gets the first
	// one's number again. Each record is named by its process too, so both are there.
	d := New(t)
	d.Add("gh", Answer{Stdout: "ok\n"})
	run(t, "gh", "pr", "view", "7")
	if err := os.Remove(filepath.Join(d.Path(), ".standin", "gh", "n")); err != nil {
		t.Fatal(err)
	}
	run(t, "gh", "pr", "view", "8")
	got := map[string]bool{}
	for _, call := range d.Calls("gh") {
		got[call[len(call)-1]] = true
	}
	if len(got) != 2 || !got["7"] || !got["8"] {
		t.Errorf("the calls = %q, want both", d.Calls("gh"))
	}
}
