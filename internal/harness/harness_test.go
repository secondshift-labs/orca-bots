package harness

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/secondshift-labs/orca-bots/internal/proc"
	"github.com/secondshift-labs/orca-bots/internal/testutil/standin"
)

func install(t *testing.T, name, want string) (Outcome, error) {
	t.Helper()
	h, ok := Named(name)
	if !ok {
		t.Fatalf("no harness named %s", name)
	}
	return h.Install(context.Background(), proc.OS{}, want)
}

func TestNamed(t *testing.T) {
	var names []string
	for _, h := range All {
		names = append(names, h.Name)
	}
	if !reflect.DeepEqual(names, []string{"claude", "codex", "pi"}) {
		t.Errorf("harnesses = %q", names)
	}
	if _, ok := Named("cursor"); ok {
		t.Error("a harness that orca-bots does not know was found")
	}
}

func TestPluginVersion(t *testing.T) {
	for _, c := range []struct {
		name, harness, stdout, want string
	}{
		{"claude", "claude", `[{"id":"other@market","version":"9.9.9"},{"id":"orca-bots@orca-bots","version":"3.2.0","scope":"user"}]`, "3.2.0"},
		{"claude, with no scope", "claude", `[{"id":"orca-bots@orca-bots","version":"3.2.0"}]`, "3.2.0"},
		{"claude, a project's entry only", "claude", `[{"id":"orca-bots@orca-bots","version":"3.0.0","scope":"project"},{"id":"orca-bots@orca-bots","version":"3.0.0","scope":"local"}]`, ""},
		{"claude, the user's among projects", "claude", `[{"id":"orca-bots@orca-bots","version":"3.0.0","scope":"local"},{"id":"orca-bots@orca-bots","version":"3.2.0","scope":"user"}]`, "3.2.0"},
		{"claude, not installed", "claude", `[]`, ""},
		{"codex", "codex", `{"installed":[{"pluginId":"orca-bots@orca-bots","version":"3.2.0"}],"available":[]}`, "3.2.0"},
		{"codex, not installed", "codex", `{"installed":[],"available":[]}`, ""},
		{"pi", "pi", "User packages:\n  git:github.com/secondshift-labs/orca-bots@v3.2.0\n", "3.2.0"},
		{"pi, a project's package only", "pi", "Project packages:\n  git:github.com/secondshift-labs/orca-bots@v2.0.0\n", ""},
		{"pi, the user's before a project's", "pi", "User packages:\n  git:github.com/secondshift-labs/orca-bots@v3.2.0\n\nProject packages:\n  git:github.com/secondshift-labs/orca-bots@v2.0.0\n", "3.2.0"},
		{"pi, a branch and not a release", "pi", "  git:github.com/secondshift-labs/orca-bots@main\n", ""},
		// What pi prints: the source, and the folder that holds the package on the line below it, further in.
		{"pi, with the folder below the source", "pi", "User packages:\n  git:github.com/secondshift-labs/orca-bots@v3.2.0\n    /home/u/.pi/agent/git/github.com/secondshift-labs/orca-bots\n", "3.2.0"},
		// Each form that `pi install` takes for a repository.
		{"pi, over ssh in git's short form", "pi", "  git:git@github.com:secondshift-labs/orca-bots@v3.2.0\n", "3.2.0"},
		{"pi, over ssh", "pi", "  ssh://git@github.com/secondshift-labs/orca-bots@v3.2.0\n", "3.2.0"},
		{"pi, over https", "pi", "  https://github.com/secondshift-labs/orca-bots.git@v3.2.0\n", "3.2.0"},
		{"pi, with a note after the source", "pi", "  git:github.com/secondshift-labs/orca-bots@v3.2.0 (filtered)\n", "3.2.0"},
		// Another package whose name starts with ours is not ours.
		{"pi, a package with a longer name", "pi", "  git:github.com/secondshift-labs/orca-bots-extras@v1.0.0\n", ""},
		{"pi, another owner's orca-bots", "pi", "  git:github.com/someone/orca-bots@v3.2.0\n", ""},
		{"pi, from a folder", "pi", "  /home/u/orca-bots\n", ""},
		{"pi, none", "pi", "No packages installed.\n", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := standin.Only(t)
			d.Add(c.harness, standin.Answer{Stdout: c.stdout})
			h, _ := Named(c.harness)
			got, err := h.PluginVersion(context.Background(), proc.OS{})
			if err != nil || got != c.want {
				t.Errorf("version = %q, err %v; want %q", got, err, c.want)
			}
		})
	}
	// A harness that fails, or that prints something else, is an error that names its command.
	d := standin.Only(t)
	d.Add("claude", standin.Answer{Stderr: "boom\nmore\n", Status: 1})
	h, _ := Named("claude")
	if _, err := h.PluginVersion(context.Background(), proc.OS{}); err == nil || err.Error() != "`claude plugin list --json` exited with status 1: boom" {
		t.Errorf("err = %v", err)
	}
	d = standin.Only(t)
	d.Add("codex", standin.Answer{Stdout: "not json"})
	h, _ = Named("codex")
	if _, err := h.PluginVersion(context.Background(), proc.OS{}); err == nil || !strings.Contains(err.Error(), "`codex plugin list --json`: printed no JSON object") {
		t.Errorf("err = %v", err)
	}
}

