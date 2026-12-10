package skills

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/secondshift-labs/orca-bots/internal/bot"
	"github.com/secondshift-labs/orca-bots/internal/bots"
)

// stubs reads each skill's SKILL.md from the repository, by the name of its folder.
func stubs(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob("../../skills/*/SKILL.md")
	if err != nil || len(files) == 0 {
		t.Fatalf("no skill found from %s: %v", "../../skills", err)
	}
	found := map[string]string{}
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		found[filepath.Base(filepath.Dir(file))] = string(text)
	}
	return found
}

func TestTheBinaryCarriesAGuideForEverySkill(t *testing.T) {
	guides, err := All()
	if err != nil {
		t.Fatal(err)
	}
	var names, folders []string
	for _, g := range guides {
		names = append(names, g.Name)
	}
	for folder := range stubs(t) {
		folders = append(folders, folder)
	}
	sort.Strings(folders)
	if strings.Join(names, " ") != strings.Join(folders, " ") {
		t.Errorf("the guides are %q, and the skills are %q", names, folders)
	}
	for _, g := range guides {
		// Pi and Codex keep every skill in one list, so the prefix is what marks a skill as orca-bots'.
		if !strings.HasPrefix(g.Name, BotPrefix) {
			t.Errorf("%s: a skill's name starts with %s", g.Name, BotPrefix)
		}
		// The summary is one line of a list: a sentence with no full stop, short enough to stay on one line
		// beside the longest name.
		if g.Summary == "" || len(g.Summary) > 90 || strings.HasSuffix(g.Summary, ".") {
			t.Errorf("%s: the summary %q is empty, longer than 90 characters, or ends with a full stop", g.Name, g.Summary)
		}
		if !strings.HasPrefix(g.Body, "#") && !strings.HasPrefix(g.Body, "<!-- cap:") {
			t.Errorf("%s: the body starts with neither its heading nor its cap: %q", g.Name, g.Body[:min(len(g.Body), 60)])
		}
		if !strings.HasSuffix(g.Body, "\n") || strings.HasSuffix(g.Body, "\n\n") || strings.Contains(g.Body, "\r") {
			t.Errorf("%s: the body does not end with one newline, or holds a carriage return", g.Name)
		}
	}
}

func TestAPrintedGuideStartsAndEndsWithALineOfItsOwn(t *testing.T) {
	g := Guide{Name: "alpha", Summary: "Do a thing", Body: "# Alpha\n\nDo it.\n"}
	want := "<!-- start of the guide alpha, 7 lines -->\n\n# Alpha\n\nDo it.\n\n<!-- end of the guide alpha, from orca-bots 1.2.3 -->\n"
	if got := g.Print("1.2.3"); got != want {
		t.Errorf("printed %q, want %q", got, want)
	}
	guides, err := All()
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range guides {
		printed := g.Print("dev")
		lines := strings.Split(strings.TrimSuffix(printed, "\n"), "\n")
		// The first line says how many lines there are, so a reader can tell that it holds them all.
		if first := lines[0]; first != StartPrefix+" "+g.Name+", "+strconv.Itoa(len(lines))+" lines -->" {
			t.Errorf("%s: the first line is %q, and the output has %d lines", g.Name, first, len(lines))
		}
		if last := lines[len(lines)-1]; last != EndPrefix+" "+g.Name+", from orca-bots dev -->" {
			t.Errorf("%s: the last line is %q", g.Name, last)
		}
		// Each of the two is in the output once, so neither can be met in the middle of a guide.
		if strings.Count(printed, StartPrefix) != 1 || strings.Count(printed, EndPrefix) != 1 {
			t.Errorf("%s: the words that start or end a guide are in it more than once", g.Name)
		}
	}
}

func TestNoPrintedGuideIsLargerThanWhatEveryHarnessDeliversWhole(t *testing.T) {
	guides, err := All()
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range guides {
		// The longest version that a build stamps is what git describe prints for a build from a clone.
		if size := len(g.Print("v999.999.999-9999-g0123456789ab-dirty")); size > MaxPrinted {
			t.Errorf("%s prints %d bytes, over the %d that Pi and Codex are known to deliver whole; split the guide, or print it in parts", g.Name, size, MaxPrinted)
		}
	}
}

