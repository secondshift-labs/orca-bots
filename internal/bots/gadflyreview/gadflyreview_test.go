package gadflyreview

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/secondshift-labs/orca-bots/internal/bot"
	"github.com/secondshift-labs/orca-bots/internal/settings"
	"github.com/secondshift-labs/orca-bots/internal/testutil/standin"
)

// What is this bot's own, beside the engine: its prechecks, which call gadfly, the one-time adoption of what
// `gadfly bot` recorded, the defaults that gadfly's flavor gives, and its rows of doctor.

// gadflySettings is what `gadfly settings --format json` prints, for the bot's keys that a test names. Each key
// maps to its value and its source.
func gadflySettings(t *testing.T, values map[string][2]any) string {
	t.Helper()
	out := map[string]map[string]any{}
	for key, v := range values {
		out[key] = map[string]any{"value": v[0], "source": v[1]}
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	return string(b) + "\n"
}

// gadflyAnswers replaces the stand-in gadfly's answer to `settings --format json`. more come first, so that an
// answer of a test's own wins over the stand-in's own answer to `gadfly bot`.
func (m *machine) gadflyAnswers(t *testing.T, values map[string][2]any, more ...standin.Answer) {
	t.Helper()
	m.d = standin.New(t)
	m.d.Add("gadfly", append(more, standin.Answer{When: []string{"settings", "--format", "json"}, Stdout: gadflySettings(t, values)}, noBotCommand)...)
}

// precheck runs the bot's precheck of a kind, with what it says on stderr.
func (m *machine) precheck(kind string) (due bool, stderr string) {
	var errs bytes.Buffer
	m.env.Err = &errs
	due = bot.RunPrecheck(context.Background(), spec, m.env, kind, 0)
	return due, errs.String()
}

func TestTheSweepsPrecheckIsGadflysSweepCheck(t *testing.T) {
	for name, c := range map[string]struct {
		answer standin.Answer
		due    bool
		stderr string
	}{
		"a sweep with work":      {standin.Answer{Stdout: "3 pull requests to review\n"}, true, ""},
		"a sweep with nothing":   {standin.Answer{Stdout: "nothing to review\n", Status: 1}, false, ""},
		"a check that faults":    {standin.Answer{Stderr: "error: gh is not logged in\n", Status: 3}, true, "error: gh is not logged in\nerror: `gadfly sweep --check` exited with status 3\n"},
		"a check that is killed": {standin.Answer{Status: 137}, true, "error: `gadfly sweep --check` exited with status 137\n"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			c.answer.When = []string{"sweep", "--check"}
			m.d.Add("gadfly", c.answer)
			due, stderr := m.precheck(Sweep)
			if due != c.due || stderr != c.stderr {
				t.Errorf("due %v, stderr %q; want %v, %q", due, stderr, c.due, c.stderr)
			}
			// What gadfly printed on stdout reaches the run's output, where Orca keeps it.
			if want := c.answer.Stdout; m.out.String() != want {
				t.Errorf("stdout = %q, want gadfly's %q", m.out, want)
			}
			// No call to Orca: the sweep's precheck is gadfly's alone.
			if calls := m.calls(); len(calls) != 0 {
				t.Errorf("the precheck called orca: %q", calls)
			}
		})
	}
}

func TestAPrecheckThatRunsOutOfTimeLetsTheRunGoAhead(t *testing.T) {
	// Orca stops a precheck at the setting's limit, and a stopped precheck skips the run. The bot's check
	// gets less time than that, so it is the one that is stopped, and the run goes ahead.
	m := newMachine(t)
	m.settings(`{"gadfly-review": {"precheckSeconds": 1}}`)
	m.d.Add("gadfly", standin.Answer{When: []string{"sweep", "--check"}, Run: "sleep 5"})
	start := time.Now()
	due, stderr := m.precheck(Sweep)
	if took := time.Since(start); took > 900*time.Millisecond {
		t.Errorf("the precheck took %v, past the second that Orca gives it", took)
	}
	if !due || !strings.HasPrefix(stderr, "error: ") {
		t.Errorf("due %v, stderr %q; want a run that goes ahead, and the error", due, stderr)
	}
}

// Orca stops a precheck at the time that the setting gives it, and a stopped precheck skips the run. That time
// counts from the precheck's start: the question to gadfly for the flavor's defaults spends it too, and a gadfly
// that answers late, or never, leaves the check less of it.
func TestAPrecheckKeepsWithinItsTimeWhenGadflysSettingsAreSlow(t *testing.T) {
	for name, wait := range map[string]string{"settings that answer late": "sleep 3", "settings that never answer": "sleep 30"} {
		m := newMachine(t)
		m.settings(`{"gadfly-review": {"precheckSeconds": 6}}`)
		m.d = standin.New(t)
		m.d.Add("gadfly",
			standin.Answer{When: []string{"settings", "--format", "json"}, Stdout: "{}\n", Run: wait},
			standin.Answer{When: []string{"sweep", "--check"}, Run: "sleep 30"},
		)
		start := time.Now()
		due, stderr := m.precheck(Sweep)
		if took := time.Since(start); took >= 6*time.Second {
			t.Errorf("%s: the precheck took %v, past the 6 seconds that Orca gives it", name, took)
		}
		if !due || !strings.HasPrefix(stderr, "error: ") {
			t.Errorf("%s: due %v, stderr %q; want a run that goes ahead, and the error", name, due, stderr)
		}
	}
}