func TestInstallIntoClaudeCode(t *testing.T) {
	d := standin.Only(t)
	d.Add("claude",
		standin.Answer{When: []string{"plugin", "marketplace", "list"}, Stdout: `[{"name":"other","source":"github","repo":"acme/other"},{"name":"orca-bots","source":"github","repo":"secondshift-labs/orca-bots","ref":"v3.1.0"}]`},
		standin.Answer{When: []string{"plugin", "list"}, Stdout: `[{"id":"orca-bots@orca-bots","version":"3.1.0","scope":"user"}]`},
		standin.Answer{When: []string{"plugin"}},
	)
	got, err := install(t, "claude", "3.2.0")
	if err != nil || !got.Installed {
		t.Fatalf("outcome %+v, err %v", got, err)
	}
	// The commands have the forms of the guide: the marketplace pinned with #, then the plugin from it. The
	// remove and the add name the user's scope, so that a project's settings are never changed.
	want := [][]string{
		{"plugin", "marketplace", "list", "--json"},
		{"plugin", "list", "--json"},
		{"plugin", "marketplace", "remove", "orca-bots", "--scope", "user"},
		{"plugin", "marketplace", "add", "secondshift-labs/orca-bots#v3.2.0", "--scope", "user"},
		{"plugin", "install", "orca-bots@orca-bots"},
	}
	if calls := d.Calls("claude"); !reflect.DeepEqual(calls, want) {
		t.Errorf("calls = %q, want %q", calls, want)
	}
}

// Where only a project's settings declare the marketplace, Claude Code's remove at the user's scope fails,
// and nothing of the user's is in the way of the add. The install goes on.
func TestInstallIntoClaudeCodeWhereOnlyAProjectDeclaresTheMarketplace(t *testing.T) {
	old := []standin.Answer{
		{When: []string{"plugin", "marketplace", "list"}, Stdout: `[{"name":"orca-bots","source":"github","repo":"secondshift-labs/orca-bots"}]`},
		{When: []string{"plugin", "list"}, Stdout: `[{"id":"orca-bots@orca-bots","version":"3.1.0","scope":"project"}]`},
		{When: []string{"plugin", "marketplace", "remove"}, Stderr: "Marketplace 'orca-bots' is not declared in user settings.\n", Status: 1},
	}
	d := standin.Only(t)
	d.Add("claude", append(old, standin.Answer{When: []string{"plugin"}})...)
	got, err := install(t, "claude", "3.2.0")
	if err != nil || !got.Installed {
		t.Fatalf("outcome %+v, err %v", got, err)
	}
	calls := d.Calls("claude")
	if last := calls[len(calls)-1]; strings.Join(last, " ") != "plugin install orca-bots@orca-bots" {
		t.Errorf("the last call = %q, want the plugin's install", last)
	}

	// When the add fails after that, the error names both commands.
	d = standin.Only(t)
	d.Add("claude", append(old, standin.Answer{When: []string{"plugin", "marketplace", "add"}, Stderr: "could not clone\n", Status: 1})...)
	_, err = install(t, "claude", "3.2.0")
	want := "`claude plugin marketplace add secondshift-labs/orca-bots#v3.2.0 --scope user` exited with status 1: could not clone, " +
		"after `claude plugin marketplace remove orca-bots --scope user` exited with status 1: Marketplace 'orca-bots' is not declared in user settings."
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %s", err, want)
	}
}

