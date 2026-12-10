package gadflyreview

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/secondshift-labs/orca-bots/internal/bot"
	"github.com/secondshift-labs/orca-bots/internal/proc"
	"github.com/secondshift-labs/orca-bots/internal/settings"
	"github.com/secondshift-labs/orca-bots/internal/testutil/standin"
)

// The bot commands of the engine, run with this bot's spec against a stand-in Orca and a stand-in gadfly. They
// are gadfly's own tests of `gadfly bot`, with orca-bots' names. No test asks the real Orca, which holds the
// owner's own bot, or the real gadfly, whose flavor would give the settings its defaults.

const binary = "/opt/orca-bots/bin/orca-bots"

// The two strings of each automation, as an orca-bots at the path above writes them.
const (
	sweepPrompt = "Run `/opt/orca-bots/bin/orca-bots gadfly-review print sweep` and follow what it prints."
	dailyPrompt = "Run `/opt/orca-bots/bin/orca-bots gadfly-review print daily` and follow what it prints."
	sweepCheck  = "/opt/orca-bots/bin/orca-bots gadfly-review precheck sweep --seconds 60"
	dailyCheck  = "/opt/orca-bots/bin/orca-bots gadfly-review precheck daily --seconds 60"
)

// spec is the bot under test.
var spec = Spec()

// noBotCommand is the answer of a gadfly that dropped `gadfly bot`, to each `gadfly bot` command: gadfly's own words
// for a command that it does not have.
var noBotCommand = standin.Answer{When: []string{"bot"}, Stderr: "error: unknown command \"bot\" for \"gadfly\"\n", Status: 2}

// Each command of the engine, with the bot's spec.
var (
	Setup  = func(ctx context.Context, env bot.Env) error { return bot.Setup(ctx, spec, env) }
	Update = func(ctx context.Context, env bot.Env) (bot.Outcome, error) { return bot.Update(ctx, spec, env) }
	Stale  = func(ctx context.Context, env bot.Env) (bool, error) { return bot.Stale(ctx, spec, env) }
	Status = func(ctx context.Context, env bot.Env) error { return bot.Status(ctx, spec, env) }
	Print  = func(env bot.Env, name string) (string, error) {
		return bot.Print(context.Background(), spec, env, name)
	}
	WriteImage   = func(path string) error { return bot.WriteImage(spec, path) }
	PrecheckPath = func(env bot.Env) []string { return bot.PrecheckPath(context.Background(), spec, env) }
	ReadState    = func(env settings.Env) (bot.State, bool, error) { return bot.ReadState(spec, env) }
	WriteState   = func(env settings.Env, st bot.State) error { return bot.WriteState(spec, env, st) }
	statePath    = func(env settings.Env) string { return bot.StatePath(spec, env) }
)

// The names that gadfly's tests use for the engine's types.
type (
	Env     = bot.Env
	State   = bot.State
	Refusal = bot.Refusal
	Outcome = bot.Outcome
)

const SetupSteps = bot.SetupText

var ImageName = spec.ImageName

// machine is a home folder with no settings file, a stand-in folder that is first on PATH, and the output of
// the command under test.
type machine struct {
	t    *testing.T
	env  Env
	d    *standin.Dir
	out  *bytes.Buffer
	home string
}

func newMachine(t *testing.T) *machine {
	t.Helper()
	// No setting of the person who runs the test may reach the git that the setup starts, and the one commit
	// that it makes needs a name.
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	for _, name := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(name, "Octo")
	}
	for _, name := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(name, "octo@example.invalid")
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := &machine{t: t, d: standin.New(t), out: &bytes.Buffer{}, home: home}
	// The machine's own gadfly would answer with its owner's flavor. The stand-in sets no default, and is a
	// gadfly that has dropped `gadfly bot`.
	m.d.Add("gadfly", standin.Answer{When: []string{"settings", "--format", "json"}, Stdout: "{}\n"}, noBotCommand)
	m.env = Env{
		Run:        proc.OS{},
		Settings:   settings.Env{Home: home, Lookup: func(string) (string, bool) { return "", false }},
		Out:        m.out,
		Executable: func() (string, error) { return binary, nil },
		Version:    "4.0.0",
		IsRelease:  func(v string) bool { return !strings.HasPrefix(v, "v") },
	}
	return m
}

// settings writes the machine's settings file.
func (m *machine) settings(text string) {
	m.t.Helper()
	path := settings.FilePath(m.env.Settings)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		m.t.Fatal(err)
	}
}

// ok is an answer of Orca with a result.
func ok(result string) string { return `{"ok":true,"result":` + result + `}` + "\n" }

// The parts of Orca's answers.
const (
	theBot   = `{"id":"bot-1","name":"Gadfly Reviewer","paused":false}`
	otherBot = `{"id":"bot-2","name":"Somebody Else","paused":false}`
)

func automation(id, name, botID, prompt, precheck string, enabled bool) string {
	check := "null"
	if precheck != "" {
		check = `{"command":` + quote(precheck) + `,"timeoutSeconds":60}`
	}
	on := "false"
	if enabled {
		on = "true"
	}
	return `{"id":` + quote(id) + `,"name":` + quote(name) + `,"prompt":` + quote(prompt) + `,"precheck":` + check +
		`,"bot":{"botId":` + quote(botID) + `},"rrule":"0 9-17 * * 1-5","enabled":` + on + `}`
}

func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(s) + `"`
}

// orca gives the stand-in Orca its answers: the bots, the projects, the automations, and an answer to each
// call that changes something.
func (m *machine) orca(bots, repos, automations string) {
	m.t.Helper()
	m.d.Add("orca",
		standin.Answer{When: []string{"bot", "list"}, Stdout: ok(`{"bots":[` + bots + `]}`)},
		standin.Answer{When: []string{"repo", "list"}, Stdout: ok(`{"repos":[` + repos + `]}`)},
		standin.Answer{When: []string{"repo", "add"}, Stdout: ok(`{"repo":{"id":"repo-9","displayName":"code-reviews","path":""}}`)},
		standin.Answer{When: []string{"automations", "list"}, Stdout: ok(`{"automations":[` + automations + `]}`)},
		standin.Answer{When: []string{"automations", "create", "--bot", "Gadfly Reviewer", "--name", "gadfly review sweep"}, Stdout: ok(`{"automation":{"id":"auto-sweep","name":"gadfly review sweep"}}`)},
		standin.Answer{When: []string{"automations", "create", "--bot", "Gadfly Reviewer", "--name", "gadfly daily update"}, Stdout: ok(`{"automation":{"id":"auto-daily","name":"gadfly daily update"}}`)},
		standin.Answer{When: []string{"automations", "edit"}, Stdout: ok(`{}`)},
	)
}