func TestTheDailyPrecheckRunsForAReleaseAnAutomationOrGadfly(t *testing.T) {
	current := automation("auto-1", "gadfly review sweep", "bot-1", sweepPrompt, sweepCheck, true) + "," +
		automation("auto-2", "gadfly daily update", "bot-1", dailyPrompt, dailyCheck, true)
	// A release of orca-bots is there to install: the run goes ahead, and nothing else is asked.
	m := newMachine(t)
	m.env.UpdateDue = func(context.Context) (bool, error) { return true, nil }
	if due, stderr := m.precheck(Daily); !due || stderr != "" {
		t.Errorf("with a release to install: due %v, stderr %q", due, stderr)
	}
	// gadfly is asked for the flavor's defaults of the settings, which hold the precheck's time, and for no
	// check of its own.
	for _, call := range m.d.Calls("gadfly") {
		if strings.Join(call, " ") != "settings --format json" {
			t.Errorf("with a release to install, gadfly was asked %q", call)
		}
	}
	if len(m.calls()) != 0 {
		t.Errorf("with a release to install, orca was asked %q", m.calls())
	}

	// An automation of the bot differs from what this orca-bots writes: the run's update rewrites it.
	m = newMachine(t)
	m.env.UpdateDue = func(context.Context) (bool, error) { return false, nil }
	m.orca(theBot, "", automation("auto-1", "gadfly review sweep", "bot-1", "Run `/old/place/gadfly bot print sweep` and follow what it prints.", "/old/place/gadfly sweep --check", true))
	if due, _ := m.precheck(Daily); !due {
		t.Error("with an automation that differs, the run was skipped")
	}
	for _, call := range m.d.Calls("gadfly") {
		if call[0] == "update" {
			t.Errorf("gadfly was asked %q after the automation said that the run is due", call)
		}
	}

	// Neither: gadfly's own check decides.
	for status, want := range map[int]bool{0: true, 1: false, 3: true} {
		m = newMachine(t)
		m.orca(theBot, "", current)
		m.d.Add("gadfly", standin.Answer{When: []string{"update", "--check"}, Status: status})
		if due, _ := m.precheck(Daily); due != want {
			t.Errorf("gadfly update --check exited %d: due %v, want %v", status, due, want)
		}
	}

	// A question that fails is a run that goes ahead, with the error said.
	m = newMachine(t)
	m.env.UpdateDue = func(context.Context) (bool, error) { return false, os.ErrDeadlineExceeded }
	if due, stderr := m.precheck(Daily); !due || !strings.HasPrefix(stderr, "error: ") {
		t.Errorf("a question that fails: due %v, stderr %q", due, stderr)
	}
}

// gadflyBotJSON writes gadfly's record of the bot, as `gadfly bot setup` left it.
func (m *machine) gadflyBotJSON(text string) string {
	m.t.Helper()
	path := gadflyState(m.env.Settings)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		m.t.Fatal(err)
	}
	return path
}