// Codex has no scopes, and a remove of its that fails stops the install.
func TestARemoveThatFailsStopsAnInstallIntoCodex(t *testing.T) {
	d := standin.Only(t)
	d.Add("codex",
		standin.Answer{When: []string{"plugin", "marketplace", "list"}, Stdout: `{"marketplaces":[{"name":"orca-bots","marketplaceSource":{"sourceType":"git","source":"https://github.com/secondshift-labs/orca-bots.git"}}]}`},
		standin.Answer{When: []string{"plugin", "list"}, Stdout: `{"marketplaces":[]}`},
		standin.Answer{When: []string{"plugin", "marketplace", "remove"}, Stderr: "no such marketplace\n", Status: 1},
		standin.Answer{When: []string{"plugin"}},
	)
	_, err := install(t, "codex", "3.2.0")
	if err == nil || err.Error() != "`codex plugin marketplace remove orca-bots` exited with status 1: no such marketplace" {
		t.Fatalf("err = %v", err)
	}
}

func TestInstallIntoAHarnessThatHasNoMarketplaceYet(t *testing.T) {
	d := standin.Only(t)
	d.Add("claude",
		standin.Answer{When: []string{"plugin", "marketplace", "list"}, Stdout: `[]`},
		standin.Answer{When: []string{"plugin", "list"}, Stdout: `[]`},
		standin.Answer{When: []string{"plugin"}},
	)
	if got, err := install(t, "claude", "3.2.0"); err != nil || !got.Installed {
		t.Fatalf("outcome %+v, err %v", got, err)
	}
	// Nothing to remove first.
	for _, call := range d.Calls("claude") {
		if strings.HasPrefix(strings.Join(call, " "), "plugin marketplace remove") {
			t.Error("a marketplace that is not there was removed")
		}
	}
}

func TestInstallDoesNothingAtTheSameVersion(t *testing.T) {
	d := standin.Only(t)
	d.Add("claude",
		standin.Answer{When: []string{"plugin", "marketplace", "list"}, Stdout: `[{"name":"orca-bots","source":"github","repo":"secondshift-labs/orca-bots"}]`},
		standin.Answer{When: []string{"plugin", "list"}, Stdout: `[{"id":"orca-bots@orca-bots","version":"3.2.0","scope":"user"}]`},
	)
	got, err := install(t, "claude", "3.2.0")
	if err != nil || !got.Already || got.Installed {
		t.Fatalf("outcome %+v, err %v", got, err)
	}
	if calls := d.Calls("claude"); len(calls) != 2 {
		t.Errorf("calls = %q, want the two that read", calls)
	}
}

// limits is a Runner that starts real processes and records the time limit that each command was given.
type limits struct {
	proc.OS
	seen map[string]time.Duration
}

func (l *limits) Capture(ctx context.Context, c proc.Cmd) (proc.Result, error) {
	l.seen[c.Name+" "+strings.Join(c.Args, " ")] = c.Limit
	return l.OS.Capture(ctx, c)
}

