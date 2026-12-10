package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/secondshift-labs/orca-bots/internal/bot"
	"github.com/secondshift-labs/orca-bots/internal/bots/gadflyreview"
	"github.com/secondshift-labs/orca-bots/internal/testutil/standin"
)

// The commands of each bot, as gadfly's tests of `gadfly bot` test them. The tests of each operation against a
// stand-in Orca are the bot's own, in its package. Here PATH holds the stand-ins alone: no test asks the real
// Orca, which holds the owner's own bot, or the real gadfly.

// botMachine is a home folder whose PATH holds the stand-ins alone, and an orca-bots at a fixed path.
func botMachine(t *testing.T) (Deps, *standin.Dir) {
	t.Helper()
	m := newMachine(t).noOrca()
	m.deps.Version = "0.5.0"
	return m.deps, m.d
}

// botOrca gives a stand-in Orca the bot of the settings' name, with these automations.
func botOrca(d *standin.Dir, automations string) {
	d.Add("orca",
		standin.Answer{When: []string{"bot", "list"}, Stdout: `{"ok":true,"result":{"bots":[{"id":"bot-1","name":"Gadfly Reviewer","paused":false}]}}` + "\n"},
		standin.Answer{When: []string{"automations", "list"}, Stdout: `{"ok":true,"result":{"automations":[` + automations + `]}}` + "\n"},
		standin.Answer{When: []string{"automations", "edit"}, Stdout: `{"ok":true,"result":{}}` + "\n"},
	)
}

// botAutomation is the sweep's automation of that bot, with a prompt and a precheck.
func botAutomation(prompt, precheck string) string {
	return `{"id":"auto-1","name":"gadfly review sweep","prompt":"` + prompt + `","precheck":{"command":"` + precheck + `","timeoutSeconds":60},"bot":{"botId":"bot-1"},"rrule":"0 9-17 * * 1-5","enabled":true}`
}

const (
	sweepPrompt = "Run `/opt/orca-bots/bin/orca-bots gadfly-review print sweep` and follow what it prints."
	sweepCheck  = "/opt/orca-bots/bin/orca-bots gadfly-review precheck sweep --seconds 60"
)

func TestBotPrintGivesAnAutomationsSteps(t *testing.T) {
	deps, d := botMachine(t)
	writeSettings(t, deps, `{"gadfly-review": {"project": "reviews"}}`)
	out, errOut, status := orcaBots(t, deps, "gadfly-review", "print", "sweep")
	if status != 0 || errOut != "" || !strings.Contains(out, "the project `reviews`") || !strings.Contains(out, "orca orchestration worker-start") {
		t.Errorf("status %d, stderr %q\n%s", status, errOut, out)
	}
	// The daily text names gadfly by the word that a shell finds, and this orca-bots by its full path.
	if out, _, status = orcaBots(t, deps, "gadfly-review", "print", "daily"); status != 0 ||
		!strings.HasPrefix(out, "Run `gadfly update` for your owner, and then `/opt/orca-bots/bin/orca-bots update`") {
		t.Errorf("status %d\n%s", status, out)
	}
	if out, _, status = orcaBots(t, deps, "gadfly-review", "print", "setup"); status != 0 || !strings.HasPrefix(out, "# Make the bot for gadfly's review sweep\n") {
		t.Errorf("status %d\n%s", status, out)
	}
	// It starts no program: a bot reads it at every run.
	for _, program := range []string{"orca", "gh", "git", "gadfly"} {
		if calls := d.Calls(program); len(calls) != 0 {
			t.Errorf("print called %s: %q", program, calls)
		}
	}
	for _, args := range [][]string{{"gadfly-review", "print"}, {"gadfly-review", "print", "hourly"}, {"gadfly-review", "print", "sweep", "daily"}} {
		if out, errOut, status := orcaBots(t, deps, args...); status != 2 || out != "" || errOut != "error: gadfly-review print takes the name of one text: sweep, daily, setup\n" {
			t.Errorf("orca-bots %q: status %d, stdout %q, stderr %q", args, status, out, errOut)
		}
	}
	// The command alone shows its help, and a word that names none of its commands is a usage error.
	if out, _, status := orcaBots(t, deps, "gadfly-review"); status != 0 || !strings.Contains(out, "Usage: orca-bots gadfly-review <command> [options]\n") {
		t.Errorf("orca-bots gadfly-review: status %d\n%s", status, out)
	}
	if _, _, status := orcaBots(t, deps, "gadfly-review", "start"); status != 2 {
		t.Errorf("orca-bots gadfly-review start: status %d, want 2", status)
	}
}