// calls returns each call that the stand-in Orca got, as one line, without the --json at its end.
func (m *machine) calls() []string {
	var lines []string
	for _, call := range m.d.Calls("orca") {
		lines = append(lines, strings.TrimSuffix(strings.Join(call, " "), " --json"))
	}
	return lines
}

func (m *machine) state() State {
	m.t.Helper()
	st, _, err := ReadState(m.env.Settings)
	if err != nil {
		m.t.Fatal(err)
	}
	return st
}

func refusalOf(t *testing.T, err error) *Refusal {
	t.Helper()
	var refusal *Refusal
	if !errors.As(err, &refusal) {
		t.Fatalf("err = %v, want a refusal", err)
	}
	return refusal
}

func TestTheBotsImageIsWrittenToANewFileAndSetsNothingInOrca(t *testing.T) {
	m := newMachine(t)
	file := filepath.Join(t.TempDir(), ImageName)
	if err := WriteImage(file); err != nil {
		t.Fatal(err)
	}
	// The file is the image that the binary carries: a PNG of 512 by 512 pixels.
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if config, err := png.DecodeConfig(f); err != nil || config.Width != 512 || config.Height != 512 {
		t.Errorf("the image = %+v, %v, want a PNG of 512 by 512", config, err)
	}
	// A file that is there is left as it is: the person's own picture of that name stays theirs.
	if err := os.WriteFile(file, []byte("the person's own"), 0o644); err != nil {
		t.Fatal(err)
	}
	if refusal := refusalOf(t, WriteImage(file)); !strings.Contains(refusal.Msg, "is already there") {
		t.Errorf("the refusal = %+v", refusal)
	}
	if b, _ := os.ReadFile(file); string(b) != "the person's own" {
		t.Errorf("the file that was there holds %q", b)
	}
	// A folder that is not there is an error, and no refusal.
	var refusal *Refusal
	if err := WriteImage(filepath.Join(t.TempDir(), "no", "such", "folder", ImageName)); err == nil || errors.As(err, &refusal) {
		t.Errorf("a folder that is not there: err = %v", err)
	}
	// Orca makes a bot and takes its image in its own app, so nothing was asked of it.
	if calls := m.calls(); len(calls) != 0 {
		t.Errorf("WriteImage called orca: %q", calls)
	}
	// The steps that say how to make the bot name the command and the file.
	text, err := Print(m.env, SetupSteps)
	if err != nil || !strings.Contains(text, "`"+binary+" gadfly-review image "+ImageName+"` writes the image to that file") {
		t.Errorf("the steps do not say how to get the image: %v\n%s", err, text)
	}
}

