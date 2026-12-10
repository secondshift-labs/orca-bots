package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/secondshift-labs/orca-bots/internal/bots"
	"github.com/secondshift-labs/orca-bots/internal/orca"
	"github.com/secondshift-labs/orca-bots/internal/testutil/standin"
)

// doctor, against stand-ins alone: no test asks the real Orca or the real gadfly.

// schemaOf is what `orca agent-context --json` prints for an Orca that has each command and flag of uses.
func schemaOf(t *testing.T, uses []orca.Use) string {
	t.Helper()
	type command struct {
		Command string   `json:"command"`
		Path    []string `json:"path"`
		Flags   []string `json:"flags"`
	}
	byName := map[string]*command{}
	var commands []*command
	for _, u := range uses {
		c, there := byName[u.Command]
		if !there {
			c = &command{Command: u.Command, Path: strings.Fields(u.Command), Flags: []string{"help"}}
			byName[u.Command] = c
			commands = append(commands, c)
		}
		c.Flags = append(c.Flags, u.Flags...)
	}
	b, err := json.Marshal(map[string]any{"schemaVersion": 1, "commandCount": len(commands), "commands": commands})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// everyUse is each command and flag that orca-bots and its bots' steps use.
func everyUse() []orca.Use {
	uses := append([]orca.Use{}, orca.Uses...)
	for _, s := range bots.All() {
		uses = append(uses, s.StepUses...)
	}
	return uses
}

// answers of a machine's stand-ins, by the call that they answer. A stand-in gives the answers of one call in
// turn, so a test that wants another answer gives it in place of the whole machine's.
type answersOf map[string]standin.Answer

// wholeMachine is a machine where every check passes: a running Orca that has every command, a gadfly whose
// own doctor finds nothing, and pi with the plugin at this release. other replaces some of those answers.
func wholeMachine(t *testing.T, other answersOf) (Deps, *standin.Dir) {
	t.Helper()
	m := newMachine(t).noOrca()
	m.deps.Version = "0.5.0"
	given := answersOf{
		"orca status":        {When: []string{"status"}, Stdout: `{"ok":true,"result":{"app":{"running":true},"runtime":{"state":"ready","reachable":true}}}`},
		"orca agent-context": {When: []string{"agent-context"}, Stdout: schemaOf(t, everyUse())},
		"gadfly --version":   {When: []string{"--version"}, Stdout: "gadfly 4.2.0\n"},
		"gadfly doctor --for gadfly-review-batch": {When: []string{"doctor", "--for", "gadfly-review-batch"}, Stdout: "ok    gh  gh is on PATH\n"},
		"gadfly settings --format json":           {When: []string{"settings", "--format", "json"}, Stdout: "{}\n"},
		"pi list":                                 {When: []string{"list"}, Stdout: "  git:github.com/secondshift-labs/orca-bots@v0.5.0\n"},
	}
	for call, answer := range other {
		given[call] = answer
	}
	for call, answer := range given {
		program, _, _ := strings.Cut(call, " ")
		m.d.Add(program, answer)
	}
	return m.deps, m.d
}

func TestDoctorExitsZeroWithNoGap(t *testing.T) {
	deps, _ := wholeMachine(t, nil)
	out, errOut, status := orcaBots(t, deps, "doctor")
	want := `ok    orca                         orca is on PATH
ok    orca-runtime                 Orca's runtime is reachable
ok    orca-schema                  Orca has the commands and flags that orca-bots uses
ok    plugin-version               the orca-bots plugin in each harness is at this binary's version (pi)
ok    gadfly-review/gadfly         gadfly is on PATH and runs (gadfly 4.2.0)
ok    gadfly-review/gadfly-doctor  gadfly has what the sweep of gadfly-review-batch needs
`
	if out != want || errOut != "" || status != 0 {
		t.Errorf("status %d, stderr %q, out:\n%s\nwant:\n%s", status, errOut, out, want)
	}
}

func TestDoctorPrintsEachGapWithItsTwoLinesAndExitsOne(t *testing.T) {
	// No Orca, no gadfly and no harness: each gap has its error and its fix, and a row that needs one that
	// failed is skipped.
	m := newMachine(t).noOrca()
	m.deps.Version = "0.5.0"
	out, errOut, status := orcaBots(t, m.deps, "doctor")
	want := `gap   orca                  orca is on PATH
error: orca is not on PATH
fix: install Orca and put its CLI on PATH
skip  orca-schema           Orca has the commands and flags that orca-bots uses (needs orca-runtime)
gap   plugin-version        the orca-bots plugin in each harness is at this binary's version
error: no harness on PATH has the orca-bots plugin
fix: orca-bots update --plugins
gap   gadfly-review/gadfly  gadfly is on PATH and runs
error: the gadfly command is not on PATH, or does not run: the bot's steps and prechecks call it
fix: curl -fsSL https://secondshift-labs.github.io/gadfly/install.sh | sh
`
	if out != want || errOut != "" || status != 1 {
		t.Errorf("status %d, stderr %q, out:\n%s\nwant:\n%s", status, errOut, out, want)
	}
}

func TestDoctorNamesWhatOrcaAndGadflyLack(t *testing.T) {
	// This Orca took away a command that the bot's steps tell it to run, and a flag that orca-bots passes.
	var uses []orca.Use
	for _, u := range everyUse() {
		switch u.Command {
		case "orchestration worker-start":
			continue
		case "automations runs":
			u.Flags = []string{"id", "json"}
		}
		uses = append(uses, u)
	}
	// gadfly's own doctor finds a gap of the sweep, and pi has an older plugin.
	deps, _ := wholeMachine(t, answersOf{
		"orca agent-context": {When: []string{"agent-context"}, Stdout: schemaOf(t, uses)},
		"gadfly doctor --for gadfly-review-batch": {When: []string{"doctor", "--for", "gadfly-review-batch"},
			Stdout: "ok    gh      gh is on PATH\ngap   loupe   loupe is on PATH\nerror: loupe is not on PATH\n", Status: 1},
		"pi list": {When: []string{"list"}, Stdout: "  git:github.com/secondshift-labs/orca-bots@v0.4.0\n"},
	})
	out, _, status := orcaBots(t, deps, "doctor")
	for _, want := range []string{
		"error: this Orca does not have orca automations runs --limit, orca orchestration worker-start\nfix: update Orca, and update orca-bots where Orca is current\n",
		"error: the orca-bots plugin is not at 0.5.0: pi has 0.4.0\nfix: orca-bots update --plugins\n",
		"error: `gadfly doctor --for gadfly-review-batch` found what the sweep lacks: loupe   loupe is on PATH\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the output lacks %q:\n%s", want, out)
		}
	}
	if status != 1 {
		t.Errorf("status %d, want 1", status)
	}
}