// Codex can fetch its catalog of remote plugins before it lists them. That took 68 seconds where it was
// measured, and gadfly had stopped the list before that one at the default limit of 30.
func TestAListOfPluginsHasMoreTimeThanTheDefault(t *testing.T) {
	d := standin.Only(t)
	d.Add("claude",
		standin.Answer{When: []string{"plugin", "marketplace", "list"}, Stdout: `[{"name":"orca-bots","source":"github","repo":"secondshift-labs/orca-bots"}]`},
		standin.Answer{When: []string{"plugin", "list"}, Stdout: `[{"id":"orca-bots@orca-bots","version":"3.2.0","scope":"user"}]`},
	)
	d.Add("codex",
		standin.Answer{When: []string{"plugin", "marketplace", "list"}, Stdout: `{"marketplaces":[]}`},
		standin.Answer{When: []string{"plugin", "list"}, Stdout: `{"installed":[{"pluginId":"orca-bots@orca-bots","version":"3.2.0"}]}`},
	)
	d.Add("pi", standin.Answer{When: []string{"list"}, Stdout: "User packages:\n  git:github.com/secondshift-labs/orca-bots@v3.2.0\n"})

	// The plugin is at the wanted version in each harness, so an install only reads.
	read, installing := &limits{seen: map[string]time.Duration{}}, &limits{seen: map[string]time.Duration{}}
	for _, h := range All {
		if got, err := h.PluginVersion(context.Background(), read); err != nil || got != "3.2.0" {
			t.Fatalf("%s: version %q, err %v", h.Name, got, err)
		}
		if got, err := h.Install(context.Background(), installing, "3.2.0"); err != nil || !got.Already {
			t.Fatalf("%s: outcome %+v, err %v", h.Name, got, err)
		}
	}
	if listLimit < 2*time.Minute {
		t.Errorf("a list has %v, and Codex's took 68 seconds where it was measured", listLimit)
	}
	lists := []string{"claude plugin list --json", "codex plugin list --json", "pi list"}
	for _, command := range lists {
		for name, run := range map[string]*limits{"PluginVersion": read, "Install": installing} {
			if got := run.seen[command]; got != listLimit {
				t.Errorf("%s gave `%s` %v, want a list's %v", name, command, got, listLimit)
			}
		}
	}
	if len(read.seen) != len(lists) {
		t.Errorf("PluginVersion ran %d commands, want the %d lists: %v", len(read.seen), len(lists), read.seen)
	}
	// The list of the marketplaces keeps the default. It was not stopped where the list of the plugins was.
	for _, command := range []string{"claude plugin marketplace list --json", "codex plugin marketplace list --json"} {
		if got, ran := installing.seen[command]; !ran || got != proc.DefaultLimit {
			t.Errorf("Install gave `%s` %v (ran: %v), want the default %v", command, got, ran, proc.DefaultLimit)
		}
	}
}

func TestInstallLeavesALocalFolderAndAnotherRepositoryAlone(t *testing.T) {
	for name, c := range map[string]struct {
		harness string
		markets string
		list    string
		want    string
	}{
		"claude, a local folder": {"claude", `[{"name":"orca-bots","source":"directory","path":"/home/u/orca-bots"}]`, `[]`,
			"the marketplace orca-bots points at /home/u/orca-bots, and not at secondshift-labs/orca-bots"},
		"claude, another repository": {"claude", `[{"name":"orca-bots","source":"github","repo":"someone/fork"}]`, `[]`,
			"the marketplace orca-bots points at someone/fork, and not at secondshift-labs/orca-bots"},
		"claude, a git URL of another repository": {"claude", `[{"name":"orca-bots","source":"git","url":"https://github.com/someone/fork.git"}]`, `[]`,
			"the marketplace orca-bots points at https://github.com/someone/fork.git, and not at secondshift-labs/orca-bots"},
		"codex, another repository": {"codex", `{"marketplaces":[{"name":"orca-bots","root":"/x","marketplaceSource":{"sourceType":"git","source":"https://github.com/someone/fork.git"}}]}`, `{"installed":[]}`,
			"the marketplace orca-bots points at https://github.com/someone/fork.git, and not at secondshift-labs/orca-bots"},
		// A name that only starts with the repository's is another repository.
		"codex, a repository with a longer name": {"codex", `{"marketplaces":[{"name":"orca-bots","root":"/x","marketplaceSource":{"sourceType":"git","source":"https://github.com/secondshift-labs/orca-bots-next.git"}}]}`, `{"installed":[]}`,
			"the marketplace orca-bots points at https://github.com/secondshift-labs/orca-bots-next.git, and not at secondshift-labs/orca-bots"},
		"codex, a local folder": {"codex", `{"marketplaces":[{"name":"orca-bots","root":"/home/u/orca-bots","marketplaceSource":{"sourceType":"local","source":"/home/u/orca-bots"}}]}`, `{"installed":[]}`,
			"the marketplace orca-bots points at /home/u/orca-bots, and not at secondshift-labs/orca-bots"},
		"codex, no source at all": {"codex", `{"marketplaces":[{"name":"orca-bots","root":"/home/u/.codex/plugins"}]}`, `{"installed":[]}`,
			"the marketplace orca-bots points at /home/u/.codex/plugins, and not at secondshift-labs/orca-bots"},
	} {
		t.Run(name, func(t *testing.T) {
			d := standin.Only(t)
			d.Add(c.harness,
				standin.Answer{When: []string{"plugin", "marketplace", "list"}, Stdout: c.markets},
				standin.Answer{When: []string{"plugin", "list"}, Stdout: c.list},
			)
			got, err := install(t, c.harness, "3.2.0")
			if err != nil || got.LeftAlone != c.want || got.Installed {
				t.Errorf("outcome %+v, err %v; want it left alone: %q", got, err, c.want)
			}
			for _, call := range d.Calls(c.harness) {
				if joined := strings.Join(call, " "); strings.Contains(joined, " add") || strings.Contains(joined, " remove") || strings.Contains(joined, " install") {
					t.Errorf("a command that changes the harness ran: %q", joined)
				}
			}
		})
	}
	for name, c := range map[string]struct{ list, want string }{
		"pi, a folder": {"User packages:\n  /home/u/work/orca-bots\n    /home/u/work/orca-bots\n",
			"the package comes from the folder /home/u/work/orca-bots"},
		"pi, another owner's repository": {"User packages:\n  git:github.com/someone/orca-bots@v1.0.0\n    /home/u/.pi/agent/git/github.com/someone/orca-bots\n",
			"the package comes from git:github.com/someone/orca-bots@v1.0.0, and not from secondshift-labs/orca-bots"},
	} {
		t.Run(name, func(t *testing.T) {
			d := standin.Only(t)
			d.Add("pi", standin.Answer{When: []string{"list"}, Stdout: c.list})
			got, err := install(t, "pi", "3.2.0")
			if err != nil || got.LeftAlone != c.want {
				t.Errorf("outcome %+v, err %v; want it left alone: %q", got, err, c.want)
			}
			if calls := d.Calls("pi"); len(calls) != 1 {
				t.Errorf("calls = %q, want the one that reads", calls)
			}
		})
	}
}

