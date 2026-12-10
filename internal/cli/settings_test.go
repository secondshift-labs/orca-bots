package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/secondshift-labs/orca-bots/internal/settings"
	"github.com/secondshift-labs/orca-bots/internal/skills"
	"github.com/secondshift-labs/orca-bots/internal/testutil/standin"
)

// settingsMachine is a home folder with a settings file of this text, and a stand-in gadfly whose flavor
// gives the defaults of flavor, a JSON object as `gadfly settings --format json` prints it.
func settingsMachine(t *testing.T, file, flavor string) Deps {
	t.Helper()
	m := newMachine(t).noOrca()
	if flavor != "" {
		m.d.Add("gadfly", standin.Answer{When: []string{"settings", "--format", "json"}, Stdout: flavor})
	}
	if file != "" {
		m.settings(file)
	}
	return m.deps
}

const acmeFlavor = `{"bot.name": {"value": "Acme Reviewer", "source": "flavor acme"}, "bot.project": {"value": "from-gadflys-file", "source": "file"}}`

// settingsExample is what `orca-bots settings` prints for a file that sets two keys, and a flavor that sets the
// bot's name. The guide shows its head.
const settingsExample = `update.version                 none                 built-in
update.auto                    false                file
update.notice                  true                 built-in
update.noticeHours             24                   built-in
update.noticeSeconds           2                    built-in
update.lockWaitSeconds         60                   built-in
update.checkSeconds            45                   built-in
update.attestation             when-present         built-in
update.harnesses               none                 built-in
gadfly-review.name             Acme Reviewer        flavor acme
gadfly-review.project          code-reviews         built-in
gadfly-review.projectFolder    ~/orca/projects      built-in
gadfly-review.sweepName        gadfly review sweep  built-in
gadfly-review.sweepSchedule    0 * * * 1-5          file
gadfly-review.dailyName        gadfly daily update  built-in
gadfly-review.dailySchedule    30 8 * * 1-5         built-in
gadfly-review.precheckSeconds  60                   built-in
gadfly-review.precheckPath     none                 built-in
gadfly-review.statusRuns       50                   built-in
`

func exampleMachine(t *testing.T) Deps {
	return settingsMachine(t, `{"update": {"auto": false}, "gadfly-review": {"sweepSchedule": "0 * * * 1-5"}}`, acmeFlavor)
}

func TestSettingsPrintsEachKeyItsValueAndItsSource(t *testing.T) {
	// A flavor's value is a default: the file's value wins over it, and it wins over the built-in one. A value
	// from gadfly's own file is no flavor's, and is not taken.
	out, errOut, status := orcaBots(t, exampleMachine(t), "settings")
	if out != settingsExample {
		t.Errorf("output:\n%s\nwant:\n%s", out, settingsExample)
	}
	if status != 0 || errOut != "" {
		t.Errorf("status %d, stderr %q", status, errOut)
	}
	deps := settingsMachine(t, `{"gadfly-review": {"name": "Mine"}}`, acmeFlavor)
	if out, _, _ := orcaBots(t, deps, "settings"); !strings.Contains(out, "gadfly-review.name             Mine                 file\n") {
		t.Errorf("the file's value does not win over the flavor's:\n%s", out)
	}
}

func TestTheGuideShowsTheSettingsFile(t *testing.T) {
	guide, err := skills.Get("orca-bots-cli")
	if err != nil {
		t.Fatal(err)
	}
	// Each key of the update is in the guide's table, with its default.
	for _, key := range settings.Update {
		if !strings.Contains(guide.Body, "| `"+key.Path+"` |") {
			t.Errorf("the guide orca-bots-cli lacks the key %s", key.Path)
		}
	}
}