func TestBotImageWritesTheImageToAFileAndRefusesOneThatIsThere(t *testing.T) {
	// It asks nothing of Orca: with no program on PATH it still writes the file.
	deps, _ := botMachine(t)
	file := filepath.Join(t.TempDir(), "gadfly-reviewer.png")
	out, errOut, status := orcaBots(t, deps, "gadfly-review", "image", file)
	if want := "wrote " + file + "\nchoose it as the bot's image in Orca\n"; status != 0 || errOut != "" || out != want {
		t.Errorf("status %d, stderr %q, stdout %q, want %q", status, errOut, out, want)
	}
	if b, err := os.ReadFile(file); err != nil || !strings.HasPrefix(string(b), "\x89PNG\r\n") {
		t.Errorf("the file is no PNG: %d bytes, %v", len(b), err)
	}
	// A second run leaves the file as it is, and says so.
	if out, errOut, status := orcaBots(t, deps, "gadfly-review", "image", file); status != 1 || out != "" ||
		errOut != "error: "+file+" is already there, and is left as it is\nfix: give the name of a file that is not there yet\n" {
		t.Errorf("a file that is there: status %d, stdout %q, stderr %q", status, out, errOut)
	}
	for _, args := range [][]string{{"gadfly-review", "image"}, {"gadfly-review", "image", "a.png", "b.png"}} {
		if _, errOut, status := orcaBots(t, deps, args...); status != 2 || errOut != "error: gadfly-review image takes the file to write, such as gadfly-reviewer.png\n" {
			t.Errorf("orca-bots %q: status %d, stderr %q", args, status, errOut)
		}
	}
}

func TestBotSetupWithNoBotExitsOneAndSaysHowToMakeOne(t *testing.T) {
	deps, d := botMachine(t)
	d.Add("orca", standin.Answer{When: []string{"bot", "list"}, Stdout: `{"ok":true,"result":{"bots":[]}}` + "\n"})
	out, errOut, status := orcaBots(t, deps, "gadfly-review", "setup")
	if status != 1 || !strings.HasPrefix(out, "# Make the bot for gadfly's review sweep\n") ||
		errOut != "error: Orca has no bot named \"Gadfly Reviewer\"\nfix: make it as the steps above say, and run `orca-bots gadfly-review setup` again\n" {
		t.Errorf("status %d, stderr %q\n%s", status, errOut, out)
	}
	// So does a status with no bot, and with no Orca at all both are a refusal that names Orca.
	if _, errOut, status := orcaBots(t, deps, "gadfly-review", "status"); status != 1 || !strings.Contains(errOut, "fix: `orca-bots gadfly-review print setup` says how to make it\n") {
		t.Errorf("status: status %d, stderr %q", status, errOut)
	}
	standin.Only(t)
	if _, errOut, status := orcaBots(t, deps, "gadfly-review", "status"); status != 1 || !strings.HasPrefix(errOut, "error: Orca does not answer: ") {
		t.Errorf("status with no Orca: status %d, stderr %q", status, errOut)
	}
	// An update of a machine with no Orca has nothing to do, and reports no failure. It does not say that
	// the automations are current: it looked at none.
	if out, errOut, status := orcaBots(t, deps, "gadfly-review", "update"); status != 0 || errOut != "" || !strings.HasPrefix(out, "nothing was updated: Orca does not answer (") || strings.Contains(out, "current") {
		t.Errorf("update with no Orca: status %d, stdout %q, stderr %q", status, out, errOut)
	}
}

