package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/secondshift-labs/orca-bots/internal/skills"
)

func TestSkillsListPrintsEachGuidesNameAndWhatItsSkillDoes(t *testing.T) {
	out, errOut, status := orcaBots(t, Deps{}, "skills", "list")
	if errOut != "" || status != 0 {
		t.Fatalf("status %d, stderr %q", status, errOut)
	}
	guides, err := skills.All()
	if err != nil {
		t.Fatal(err)
	}
	// One line for each guide, in the order of the names, with the summaries in one column. The list is
	// worked out from the guides, so that a new bot's skill needs no change here.
	width := 0
	for _, g := range guides {
		width = max(width, len(g.Name))
	}
	var want strings.Builder
	for _, g := range guides {
		want.WriteString(g.Name + strings.Repeat(" ", width-len(g.Name)+2) + g.Summary + "\n")
	}
	if out != want.String() || len(guides) < 2 {
		t.Errorf("output:\n%s\nwant:\n%s", out, want.String())
	}
	if !strings.Contains(out, "orca-bots-cli ") || !strings.Contains(out, "orca-bots-gadfly-review ") {
		t.Errorf("the list lacks the core guide or the bot's:\n%s", out)
	}
}

func TestSkillsGetPrintsTheGuideBetweenItsTwoLines(t *testing.T) {
	for name, file := range map[string]string{
		"orca-bots-cli":           "../../skill-guides/orca-bots-cli.md",
		"orca-bots-gadfly-review": "../bots/gadflyreview/orca-bots-gadfly-review.md",
	} {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		// What is printed is the file after its frontmatter, between a line that starts the guide and says how
		// many lines the output has, and a line that ends it and names this orca-bots.
		_, guide, _ := strings.Cut(strings.TrimPrefix(string(text), "---\n"), "\n---\n")
		body := strings.Trim(guide, "\n") + "\n"
		want := "<!-- start of the guide " + name + ", " + strconv.Itoa(strings.Count(body, "\n")+4) + " lines -->\n\n" +
			body + "\n<!-- end of the guide " + name + ", from orca-bots 0.4.0 -->\n"
		out, errOut, status := orcaBots(t, Deps{Version: "0.4.0"}, "skills", "get", name)
		if out != want || errOut != "" || status != 0 {
			t.Errorf("%s: status %d, stderr %q, and the output is %d bytes where the guide is %d", name, status, errOut, len(out), len(want))
		}
		if strings.Contains(out, "\nname: "+name+"\n") || strings.HasPrefix(out, "---") {
			t.Errorf("%s: the output holds the file's frontmatter", name)
		}
	}
}

func TestSkillsReadsTheBinaryAlone(t *testing.T) {
	// Every program is a stand-in that records its calls, and the settings file cannot be read. A guide is in
	// the binary, so neither matters: an agent can load its guide on a machine where everything else is broken.
	m := newMachine(t).noOrca()
	m.settings(`{"update": {`)
	broken := m.deps
	broken.Version = "0.4.0"
	for _, args := range [][]string{{"skills", "list"}, {"skills", "get", "orca-bots-cli"}, {"skills"}} {
		out, errOut, status := orcaBots(t, broken, args...)
		if out == "" || errOut != "" || status != 0 {
			t.Errorf("orca-bots %q: status %d, stderr %q, %d bytes", args, status, errOut, len(out))
		}
	}

	// A release at a terminal is when a command ends with the notice of a newer release, which reads the
	// settings, asks gh and writes a file. These commands end with no notice.
	deps, d, _ := updateMachine(t, "0.4.0", "0.5.0")
	deps.StderrIsTerminal = onTerminal
	deps.Run = &background{}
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
	for _, args := range [][]string{{"skills", "list"}, {"skills", "get", "orca-bots-gadfly-review"}, {"skills"}} {
		if out, errOut, status := orcaBots(t, deps, args...); out == "" || errOut != "" || status != 0 {
			t.Errorf("orca-bots %q: status %d, stderr %q, %d bytes", args, status, errOut, len(out))
		}
	}
	if calls := d.Calls("gh"); len(calls) != 0 {
		t.Errorf("gh was called: %q", calls)
	}
	if files := written(); len(files) != 0 {
		t.Errorf("a skills command wrote %q", files)
	}
	// The same machine does give another command its notice, so the checks above can fail.
	if _, errOut, _ := orcaBots(t, deps, "bots"); !strings.HasPrefix(errOut, "notice: ") || len(d.Calls("gh")) == 0 {
		t.Errorf("orca-bots bots gave no notice (stderr %q), so this test cannot tell a notice from none", errOut)
	}
}

func TestSkillsRefusesWrongWords(t *testing.T) {
	for want, args := range map[string][]string{
		"error: orca-bots has no guide named 'orca-bots-clis'\nfix: orca-bots skills list prints the names\n":     {"skills", "get", "orca-bots-clis"},
		"error: orca-bots has no guide named ''\nfix: orca-bots skills list prints the names\n":                   {"skills", "get", ""},
		"error: orca-bots has no guide named 'ORCA-BOTS-CLI'\nfix: orca-bots skills list prints the names\n":      {"skills", "get", "ORCA-BOTS-CLI"},
		"error: orca-bots has no guide named '../orca-bots-cli'\nfix: orca-bots skills list prints the names\n":   {"skills", "get", "../orca-bots-cli"},
		"error: skills get takes the name of one skill, and got 0\nfix: orca-bots skills list prints the names\n": {"skills", "get"},
		"error: skills get takes the name of one skill, and got 2\nfix: orca-bots skills list prints the names\n": {"skills", "get", "orca-bots-cli", "orca-bots-gadfly-review"},
		"error: unknown command \"show\" for \"orca-bots skills\"\n":                                              {"skills", "show"},
		"error: unknown flag: --json\n": {"skills", "list", "--json"},
	} {
		out, errOut, status := orcaBots(t, Deps{}, args...)
		if out != "" || errOut != want || status != 2 {
			t.Errorf("orca-bots %q: out %q, stderr %q, status %d; want %q and 2", args, out, errOut, status, want)
		}
	}
}

func TestSkillsAloneShowsTheCommandsThatItHolds(t *testing.T) {
	out, errOut, status := orcaBots(t, Deps{}, "skills")
	help, _, _ := orcaBots(t, Deps{}, "skills", "--help")
	if status != 0 || errOut != "" || out != help {
		t.Fatalf("status %d, stderr %q, and the output is not the help:\n%s", status, errOut, out)
	}
	if !strings.Contains(out, "Usage: orca-bots skills <command> [options]\n\n") {
		t.Errorf("the usage is not the one form:\n%s", out)
	}
	root, _, _ := orcaBots(t, Deps{}, "--help")
	if !strings.Contains(root, "\nSkills:\n  skills list  ") || strings.Contains(root, "\n  skills  ") {
		t.Errorf("the first command's help lists skills alone:\n%s", root)
	}
}