func TestAMarketplaceFromAGitURLOfThisRepositoryIsOurs(t *testing.T) {
	d := standin.Only(t)
	d.Add("claude",
		standin.Answer{When: []string{"plugin", "marketplace", "list"}, Stdout: `[{"name":"orca-bots","source":"git","url":"git@github.com:secondshift-labs/orca-bots.git"}]`},
		standin.Answer{When: []string{"plugin", "list"}, Stdout: `[{"id":"orca-bots@orca-bots","version":"3.1.0","scope":"user"}]`},
		standin.Answer{When: []string{"plugin"}},
	)
	if got, err := install(t, "claude", "3.2.0"); err != nil || !got.Installed {
		t.Fatalf("outcome %+v, err %v", got, err)
	}
}

func TestInstallIntoCodex(t *testing.T) {
	d := standin.Only(t)
	d.Add("codex",
		standin.Answer{When: []string{"plugin", "marketplace", "list"}, Stdout: `{"marketplaces":[{"name":"orca-bots","root":"/x","marketplaceSource":{"sourceType":"git","source":"https://github.com/secondshift-labs/orca-bots.git"}}]}`},
		standin.Answer{When: []string{"plugin", "list"}, Stdout: `{"installed":[{"pluginId":"orca-bots@orca-bots","version":"3.1.0"}]}`},
		standin.Answer{When: []string{"plugin"}},
	)
	if got, err := install(t, "codex", "3.2.0"); err != nil || !got.Installed {
		t.Fatalf("outcome %+v, err %v", got, err)
	}
	want := [][]string{
		{"plugin", "marketplace", "list", "--json"},
		{"plugin", "list", "--json"},
		{"plugin", "marketplace", "remove", "orca-bots"},
		{"plugin", "marketplace", "add", "secondshift-labs/orca-bots", "--ref", "v3.2.0"},
		{"plugin", "add", "orca-bots@orca-bots"},
	}
	if calls := d.Calls("codex"); !reflect.DeepEqual(calls, want) {
		t.Errorf("calls = %q, want %q", calls, want)
	}
}