func TestTheFirstUpdateTakesOverWhatGadflyBotRecorded(t *testing.T) {
	m := newMachine(t)
	record := m.gadflyBotJSON(`{"version":1,"bot":"Review Bot","automations":{"sweep":"auto-1","daily":"auto-2"},"tools":{"orca":"/Applications/Orca/bin"}}`)
	// The owner named the bot and moved the sweep's schedule in gadfly's file and a variable, and a flavor
	// names the daily automation. Only the owner's own values are copied.
	m.gadflyAnswers(t, map[string][2]any{
		"bot.name":          {"Review Bot", "file"},
		"bot.sweepSchedule": {"0 * * * 1-5", "variable"},
		"bot.dailyName":     {"the flavor's update", "flavor acme"},
		"bot.project":       {"code-reviews", "built-in"},
		"bot.precheckPath":  {nil, "built-in"},
	})
	// Orca has the automations under the names that gadfly gave them, with gadfly's prompts.
	m.orca(`{"id":"bot-1","name":"Review Bot","paused":false}`, "",
		automation("auto-1", "Hourly reviews", "bot-1", "Run `/opt/gadfly/bin/gadfly bot print sweep` and follow what it prints.", "/opt/gadfly/bin/gadfly sweep --check", true)+","+
			automation("auto-2", "the flavor's update", "bot-1", "Run `/opt/gadfly/bin/gadfly bot print daily` and follow what it prints.", "/opt/gadfly/bin/gadfly update --check", true))
	done, err := Update(context.Background(), m.env)
	if err != nil || done.Edited != 2 {
		t.Fatalf("done %+v, err %v, stdout:\n%s", done, err, m.out)
	}
	out := m.out.String()
	for _, want := range []string{
		"copied gadfly's settings of the bot into orca-bots: gadfly-review.name, gadfly-review.sweepSchedule\n",
		"took over gadfly's record of the bot from " + record + "\n",
		// The sweep was renamed in Orca, and is found by the id that gadfly recorded.
		"updated the automation Hourly reviews\n  its prompt was: Run `/opt/gadfly/bin/gadfly bot print sweep` and follow what it prints.\n  its precheck was: /opt/gadfly/bin/gadfly sweep --check\n",
		"updated the automation the flavor's update\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	// orca-bots' own file holds the owner's values, and no flavor's, which stays a default.
	b, err := os.ReadFile(settings.FilePath(m.env.Settings))
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]map[string]any
	if err := json.Unmarshal(b, &file); err != nil || !reflect.DeepEqual(file["gadfly-review"], map[string]any{"name": "Review Bot", "sweepSchedule": "0 * * * 1-5"}) {
		t.Errorf("the settings file = %s, %v", b, err)
	}
	c, err := bot.Load(context.Background(), spec, m.env)
	if err != nil || c.Name != "Review Bot" || c.Names[Daily] != "the flavor's update" || c.Schedules[Sweep] != "0 * * * 1-5" {
		t.Errorf("the settings = %+v, %v", c, err)
	}
	// The record is orca-bots' now, with the ids that gadfly recorded.
	if st := m.state(); st.Bot != "Review Bot" || !reflect.DeepEqual(st.Automations, map[string]string{Sweep: "auto-1", Daily: "auto-2"}) {
		t.Errorf("the state = %+v", st)
	}
	// gadfly's record is left as it was: gadfly is not changed by orca-bots.
	if b, err := os.ReadFile(record); err != nil || !strings.Contains(string(b), `"Review Bot"`) {
		t.Errorf("gadfly's record = %s, %v", b, err)
	}

	// The second update takes over nothing: orca-bots has its own record.
	m.out.Reset()
	if _, err := Update(context.Background(), m.env); err != nil || strings.Contains(m.out.String(), "took over") || strings.Contains(m.out.String(), "copied") {
		t.Errorf("a second update: err %v, stdout %q", err, m.out)
	}
}

// gadfly 4's `gadfly bot` finds the bot's automations by their names, and its `gadfly update` rewrites them to
// gadfly's wording. orca-bots starts to manage the bot only once the installed gadfly has let it go: two
// programs that rewrite each other's prompts would do so at each daily run.
func TestTheFirstSetupOrUpdateWaitsUntilGadflyLetsTheBotGo(t *testing.T) {
	printSweep := []string{"bot", "print", "sweep"}
	for name, c := range map[string]struct {
		answer  standin.Answer
		refused string
	}{
		"a gadfly that still has gadfly bot": {standin.Answer{Stdout: "Start one Orca worker in the project code-reviews.\n"},
			"gadfly 4 still has `gadfly bot`, whose `gadfly update` would rewrite this bot's automations back to gadfly's wording; update gadfly first"},
		"a gadfly that cannot say": {standin.Answer{Stderr: "error: the flavor acme is not there\n", Status: 3},
			"orca-bots cannot tell whether gadfly still manages this bot: `gadfly bot print sweep` exited with status 3: error: the flavor acme is not there"},
		// gadfly's own words for a command that it does not have, with its usage status: gadfly let the bot go.
		"a gadfly with no bot command": {standin.Answer{Stderr: "error: unknown command \"bot\" for \"gadfly\"\n", Status: 2}, ""},
		// Each answer below is no such sign, and refuses.
		"a gadfly 4 that names orca-bots": {standin.Answer{Stdout: "Start one Orca worker in the project code-reviews.\n", Stderr: "warning: gadfly bot is deprecated, and will be moved to orca-bots in gadfly 5\n"},
			"gadfly 4 still has `gadfly bot`, whose `gadfly update` would rewrite this bot's automations back to gadfly's wording; update gadfly first"},
		"another usage error": {standin.Answer{Stderr: "error: the settings file /home/octo/.config/gadfly/settings.json is not one JSON object\n", Status: 2},
			"orca-bots cannot tell whether gadfly still manages this bot: `gadfly bot print sweep` exited with status 2: error: the settings file /home/octo/.config/gadfly/settings.json is not one JSON object"},
		"a stub's error": {standin.Answer{Stderr: "error: gadfly bot moved to orca-bots\n", Status: 1},
			"orca-bots cannot tell whether gadfly still manages this bot: `gadfly bot print sweep` exited with status 1: error: gadfly bot moved to orca-bots"},
	} {
		for _, command := range []string{"setup", "update"} {
			m := newMachine(t)
			m.gadflyBotJSON(`{"version":1,"bot":"Gadfly Reviewer","automations":{"sweep":"auto-1"},"tools":{}}`)
			c.answer.When = printSweep
			m.gadflyAnswers(t, map[string][2]any{"bot.statusRuns": {20, "file"}}, c.answer)
			m.orca(theBot, `{"id":"repo-1","displayName":"code-reviews","path":"/x"}`, automation("auto-1", "gadfly review sweep", "bot-1", "Run `/opt/gadfly/bin/gadfly bot print sweep` and follow what it prints.", "/opt/gadfly/bin/gadfly sweep --check", true))
			var err error
			if command == "setup" {
				err = Setup(context.Background(), m.env)
			} else {
				_, err = Update(context.Background(), m.env)
			}
			_, found, _ := ReadState(m.env.Settings)
			if c.refused == "" {
				if err != nil || !found {
					t.Errorf("%s, %s: err %v, state written %v, stdout:\n%s", name, command, err, found, m.out)
				}
				continue
			}
			refusal := refusalOf(t, err)
			// A gadfly 4 is updated. Any other answer is one to read: the probe's own command says why.
			fix := "update gadfly to a release without `gadfly bot`, and run this again"
			if !strings.HasPrefix(c.refused, "gadfly 4 ") {
				fix = "run `" + filepath.Join(m.d.Path(), "gadfly") + " bot print sweep` to see why, and run this again once it says that it has no `bot` command"
			}
			if refusal.Msg != c.refused || refusal.Fix != fix {
				t.Errorf("%s, %s: %q, fix %q", name, command, refusal.Msg, refusal.Fix)
			}
			// Nothing is written, and Orca is not asked: the next setup or update tries again.
			if _, err := os.Stat(settings.FilePath(m.env.Settings)); found || err == nil || len(m.calls()) != 0 || m.out.Len() != 0 {
				t.Errorf("%s, %s: state written %v, settings file %v, orca asked %q, stdout %q", name, command, found, err, m.calls(), m.out)
			}
		}
	}

	// A machine with no gadfly and no record of gadfly's has nothing that manages the bot.
	m := newMachine(t)
	m.d = standin.Only(t)
	m.orca(theBot, "", "")
	if _, err := Update(context.Background(), m.env); err != nil {
		t.Errorf("no gadfly and no record: err %v, stdout %q", err, m.out)
	}
}