func TestDoctorForOneBotLeavesOutThePlugin(t *testing.T) {
	deps, d := wholeMachine(t, nil)
	out, _, status := orcaBots(t, deps, "doctor", "--for", "gadfly-review")
	if status != 0 || strings.Contains(out, "plugin-version") || !strings.Contains(out, "gadfly-review/gadfly ") || !strings.HasPrefix(out, "ok    orca ") {
		t.Errorf("status %d, out:\n%s", status, out)
	}
	if calls := d.Calls("pi"); len(calls) != 0 {
		t.Errorf("pi was asked %q", calls)
	}
	// A build that is no release skips the plugin's row: it has no tag to compare with.
	deps.Version = "dev"
	if out, _, status := orcaBots(t, deps, "doctor"); status != 0 || !strings.Contains(out, "skip  plugin-version               the orca-bots plugin in each harness is at this binary's version (this build is not a release)\n") {
		t.Errorf("a build from a clone: status %d, out:\n%s", status, out)
	}
}

func TestDoctorSaysWhenOrcasRuntimeIsDown(t *testing.T) {
	deps, _ := wholeMachine(t, answersOf{
		"orca status": {When: []string{"status"}, Stdout: `{"ok":false,"error":{"code":"runtime_unavailable","message":"Orca is not running"}}`, Status: 1},
	})
	out, _, status := orcaBots(t, deps, "doctor")
	if status != 1 || !strings.Contains(out, "gap   orca-runtime                 Orca's runtime is reachable\nerror: Orca's runtime did not answer: Orca is not running\nfix: orca open\n") ||
		!strings.Contains(out, "skip  orca-schema ") {
		t.Errorf("status %d, out:\n%s", status, out)
	}
}