func TestGetReturnsOneGuideAndNamesTheOthersForANameItDoesNotHave(t *testing.T) {
	g, err := Get("orca-bots-cli")
	if err != nil || g.Name != "orca-bots-cli" || !strings.Contains(g.Body, "orca-bots doctor") {
		t.Fatalf("Get(orca-bots-cli) = %q, %v", g.Name, err)
	}
	_, err = Get("orca-bots-clis")
	var unknown *Unknown
	if !errors.As(err, &unknown) || unknown.Name != "orca-bots-clis" || len(unknown.Names) < 2 {
		t.Fatalf("Get of a name that no guide has: %v", err)
	}
	if err.Error() != "orca-bots has no guide named 'orca-bots-clis'" {
		t.Errorf("the error is %q", err)
	}
}

func TestAGuideIsReadFromItsFileWithItsNameAndItsSummary(t *testing.T) {
	// A guide's frontmatter holds what a harness reads about the skill, and the summary for the list.
	good := "---\nname: alpha\nsummary: Do a thing\ndescription: >-\n  Do a thing when someone asks for it. Trigger on: \"do it\".\nargument-hint: \"[what to do]\"\nallowed-tools:\n  - Bash(alpha run)\n  - Bash(alpha check)\n---\n\n# Alpha\n\nDo it.\n"
	guides, err := load(fstest.MapFS{
		"skill-guides/beta.md":  {Data: []byte(strings.ReplaceAll(good, "alpha", "beta"))},
		"skill-guides/alpha.md": {Data: []byte(good)},
		// Only a file of the guides' folder is a guide: a folder under it, and a skill's own files, are not.
		"skill-guides/alpha/references/notes.md": {Data: []byte("not a guide")},
		"skills/alpha/SKILL.md":                  {Data: []byte("not a guide")},
	})
	if err != nil || len(guides) != 2 || guides[0].Name != "alpha" || guides[1].Name != "beta" {
		t.Fatalf("load = %v, %v", guides, err)
	}
	if guides[0].Summary != "Do a thing" || guides[0].Body != "# Alpha\n\nDo it.\n" {
		t.Errorf("the guide is %+v", guides[0])
	}
	// A file that is not well formed is an error that names the file, and never a guide with a part missing.
	_, err = load(fstest.MapFS{"skill-guides/alpha.md": {Data: []byte(strings.Replace(good, "summary: Do a thing\n", "", 1))}})
	if err == nil || err.Error() != "skill-guides/alpha.md: the frontmatter has no summary" {
		t.Errorf("the error is %v", err)
	}
}

// A bot's guide comes from its Spec, and is named after the bot. It is read with the rules of a core guide, and
// sorted in among them.
func TestABotsGuideIsReadFromItsSpec(t *testing.T) {
	core := fstest.MapFS{"skill-guides/orca-bots-cli.md": {Data: []byte("---\nname: orca-bots-cli\nsummary: Look up a command\ndescription: The reference\n---\n# CLI\n")}}
	guide := "---\nname: orca-bots-alpha\nsummary: Run the alpha bot\ndescription: The alpha bot\n---\n# Alpha\n"
	specs := []*bot.Spec{{ID: "zeta"}, {ID: "alpha", Guide: guide}}
	guides, err := gather(core, specs)
	if err != nil || len(guides) != 2 || guides[0].Name != "orca-bots-alpha" || guides[1].Name != "orca-bots-cli" {
		t.Fatalf("gather = %+v, %v", guides, err)
	}
	// A guide whose frontmatter names another skill is refused, so the stub's command and the guide agree.
	specs[1].Guide = strings.Replace(guide, "name: orca-bots-alpha", "name: orca-bots-beta", 1)
	if _, err := gather(core, specs); err == nil || !strings.HasPrefix(err.Error(), "the guide of the bot alpha: the name") {
		t.Errorf("a guide with another name: %v", err)
	}
	// A bot whose id makes the name of a core guide cannot take its place.
	clash := []*bot.Spec{{ID: "cli", Guide: strings.ReplaceAll(guide, "orca-bots-alpha", "orca-bots-cli")}}
	if _, err := gather(core, clash); err == nil || !strings.Contains(err.Error(), "has the name of a core guide") {
		t.Errorf("a bot's guide with a core guide's name: %v", err)
	}
}