func TestInstallIntoPi(t *testing.T) {
	d := standin.Only(t)
	d.Add("pi",
		standin.Answer{When: []string{"list"}, Stdout: "User packages:\n  git:github.com/secondshift-labs/orca-bots@v3.1.0\n"},
		standin.Answer{},
	)
	if got, err := install(t, "pi", "3.2.0"); err != nil || !got.Installed {
		t.Fatalf("outcome %+v, err %v", got, err)
	}
	// The old source goes, then the new. orca-bots' skills need no other package, unlike gadfly's.
	want := [][]string{
		{"list"},
		{"remove", "git:github.com/secondshift-labs/orca-bots@v3.1.0"},
		{"install", "git:github.com/secondshift-labs/orca-bots@v3.2.0"},
	}
	if calls := d.Calls("pi"); !reflect.DeepEqual(calls, want) {
		t.Errorf("calls = %q, want %q", calls, want)
	}

	// A source over SSH is ours too. Its folder is on the line below it, and is no source. What pi printed
	// is what pi is asked to remove.
	d = standin.Only(t)
	d.Add("pi",
		standin.Answer{When: []string{"list"}, Stdout: "User packages:\n  npm:pi-subagents\n    /home/u/.pi/agent/npm/pi-subagents\n  git:git@github.com:secondshift-labs/orca-bots@v3.1.0\n    /home/u/.pi/agent/git/github.com/secondshift-labs/orca-bots\n"},
		standin.Answer{},
	)
	if got, err := install(t, "pi", "3.2.0"); err != nil || !got.Installed {
		t.Fatalf("outcome %+v, err %v", got, err)
	}
	want = [][]string{
		{"list"},
		{"remove", "git:git@github.com:secondshift-labs/orca-bots@v3.1.0"},
		{"install", "git:github.com/secondshift-labs/orca-bots@v3.2.0"},
	}
	if calls := d.Calls("pi"); !reflect.DeepEqual(calls, want) {
		t.Errorf("calls = %q, want %q", calls, want)
	}
	// The folder below a source is not a source: another package that happens to live in a folder named
	// orca-bots does not make ours a package from a folder.
	d = standin.Only(t)
	d.Add("pi", standin.Answer{When: []string{"list"}, Stdout: "User packages:\n  git:github.com/acme/tools@v1.0.0\n    /home/u/work/orca-bots\n"}, standin.Answer{})
	if got, err := install(t, "pi", "3.2.0"); err != nil || !got.Installed {
		t.Fatalf("outcome %+v, err %v", got, err)
	}
	if calls := d.Calls("pi"); !reflect.DeepEqual(calls, [][]string{{"list"}, {"install", "git:github.com/secondshift-labs/orca-bots@v3.2.0"}}) {
		t.Errorf("calls = %q", calls)
	}
	// With none of ours yet, one install is enough.
	d = standin.Only(t)
	d.Add("pi", standin.Answer{When: []string{"list"}, Stdout: "No packages installed.\n"}, standin.Answer{})
	if got, err := install(t, "pi", "3.2.0"); err != nil || !got.Installed {
		t.Fatalf("outcome %+v, err %v", got, err)
	}
	if calls := d.Calls("pi"); !reflect.DeepEqual(calls, [][]string{{"list"}, {"install", "git:github.com/secondshift-labs/orca-bots@v3.2.0"}}) {
		t.Errorf("calls = %q", calls)
	}
	// At the version already: nothing but the read.
	d = standin.Only(t)
	d.Add("pi", standin.Answer{When: []string{"list"}, Stdout: "  git:github.com/secondshift-labs/orca-bots@v3.2.0\n"})
	if got, err := install(t, "pi", "3.2.0"); err != nil || !got.Already {
		t.Fatalf("outcome %+v, err %v", got, err)
	}
}