// gadfly4 writes a gadfly 4 into a folder that is not on PATH: it still has `gadfly bot`, and its flavor sets no
// default.
func gadfly4(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "gadfly")
	text := "#!/bin/sh\ncase \"$1 $2\" in\n\"bot print\") echo 'Start one Orca worker in the project code-reviews.' ;;\n\"settings --format\") echo '{}' ;;\n*) exit 97 ;;\nesac\n"
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// A gadfly 4 that is installed but is not on the PATH of the shell that runs setup or update still manages the
// bot, and its `gadfly update` would rewrite the automations. So the probe looks for gadfly where its installer
// puts it and where gadfly's own automations run it, and a machine with gadfly's record and no gadfly found
// refuses: nothing there says that gadfly let the bot go.
func TestTheProbeFindsAGadflyThatIsNotOnPath(t *testing.T) {
	refused := func(t *testing.T, m *machine, what string) *Refusal {
		t.Helper()
		_, err := Update(context.Background(), m.env)
		var refusal *Refusal
		if !errors.As(err, &refusal) {
			t.Errorf("%s: err %v, want a refusal; stdout %q", what, err, m.out)
			return nil
		}
		if _, found, _ := ReadState(m.env.Settings); found || len(m.calls()) > 1 {
			t.Errorf("%s: state written %v, orca asked %q", what, found, m.calls())
		}
		return refusal
	}
	record := `{"version":1,"bot":"Gadfly Reviewer","automations":{"sweep":"auto-1"},"tools":{}}`
	gadflys := "Run `/opt/gadfly/bin/gadfly bot print sweep` and follow what it prints."

	// In ~/.local/bin, where gadfly's installer puts it by default.
	m := newMachine(t)
	m.d = standin.Only(t)
	m.gadflyBotJSON(record)
	gadfly4(t, filepath.Join(m.home, ".local", "bin"))
	m.orca(theBot, "", "")
	if r := refused(t, m, "~/.local/bin"); r != nil && !strings.HasPrefix(r.Msg, "gadfly 4 still has `gadfly bot`") {
		t.Errorf("~/.local/bin: %q", r.Msg)
	}

	// In the folder that GADFLY_INSTALL_DIR names.
	m = newMachine(t)
	m.d = standin.Only(t)
	m.gadflyBotJSON(record)
	dir := filepath.Join(t.TempDir(), "tools")
	gadfly4(t, dir)
	m.env.Settings.Lookup = func(name string) (string, bool) {
		if name == "GADFLY_INSTALL_DIR" {
			return dir, true
		}
		return "", false
	}
	m.orca(theBot, "", "")
	if r := refused(t, m, "GADFLY_INSTALL_DIR"); r != nil && !strings.HasPrefix(r.Msg, "gadfly 4 still has `gadfly bot`") {
		t.Errorf("GADFLY_INSTALL_DIR: %q", r.Msg)
	}

	// In the precheck of one of gadfly's own automations.
	m = newMachine(t)
	m.d = standin.Only(t)
	m.gadflyBotJSON(record)
	path := gadfly4(t, filepath.Join(t.TempDir(), "elsewhere"))
	m.orca(theBot, "", automation("auto-1", "gadfly review sweep", "bot-1", gadflys, path+" sweep --check", true))
	if r := refused(t, m, "a precheck"); r != nil && !strings.HasPrefix(r.Msg, "gadfly 4 still has `gadfly bot`") {
		t.Errorf("a precheck: %q", r.Msg)
	}

	// Nowhere: with gadfly's record there, nothing says that gadfly let the bot go.
	m = newMachine(t)
	m.d = standin.Only(t)
	m.gadflyBotJSON(record)
	m.orca(theBot, "", automation("auto-1", "gadfly review sweep", "bot-1", gadflys, "/opt/gadfly/bin/gadfly sweep --check", true))
	if r := refused(t, m, "no gadfly"); r != nil && r.Fix != "put gadfly on PATH, or install it, since the bot's sweep runs it, and run this again" {
		t.Errorf("no gadfly: %q, fix %q", r.Msg, r.Fix)
	}
}

