package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	shipped "github.com/secondshift-labs/orca-bots"
	"github.com/secondshift-labs/orca-bots/internal/bot"
	"github.com/secondshift-labs/orca-bots/internal/proc"
	"github.com/secondshift-labs/orca-bots/internal/settings"
	"github.com/secondshift-labs/orca-bots/internal/testutil/standin"
)

// orcaBots runs the command line in a test and returns what it printed and its status.
func orcaBots(t *testing.T, deps Deps, args ...string) (stdout, stderr string, status int) {
	t.Helper()
	var out, errOut bytes.Buffer
	deps.Stdin = strings.NewReader("")
	deps.Stdout, deps.Stderr = &out, &errOut
	if deps.Run == nil {
		deps.Run = guarded{t: t}
	}
	if deps.Home == "" {
		// A home folder of its own, so that no test reads the settings of the person who runs it.
		deps.Home = t.TempDir()
	}
	status = Execute(deps, args)
	return out.String(), errOut.String(), status
}

// guarded is the runner of a test that names none. It starts real processes, and none in the background. A
// command that acts as a release and finds a newer one would start the binary that runs with `update`, and
// in a test that binary is the test's own, which would run every test again.
type guarded struct {
	proc.OS
	t *testing.T
}

func (g guarded) Detach(c proc.Cmd, _ string) error {
	g.t.Helper()
	g.t.Errorf("the test started %s %q in the background; give it a runner that records the start", c.Name, c.Args)
	return errors.New("a test starts no process in the background")
}

// machine is a home folder of its own, and stand-ins first on PATH: a gadfly that sets no flavor default, so
// that no test reads the flavor of the person who runs it, and no Orca until a test gives it one.
type machine struct {
	t    *testing.T
	d    *standin.Dir
	deps Deps
}

func newMachine(t *testing.T) *machine {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := &machine{t: t, d: standin.New(t)}
	// The stand-in gadfly sets no default, and has dropped `gadfly bot`.
	m.d.Add("gadfly", standin.Answer{When: []string{"settings", "--format", "json"}, Stdout: "{}\n"},
		standin.Answer{When: []string{"bot"}, Stderr: "error: unknown command \"bot\" for \"gadfly\"\n", Status: 2})
	m.deps = Deps{Home: home, Executable: func() (string, error) { return "/opt/orca-bots/bin/orca-bots", nil }}
	return m
}

// noOrca makes the stand-ins the whole of PATH, with no Orca and no gadfly in it.
func (m *machine) noOrca() *machine {
	m.d = standin.Only(m.t)
	return m
}

func (m *machine) settings(text string) {
	m.t.Helper()
	path := settings.FilePath(m.deps.settingsEnv())
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		m.t.Fatal(err)
	}
}

// echoBot is a second bot, to show that the commands come from the registry and not from one bot. It has one
// automation, no project and no image, and a precheck that says what its setting holds.
func echoBot() *bot.Spec {
	return &bot.Spec{
		ID:         "echo",
		Summary:    "Say hello every morning",
		Name:       "Echo",
		Describe:   "I say hello.",
		SetupSteps: "Make a bot named {{botName}}, then run `{{orcaBots}} echo setup`.\n",
		Automations: []bot.Automation{
			{Kind: "hello", About: "the greeting", Name: "echo hello", Schedule: "0 9 * * *", Steps: "Say hello as {{botName}}.\n"},
		},
		Precheck: func(_ context.Context, p bot.Precheck) (bool, error) { return p.Config.Name == "Echo", nil },
		Doctor: func(context.Context, bot.Env) []bot.Row {
			return []bot.Row{{ID: "voice", Summary: "the bot has a voice", OK: true}}
		},
	}
}