// Each registered bot brings a skill of its own, so that its commands have a guide beside the core one.
func TestEachRegisteredBotHasAGuide(t *testing.T) {
	for _, s := range bots.All() {
		if _, err := Get(BotPrefix + s.ID); err != nil {
			t.Errorf("the bot %s: %v", s.ID, err)
		}
	}
}

// guideCases reads the list of guide files that this reader and scripts/skill_stubs.py are both tested with.
// The two read a guide's frontmatter with no YAML library, and MUST accept and refuse the same files.
func guideCases(t *testing.T) []struct {
	Case string `json:"case"`
	OK   bool   `json:"ok"`
	Text string `json:"text"`
} {
	t.Helper()
	data, err := os.ReadFile("testdata/guides.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Case string `json:"case"`
		OK   bool   `json:"ok"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(data, &cases); err != nil || len(cases) < 40 {
		t.Fatalf("testdata/guides.json: %d cases, %v", len(cases), err)
	}
	return cases
}

func TestAGuideFileThatIsNotWellFormedIsRefused(t *testing.T) {
	accepted := 0
	for _, c := range guideCases(t) {
		g, err := parse("orca-bots-alpha", c.Text)
		if (err == nil) != c.OK {
			t.Errorf("%s: well formed is %v, and the error is %v", c.Case, c.OK, err)
			continue
		}
		if c.OK {
			accepted++
			if g.Name != "orca-bots-alpha" || g.Summary != "Do a thing" || !strings.Contains(g.Body, "# Alpha\n") {
				t.Errorf("%s: the guide is %+v", c.Case, g)
			}
		}
	}
	if accepted < 5 {
		t.Errorf("%d cases were accepted, so the list no longer shows what a well-formed guide may hold", accepted)
	}
}

// A stub holds what only a file in a harness can give, and nothing of the skill's steps. These are the rules
// that tie each stub to its guide.
func TestEachStubSendsItsReaderToItsGuideAndBindsWhatTheGuideNames(t *testing.T) {
	relative := regexp.MustCompile("\\]\\((references|scripts)/|`(references|scripts)/")
	for name, stub := range stubs(t) {
		guide, err := Get(name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		front, body, found := strings.Cut(strings.TrimPrefix(stub, "---\n"), "\n---\n")
		if !found || !strings.Contains(front, "name: "+name+"\n") {
			t.Errorf("%s: the stub has no frontmatter with its folder's name", name)
			continue
		}
		command := "orca-bots skills get " + name
		// The command is in the stub once as a line to run, and the harness is told to allow it.
		if !strings.Contains(body, "```sh\n"+command+"\n```") {
			t.Errorf("%s: the stub does not give `%s` as a command to run", name, command)
		}
		if !strings.Contains(front+"\n", "allowed-tools:\n  - Bash("+command+")\n") {
			t.Errorf("%s: the first line of allowed-tools does not grant `%s`", name, command)
		}
		for _, prefix := range []string{StartPrefix, EndPrefix} {
			if !strings.Contains(body, "`"+prefix+"`") {
				t.Errorf("%s: the stub does not name the line of a whole guide that starts with %q", name, prefix)
			}
		}
		if !strings.Contains(body, "If either line is missing, or the harness says that it left part of the output out, you do not have the whole guide. Read the rest before you act") {
			t.Errorf("%s: the stub does not tell the agent to read the rest of a guide that was cut short", name)
		}
		// Every skill needs the binary, so a stub has one answer for a machine where the command fails: stop.
		// It says how to install orca-bots when there is none, and gives the command's error for any other failure.
		for _, rule := range []string{
			"- If `orca-bots` is not on `PATH`, stop, and print the command that installs it: `curl -fsSL https://secondshift-labs.github.io/orca-bots/install.sh | sh`.",
			"- If the command fails for any other reason, stop, and print its error.",
		} {
			if !strings.Contains(body, rule) {
				t.Errorf("%s: the stub does not hold the rule %q", name, rule)
			}
		}
		// A copy of the guide in the plugin's folders can be another version than the binary's. No stub names
		// one, and each says not to work from one. The file that a harness keeps a long output in is no such
		// copy: it is what the program printed, and the stub sends the agent to it for the rest of a cut guide.
		if !strings.Contains(body, "You MUST NOT work from memory of an earlier run, or from a copy of the guide in the plugin's folders.") {
			t.Errorf("%s: the stub does not tell the agent to work from what the program prints alone", name)
		}
		if strings.Contains(body, "guide.md") || strings.Contains(body, "skill-guides") {
			t.Errorf("%s: the stub names a file that holds the guide", name)
		}
		// What the harness fills in is filled in only in the stub. The guide is printed by a program, which
		// cannot know these values, so each one that the guide names is bound in the stub.
		for what, c := range map[string]struct {
			named bool
			text  string
		}{
			"the arguments": {strings.Contains(guide.Body, "$ARGUMENTS"), "In Claude Code they are between these brackets, and can be empty: [$ARGUMENTS]. Elsewhere they are the text that followed this skill's name."},
			"the root":      {strings.Contains(guide.Body, "<root>"), "In Claude Code it is `${CLAUDE_PLUGIN_ROOT}`. Elsewhere, run `realpath \"<folder of this SKILL.md>/../..\"`"},
			"a relative path in the skill's folder": {relative.MatchString(guide.Body),
				"It is the folder of this SKILL.md, which in Claude Code is `${CLAUDE_SKILL_DIR}`. A path in the guide that starts with `references/` or `scripts/` is in it."},
		} {
			if c.named != strings.Contains(body, c.text) {
				t.Errorf("%s: the guide names %s: %v, and the stub binds it: %v", name, what, c.named, !c.named)
			}
		}
		// A guide names the root as `<root>` and a file of its skill by a path under the skill's folder. The two
		// variables that Claude Code fills into a SKILL.md mean nothing in a guide.
		for _, variable := range []string{"${CLAUDE_PLUGIN_ROOT}", "${CLAUDE_SKILL_DIR}"} {
			if strings.Contains(guide.Body, variable) {
				t.Errorf("%s: the guide names %s, which nothing fills in for a guide", name, variable)
			}
		}
		// The stub holds no step of the skill: it is short, and the skill's words are in the guide.
		if words := len(strings.Fields(body)); words > 360 {
			t.Errorf("%s: the stub is %d words, and a stub holds no more than how to load the guide", name, words)
		}
		if strings.Contains(body, "## Step") {
			t.Errorf("%s: the stub holds a step of the skill", name)
		}
	}
}

// A harness fills its values into a SKILL.md and into nothing else. In a guide's prose such a name is a word that
// the stub binds. In a command it would be a shell variable that no shell has, and the command would run with
// nothing in its place.
func TestNoCommandInAGuideHoldsAValueThatOnlyAHarnessFillsIn(t *testing.T) {
	guides, err := All()
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range guides {
		fenced := false
		for n, line := range strings.Split(g.Body, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "```") {
				fenced = !fenced
				continue
			}
			if !fenced {
				continue
			}
			for _, name := range []string{"$ARGUMENTS", "${CLAUDE_SKILL_DIR}", "${CLAUDE_PLUGIN_ROOT}"} {
				if strings.Contains(line, name) {
					t.Errorf("%s: line %d of the guide's text holds %s in a command: %s", g.Name, n+1, name, strings.TrimSpace(line))
				}
			}
		}
		if fenced {
			t.Errorf("%s: a fenced block of the guide never closes", g.Name)
		}
	}
}