// A program of Node that dies prints the place in its code first, then that line of code, then a line that
// points at the column, and only then the error. The first line alone says nothing of what went wrong.
func TestAFailureKeepsTheLinesAfterTheFirst(t *testing.T) {
	stderr := "\nfile:///opt/pi/chunk.js:47\n" +
		strings.Repeat("x", 500) + "\n" +
		strings.Repeat(" ", 400) + "^\n" +
		"\n" +
		"Error: the registry answered 503  \n" +
		"    at list (file:///opt/pi/chunk.js:47:9)\n" +
		strings.Repeat("    at another place\n", 20)
	d := standin.Only(t)
	d.Add("pi", standin.Answer{When: []string{"list"}, Stderr: stderr, Status: 1})
	_, err := install(t, "pi", "3.2.0")
	if err == nil || err.Error() != "`pi list` exited with status 1: file:///opt/pi/chunk.js:47" {
		t.Fatalf("err = %v", err)
	}
	var failure *Failure
	if !errors.As(err, &failure) {
		t.Fatalf("the error is a %T, and not a *Failure", err)
	}
	more := failure.More()
	// The line of code is cut, the line that points at a column far to the right is left out, and so is
	// each empty line. A line keeps the space that it starts with, and loses the space at its end.
	want := []string{strings.Repeat("x", 200) + "…", "Error: the registry answered 503", "    at list (file:///opt/pi/chunk.js:47:9)", "    at another place"}
	if len(more) < len(want) || !reflect.DeepEqual(more[:len(want)], want) {
		t.Errorf("the lines after the first = %q, want them to start with %q", more, want)
	}
	if len(more) != failureLines-1 {
		t.Errorf("%d lines after the first, want %d", len(more), failureLines-1)
	}

	// All that a dying Node prints is kept: the place, the line of code, an error of three lines, the ten
	// places that it came through, and the version of Node, which can be the line that says what is wrong.
	whole := "file:///opt/pi/chunk.js:47\nthe line of code\n   ^\n\nTypeError: no such function\n  it is not in this Node\n  see the engines\n" +
		strings.Repeat("    at a place\n", 10) + "\nNode.js v23.2.0\n"
	if got := said([]byte(whole)); len(got) != failureLines || got[len(got)-1] != "Node.js v23.2.0" {
		t.Errorf("of a dying Node's %d lines, %d are kept, and the last is %q", 16, len(got), got[len(got)-1])
	}

	// A command that printed one line, or none, has no more to give.
	for _, quiet := range []*Failure{{Command: "pi list", Status: 2}, {Command: "pi list", Status: 2, Stderr: said([]byte("no such package\n"))}} {
		if got := quiet.More(); got != nil {
			t.Errorf("more of %q = %q, want none", quiet.Stderr, got)
		}
	}
	if got := (&Failure{Command: "pi list", Status: 2}).Error(); got != "`pi list` exited with status 2" {
		t.Errorf("a failure that printed nothing reads %q", got)
	}
}

// A harness's command gets a file for its stderr, and not a pipe. A program of Node that dies loses what it
// prints past the 64 KB that a pipe takes at once, and the error comes after a line of its code that can be
// longer than that.
func TestAHarnesssCommandGetsAFileForItsStderr(t *testing.T) {
	d := standin.Only(t)
	d.Add("pi", standin.Answer{When: []string{"list"}, Run: `if [ -f /dev/stderr ]; then echo "stderr is a file" >&2; else echo "stderr is no file" >&2; fi; exit 1`})
	_, err := install(t, "pi", "3.2.0")
	if err == nil || err.Error() != "`pi list` exited with status 1: stderr is a file" {
		t.Fatalf("err = %v", err)
	}
}

func TestAnInstallThatFailsNamesItsCommand(t *testing.T) {
	d := standin.Only(t)
	d.Add("claude",
		standin.Answer{When: []string{"plugin", "marketplace", "list"}, Stdout: `[]`},
		standin.Answer{When: []string{"plugin", "list"}, Stdout: `[]`},
		standin.Answer{When: []string{"plugin", "marketplace", "add"}, Stderr: "could not clone\n", Status: 1},
	)
	_, err := install(t, "claude", "3.2.0")
	if err == nil || err.Error() != "`claude plugin marketplace add secondshift-labs/orca-bots#v3.2.0 --scope user` exited with status 1: could not clone" {
		t.Fatalf("err = %v", err)
	}
	// The plugin's own install does not run after a marketplace that failed.
	for _, call := range d.Calls("claude") {
		if strings.Join(call, " ") == "plugin install orca-bots@orca-bots" {
			t.Error("the plugin was installed after its marketplace failed")
		}
	}
}