func TestVersion(t *testing.T) {
	out, errOut, status := orcaBots(t, Deps{}, "--version")
	if out != "orca-bots dev\n" || errOut != "" || status != 0 {
		t.Errorf("a build that sets no version: out %q, stderr %q, status %d", out, errOut, status)
	}
	out, _, status = orcaBots(t, Deps{Version: "1.2.0"}, "--version")
	if out != "orca-bots 1.2.0\n" || status != 0 {
		t.Errorf("a release: out %q, status %d", out, status)
	}
}

func TestNoCommandPrintsTheHelp(t *testing.T) {
	out, errOut, status := orcaBots(t, Deps{})
	if status != 0 || errOut != "" {
		t.Errorf("status %d, stderr %q", status, errOut)
	}
	for _, want := range []string{"Set up and keep the Orca bots", "Setup:\n", "Bots:\n", "Skills:\n", "doctor", "gadfly-review status", "gadfly-review precheck", "skills get", "--version"} {
		if !strings.Contains(out, want) {
			t.Errorf("the help lacks %q:\n%s", want, out)
		}
	}
	help, _, _ := orcaBots(t, Deps{}, "--help")
	if help != out {
		t.Error("--help prints something other than a bare orca-bots does")
	}
}

func TestWrongArgumentsExitTwo(t *testing.T) {
	for args, want := range map[string]string{
		"zzz":                          `error: unknown command "zzz" for "orca-bots"` + "\n",
		"--nope":                       "error: unknown flag: --nope\n",
		"doctor --nope":                "error: unknown flag: --nope\n",
		"doctor extra":                 `error: unknown command "extra" for "orca-bots doctor"` + "\n",
		"gadfly-review bogus":          `error: unknown command "bogus" for "orca-bots gadfly-review"` + "\n",
		"gadfly-review print":          "error: gadfly-review print takes the name of one text: sweep, daily, setup\n",
		"gadfly-review print daily x":  "error: gadfly-review print takes the name of one text: sweep, daily, setup\n",
		"gadfly-review precheck setup": "error: gadfly-review precheck takes the kind of one automation: sweep, daily\n",
		"gadfly-review image":          "error: gadfly-review image takes the file to write, such as gadfly-reviewer.png\n",
		"update --check --plugins":     "error: --check and --plugins are each used alone\n",
		"settings --format yaml":       "error: --format takes text or json, and got 'yaml'\n",
		"doctor --for nobody":          "error: --for takes the id of a bot: gadfly-review, and got 'nobody'\n",
		"completion tcsh":              "error: completion takes the name of one shell: bash, zsh, fish, powershell\n",
	} {
		out, errOut, status := orcaBots(t, Deps{}, strings.Fields(args)...)
		if status != 2 || errOut != want || out != "" {
			t.Errorf("orca-bots %s: out %q, stderr %q, status %d", args, out, errOut, status)
		}
	}
}

func TestRunGivesEveryErrorAKind(t *testing.T) {
	plain := run(func(*cobra.Command, []string) error { return errors.New("it broke") })(nil, nil)
	var e *Error
	if !errors.As(plain, &e) || e.Kind != Fault || e.Msg != "it broke" {
		t.Errorf("an error with no kind became %#v, want a fault", plain)
	}
	kept := run(func(*cobra.Command, []string) error { return usage("wrong") })(nil, nil)
	if !errors.As(kept, &e) || e.Kind != Usage {
		t.Errorf("a usage error became %#v", kept)
	}
	if err := run(func(*cobra.Command, []string) error { return nil })(nil, nil); err != nil {
		t.Errorf("no error became %v", err)
	}
}

func TestDepsPreferTheirOwnVersions(t *testing.T) {
	if got := (Deps{}).version(); got != version {
		t.Errorf("version() = %q, want the stamped %q", got, version)
	}
	if got := (Deps{Version: "1.2.3", PluginVersion: "1.2.3"}).pluginVersion(); got != "1.2.3" {
		t.Errorf("pluginVersion() = %q", got)
	}
	// A build that stamped no plugin version reads it from the package.json that the binary carries.
	want := pluginVersion
	if want == "" {
		want = shipped.PluginVersion()
	}
	if got := (Deps{}).pluginVersion(); got != want || got == "" {
		t.Errorf("pluginVersion() = %q, want %q", got, want)
	}
}