func TestBotUpdateSaysWhatItFound(t *testing.T) {
	deps, d := botMachine(t)
	// The automation is there and both of its strings are this orca-bots': it is current, and that is said.
	botOrca(d, botAutomation(sweepPrompt, sweepCheck))
	if out, errOut, status := orcaBots(t, deps, "gadfly-review", "update"); status != 0 || errOut != "" || out != "the bot's automations are current\n" {
		t.Errorf("current: status %d, stdout %q, stderr %q", status, out, errOut)
	}
	// The bot has another name than the setting's. Nothing was compared, so nothing is called current.
	deps, d = botMachine(t)
	d.Add("orca", standin.Answer{When: []string{"bot", "list"}, Stdout: `{"ok":true,"result":{"bots":[{"id":"bot-1","name":"My Reviewer","paused":false}]}}` + "\n"})
	if out, errOut, status := orcaBots(t, deps, "gadfly-review", "update"); status != 0 || errOut != "" ||
		out != "nothing was updated: Orca has no bot named \"Gadfly Reviewer\", which is the name of the setting gadfly-review.name\n" {
		t.Errorf("a bot of another name: status %d, stdout %q, stderr %q", status, out, errOut)
	}
	// The bot is there, and has no automation of either name.
	deps, d = botMachine(t)
	botOrca(d, "")
	if out, errOut, status := orcaBots(t, deps, "gadfly-review", "update"); status != 0 || errOut != "" || !strings.HasPrefix(out, "nothing was updated: the bot \"Gadfly Reviewer\" has no automation named ") {
		t.Errorf("no automation: status %d, stdout %q, stderr %q", status, out, errOut)
	}
	// One that it rewrote gets its lines, and no line that says "current".
	deps, d = botMachine(t)
	botOrca(d, botAutomation("an older sentence", sweepCheck))
	if out, errOut, status := orcaBots(t, deps, "gadfly-review", "update"); status != 0 || errOut != "" || out != "updated the automation gadfly review sweep\n  its prompt was: an older sentence\n" {
		t.Errorf("rewritten: status %d, stdout %q, stderr %q", status, out, errOut)
	}
}

// managed gives orca-bots a state for the gadfly review bot, as its first setup or update leaves it.
func managed(t *testing.T, deps Deps) {
	t.Helper()
	if err := bot.WriteState(gadflyreview.Spec(), deps.settingsEnv(), bot.NewState()); err != nil {
		t.Fatal(err)
	}
}