func TestSetupWithNoBotPrintsHowToMakeOneAndRefuses(t *testing.T) {
	m := newMachine(t)
	m.orca(otherBot, "", "")
	refusal := refusalOf(t, Setup(context.Background(), m.env))
	if refusal.Msg != `Orca has no bot named "Gadfly Reviewer"` || !strings.Contains(refusal.Fix, "orca-bots gadfly-review setup") {
		t.Errorf("the refusal = %+v", refusal)
	}
	text := m.out.String()
	for _, want := range []string{"   Gadfly Reviewer\n", "I review nothing myself", "Run `" + binary + " gadfly-review setup`", "`" + sweepCheck + "`", "`" + dailyCheck + "`", "0 9-17 * * 1-5", "30 8 * * 1-5"} {
		if !strings.Contains(text, want) {
			t.Errorf("the steps lack %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "{{") {
		t.Errorf("a value was not filled in:\n%s", text)
	}
	// Nothing was made, and no state was written.
	if calls := m.calls(); !reflect.DeepEqual(calls, []string{"bot list"}) {
		t.Errorf("the calls to orca = %q", calls)
	}
	if _, found, _ := ReadState(m.env.Settings); found {
		t.Error("a state file was written")
	}
}

func TestSetupMakesTheProjectAndBothAutomationsTurnedOff(t *testing.T) {
	m := newMachine(t)
	m.orca(theBot+","+otherBot, `{"id":"repo-1","displayName":"widget","path":"/code/widget"}`, automation("auto-x", "gadfly review sweep", "bot-2", "another bot's", "", true))
	if err := Setup(context.Background(), m.env); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(m.home, "orca", "projects", "code-reviews")
	want := "bot: Gadfly Reviewer\n" +
		"project: code-reviews at " + folder + " (created)\n" +
		"automation: gadfly review sweep (created, turned off, on the schedule 0 9-17 * * 1-5)\n" +
		"automation: gadfly daily update (created, turned off, on the schedule 30 8 * * 1-5)\n" +
		"Read each new automation in Orca, and turn it on there.\n"
	if got := m.out.String(); got != want {
		t.Errorf("stdout =\n%s\nwant\n%s", got, want)
	}
	// The calls, in their order. Each automation is made for the bot by its name, turned off, with the fixed
	// sentence as its prompt, the binary's full path in its precheck, and the time limit of the settings. An
	// automation of another bot with the same name is not this bot's.
	wantCalls := []string{
		"bot list",
		"automations list",
		"repo list",
		"repo add --path " + folder,
		"automations create --bot Gadfly Reviewer --name gadfly review sweep --prompt " + sweepPrompt + " --trigger 0 9-17 * * 1-5 --precheck " + sweepCheck + " --precheck-timeout 60 --disabled",
		"automations create --bot Gadfly Reviewer --name gadfly daily update --prompt " + dailyPrompt + " --trigger 30 8 * * 1-5 --precheck " + dailyCheck + " --precheck-timeout 60 --disabled",
	}
	if calls := m.calls(); !reflect.DeepEqual(calls, wantCalls) {
		t.Errorf("the calls to orca =\n%s\nwant\n%s", strings.Join(calls, "\n"), strings.Join(wantCalls, "\n"))
	}
	// The project is a git repository on main with one commit, which is what Orca makes a worktree from.
	branch, err := exec.Command("git", "-C", folder, "rev-parse", "--abbrev-ref", "HEAD").Output()
	if err != nil || strings.TrimSpace(string(branch)) != "main" {
		t.Errorf("the project's branch = %q, %v", branch, err)
	}
	count, err := exec.Command("git", "-C", folder, "rev-list", "--count", "HEAD").Output()
	if err != nil || strings.TrimSpace(string(count)) != "1" {
		t.Errorf("the project's commits = %q, %v", count, err)
	}
	// The state: the bot, both ids, and the folder of each program that was found. The stand-in folder holds
	// orca, and git is the machine's own.
	st := m.state()
	if st.Bot != "Gadfly Reviewer" || !reflect.DeepEqual(st.Automations, map[string]string{Sweep: "auto-sweep", Daily: "auto-daily"}) {
		t.Errorf("the state = %+v", st)
	}
	if st.Tools["orca"] != m.d.Path() || st.Tools["git"] == "" {
		t.Errorf("the recorded folders = %+v, want orca in %s and git in its own folder", st.Tools, m.d.Path())
	}
	if _, recorded := st.Tools["loupe"]; recorded && st.Tools["loupe"] == "" {
		t.Errorf("a program that was not found has an empty folder on record: %+v", st.Tools)
	}
}

func TestSetupAdoptsWhatIsThereAndMakesNoSecond(t *testing.T) {
	m := newMachine(t)
	project := `{"id":"repo-7","displayName":"code-reviews","path":"/work/code-reviews"}`
	// The sweep's automation is there under its name, with a prompt of the owner's own. The daily one is not.
	m.orca(theBot, project, automation("auto-1", "gadfly review sweep", "bot-1", "Hourly review sweep, by hand.", "", true)+","+
		automation("auto-2", "the owner's own", "bot-1", "something else", "", true))
	if err := Setup(context.Background(), m.env); err != nil {
		t.Fatal(err)
	}
	want := "bot: Gadfly Reviewer\n" +
		"project: code-reviews at /work/code-reviews (found)\n" +
		"automation: gadfly review sweep (found; its prompt and its precheck differ; `orca-bots gadfly-review update` rewrites them)\n" +
		"automation: gadfly daily update (created, turned off, on the schedule 30 8 * * 1-5)\n" +
		"Read each new automation in Orca, and turn it on there.\n"
	if got := m.out.String(); got != want {
		t.Errorf("stdout =\n%s\nwant\n%s", got, want)
	}
	// Nothing of the bot itself is written, the project is not added again, and the automation that is
	// there is neither made again nor edited.
	for _, call := range m.calls() {
		if strings.HasPrefix(call, "repo add") || strings.HasPrefix(call, "automations edit") || strings.Contains(call, "--name gadfly review sweep") || strings.HasPrefix(call, "bot ") && call != "bot list" {
			t.Errorf("setup called orca %s", call)
		}
	}
	if st := m.state(); !reflect.DeepEqual(st.Automations, map[string]string{Sweep: "auto-1", Daily: "auto-daily"}) {
		t.Errorf("the ids of the state = %+v", st.Automations)
	}

	// With the state file lost, a second setup finds both automations by their names and makes no third.
	if err := os.Remove(statePath(m.env.Settings)); err != nil {
		t.Fatal(err)
	}
	again := newMachine(t)
	again.env.Settings, again.home = m.env.Settings, m.home
	again.orca(theBot, project, automation("auto-1", "gadfly review sweep", "bot-1", sweepPrompt, sweepCheck, true)+","+
		automation("auto-daily", "gadfly daily update", "bot-1", dailyPrompt, dailyCheck, false))
	if err := Setup(context.Background(), again.env); err != nil {
		t.Fatal(err)
	}
	wantAgain := "bot: Gadfly Reviewer\nproject: code-reviews at /work/code-reviews (found)\nautomation: gadfly review sweep (found)\nautomation: gadfly daily update (found)\n"
	if got := again.out.String(); got != wantAgain {
		t.Errorf("stdout of the second setup =\n%s\nwant\n%s", got, wantAgain)
	}
	if calls := again.calls(); !reflect.DeepEqual(calls, []string{"bot list", "automations list", "repo list"}) {
		t.Errorf("the calls of the second setup = %q", calls)
	}
	if st := again.state(); !reflect.DeepEqual(st.Automations, map[string]string{Sweep: "auto-1", Daily: "auto-daily"}) {
		t.Errorf("the ids after the second setup = %+v", st.Automations)
	}
}

func TestSetupRefusesWhatItCannotTellApart(t *testing.T) {
	// Two projects with the name: the reviews would nest under one of them by chance.
	m := newMachine(t)
	m.orca(theBot, `{"id":"r1","displayName":"code-reviews","path":"/a/code-reviews"},{"id":"r2","displayName":"code-reviews","path":"/b/code-reviews"}`, "")
	refusal := refusalOf(t, Setup(context.Background(), m.env))
	if refusal.Msg != `Orca has 2 projects named "code-reviews": /a/code-reviews, /b/code-reviews` {
		t.Errorf("the refusal = %+v", refusal)
	}
	for _, call := range m.calls() {
		if strings.HasPrefix(call, "repo add") || strings.HasPrefix(call, "automations create") {
			t.Errorf("setup called orca %s", call)
		}
	}

	// Two bots with the name.
	m = newMachine(t)
	m.orca(theBot+`,{"id":"bot-3","name":"Gadfly Reviewer","paused":false}`, "", "")
	if refusal := refusalOf(t, Setup(context.Background(), m.env)); refusal.Msg != `Orca has 2 bots named "Gadfly Reviewer"` {
		t.Errorf("the refusal = %+v", refusal)
	}

	// The project's folder holds somebody's files, and is no git repository.
	m = newMachine(t)
	m.orca(theBot, "", "")
	folder := filepath.Join(m.home, "orca", "projects", "code-reviews")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "notes.txt"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if refusal := refusalOf(t, Setup(context.Background(), m.env)); refusal.Msg != folder+" exists, holds files and is not a git repository" {
		t.Errorf("the refusal = %+v", refusal)
	}
	if _, err := os.Stat(filepath.Join(folder, ".git")); err == nil {
		t.Error("the folder was made a git repository")
	}

	// An Orca that is not there is a refusal that says so, and no fault.
	m = newMachine(t)
	m.d = standin.Only(t, "git")
	if refusal := refusalOf(t, Setup(context.Background(), m.env)); !strings.HasPrefix(refusal.Msg, "Orca does not answer: ") {
		t.Errorf("the refusal = %+v", refusal)
	}
}

func TestUpdateRewritesTheStringsThatDifferAndNothingElse(t *testing.T) {
	m := newMachine(t)
	old := "Hourly review sweep for my owner.\n\n1. Find the workspace.\n2. Start one worker."
	m.orca(theBot, "", automation("auto-1", "gadfly review sweep", "bot-1", old, "", true)+","+
		automation("auto-2", "gadfly daily update", "bot-1", dailyPrompt, dailyCheck, false)+","+
		automation("auto-3", "the owner's own", "bot-1", "something else", "", true))
	done, err := Update(context.Background(), m.env)
	if err != nil || done.Edited != 1 || done.Nothing != "" {
		t.Fatalf("done %+v, err %v, want one edit", done, err)
	}
	// The old prompt has several lines, so it is its owner's own text, and Orca held the only copy. It is
	// kept whole in a file of the state folder, and the report names that file.
	kept, err := filepath.Glob(filepath.Join(settings.StateDir(m.env.Settings), "gadfly-review-replaced", "sweep-prompt-*.md"))
	if err != nil || len(kept) != 1 {
		t.Fatalf("the files of replaced prompts = %q, %v, want one", kept, err)
	}
	if text, err := os.ReadFile(kept[0]); err != nil || string(text) != old+"\n" {
		t.Errorf("the kept prompt = %q, %v, want the whole old prompt", text, err)
	}
	want := "updated the automation gadfly review sweep\n  its prompt was: Hourly review sweep for my owner. (and 3 more lines; the whole prompt is in " + kept[0] + ")\n  its precheck was: none\n"
	if got := m.out.String(); got != want {
		t.Errorf("stdout =\n%s\nwant\n%s", got, want)
	}
	// The edit passes the id, both strings and the precheck's time limit, which an edit resets. It passes
	// no schedule, and nothing that turns the automation on or off.
	wantCalls := []string{"bot list", "automations list",
		"automations edit --id auto-1 --prompt " + sweepPrompt + " --precheck " + sweepCheck + " --precheck-timeout 60"}
	if calls := m.calls(); !reflect.DeepEqual(calls, wantCalls) {
		t.Errorf("the calls to orca =\n%s\nwant\n%s", strings.Join(calls, "\n"), strings.Join(wantCalls, "\n"))
	}
	if st := m.state(); st.Bot != "Gadfly Reviewer" || st.Automations[Sweep] != "auto-1" || st.Tools["orca"] != m.d.Path() {
		t.Errorf("the state = %+v", st)
	}
	if stale, err := Stale(context.Background(), m.env); err != nil || !stale {
		t.Errorf("stale = %v, %v, want true while Orca still answers with the old strings", stale, err)
	}

	// With both current there is nothing to edit, and nothing is printed.
	m = newMachine(t)
	m.orca(theBot, "", automation("auto-1", "gadfly review sweep", "bot-1", sweepPrompt, sweepCheck, true))
	if done, err := Update(context.Background(), m.env); err != nil || done != (Outcome{}) || m.out.Len() != 0 {
		t.Errorf("done %+v, err %v, stdout %q, want nothing", done, err, m.out)
	}
	if stale, err := Stale(context.Background(), m.env); err != nil || stale {
		t.Errorf("stale = %v, %v, want false", stale, err)
	}
	// A precheck that differs alone is rewritten too. Its time limit is the same, and gets no line.
	m = newMachine(t)
	m.orca(theBot, "", automation("auto-1", "gadfly review sweep", "bot-1", sweepPrompt, "/old/place/gadfly sweep --check", true))
	if done, err := Update(context.Background(), m.env); err != nil || done.Edited != 1 || m.out.String() != "updated the automation gadfly review sweep\n  its precheck was: /old/place/gadfly sweep --check\n" {
		t.Errorf("done %+v, err %v, stdout %q", done, err, m.out)
	}
	// A prompt of one line is printed whole, and no file is kept: such a prompt is gadfly's own sentence
	// with another path.
	m = newMachine(t)
	m.orca(theBot, "", automation("auto-1", "gadfly review sweep", "bot-1", "Run `/old/place/gadfly bot print sweep` and follow what it prints.", sweepCheck, true))
	if done, err := Update(context.Background(), m.env); err != nil || done.Edited != 1 ||
		m.out.String() != "updated the automation gadfly review sweep\n  its prompt was: Run `/old/place/gadfly bot print sweep` and follow what it prints.\n" {
		t.Errorf("done %+v, err %v, stdout %q", done, err, m.out)
	}
	if _, err := os.Stat(filepath.Join(settings.StateDir(m.env.Settings), "gadfly-review-replaced")); err == nil {
		t.Error("a prompt of one line was kept in a file")
	}
}

func TestAnOldPromptThatCannotBeKeptIsNotReplaced(t *testing.T) {
	m := newMachine(t)
	m.orca(theBot, "", automation("auto-1", "gadfly review sweep", "bot-1", "The owner's own steps.\n1. One.\n2. Two.", "", true))
	// The folder for the replaced prompts cannot be made: a file has its name.
	state := settings.StateDir(m.env.Settings)
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "gadfly-review-replaced"), []byte("in the way\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	done, err := Update(context.Background(), m.env)
	if err == nil || !strings.Contains(err.Error(), "keep the old prompt of the sweep automation") || done.Edited != 0 {
		t.Errorf("done %+v, err %v, want a failure that names the prompt", done, err)
	}
	// Orca still holds the only copy, so it was not asked to replace it.
	for _, call := range m.calls() {
		if strings.HasPrefix(call, "automations edit") {
			t.Errorf("update called orca %s", call)
		}
	}
}

func TestAPrecheckTimeLimitThatDiffersIsRewritten(t *testing.T) {
	// The settings give a precheck 90 seconds, and Orca still stops it after the 60 that it was made with. The
	// precheck's command holds Orca's limit, so it differs too, and the edit writes both.
	sweepCheck90 := strings.TrimSuffix(sweepCheck, "60") + "90"
	m := newMachine(t)
	m.settings(`{"gadfly-review": {"precheckSeconds": 90}}`)
	m.orca(theBot, "", automation("auto-1", "gadfly review sweep", "bot-1", sweepPrompt, sweepCheck, true))
	m.d.Add("orca", standin.Answer{When: []string{"automations", "runs"}, Stdout: ok(`{"runs":[]}`)})
	if stale, err := Stale(context.Background(), m.env); err != nil || !stale {
		t.Errorf("stale = %v, %v, want true", stale, err)
	}
	if err := Status(context.Background(), m.env); err != nil || !strings.Contains(m.out.String(), "; its precheck differs; `orca-bots gadfly-review update` rewrites it\n") {
		t.Errorf("status: err %v, stdout %q", err, m.out)
	}
	m.out.Reset()
	done, err := Update(context.Background(), m.env)
	if err != nil || done.Edited != 1 {
		t.Fatalf("done %+v, err %v, want one edit", done, err)
	}
	if got, want := m.out.String(), "updated the automation gadfly review sweep\n  its precheck was: "+sweepCheck+"\n  its precheck's time limit was: 60s, and is now 90s\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	calls := m.calls()
	if want := "automations edit --id auto-1 --prompt " + sweepPrompt + " --precheck " + sweepCheck90 + " --precheck-timeout 90"; calls[len(calls)-1] != want {
		t.Errorf("the edit =\n%s\nwant\n%s", calls[len(calls)-1], want)
	}

	// A limit that its owner changed in Orca, under a current command, is rewritten too.
	m = newMachine(t)
	m.settings(`{"gadfly-review": {"precheckSeconds": 90}}`)
	m.orca(theBot, "", automation("auto-1", "gadfly review sweep", "bot-1", sweepPrompt, sweepCheck90, true))
	m.d.Add("orca", standin.Answer{When: []string{"automations", "runs"}, Stdout: ok(`{"runs":[]}`)})
	if err := Status(context.Background(), m.env); err != nil || !strings.Contains(m.out.String(), "; its precheck's time limit differs; `orca-bots gadfly-review update` rewrites it\n") {
		t.Errorf("status of a limit alone: err %v, stdout %q", err, m.out)
	}
}

func TestAnAutomationThatWasRenamedInOrcaIsFoundByItsId(t *testing.T) {
	// A setup recorded the sweep's automation as auto-1. Its owner then renamed it in Orca.
	renamed := automation("auto-1", "Hourly reviews", "bot-1", "Run `/old/place/gadfly bot print sweep` and follow what it prints.", sweepCheck, true)
	daily := automation("auto-2", "gadfly daily update", "bot-1", dailyPrompt, dailyCheck, true)
	project := `{"id":"repo-7","displayName":"code-reviews","path":"/work/code-reviews"}`
	recorded := State{Bot: "Gadfly Reviewer", Automations: map[string]string{Sweep: "auto-1", Daily: "auto-2"}, Tools: map[string]string{}}
	scene := func(automations string, st State) *machine {
		m := newMachine(t)
		m.orca(theBot+","+otherBot, project, automations)
		m.d.Add("orca", standin.Answer{When: []string{"automations", "runs"}, Stdout: ok(`{"runs":[]}`)})
		if err := WriteState(m.env.Settings, st); err != nil {
			t.Fatal(err)
		}
		return m
	}

	// Setup makes no second sweep beside it.
	m := scene(renamed+","+daily, recorded)
	if err := Setup(context.Background(), m.env); err != nil {
		t.Fatal(err)
	}
	want := "bot: Gadfly Reviewer\nproject: code-reviews at /work/code-reviews (found)\n" +
		"automation: Hourly reviews (found by its id; the setting gadfly-review.sweepName says \"gadfly review sweep\"; its prompt differs; `orca-bots gadfly-review update` rewrites it)\n" +
		"automation: gadfly daily update (found)\n"
	if got := m.out.String(); got != want {
		t.Errorf("stdout of setup =\n%s\nwant\n%s", got, want)
	}
	for _, call := range m.calls() {
		if strings.HasPrefix(call, "automations create") {
			t.Errorf("setup called orca %s", call)
		}
	}
	// Update still rewrites it, and the check before the daily run still sees that it is behind.
	m = scene(renamed+","+daily, recorded)
	if stale, err := Stale(context.Background(), m.env); err != nil || !stale {
		t.Errorf("stale = %v, %v, want true", stale, err)
	}
	if done, err := Update(context.Background(), m.env); err != nil || done.Edited != 1 || !strings.HasPrefix(m.out.String(), "updated the automation Hourly reviews\n") {
		t.Errorf("done %+v, err %v, stdout %q", done, err, m.out)
	}
	// Status shows it as the sweep, and not as an automation that is not there.
	m = scene(renamed+","+daily, recorded)
	if err := Status(context.Background(), m.env); err != nil {
		t.Fatal(err)
	}
	if out := m.out.String(); !strings.Contains(out, "automation: Hourly reviews — on, ") || !strings.Contains(out, "  found by its id: the setting gadfly-review.sweepName says \"gadfly review sweep\"\n") ||
		strings.Contains(out, "is not there") || strings.Contains(out, "another automation") {
		t.Errorf("stdout of status =\n%s", out)
	}

	// The name comes first. With an automation of the setting's name, that one is the sweep, and the one on
	// record is one of the bot's others.
	m = scene(renamed+","+daily+","+automation("auto-3", "gadfly review sweep", "bot-1", sweepPrompt, sweepCheck, true), recorded)
	if err := Status(context.Background(), m.env); err != nil {
		t.Fatal(err)
	}
	if out := m.out.String(); !strings.Contains(out, "automation: gadfly review sweep — on, ") || !strings.Contains(out, "another automation of the bot: Hourly reviews (orca-bots leaves it alone)\n") {
		t.Errorf("stdout of status, with an automation of the name =\n%s", out)
	}
	// An id on record that is another bot's automation now is not this bot's.
	m = scene(automation("auto-1", "Hourly reviews", "bot-2", "another bot's", "", true)+","+daily, recorded)
	if err := Status(context.Background(), m.env); err != nil || !strings.Contains(m.out.String(), "automation: gadfly review sweep is not there; `orca-bots gadfly-review setup` makes it\n") {
		t.Errorf("an id of another bot's automation: err %v, stdout %q", err, m.out)
	}
	// An owner takes an automation back by renaming it and giving it a prompt of their own. gadfly then
	// leaves it alone: an update rewrites nothing of it, and status lists it with the bot's other automations.
	back := automation("auto-1", "My own sweep", "bot-1", "My own steps.\n1. One.\n2. Two.", "", true)
	m = scene(back+","+daily, recorded)
	if done, err := Update(context.Background(), m.env); err != nil || done.Edited != 0 || m.out.Len() != 0 {
		t.Errorf("an automation that was taken back: done %+v, err %v, stdout %q", done, err, m.out)
	}
	for _, call := range m.calls() {
		if strings.HasPrefix(call, "automations edit") {
			t.Errorf("update called orca %s", call)
		}
	}
	if stale, err := Stale(context.Background(), m.env); err != nil || stale {
		t.Errorf("an automation that was taken back: stale = %v, %v", stale, err)
	}
	m = scene(back+","+daily, recorded)
	if err := Status(context.Background(), m.env); err != nil || !strings.Contains(m.out.String(), "automation: gadfly review sweep is not there; `orca-bots gadfly-review setup` makes it\n") ||
		!strings.Contains(m.out.String(), "another automation of the bot: My own sweep (orca-bots leaves it alone)\n") {
		t.Errorf("status of an automation that was taken back: err %v, stdout %q", err, m.out)
	}
	// Under the setting's name, a prompt of the owner's own is the hand-over: gadfly rewrites it.
	m = scene(automation("auto-9", "gadfly review sweep", "bot-1", "My own steps.\n1. One.", "", true)+","+daily, recorded)
	if done, err := Update(context.Background(), m.env); err != nil || done.Edited != 1 {
		t.Errorf("an automation of the setting's name with the owner's prompt: done %+v, err %v", done, err)
	}

	// One automation is never both. With one name for both kinds in the settings, the automation of that
	// name is the sweep, and the daily update is not there.
	m = scene(automation("auto-1", "the one", "bot-1", sweepPrompt, sweepCheck, true), State{Automations: map[string]string{}, Tools: map[string]string{}})
	m.settings(`{"gadfly-review": {"sweepName": "the one", "dailyName": "the one"}}`)
	if err := Status(context.Background(), m.env); err != nil || !strings.Contains(m.out.String(), "automation: the one — on, ") ||
		!strings.Contains(m.out.String(), "automation: the one is not there; `orca-bots gadfly-review setup` makes it\n") {
		t.Errorf("one name for both kinds: err %v, stdout %q", err, m.out)
	}
	// So with an id that the state records for both kinds: it is the sweep's, whose sentence it holds.
	m = scene(renamed, State{Automations: map[string]string{Sweep: "auto-1", Daily: "auto-1"}, Tools: map[string]string{}})
	if err := Status(context.Background(), m.env); err != nil || !strings.Contains(m.out.String(), "automation: gadfly daily update is not there; `orca-bots gadfly-review setup` makes it\n") {
		t.Errorf("one id for both kinds: err %v, stdout %q", err, m.out)
	}
}

func TestUpdateDoesNothingWhereThereIsNothingToUpdate(t *testing.T) {
	// No bot of the name, and a bot with no automation.
	for name, automations := range map[string][3]string{
		"no bot":        {otherBot, automation("auto-1", "gadfly review sweep", "bot-2", "another bot's", "", true), `Orca has no bot named "Gadfly Reviewer", which is the name of the setting gadfly-review.name`},
		"no automation": {theBot, "", `the bot "Gadfly Reviewer" has no automation named "gadfly review sweep" or "gadfly daily update", which are the names of the settings gadfly-review.sweepName and gadfly-review.dailyName; ` + "`orca-bots gadfly-review setup` makes them"},
	} {
		m := newMachine(t)
		m.orca(automations[0], "", automations[1])
		// It reports no failure, prints nothing, and says in its outcome why nothing was looked at: a
		// person who runs the command must not be told that the automations are current.
		if done, err := Update(context.Background(), m.env); err != nil || done.Edited != 0 || done.Nothing != automations[2] || m.out.Len() != 0 {
			t.Errorf("%s: done %+v, err %v, stdout %q", name, done, err, m.out)
		}
		if _, found, _ := ReadState(m.env.Settings); found {
			t.Errorf("%s: a state file was written", name)
		}
		if stale, err := Stale(context.Background(), m.env); err != nil || stale {
			t.Errorf("%s: stale = %v, %v", name, stale, err)
		}
	}
	// No Orca on this machine.
	m := newMachine(t)
	m.d = standin.Only(t, "git")
	if done, err := Update(context.Background(), m.env); err != nil || done.Edited != 0 || !strings.HasPrefix(done.Nothing, "Orca does not answer (") {
		t.Errorf("no Orca: done %+v, err %v", done, err)
	}
	if stale, err := Stale(context.Background(), m.env); err != nil || stale {
		t.Errorf("no Orca: stale = %v, %v", stale, err)
	}
	// An Orca from before bots answers `bot list` as a command that it does not know. Such a machine has no
	// bot, so an update of gadfly must not fail on it.
	m = newMachine(t)
	m.d.Add("orca", standin.Answer{Stdout: `{"ok":false,"error":{"code":"invalid_argument","message":"Unknown command: bot list"}}` + "\n", Status: 1})
	if done, err := Update(context.Background(), m.env); err != nil || done.Edited != 0 || !strings.HasPrefix(done.Nothing, "this Orca has no bots (") {
		t.Errorf("an Orca from before bots: done %+v, err %v", done, err)
	}
	if stale, err := Stale(context.Background(), m.env); err != nil || stale {
		t.Errorf("an Orca from before bots: stale = %v, %v", stale, err)
	}
	for name, command := range map[string]func() error{
		"setup":  func() error { return Setup(context.Background(), m.env) },
		"status": func() error { return Status(context.Background(), m.env) },
	} {
		if refusal := refusalOf(t, command()); !strings.HasPrefix(refusal.Msg, "this Orca lacks a command that the bot needs: ") || !strings.HasPrefix(refusal.Fix, "update Orca") {
			t.Errorf("%s with an Orca from before bots: %+v", name, refusal)
		}
	}
	// An Orca that answers, and refuses the edit, is a failure. The prompt of several lines that was kept
	// for the edit is removed again: Orca still holds it, and no line would name the copy.
	m = newMachine(t)
	m.d.Add("orca", standin.Answer{When: []string{"automations", "edit"}, Stdout: `{"ok":false,"error":{"code":"invalid_argument","message":"the precheck is too long"}}` + "\n", Status: 1})
	m.orca(theBot, "", automation("auto-1", "gadfly review sweep", "bot-1", "The owner's own steps.\n1. One.", "", true))
	if _, err := Update(context.Background(), m.env); err == nil || !strings.Contains(err.Error(), "the precheck is too long") {
		t.Errorf("a refused edit: err = %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(settings.StateDir(m.env.Settings), "gadfly-review-replaced", "*")); len(left) != 0 {
		t.Errorf("a refused edit left the copies %q", left)
	}
}

func TestStatusShowsTheBotItsAutomationsAndTheSkippedRuns(t *testing.T) {
	m := newMachine(t)
	m.orca(`{"id":"bot-1","name":"Gadfly Reviewer","paused":true}`, "",
		automation("auto-1", "gadfly review sweep", "bot-1", sweepPrompt, sweepCheck, true)+","+
			automation("auto-2", "gadfly daily update", "bot-1", "old words", dailyCheck, false)+","+
			automation("auto-3", "the owner's own", "bot-1", "something else", "", true))
	m.d.Add("orca",
		standin.Answer{When: []string{"automations", "runs", "--id", "auto-1"}, Stdout: ok(`{"runs":[{"status":"skipped_precheck"},{"status":"completed"},{"status":"skipped_precheck"},{"status":"failed","error":"x"}]}`)},
		standin.Answer{When: []string{"automations", "runs", "--id", "auto-2"}, Stdout: ok(`{"runs":[]}`)},
	)
	// The state records orca in a folder that no longer holds it, and git in one that does.
	gone := filepath.Join(m.home, "old-bin")
	if err := WriteState(m.env.Settings, State{Bot: "Gadfly Reviewer", Automations: map[string]string{}, Tools: map[string]string{"orca": gone, "gh": m.d.Path()}}); err != nil {
		t.Fatal(err)
	}
	m.d.Add("gh", standin.Answer{})
	if err := Status(context.Background(), m.env); err != nil {
		t.Fatal(err)
	}
	want := "bot: Gadfly Reviewer (paused)\n" +
		"automation: gadfly review sweep — on, on the schedule 0 9-17 * * 1-5; its prompt and its precheck are current\n" +
		"  its precheck skipped 2 of its last 4 runs\n" +
		"automation: gadfly daily update — off, on the schedule 0 9-17 * * 1-5; its prompt differs; `orca-bots gadfly-review update` rewrites it\n" +
		"  its precheck skipped 0 of its last 0 runs\n" +
		"another automation of the bot: the owner's own (orca-bots leaves it alone)\n" +
		"orca is no longer in " + gone + ", where a precheck looks for it; `orca-bots gadfly-review update` records where it is now\n"
	if got := m.out.String(); got != want {
		t.Errorf("stdout =\n%s\nwant\n%s", got, want)
	}
	// It asked for as many runs as the setting gives, and changed nothing.
	for _, call := range m.calls() {
		if strings.HasPrefix(call, "automations runs") && !strings.HasSuffix(call, "--limit 50") {
			t.Errorf("status asked %s", call)
		}
		if strings.HasPrefix(call, "automations edit") || strings.HasPrefix(call, "automations create") || strings.HasPrefix(call, "repo add") {
			t.Errorf("status called orca %s", call)
		}
	}

	// With no bot it says how to make one. With an automation that is not there it names the command.
	m = newMachine(t)
	m.orca(otherBot, "", "")
	if refusal := refusalOf(t, Status(context.Background(), m.env)); !strings.Contains(refusal.Fix, "orca-bots gadfly-review print setup") {
		t.Errorf("the refusal = %+v", refusal)
	}
	m = newMachine(t)
	m.orca(theBot, "", "")
	if err := Status(context.Background(), m.env); err != nil || !strings.Contains(m.out.String(), "automation: gadfly review sweep is not there; `orca-bots gadfly-review setup` makes it\n") {
		t.Errorf("err %v, stdout %q", err, m.out)
	}
}

func TestPrintGivesEachTextWithTheSettingsValuesInPlace(t *testing.T) {
	m := newMachine(t)
	// The texts name the gadfly that is on PATH, which is the stand-in.
	gadfly := filepath.Join(m.d.Path(), "gadfly")
	path := settings.FilePath(m.env.Settings)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"gadfly-review": {"name": "Review Bot", "project": "reviews", "sweepName": "the sweep", "dailyName": "the update"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, wants := range map[string][]string{
		Sweep: {"the project `reviews`", "there is no reviews project. Run `" + binary + " gadfly-review setup`.", "with `sweep --quiet-repeats` as its arguments",
			"\norca orchestration worker-start --worktree \"<workspace>\" --agent claude --task-title \"Review sweep\" --spec-file - <<'SPEC'\n", "\nSPEC\n", "NO_REPLY"},
		Daily:      {"Run `" + gadfly + " update` for your owner, and then `" + binary + " update`", "`error:` or `fix:`", "updated the automation"},
		SetupSteps: {"   Review Bot\n", "`the sweep`", "`the update`", "the Orca project `reviews`"},
	} {
		text, err := Print(m.env, name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("the text %s lacks %q:\n%s", name, want, text)
			}
		}
		if strings.Contains(text, "{{") || strings.Contains(text, "Gadfly Reviewer") || strings.Contains(text, "code-reviews") {
			t.Errorf("the text %s holds a value that was not filled in, or a built-in one:\n%s", name, text)
		}
	}
	// It asks Orca nothing and writes nothing.
	if calls := m.calls(); len(calls) != 0 {
		t.Errorf("print called orca: %q", calls)
	}
	if _, found, _ := ReadState(m.env.Settings); found {
		t.Error("print wrote the state file")
	}
	if refusal := refusalOf(t, func() error { _, err := Print(m.env, "hourly"); return err }()); refusal.Fix != "the texts are sweep, daily, setup" {
		t.Errorf("the refusal = %+v", refusal)
	}
}

func TestABinaryInAFolderWithASpaceIsOneWordOfBothStrings(t *testing.T) {
	m := newMachine(t)
	m.env.Executable = func() (string, error) { return "/Users/octo/My Tools/it's/orca-bots", nil }
	m.orca(theBot, "", automation("auto-1", "gadfly review sweep", "bot-1", "old", "", true))
	if _, err := Update(context.Background(), m.env); err != nil {
		t.Fatal(err)
	}
	quoted := `'/Users/octo/My Tools/it'\''s/orca-bots'`
	want := "automations edit --id auto-1 --prompt Run `" + quoted + " gadfly-review print sweep` and follow what it prints. --precheck " + quoted + " gadfly-review precheck sweep --seconds 60 --precheck-timeout 60"
	if calls := m.calls(); calls[len(calls)-1] != want {
		t.Errorf("the edit =\n%s\nwant\n%s", calls[len(calls)-1], want)
	}
}

func TestThePrecheckPathIsTheSettingOrElseTheRecordedFolders(t *testing.T) {
	m := newMachine(t)
	// With no state there is nothing to add.
	if folders := PrecheckPath(m.env); len(folders) != 0 {
		t.Errorf("with no state: %q", folders)
	}
	// The recorded folders, each once, in the order of the programs.
	if err := WriteState(m.env.Settings, State{Tools: map[string]string{"loupe": "/opt/tools", "orca": "/Applications/Orca/bin", "gh": "/opt/tools", "git": "/usr/bin"}}); err != nil {
		t.Fatal(err)
	}
	if folders, want := PrecheckPath(m.env), []string{"/Applications/Orca/bin", "/opt/tools", "/usr/bin"}; !reflect.DeepEqual(folders, want) {
		t.Errorf("the recorded folders = %q, want %q", folders, want)
	}
	// The setting takes their place.
	own := t.TempDir()
	path := settings.FilePath(m.env.Settings)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"gadfly-review": {"precheckPath": [`+quote(own)+`]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if folders := PrecheckPath(m.env); !reflect.DeepEqual(folders, []string{own}) {
		t.Errorf("with the setting: %q, want %q", folders, own)
	}
	// A folder under the home folder is written with ~ in the settings. PATH takes no ~, so the folder goes
	// onto it written out.
	tools := filepath.Join(m.home, "tools")
	if err := os.MkdirAll(tools, 0o755); err != nil {
		t.Fatal(err)
	}
	m.settings(`{"gadfly-review": {"precheckPath": ["~/tools"]}}`)
	if folders := PrecheckPath(m.env); !reflect.DeepEqual(folders, []string{tools}) {
		t.Errorf("with a folder under ~: %q, want %q", folders, tools)
	}
}

func TestTheSpecOfTheSweepsStepsReachesOrcaAsItIsWritten(t *testing.T) {
	// The bot types the command of the steps into a shell. The spec holds backticks and both kinds of
	// quotes, which a shell changes inside an argument. So the steps hand it to Orca on stdin, and this runs
	// the command as it is printed, in each shell that a bot's terminal can have.
	m := newMachine(t)
	text, err := Print(m.env, Sweep)
	if err != nil {
		t.Fatal(err)
	}
	_, after, found := strings.Cut(text, "\n```sh\n")
	command, _, closed := strings.Cut(after, "\n```\n")
	if !found || !closed {
		t.Fatalf("the steps hold no fenced command:\n%s", text)
	}
	if strings.Contains(command, "--spec ") {
		t.Errorf("the command passes the spec as an argument:\n%s", command)
	}
	_, spec, _ := strings.Cut(command, "<<'SPEC'\n")
	spec = strings.TrimSuffix(spec, "\nSPEC")
	for _, want := range []string{"with `sweep --quiet-repeats` as its arguments", `"Your pick"`, "worker_done"} {
		if !strings.Contains(spec, want) {
			t.Errorf("the spec lacks %q:\n%s", want, spec)
		}
	}
	// The stand-in Orca writes what it reads on stdin to a file.
	got := filepath.Join(t.TempDir(), "spec.txt")
	m.d.Add("orca", standin.Answer{When: []string{"orchestration", "worker-start"}, Run: `/bin/cat > '` + got + `'`})
	for _, shell := range []string{"sh", "bash", "zsh"} {
		if _, err := exec.LookPath(shell); err != nil {
			continue
		}
		_ = os.Remove(got)
		run := exec.Command(shell, "-c", strings.Replace(command, "<workspace>", "id:r1::/work/code-reviews", 1))
		if out, err := run.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", shell, err, out)
		}
		if read, err := os.ReadFile(got); err != nil || string(read) != spec+"\n" {
			t.Errorf("%s handed Orca\n%s\nwant\n%s", shell, read, spec)
		}
	}
	calls := m.d.Calls("orca")
	if len(calls) == 0 || strings.Join(calls[0], " ") != "orchestration worker-start --worktree id:r1::/work/code-reviews --agent claude --task-title Review sweep --spec-file -" {
		t.Errorf("the calls to orca = %q", calls)
	}
}

func TestABuildThatIsNoReleaseSaysThatTheAutomationsNowRunIt(t *testing.T) {
	line := "This orca-bots is no release (v4.0.0-3-gabc1234), and the automations now run it at " + binary + ". `orca-bots update` does not replace such a build: run `orca-bots gadfly-review update` with a released orca-bots to point them at that one.\n"
	// A setup that made an automation, and an update that rewrote one.
	m := newMachine(t)
	m.env.Version = "v4.0.0-3-gabc1234"
	m.orca(theBot, `{"id":"repo-7","displayName":"code-reviews","path":"/work/code-reviews"}`, "")
	if err := Setup(context.Background(), m.env); err != nil || !strings.HasSuffix(m.out.String(), "turn it on there.\n"+line) {
		t.Errorf("setup: err %v, stdout %q", err, m.out)
	}
	m = newMachine(t)
	m.env.Version = "v4.0.0-3-gabc1234"
	m.orca(theBot, "", automation("auto-1", "gadfly review sweep", "bot-1", "old", sweepCheck, true))
	if _, err := Update(context.Background(), m.env); err != nil || !strings.HasSuffix(m.out.String(), "  its prompt was: old\n"+line) {
		t.Errorf("update: err %v, stdout %q", err, m.out)
	}
	// One that wrote nothing into Orca says nothing.
	m = newMachine(t)
	m.env.Version = "v4.0.0-3-gabc1234"
	m.orca(theBot, "", automation("auto-1", "gadfly review sweep", "bot-1", sweepPrompt, sweepCheck, true))
	if _, err := Update(context.Background(), m.env); err != nil || m.out.Len() != 0 {
		t.Errorf("update with nothing to rewrite: err %v, stdout %q", err, m.out)
	}
}

func TestTheProjectIsARepositoryOfItsOwnUnderTheSettingsName(t *testing.T) {
	// The home folder is a git repository, as a home folder with its dotfiles under git is. The project's
	// folder is there, empty, inside it.
	m := newMachine(t)
	m.orca(theBot, "", "")
	if out, err := exec.Command("git", "-C", m.home, "init", "-q", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	folder := filepath.Join(m.home, "orca", "projects", "code-reviews")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Setup(context.Background(), m.env); err != nil {
		t.Fatal(err)
	}
	// The folder was made a repository of its own, with its commit, and that folder was added to Orca.
	top, err := exec.Command("git", "-C", folder, "rev-parse", "--show-toplevel").Output()
	if err != nil || strings.TrimSpace(string(top)) != folder {
		t.Errorf("the project's top folder = %q, %v, want %s", top, err, folder)
	}
	if count, err := exec.Command("git", "-C", folder, "rev-list", "--count", "HEAD").Output(); err != nil || strings.TrimSpace(string(count)) != "1" {
		t.Errorf("the project's commits = %q, %v", count, err)
	}
	if _, err := exec.Command("git", "-C", m.home, "rev-parse", "--verify", "-q", "HEAD").Output(); err == nil {
		t.Error("the commit went into the repository around the project")
	}

	// A folder inside a repository that holds files is somebody's own, as one outside of any is.
	m = newMachine(t)
	m.orca(theBot, "", "")
	if out, err := exec.Command("git", "-C", m.home, "init", "-q", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	folder = filepath.Join(m.home, "orca", "projects", "code-reviews")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "notes.txt"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if refusal := refusalOf(t, Setup(context.Background(), m.env)); refusal.Msg != folder+" exists, holds files and is not a git repository" {
		t.Errorf("the refusal = %+v", refusal)
	}
	for _, call := range m.calls() {
		if strings.HasPrefix(call, "repo add") {
			t.Errorf("setup called orca %s", call)
		}
	}

	// Orca already tracks the folder, under a name that its owner gave it. The bot's steps look for the
	// setting's name, so setup refuses, and makes no automation for a project that no sweep would find.
	m = newMachine(t)
	m.d.Add("orca", standin.Answer{When: []string{"repo", "add"}, Stdout: ok(`{"repo":{"id":"repo-9","displayName":"Old Reviews","path":""}}`)})
	m.orca(theBot, "", "")
	folder = filepath.Join(m.home, "orca", "projects", "code-reviews")
	refusal := refusalOf(t, Setup(context.Background(), m.env))
	if refusal.Msg != "Orca tracks "+folder+` as the project "Old Reviews", and the setting gadfly-review.project names "code-reviews"` ||
		refusal.Fix != "rename the project in Orca, or run `orca-bots settings set gadfly-review.project 'Old Reviews'`" {
		t.Errorf("the refusal = %+v", refusal)
	}
	if strings.Contains(m.out.String(), "(created)") {
		t.Errorf("setup said that it created the project:\n%s", m.out)
	}
	for _, call := range m.calls() {
		if strings.HasPrefix(call, "automations create") {
			t.Errorf("setup called orca %s", call)
		}
	}
}