// Each bot of the registry is a command of its own, with the same commands, and its keys are in the settings.
// A second bot needs nothing of the command line but its spec.
func TestEachBotOfTheRegistryGetsItsCommandsAndItsSettings(t *testing.T) {
	m := newMachine(t)
	m.deps.Bots = []*bot.Spec{echoBot()}
	out, _, status := orcaBots(t, m.deps, "--help")
	if status != 0 || !strings.Contains(out, "echo status") || !strings.Contains(out, "echo precheck") || strings.Contains(out, "gadfly-review") {
		t.Errorf("status %d, help:\n%s", status, out)
	}
	// A bot with no image has no image command.
	if strings.Contains(out, "echo image") {
		t.Errorf("a bot with no image has an image command:\n%s", out)
	}
	out, _, status = orcaBots(t, m.deps, "bots")
	if status != 0 || out != "echo  Say hello every morning (automations: hello)\n" {
		t.Errorf("bots: status %d, out %q", status, out)
	}
	out, _, status = orcaBots(t, m.deps, "echo", "print", "hello")
	if status != 0 || out != "Say hello as Echo.\n" {
		t.Errorf("print: status %d, out %q", status, out)
	}
	out, _, status = orcaBots(t, m.deps, "echo", "print", "setup")
	if status != 0 || out != "Make a bot named Echo, then run `/opt/orca-bots/bin/orca-bots echo setup`.\n" {
		t.Errorf("print setup: status %d, out %q", status, out)
	}
	// The bot's keys are under its id, with no project, and the precheck reads them.
	out, _, _ = orcaBots(t, m.deps, "settings")
	for _, want := range []string{"echo.name ", "echo.helloName ", "echo.helloSchedule ", "echo.precheckSeconds "} {
		if !strings.Contains(out, want) {
			t.Errorf("the settings lack %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "echo.project") {
		t.Errorf("a bot with no project has its keys:\n%s", out)
	}
	if _, _, status := orcaBots(t, m.deps, "echo", "precheck", "hello"); status != 0 {
		t.Errorf("the precheck with the built-in name: status %d", status)
	}
	if out, errOut, status := orcaBots(t, m.deps, "settings", "set", "echo.name", "Other"); status != 0 || out != "echo.name = Other\n" {
		t.Errorf("set: status %d, out %q, stderr %q", status, out, errOut)
	}
	if _, _, status := orcaBots(t, m.deps, "echo", "precheck", "hello"); status != 1 {
		t.Errorf("the precheck with the name set: status %d, want 1", status)
	}
}

// A bot's id is a command of the first level, beside doctor, settings, update and the rest. A bot whose id
// were one of theirs would hide that command, or be hidden by it.
func TestNoBotOfTheRegistryTakesTheNameOfACommand(t *testing.T) {
	builtIn := map[string]bool{"help": true, "completion": true}
	for _, cmd := range newRoot(Deps{Bots: []*bot.Spec{}}).Commands() {
		builtIn[cmd.Name()] = true
		for _, alias := range cmd.Aliases {
			builtIn[alias] = true
		}
	}
	if len(builtIn) < 6 {
		t.Fatalf("found the commands %v, and orca-bots has more", builtIn)
	}
	for _, s := range (Deps{}).bots() {
		if builtIn[s.ID] {
			t.Errorf("the bot %s has the name of a command of orca-bots", s.ID)
		}
	}
	// Spec.Check refuses each of these names, from its own list, which has to hold every one.
	for name := range builtIn {
		if !slices.Contains(bot.Commands, name) {
			t.Errorf("bot.Commands lacks %s, a command of orca-bots", name)
		}
	}
}