// Before the takeover, the commands that only read see the bot as the takeover will: by the name that its owner
// set in gadfly's file, with an automation that its owner renamed in Orca, found by the id in gadfly's record.
// They write nothing: the takeover is the first setup's or update's.
func TestStatusAndThePrecheckSeeGadflysRecordBeforeTheTakeover(t *testing.T) {
	m := newMachine(t)
	m.gadflyBotJSON(`{"version":1,"bot":"Review Bot","automations":{"sweep":"auto-1","daily":"auto-2"},"tools":{}}`)
	m.gadflyAnswers(t, map[string][2]any{"bot.name": {"Review Bot", "file"}}, standin.Answer{When: []string{"update", "--check"}, Status: 1})
	// The daily automation is current. The sweep's has gadfly's prompt, under a name of its owner's.
	m.orca(`{"id":"bot-1","name":"Review Bot","paused":false}`, "",
		automation("auto-1", "Hourly reviews", "bot-1", "Run `/opt/gadfly/bin/gadfly bot print sweep` and follow what it prints.", "/opt/gadfly/bin/gadfly sweep --check", true)+","+
			automation("auto-2", "gadfly daily update", "bot-1", dailyPrompt, dailyCheck, true))
	m.d.Add("orca", standin.Answer{When: []string{"automations", "runs"}, Stdout: ok(`{"runs":[]}`)})
	if err := Status(context.Background(), m.env); err != nil {
		t.Fatalf("status: %v", err)
	}
	for _, want := range []string{
		"bot: Review Bot\n",
		// The prompt is still gadfly's, and orca-bots has not taken the bot over: status promises no rewrite, which
		// the update would refuse while gadfly still manages the bot.
		"automation: Hourly reviews — on, on the schedule 0 9-17 * * 1-5; its prompt and its precheck differ; another program still writes them, and `orca-bots gadfly-review update` takes them over once that program lets the bot go\n  found by its id: the setting gadfly-review.sweepName says \"gadfly review sweep\"\n",
	} {
		if !strings.Contains(m.out.String(), want) {
			t.Errorf("status lacks %q:\n%s", want, m.out)
		}
	}
	// The daily precheck sees the sweep that the takeover's update will rewrite, and lets the run go ahead.
	m.env.UpdateDue = func(context.Context) (bool, error) { return false, nil }
	if due, stderr := m.precheck(Daily); !due || stderr != "" {
		t.Errorf("the daily precheck: due %v, stderr %q", due, stderr)
	}
	// Nothing was written.
	if _, found, _ := ReadState(m.env.Settings); found {
		t.Error("a command that only reads wrote orca-bots' state")
	}
	if _, err := os.Stat(settings.FilePath(m.env.Settings)); err == nil {
		t.Error("a command that only reads wrote orca-bots' settings file")
	}
	// The settings show the owner's name as gadfly's, until the takeover copies it.
	if s, err := bot.Settings(context.Background(), spec, m.env); err != nil {
		t.Fatal(err)
	} else if v, err := s.Resolve("gadfly-review.name"); err != nil || v.V != "Review Bot" || v.Source != "gadfly file" {
		t.Errorf("gadfly-review.name = %+v, %v", v, err)
	}
}

// The owner's settings of the bot do not depend on gadfly's record of it. A record that cannot be read brings no
// automation's id, and still the settings that the owner set in gadfly's file count, before the takeover and after
// it: without the bot's name, setup would look for the built-in one, and make a second bot or a second sweep.
func TestAnUnreadableRecordStillBringsTheOwnersSettings(t *testing.T) {
	m := newMachine(t)
	m.gadflyBotJSON("not json")
	m.gadflyAnswers(t, map[string][2]any{"bot.name": {"Review Bot", "file"}})
	m.orca(`{"id":"bot-1","name":"Review Bot","paused":false}`, "", "")
	// Before the takeover, a command that only reads finds the bot by the owner's name.
	if c, err := bot.Load(context.Background(), spec, m.env); err != nil || c.Name != "Review Bot" {
		t.Errorf("before the takeover: the name = %q, %v", c.Name, err)
	}
	if _, err := Update(context.Background(), m.env); err != nil {
		t.Fatalf("update: %v, stdout %q", err, m.out)
	}
	out := m.out.String()
	if !strings.Contains(out, "copied gadfly's settings of the bot into orca-bots: gadfly-review.name\n") || !strings.Contains(out, "cannot be read, so orca-bots finds the automations by their names") {
		t.Errorf("stdout:\n%s", out)
	}
	if b, err := os.ReadFile(settings.FilePath(m.env.Settings)); err != nil || !strings.Contains(string(b), `"Review Bot"`) {
		t.Errorf("the settings file = %s, %v", b, err)
	}
}