// The last step of `orca-bots update` runs on its own, in the background too. It brings only the bots that
// orca-bots set up to the new binary: a bot that gadfly still manages would otherwise be taken over by an
// update that nobody asked for.
func TestUpdateLeavesABotThatOrcaBotsDidNotSetUp(t *testing.T) {
	deps, d, _ := updateMachine(t, "0.5.0", "0.5.0")
	// gadfly's record of the bot, and a gadfly that still has gadfly bot.
	record := filepath.Join(deps.Home, ".local", "state", "gadfly", "bot.json")
	if err := os.MkdirAll(filepath.Dir(record), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(record, []byte(`{"version":1,"bot":"Gadfly Reviewer","automations":{"sweep":"auto-1"},"tools":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	d.Add("gadfly",
		standin.Answer{When: []string{"settings", "--format", "json"}, Stdout: "{}\n"},
		standin.Answer{When: []string{"bot", "print", "sweep"}, Stdout: "Start one Orca worker.\n"},
	)
	botOrca(d, botAutomation("Run `/opt/gadfly/bin/gadfly bot print sweep` and follow what it prints.", "/opt/gadfly/bin/gadfly sweep --check"))
	for _, args := range [][]string{{"update"}, {"update", "--finish"}} {
		out, errOut, status := orcaBots(t, deps, args...)
		if status != 0 || errOut != "" || strings.Contains(out, "gadfly-review") || len(d.Calls("orca")) != 0 || len(d.Calls("gadfly")) != 0 {
			t.Errorf("%q: status %d, stderr %q, orca asked %q, gadfly asked %q\n%s", args, status, errOut, d.Calls("orca"), d.Calls("gadfly"), out)
		}
		if _, found, _ := bot.ReadState(gadflyreview.Spec(), deps.settingsEnv()); found {
			t.Errorf("%q took over gadfly's record", args)
		}
	}
}

// gadfly's own update warns and goes on when its flavor cannot be read: the binary and the plugin did install,
// and the fault is in gadfly's settings. orca-bots' does too. It still skips the bot's step, so that no built-in
// value takes the place of the flavor's, and says why with the fix, which the daily run reports.
func TestUpdateWarnsAndGoesOnPastDefaultsThatCannotBeRead(t *testing.T) {
	for _, args := range [][]string{{"update"}, {"update", "--finish"}} {
		deps, d, target := updateMachine(t, "0.5.0", "0.5.0")
		managed(t, deps)
		d.Add("gadfly", standin.Answer{When: []string{"settings", "--format", "json"}, Stderr: "error: the flavor acme is not there\n", Status: 3})
		botOrca(d, botAutomation("an older sentence", target+" gadfly-review precheck sweep --seconds 60"))
		out, errOut, status := orcaBots(t, deps, args...)
		want := "warning: the automations of gadfly-review were not looked at, because its defaults cannot be read: " +
			"gadfly's settings, which give this bot's defaults, cannot be read: `gadfly settings --format json` exited with status 3: error: the flavor acme is not there\n" +
			"fix: run `gadfly settings`, which says what is wrong\n"
		if status != 0 || errOut != want || len(d.Calls("orca")) != 0 {
			t.Errorf("%q: status %d, stderr %q, orca asked %q\n%s", args, status, errOut, d.Calls("orca"), out)
		}
	}

	// In the background, the step records the bot, and a later command says so.
	deps, d, _ := lookMachine(t, "0.4.0", "0.5.0", "")
	if _, _, status := orcaBots(t, deps, "bots"); status != 0 {
		t.Fatalf("the command that starts the update: status %d", status)
	}
	deps.Version = "0.5.0"
	managed(t, deps)
	d.Add("gadfly", standin.Answer{When: []string{"settings", "--format", "json"}, Stderr: "error: the flavor acme is not there\n", Status: 3})
	if _, _, status := orcaBots(t, deps, "update", "--finish"); status != 0 {
		t.Fatalf("the background finish: status %d", status)
	}
	deps.StderrIsTerminal = onTerminal
	if _, errOut, _ := orcaBots(t, deps, "bots"); !strings.Contains(errOut, "notice: orca-bots updated itself from 0.4.0 to 0.5.0, but did not look at the automations of gadfly-review, whose defaults cannot be read; run `orca-bots gadfly-review status`, which says why") {
		t.Errorf("the next command: stderr %q", errOut)
	}
}

func TestUpdateEndsWithEachBotsUpdate(t *testing.T) {
	edits := func(d *standin.Dir) (n int) {
		for _, call := range d.Calls("orca") {
			if len(call) > 1 && call[0] == "automations" && call[1] == "edit" {
				n++
			}
		}
		return n
	}
	// The automations name the binary at the path that the update installs to.
	prompt := func(target string) string {
		return "Run `" + target + " gadfly-review print sweep` and follow what it prints."
	}
	// With nothing newer, the update does the steps that follow itself: the plugin, and then each bot that
	// orca-bots set up.
	deps, d, target := updateMachine(t, "0.5.0", "0.5.0")
	managed(t, deps)
	botOrca(d, botAutomation("an older sentence", target+" gadfly-review precheck sweep --seconds 60"))
	out, errOut, status := orcaBots(t, deps, "update")
	want := "updated the automation gadfly review sweep\n  its prompt was: an older sentence\norca-bots 0.5.0 is the release for this machine; no binary was installed\n"
	if status != 0 || errOut != "" || !strings.HasSuffix(out, want) || edits(d) != 1 {
		t.Errorf("status %d, stderr %q, %d edits\n%s", status, errOut, edits(d), out)
	}
	// The new binary is started with --finish after an install, and does the same.
	deps, d, target = updateMachine(t, "0.5.0", "0.5.0")
	managed(t, deps)
	botOrca(d, botAutomation("an older sentence", target+" gadfly-review precheck sweep --seconds 60"))
	if out, errOut, status := orcaBots(t, deps, "update", "--finish"); status != 0 || errOut != "" || !strings.Contains(out, "updated the automation gadfly review sweep\n") || edits(d) != 1 {
		t.Errorf("--finish: status %d, stderr %q, %d edits\n%s", status, errOut, edits(d), out)
	}
	// Current automations are said to be so, under the bot's id.
	deps, d, target = updateMachine(t, "0.5.0", "0.5.0")
	managed(t, deps)
	botOrca(d, botAutomation(prompt(target), target+" gadfly-review precheck sweep --seconds 60"))
	if out, _, status := orcaBots(t, deps, "update", "--finish"); status != 0 || !strings.Contains(out, "gadfly-review: the bot's automations are current\n") {
		t.Errorf("current: status %d\n%s", status, out)
	}
	// --plugins is the plugin alone.
	deps, d, target = updateMachine(t, "0.5.0", "0.5.0")
	managed(t, deps)
	botOrca(d, botAutomation("an older sentence", target+" gadfly-review precheck sweep --seconds 60"))
	if _, _, status := orcaBots(t, deps, "update", "--plugins"); status != 0 || len(d.Calls("orca")) != 0 {
		t.Errorf("--plugins: status %d, and orca was asked %q", status, d.Calls("orca"))
	}
	// An edit that Orca refuses is said, with the command that tries it again, and the status is 1.
	deps, d, target = updateMachine(t, "0.5.0", "0.5.0")
	managed(t, deps)
	d.Add("orca", standin.Answer{When: []string{"automations", "edit"}, Stdout: `{"ok":false,"error":{"code":"invalid_argument","message":"no such automation"}}` + "\n", Status: 1})
	botOrca(d, botAutomation("an older sentence", target+" gadfly-review precheck sweep --seconds 60"))
	if _, errOut, status := orcaBots(t, deps, "update"); status != 1 || !strings.Contains(errOut, "no such automation") || !strings.Contains(errOut, "the automations of gadfly-review were not brought up to date") {
		t.Errorf("a refused edit: status %d, stderr %q", status, errOut)
	}
	// A harness whose plugin failed does not hide that the bot's update failed too. Both are said.
	deps, d, target = updateMachine(t, "0.5.0", "0.5.0")
	managed(t, deps)
	d.Add("pi",
		standin.Answer{When: []string{"list"}, Stdout: "  npm:something-else\n"},
		standin.Answer{When: []string{"install"}, Stderr: "could not clone\n", Status: 1},
	)
	d.Add("orca", standin.Answer{When: []string{"automations", "edit"}, Stdout: `{"ok":false,"error":{"code":"invalid_argument","message":"no such automation"}}` + "\n", Status: 1})
	botOrca(d, botAutomation("an older sentence", target+" gadfly-review precheck sweep --seconds 60"))
	out, errOut, status = orcaBots(t, deps, "update", "--finish")
	if status != 1 || !strings.Contains(out, "pi: the plugin was not installed") || !strings.Contains(errOut, "no such automation") {
		t.Errorf("a harness and the bot both failed: status %d, stdout %q, stderr %q", status, out, errOut)
	}
}

func TestAPrecheckExitsZeroToRunAndOneToSkip(t *testing.T) {
	// The sweep's precheck is gadfly's own sweep check, with its status.
	for check, want := range map[int]int{0: 0, 1: 1} {
		deps, d := botMachine(t)
		d.Add("gadfly",
			standin.Answer{When: []string{"settings", "--format", "json"}, Stdout: "{}\n"},
			standin.Answer{When: []string{"sweep", "--check"}, Stdout: "a PR to review\n", Status: check},
		)
		out, errOut, status := orcaBots(t, deps, "gadfly-review", "precheck", "sweep")
		if status != want || out != "a PR to review\n" || errOut != "" {
			t.Errorf("gadfly sweep --check exits %d: status %d, want %d; out %q, stderr %q", check, status, want, out, errOut)
		}
	}
	// A fault never skips a run: the precheck says the error, and exits 0. No gadfly on PATH is one.
	deps, _ := botMachine(t)
	if out, errOut, status := orcaBots(t, deps, "gadfly-review", "precheck", "sweep"); status != 0 || out != "" || !strings.HasPrefix(errOut, "error: `gadfly sweep --check` did not answer") {
		t.Errorf("no gadfly: status %d, out %q, stderr %q", status, out, errOut)
	}
	if _, errOut, status := orcaBots(t, deps, "gadfly-review", "precheck", "setup"); status != 2 || errOut != "error: gadfly-review precheck takes the kind of one automation: sweep, daily\n" {
		t.Errorf("a text that is no automation: status %d, stderr %q", status, errOut)
	}
}

// Orca's limit is on the precheck's own command line, which orca-bots writes in the same edit as the limit
// itself. The precheck counts with it from its start, before it reads any setting: a flavor that lowers the limit,
// with a gadfly that answers late, can no longer take the precheck past the time that Orca gives it.
func TestAPrecheckTakesOrcasLimitFromItsCommandLine(t *testing.T) {
	deps, d := botMachine(t)
	d.Add("gadfly",
		standin.Answer{When: []string{"settings", "--format", "json"}, Stdout: `{"bot.precheckSeconds": {"value": 4, "source": "flavor acme"}}` + "\n", Run: "sleep 6"},
		standin.Answer{When: []string{"sweep", "--check"}, Run: "sleep 30"},
	)
	start := time.Now()
	_, errOut, status := orcaBots(t, deps, "gadfly-review", "precheck", "sweep", "--seconds", "4")
	if took := time.Since(start); took >= 4*time.Second || status != 0 || !strings.HasPrefix(errOut, "error: ") {
		t.Errorf("took %v, status %d, stderr %q; want a run that goes ahead within the 4 seconds that Orca gives", took, status, errOut)
	}
	// An automation that an older orca-bots wrote has no --seconds. Its precheck still runs, with the setting.
	deps, d = botMachine(t)
	d.Add("gadfly",
		standin.Answer{When: []string{"settings", "--format", "json"}, Stdout: "{}\n"},
		standin.Answer{When: []string{"sweep", "--check"}, Stdout: "nothing to review\n", Status: 1},
	)
	if out, _, status := orcaBots(t, deps, "gadfly-review", "precheck", "sweep"); status != 1 || out != "nothing to review\n" {
		t.Errorf("with no --seconds: status %d, out %q", status, out)
	}
	if _, errOut, status := orcaBots(t, deps, "gadfly-review", "precheck", "sweep", "--seconds", "0"); status != 2 || !strings.Contains(errOut, "from 1 to 600") {
		t.Errorf("--seconds 0: status %d, stderr %q", status, errOut)
	}
}

func TestAPrecheckLooksForItsProgramsInTheRecordedFolders(t *testing.T) {
	// The PATH that Orca gives a precheck holds no gadfly. The folder that the bot's setup recorded does.
	elsewhere := standin.New(t)
	elsewhere.Add("gadfly",
		standin.Answer{When: []string{"settings", "--format", "json"}, Stdout: "{}\n"},
		standin.Answer{When: []string{"sweep", "--check"}, Stdout: "nothing to review\n", Status: 1},
	)
	short := t.TempDir()
	t.Setenv("PATH", short)
	deps := newMachine(t).deps
	t.Setenv("PATH", short)
	if _, errOut, status := orcaBots(t, deps, "gadfly-review", "precheck", "sweep"); status != 0 || !strings.Contains(errOut, "did not answer") {
		t.Fatalf("with no record: status %d, stderr %q, want the line of a gadfly that is not found", status, errOut)
	}
	if err := bot.WriteState(gadflyreview.Spec(), deps.settingsEnv(), bot.State{Tools: map[string]string{"gadfly": elsewhere.Path()}}); err != nil {
		t.Fatal(err)
	}
	if out, _, status := orcaBots(t, deps, "gadfly-review", "precheck", "sweep"); status != 1 || out != "nothing to review\n" {
		t.Errorf("with the folder on record: status %d, out %q, want gadfly's own answer", status, out)
	}
	// The folders come after the ones that PATH held, and the process's PATH is the longer list, so that
	// each program that the check starts has it too.
	if got, want := os.Getenv("PATH"), short+string(os.PathListSeparator)+elsewhere.Path(); got != want {
		t.Errorf("PATH = %q, want %q", got, want)
	}
	// The setting gadfly-review.precheckPath takes the place of the recorded folders.
	t.Setenv("PATH", short)
	writeSettings(t, deps, `{"gadfly-review": {"precheckPath": ["`+t.TempDir()+`"]}}`)
	if _, errOut, status := orcaBots(t, deps, "gadfly-review", "precheck", "sweep"); status != 0 || !strings.Contains(errOut, "did not answer") {
		t.Errorf("with the setting: status %d, stderr %q, want a gadfly that is not found", status, errOut)
	}
}
