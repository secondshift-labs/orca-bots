package cli

import (
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// answers runs the hidden command that a shell calls at a press of the tab key, and returns the words that it
// offers, each without what the word means, and the number of cobra's directive.
func answers(t *testing.T, words ...string) (offered []string, directive string) {
	t.Helper()
	out, _, status := orcaBots(t, Deps{}, append([]string{"__complete"}, words...)...)
	if status != 0 {
		t.Fatalf("orca-bots __complete %q ended with status %d", words, status)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	last := lines[len(lines)-1]
	if !strings.HasPrefix(last, ":") {
		t.Fatalf("orca-bots __complete %q printed no directive:\n%s", words, out)
	}
	for _, line := range lines[:len(lines)-1] {
		word, _, _ := strings.Cut(line, "\t")
		offered = append(offered, word)
	}
	return offered, strings.TrimPrefix(last, ":")
}

// The numbers of cobra's directives: offer the files of the folder, offer no file, and offer folders only.
const (
	offerFiles   = "0"
	offerNothing = "4"
	offerFolders = "16"
)

func TestCompletionPrintsAScriptForEachShell(t *testing.T) {
	for shell, mark := range map[string]string{
		"bash":       "__start_orca-bots",
		"zsh":        "#compdef orca-bots",
		"fish":       "complete -c orca-bots",
		"powershell": "Register-ArgumentCompleter -CommandName 'orca-bots'",
	} {
		out, errOut, status := orcaBots(t, Deps{}, "completion", shell)
		if status != 0 || errOut != "" || !strings.Contains(out, mark) {
			t.Errorf("orca-bots completion %s: status %d, stderr %q, and the script lacks %q", shell, status, errOut, mark)
		}
		// The script asks the binary what can follow, so it names the hidden command and holds no bot.
		if !strings.Contains(out, "__complete") || strings.Contains(out, "gadfly-review") {
			t.Errorf("the script for %s does not ask orca-bots, or holds a list of its commands", shell)
		}
	}
	for _, args := range [][]string{{"completion"}, {"completion", "tcsh"}, {"completion", "zsh", "bash"}} {
		out, errOut, status := orcaBots(t, Deps{}, args...)
		if status != 2 || out != "" || errOut != "error: completion takes the name of one shell: bash, zsh, fish, powershell\n" {
			t.Errorf("orca-bots %q: status %d, stdout %q, stderr %q", args, status, out, errOut)
		}
	}
}

func TestAShellIsOfferedWhatCanFollow(t *testing.T) {
	// The commands, each bot among them, and nothing that is hidden.
	offered, directive := answers(t, "")
	for _, command := range []string{"doctor", "settings", "update", "completion", "bots", "gadfly-review", "skills"} {
		if !slices.Contains(offered, command) {
			t.Errorf("the commands offered are %q, with no %s", offered, command)
		}
	}
	if directive != offerNothing {
		t.Errorf("after orca-bots: directive %s, want no file", directive)
	}

	for name, c := range map[string]struct {
		words     []string
		want      []string
		directive string
	}{
		"a bot's commands":                       {[]string{"gadfly-review", ""}, []string{"status", "setup", "update", "print", "precheck", "image"}, offerNothing},
		"the texts that print takes":             {[]string{"gadfly-review", "print", ""}, []string{"sweep", "daily", "setup"}, offerNothing},
		"the kinds that precheck takes":          {[]string{"gadfly-review", "precheck", ""}, []string{"sweep", "daily"}, offerNothing},
		"a second word of print":                 {[]string{"gadfly-review", "print", "sweep", ""}, nil, offerNothing},
		"the file that image writes":             {[]string{"gadfly-review", "image", ""}, nil, offerFiles},
		"the shells":                             {[]string{"completion", ""}, []string{"bash", "zsh", "fish", "powershell"}, offerNothing},
		"the forms of the settings":              {[]string{"settings", "--format", ""}, []string{"text", "json"}, offerNothing},
		"the bots of doctor":                     {[]string{"doctor", "--for", ""}, []string{"gadfly-review"}, offerNothing},
		"a command that takes no word":           {[]string{"bots", ""}, nil, offerNothing},
		"the flags of update, and no hidden one": {[]string{"update", "--"}, []string{"--check", "--help", "--plugins"}, offerNothing},
		"a setting's choices":                    {[]string{"settings", "set", "update.attestation", ""}, []string{"when-present", "required"}, offerNothing},
		"a list's choices, each once":            {[]string{"settings", "set", "update.harnesses", "pi", ""}, []string{"claude", "codex"}, offerNothing},
		"true or false":                          {[]string{"settings", "set", "update.auto", ""}, []string{"true", "false"}, offerNothing},
		"a folder":                               {[]string{"settings", "set", "gadfly-review.projectFolder", ""}, nil, offerFolders},
		"a name":                                 {[]string{"settings", "set", "gadfly-review.name", ""}, nil, offerNothing},
		"a second value of a single key":         {[]string{"settings", "set", "update.auto", "true", ""}, nil, offerNothing},
		"the word after the key of unset":        {[]string{"settings", "unset", "update.auto", ""}, nil, offerNothing},
	} {
		offered, directive := answers(t, c.words...)
		if !slices.Equal(offered, c.want) || directive != c.directive {
			t.Errorf("%s: offered %q with directive %s, want %q with %s", name, offered, directive, c.want, c.directive)
		}
	}

	// The names that the binary itself holds: the skills and the settings.
	if offered, _ = answers(t, "skills", "get", ""); !slices.Equal(offered, []string{"orca-bots-cli", "orca-bots-gadfly-review"}) {
		t.Errorf("the skills offered are %q", offered)
	}
	for _, verb := range []string{"set", "unset"} {
		if offered, directive = answers(t, "settings", verb, ""); !slices.Contains(offered, "update.auto") || !slices.Contains(offered, "gadfly-review.sweepSchedule") || directive != offerNothing {
			t.Errorf("the keys offered to settings %s are %q, with directive %s", verb, offered, directive)
		}
	}
	// Each word comes with what it means, for a shell that shows it.
	out, _, _ := orcaBots(t, Deps{}, "__complete", "skills", "get", "orca-bots-g")
	if !strings.HasPrefix(out, "orca-bots-gadfly-review\tSet up, check and keep the Orca bot") {
		t.Errorf("orca-bots __complete skills get orca-bots-g printed\n%s", out)
	}
}

func TestCompletionEndsWithNoNoticeOfANewerRelease(t *testing.T) {
	// A shell reads the script at each start, and asks what can follow at each press of the tab key. A
	// look for a newer release would read the settings, ask gh and write a file every time.
	deps, d, back := lookMachine(t, "0.4.0", "0.5.0", "")
	deps.StderrIsTerminal = onTerminal
	written := func() []string {
		var files []string
		_ = filepath.WalkDir(filepath.Join(deps.Home, ".local"), func(path string, entry fs.DirEntry, err error) error {
			if err == nil && !entry.IsDir() {
				files = append(files, path)
			}
			return nil
		})
		return files
	}
	for _, args := range [][]string{{"completion", "zsh"}, {"__complete", "skills", "get", ""}, {"__completeNoDesc", "gadfly-review", ""}} {
		if out, errOut, status := orcaBots(t, deps, args...); out == "" || strings.Contains(errOut, "notice:") || status != 0 {
			t.Errorf("orca-bots %q: status %d, stderr %q, %d bytes", args, status, errOut, len(out))
		}
	}
	if files := written(); len(files) != 0 || len(d.Calls("gh")) != 0 || len(back.started) != 0 {
		t.Errorf("a completion wrote %q, asked gh %q, and started %d updates", files, d.Calls("gh"), len(back.started))
	}
	// The same machine does give another command its look, so the checks above can fail.
	if _, _, status := orcaBots(t, deps, "bots"); status != 0 || len(written()) == 0 {
		t.Errorf("orca-bots bots: status %d, and it wrote nothing, so this test cannot tell a look from none", status)
	}
}