// The state that the takeover writes marks it as done. A takeover whose settings could not be copied is not
// done: it stops the command, and the next setup or update tries it again, so that a name that the owner gave the
// bot in gadfly's file is not lost.
func TestATakeoverThatCannotCopyTheSettingsIsTriedAgain(t *testing.T) {
	m := newMachine(t)
	m.gadflyBotJSON(`{"version":1,"bot":"Review Bot","automations":{"sweep":"auto-1"},"tools":{}}`)
	m.d = standin.New(t)
	m.d.Add("gadfly", standin.Answer{When: []string{"settings", "--format", "json"}, Stderr: "error: the flavor acme is not there\n", Status: 3}, noBotCommand)
	m.orca(`{"id":"bot-1","name":"Review Bot","paused":false}`, "", "")
	if _, err := Update(context.Background(), m.env); err == nil || strings.Contains(m.out.String(), "took over") {
		t.Errorf("the first update: err %v, stdout %q", err, m.out)
	}
	if _, found, _ := ReadState(m.env.Settings); found {
		t.Error("a takeover that copied no settings was marked as done")
	}

	// gadfly's settings are mended. The next update, a new process that asks gadfly again, takes the bot over.
	asked.Delete(settings.FilePath(m.env.Settings))
	m.gadflyAnswers(t, map[string][2]any{"bot.name": {"Review Bot", "file"}})
	m.orca(`{"id":"bot-1","name":"Review Bot","paused":false}`, "", "")
	m.out.Reset()
	if _, err := Update(context.Background(), m.env); err != nil || !strings.Contains(m.out.String(), "copied gadfly's settings of the bot into orca-bots: gadfly-review.name\n") {
		t.Errorf("the second update: err %v, stdout %q", err, m.out)
	}
	if c, err := bot.Load(context.Background(), spec, m.env); err != nil || c.Name != "Review Bot" {
		t.Errorf("the settings after the takeover: %+v, %v", c, err)
	}
}

func TestAMachineWithNoGadflyBotTakesOverNothing(t *testing.T) {
	m := newMachine(t)
	m.orca(theBot, "", "")
	if done, err := Update(context.Background(), m.env); err != nil || strings.Contains(m.out.String(), "took over") || !strings.HasPrefix(done.Nothing, "the bot ") {
		t.Errorf("done %+v, err %v, stdout %q", done, err, m.out)
	}
	// gadfly was asked whether it still manages the bot, and for the flavor's defaults, and for nothing to copy.
	for _, call := range m.d.Calls("gadfly") {
		if call := strings.Join(call, " "); call != "settings --format json" && call != "bot print sweep" {
			t.Errorf("gadfly was asked %q", call)
		}
	}

	// A record that cannot be read brings nothing, and the automations are found by their names.
	m = newMachine(t)
	m.gadflyBotJSON("not json")
	m.orca(theBot, "", automation("auto-1", "gadfly review sweep", "bot-1", sweepPrompt, sweepCheck, true))
	if _, err := Update(context.Background(), m.env); err != nil || !strings.Contains(m.out.String(), "cannot be read, so orca-bots finds the automations by their names") {
		t.Errorf("an unreadable record: err %v, stdout %q", err, m.out)
	}
}

func TestAFlavorsDefaultsAreBelowTheFileAndAboveTheBuiltInValues(t *testing.T) {
	m := newMachine(t)
	m.gadflyAnswers(t, map[string][2]any{
		"bot.name":       {"Flavor Bot", "flavor acme"},
		"bot.statusRuns": {20, "flavor acme"},
		// gadfly's own file is no flavor: the adoption copied it once, and it is no default here.
		"bot.sweepName": {"gadfly's file", "file"},
	})
	m.settings(`{"gadfly-review": {"statusRuns": 30}}`)
	s, err := bot.Settings(context.Background(), spec, m.env)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]settings.Value{
		"gadfly-review.name":       {Path: "gadfly-review.name", V: "Flavor Bot", Source: "flavor acme"},
		"gadfly-review.statusRuns": {Path: "gadfly-review.statusRuns", V: 30, Source: "file"},
		"gadfly-review.sweepName":  {Path: "gadfly-review.sweepName", V: "gadfly review sweep", Source: "built-in"},
	} {
		if got, err := s.Resolve(key); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %+v, %v; want %+v", key, got, err, want)
		}
	}
	// Each command reads the settings more than once. gadfly is asked once.
	for range 3 {
		if _, err := bot.Load(context.Background(), spec, m.env); err != nil {
			t.Fatal(err)
		}
	}
	if calls := m.d.Calls("gadfly"); len(calls) != 1 {
		t.Errorf("gadfly was asked %d times: %q", len(calls), calls)
	}

	// A flavor's value that a key does not take is an error that names the flavor.
	m = newMachine(t)
	m.gadflyAnswers(t, map[string][2]any{"bot.precheckSeconds": {900, "flavor acme"}})
	if _, err := bot.Load(context.Background(), spec, m.env); err == nil || err.Error() != "the setting gadfly-review.precheckSeconds in the flavor acme must be from 1 to 600" {
		t.Errorf("a flavor's value out of range: %v", err)
	}

	// With no gadfly, the built-in values hold.
	m = newMachine(t)
	m.d = standin.Only(t)
	if c, err := bot.Load(context.Background(), spec, m.env); err != nil || c.Name != "Gadfly Reviewer" || c.StatusRuns != 50 {
		t.Errorf("no gadfly: %+v, %v", c, err)
	}
}