func TestSettingsJSONKeepsTheTablesOrder(t *testing.T) {
	deps := exampleMachine(t)
	out, _, status := orcaBots(t, deps, "settings", "--format", "json")
	if status != 0 {
		t.Fatalf("status %d", status)
	}
	var decoded map[string]struct {
		Value  any    `json:"value"`
		Source string `json:"source"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("the output is not JSON: %v\n%s", err, out)
	}
	table := deps.table()
	if len(decoded) != len(table) {
		t.Errorf("the object has %d keys, want %d", len(decoded), len(table))
	}
	if got := decoded["update.auto"]; got.Source != "file" || got.Value != false {
		t.Errorf("update.auto = %+v", got)
	}
	if got := decoded["gadfly-review.name"]; got.Source != "flavor acme" || got.Value != "Acme Reviewer" {
		t.Errorf("gadfly-review.name = %+v, want the flavor's", got)
	}
	if got := decoded["update.version"]; got.Value != nil || got.Source != "built-in" {
		t.Errorf("update.version = %+v, want null from built-in", got)
	}
	if got := decoded["gadfly-review.statusRuns"]; got.Value != 50.0 {
		t.Errorf("gadfly-review.statusRuns = %+v", got)
	}
	at := -1
	for _, key := range table {
		next := strings.Index(out, `"`+key.Path+`": {`)
		if next <= at {
			t.Fatalf("%s is out of the table's order in:\n%s", key.Path, out)
		}
		at = next
	}
}

func TestSettingsTakesItsFormAsOneFlag(t *testing.T) {
	deps := exampleMachine(t)
	for line, args := range map[string][]string{
		"error: --format takes text or json, and got 'yaml'\n": {"settings", "--format", "yaml"},
		"error: --format takes text or json, and got 'JSON'\n": {"settings", "--format", "JSON"},
		"error: --format takes text or json, and got ''\n":     {"settings", "--format", ""},
		"error: unknown flag: --json\n":                        {"settings", "--json"},
	} {
		out, errOut, status := orcaBots(t, deps, args...)
		if out != "" || errOut != line || status != 2 {
			t.Errorf("orca-bots %q: out %q, stderr %q, status %d; want %q and 2", args, out, errOut, status, line)
		}
	}
	plain, _, _ := orcaBots(t, deps, "settings")
	named, errOut, status := orcaBots(t, deps, "settings", "--format", "text")
	if status != 0 || errOut != "" || named != plain || plain == "" {
		t.Errorf("--format text: status %d, stderr %q, and the lines differ from no flag's:\n%s", status, errOut, named)
	}
}

func TestSettingsWarnsAboutAKeyItDoesNotKnow(t *testing.T) {
	deps := settingsMachine(t, `{"futureKey": 1, "update": {"noticeHours": 2}}`, "")
	out, errOut, status := orcaBots(t, deps, "settings")
	if status != 0 || !strings.Contains(out, "update.noticeHours             2 ") {
		t.Errorf("status %d, out:\n%s", status, out)
	}
	want := "warning: the settings file " + settings.FilePath(deps.settingsEnv()) + " holds the key futureKey, which this orca-bots does not know\n"
	if errOut != want {
		t.Errorf("stderr %q, want %q", errOut, want)
	}
}

func TestSettingsExitsThreeForAValueThatFailsItsCheck(t *testing.T) {
	deps := settingsMachine(t, `{"update": {"noticeHours": 0}}`, "")
	out, errOut, status := orcaBots(t, deps, "settings")
	path := settings.FilePath(deps.settingsEnv())
	want := "error: the setting update.noticeHours in " + path + " must be at least 1\nfix: orca-bots settings set update.noticeHours <value>, or orca-bots settings unset update.noticeHours\n"
	if status != 3 || errOut != want || out != "" {
		t.Errorf("out %q, stderr %q, status %d", out, errOut, status)
	}
	// A flavor's value that the key does not take names the flavor.
	deps = settingsMachine(t, "", `{"bot.precheckSeconds": {"value": 0, "source": "flavor acme"}}`)
	if _, errOut, status = orcaBots(t, deps, "settings"); status != 3 || !strings.Contains(errOut, "gadfly-review.precheckSeconds in the flavor acme must be from 1 to 600") {
		t.Errorf("a flavor's value: stderr %q, status %d", errOut, status)
	}
	// A file that is not JSON is a fault too.
	deps = settingsMachine(t, `{"update": `, "")
	if _, errOut, status = orcaBots(t, deps, "settings"); status != 3 || !strings.Contains(errOut, "is not one JSON object") {
		t.Errorf("stderr %q, status %d", errOut, status)
	}
}

func TestSettingsSetAndUnset(t *testing.T) {
	deps := settingsMachine(t, "", "")
	for _, c := range []struct {
		args        []string
		out, errOut string
		status      int
	}{
		{[]string{"set", "update.noticeHours", "2"}, "update.noticeHours = 2\n", "", 0},
		{[]string{"set", "update.harnesses", "claude", "pi"}, "update.harnesses = [\"claude\",\"pi\"]\n", "", 0},
		{[]string{"set", "update.harnesses"}, "update.harnesses = []\n", "", 0},
		{[]string{"set", "gadfly-review.name", "Two Words"}, "gadfly-review.name = Two Words\n", "", 0},
		{[]string{"set", "update.harnesses", "vim"}, "", "error: the value for update.harnesses is not valid: \"vim\" is not one of claude, codex, pi\n", 1},
		{[]string{"set", "update.noticeHour", "2"}, "", "error: update.noticeHour is not a setting\nfix: run `orca-bots settings` for the keys\n", 1},
		{[]string{"set", "gadfly-review.precheckSeconds", "0"}, "", "error: the value for gadfly-review.precheckSeconds is not valid: must be from 1 to 600\n", 1},
		{[]string{"set", "update.noticeHours"}, "", "error: update.noticeHours takes one value, and got 0\n", 2},
		{[]string{"set", "update.noticeHours", "1", "2"}, "", "error: update.noticeHours takes one value, and got 2\n", 2},
		{[]string{"set"}, "", "error: requires at least 1 arg(s), only received 0\n", 2},
		{[]string{"unset", "update.noticeHours"}, "removed update.noticeHours\n", "", 0},
		{[]string{"unset", "update.noticeHours"}, "update.noticeHours was not set\n", "", 0},
		{[]string{"unset", "update.noticeHour"}, "update.noticeHour was not set, and is not a setting\n", "", 0},
		{[]string{"unset", "update"}, "", "error: update is a group of keys, and unset removes one key\nfix: run `orca-bots settings` for the keys\n", 1},
		{[]string{"unset"}, "", "error: accepts 1 arg(s), received 0\n", 2},
	} {
		out, errOut, status := orcaBots(t, deps, append([]string{"settings"}, c.args...)...)
		if out != c.out || errOut != c.errOut || status != c.status {
			t.Errorf("settings %s: out %q, stderr %q, status %d; want %q, %q, %d", strings.Join(c.args, " "), out, errOut, status, c.out, c.errOut, c.status)
		}
	}
	out, _, _ := orcaBots(t, deps, "settings")
	for _, want := range []string{
		"gadfly-review.name             Two Words            file",
		"update.harnesses               []                   file",
		"update.noticeHours             24                   built-in",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the listing lacks %q:\n%s", want, out)
		}
	}
}

func TestSettingsWarnsWhenABotsDefaultsCannotBeRead(t *testing.T) {
	m := newMachine(t).noOrca()
	m.d.Add("gadfly", standin.Answer{Stderr: "error: the flavor acme is not there\n", Status: 3})
	out, errOut, status := orcaBots(t, m.deps, "settings")
	want := "warning: gadfly-review: gadfly's flavor gives this bot's defaults, and cannot be read: `gadfly settings --format json` exited with status 3: error: the flavor acme is not there; run `gadfly flavor check`, which says what is wrong\n"
	if status != 0 || errOut != want || !strings.Contains(out, "gadfly-review.name             Gadfly Reviewer      built-in\n") {
		t.Errorf("status %d, stderr %q, out:\n%s", status, errOut, out)
	}
	// A bot's command stops on it, with the fix.
	if _, errOut, status := orcaBots(t, m.deps, "gadfly-review", "print", "sweep"); status != 1 || !strings.HasSuffix(errOut, "fix: run `gadfly flavor check`, which says what is wrong\n") {
		t.Errorf("print: status %d, stderr %q", status, errOut)
	}
}