// A gadfly whose flavor cannot be read stops the bot's commands, as it stopped `gadfly bot`'s: the built-in values
// in its place would have an update write them over the ones that the flavor sets.
func TestAFlavorThatCannotBeReadStopsTheBotsCommands(t *testing.T) {
	for name, answer := range map[string]standin.Answer{
		"exited with status 3: error: the flavor acme is not there": {Stderr: "error: the flavor acme is not there\nfix: gadfly settings unset flavor\n", Status: 3},
		"printed no JSON object: ":                                  {Stdout: "not json\n"},
	} {
		// The stand-ins are the whole of PATH: an Orca that is asked records the call, and no real one is reached.
		m := newMachine(t)
		m.d = standin.Only(t)
		m.d.Add("gadfly", answer)
		m.d.Add("orca", standin.Answer{Stdout: ok(`{"bots":[]}`)})
		_, err := bot.Load(context.Background(), spec, m.env)
		var refusal *bot.DefaultsUnreadable
		if !errors.As(err, &refusal) {
			t.Fatalf("%s: err = %v, want defaults that cannot be read", name, err)
		}
		if !strings.HasPrefix(refusal.Msg, "gadfly's settings, which give this bot's defaults, cannot be read: `gadfly settings --format json` "+name) ||
			refusal.Fix != "run `gadfly settings`, which says what is wrong" {
			t.Errorf("%s: %q, fix %q", name, refusal.Msg, refusal.Fix)
		}
		// The update changes nothing, and says why. Orca is not asked.
		if _, err := Update(context.Background(), m.env); err == nil || len(m.d.Calls("orca")) != 0 {
			t.Errorf("%s: the update: %v, orca %q", name, err, m.d.Calls("orca"))
		}
		// A precheck lets the run go ahead, after the error's line.
		if !bot.RunPrecheck(context.Background(), spec, m.env, Sweep, 0) {
			t.Errorf("%s: the precheck skipped the run", name)
		}
	}
}

// `gadfly settings --format json` resolves every key of gadfly's, and prints nothing at all when one of them is
// invalid, the bot's or not. So the error names gadfly's own line, which says which key it is, and the fix is
// `gadfly settings`, which says it too, and not the flavor's check, which finds nothing wrong.
func TestGadflySettingsThatCannotBeReadNameTheRealFailure(t *testing.T) {
	m := newMachine(t)
	m.d = standin.Only(t)
	m.d.Add("gadfly", standin.Answer{When: []string{"settings", "--format", "json"},
		Stderr: "error: the setting batch.maxParallel in the settings file /home/octo/.config/gadfly/settings.json must be at least 1\n", Status: 3})
	_, err := bot.Load(context.Background(), spec, m.env)
	var unreadable *bot.DefaultsUnreadable
	if !errors.As(err, &unreadable) {
		t.Fatalf("err = %v, want defaults that cannot be read", err)
	}
	if want := "gadfly's settings, which give this bot's defaults, cannot be read: `gadfly settings --format json` exited with status 3: " +
		"error: the setting batch.maxParallel in the settings file /home/octo/.config/gadfly/settings.json must be at least 1"; unreadable.Msg != want {
		t.Errorf("the error = %q, want %q", unreadable.Msg, want)
	}
	if unreadable.Fix != "run `gadfly settings`, which says what is wrong" {
		t.Errorf("the fix = %q", unreadable.Fix)
	}
}

// orca-bots' own setting of a precheck's folders is in its settings file, which no flavor is above, so it holds
// when gadfly's settings cannot be read: the precheck still finds its programs, and runs gadfly's check.
func TestThePrecheckPathOfTheFileHoldsWhenGadflysSettingsCannotBeRead(t *testing.T) {
	m := newMachine(t)
	own := t.TempDir()
	m.settings(`{"gadfly-review": {"precheckPath": ["` + own + `"]}}`)
	m.d = standin.New(t)
	m.d.Add("gadfly", standin.Answer{When: []string{"settings", "--format", "json"}, Stderr: "error: the flavor acme is not there\n", Status: 3})
	if err := WriteState(m.env.Settings, State{Tools: map[string]string{"gadfly": "/recorded/bin"}}); err != nil {
		t.Fatal(err)
	}
	if folders := PrecheckPath(m.env); !reflect.DeepEqual(folders, []string{own}) {
		t.Errorf("the folders = %q, want the setting's %q", folders, own)
	}
}

// Orca gives a precheck a short PATH, with no gadfly on it. The precheck adds the recorded folders, and gadfly is
// then found there: a gadfly that was not found before is asked again, and its flavor's defaults hold.
func TestAGadflyThatWasNotFoundIsAskedAgainOnceThePathHasIt(t *testing.T) {
	m := newMachine(t)
	m.gadflyAnswers(t, map[string][2]any{"bot.name": {"Flavor Bot", "flavor acme"}})
	elsewhere := m.d
	t.Setenv("PATH", t.TempDir())
	// setup found orca there, and no gadfly yet.
	if err := WriteState(m.env.Settings, State{Tools: map[string]string{"orca": elsewhere.Path()}}); err != nil {
		t.Fatal(err)
	}
	bot.ExtendPath(context.Background(), spec, m.env)
	if c, err := bot.Load(context.Background(), spec, m.env); err != nil || c.Name != "Flavor Bot" {
		t.Errorf("the name = %q, %v; want the flavor's", c.Name, err)
	}
}

// A precheck reads gadfly's settings with what is left of its own time. A read that the caller's time cut short
// says the time that it had, and is not kept for the process: a later read with time of its own asks again.
func TestAReadThatTheCallersTimeCutShortIsNotKept(t *testing.T) {
	m := newMachine(t)
	m.d = standin.New(t)
	m.d.Add("gadfly", standin.Answer{When: []string{"settings", "--format", "json"}, Stdout: `{"bot.name": {"value": "Flavor Bot", "source": "flavor acme"}}` + "\n", Run: "sleep 1"})
	short, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err := bot.Load(short, spec, m.env)
	if err == nil || strings.Contains(err.Error(), "20s") || !regexp.MustCompile(`after [23]00ms$`).MatchString(err.Error()) {
		t.Errorf("the cut-short read: %v", err)
	}
	if c, err := bot.Load(context.Background(), spec, m.env); err != nil || c.Name != "Flavor Bot" {
		t.Errorf("the later read: %q, %v", c.Name, err)
	}
}

func TestDoctorAsksGadflyWhatTheSweepNeeds(t *testing.T) {
	m := newMachine(t)
	m.d.Add("gadfly",
		standin.Answer{When: []string{"--version"}, Stdout: "gadfly 4.0.3\n"},
		standin.Answer{When: []string{"doctor", "--for", "gadfly-review-batch"}, Stdout: "ok    gh    gh is on PATH\n"},
	)
	rows := doctor(context.Background(), m.env)
	want := []bot.Row{
		{ID: "gadfly", Summary: "gadfly is on PATH and runs", OK: true, Detail: "gadfly 4.0.3"},
		{ID: "gadfly-doctor", Summary: "gadfly has what the sweep of gadfly-review-batch needs", OK: true},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Errorf("rows = %+v, want %+v", rows, want)
	}

	// gadfly's own gaps are named in the row's error.
	m = newMachine(t)
	m.d.Add("gadfly",
		standin.Answer{When: []string{"--version"}, Stdout: "gadfly 4.0.3\n"},
		standin.Answer{When: []string{"doctor"}, Stdout: "ok    gh      gh is on PATH\ngap   orgs    the queue's organizations are set\nerror: no organization\nfix: gadfly settings set orgs <org>\n", Status: 1},
	)
	rows = doctor(context.Background(), m.env)
	if len(rows) != 2 || rows[1].OK || rows[1].Error != "`gadfly doctor --for gadfly-review-batch` found what the sweep lacks: orgs    the queue's organizations are set" {
		t.Errorf("rows = %+v", rows)
	}

	// With no gadfly, the one row says how to install it.
	m = newMachine(t)
	m.d = standin.Only(t)
	rows = doctor(context.Background(), m.env)
	if len(rows) != 1 || rows[0].OK || rows[0].Fix != gadflyInstall {
		t.Errorf("rows = %+v", rows)
	}
}

func TestTheSpecIsWhole(t *testing.T) {
	if err := spec.Check(); err != nil {
		t.Fatal(err)
	}
	// The steps that the daily automation follows update both programs, and the second even when the first
	// fails: orca-bots' update is what brings the automations to its wording.
	m := newMachine(t)
	text, err := Print(m.env, Daily)
	if err != nil || !strings.Contains(text, "Run the second one even when the first one fails.") || !strings.Contains(text, "`"+binary+" update`") {
		t.Errorf("the daily steps: %v\n%s", err, text)
	}
	// Both updates warn and go on past a flavor that cannot be read, so the report names each warning and its fix.
	if !strings.Contains(text, "report each line of either that starts with `warning:`, with the `fix:` line that follows it") {
		t.Errorf("the daily steps report no warning:\n%s", text)
	}
	// The bot's skill is named after it.
	if !strings.HasPrefix(spec.Guide, "---\nname: orca-bots-"+ID+"\n") {
		t.Errorf("the guide starts %q", spec.Guide[:min(len(spec.Guide), 60)])
	}
}
