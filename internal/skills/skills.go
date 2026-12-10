// Package skills serves each skill's guide from the binary.
//
// A skill's file in a harness, its SKILL.md, is a stub: it tells the agent to run `orca-bots skills get <name>`
// and to follow what that prints. So the guide that an agent reads is the guide of the binary that it runs.
//
// There are two kinds of guide. A core skill's is skill-guides/<name>.md at the repository's root. A bot's is
// orca-bots-<id>.md in the bot's own package, which embeds it, so that a new bot brings its skill with it and
// changes no file outside its package but the registry. Both are read with the same rules.
package skills

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	orcabots "github.com/secondshift-labs/orca-bots"
	"github.com/secondshift-labs/orca-bots/internal/bot"
	"github.com/secondshift-labs/orca-bots/internal/bots"
)

// Guide is one skill's guide.
type Guide struct {
	// Name is the skill's name, which is the name of the guide's file and of the skill's folder.
	Name string
	// Summary is one line that says what the skill does, for a list.
	Summary string
	// Body is the guide as Markdown, without its frontmatter. It ends with one newline.
	Body string
}

// StartPrefix and EndPrefix start the first and the last line of a printed guide. A harness cuts a long output
// short, and each one keeps a different part: Claude Code keeps the start, Pi keeps the end, and Codex keeps
// both ends. A reader that has met both lines, with no word from the harness between them, has the whole guide.
const (
	StartPrefix = "<!-- start of the guide"
	EndPrefix   = "<!-- end of the guide"
)

// MaxPrinted is the most bytes that a printed guide may have. Pi keeps the last 50 KB of a command's output, and
// Codex 0.171 delivered an output of exactly this size whole, made of the largest guide's own text. So a guide
// of this size arrives whole in both. A guide that outgrows it has to be split, or printed in parts.
const MaxPrinted = 45_000

// Unknown is the error for a name that no guide has. Names holds the names that exist.
type Unknown struct {
	Name  string
	Names []string
}

func (u *Unknown) Error() string { return "orca-bots has no guide named '" + u.Name + "'" }

// BotPrefix starts the name of a bot's skill, which is BotPrefix and the bot's id.
const BotPrefix = "orca-bots-"

// All returns every guide that the binary carries, in the order of their names: the core skills' and each
// registered bot's.
func All() ([]Guide, error) { return gather(orcabots.Guides, bots.All()) }

// gather reads the core guides of a file system and the guide of each bot that has one.
func gather(core fs.FS, specs []*bot.Spec) ([]Guide, error) {
	guides, err := load(core)
	if err != nil {
		return nil, err
	}
	for _, s := range specs {
		if s.Guide == "" {
			continue
		}
		name := BotPrefix + s.ID
		g, err := parse(name, s.Guide)
		if err != nil {
			return nil, fmt.Errorf("the guide of the bot %s: %w", s.ID, err)
		}
		if slices.ContainsFunc(guides, func(o Guide) bool { return o.Name == name }) {
			return nil, fmt.Errorf("the guide of the bot %s has the name of a core guide, %s", s.ID, name)
		}
		guides = append(guides, g)
	}
	sort.Slice(guides, func(i, j int) bool { return guides[i].Name < guides[j].Name })
	return guides, nil
}

// Get returns the guide of one skill. The error for a name that no guide has is an *Unknown.
func Get(name string) (Guide, error) {
	all, err := All()
	if err != nil {
		return Guide{}, err
	}
	names := make([]string, 0, len(all))
	for _, g := range all {
		if g.Name == name {
			return g, nil
		}
		names = append(names, g.Name)
	}
	return Guide{}, &Unknown{Name: name, Names: names}
}

// Print returns the guide as `orca-bots skills get` writes it: a first line that names the guide and says how many
// lines the output has, an empty line, the body, an empty line, and a last line that names the guide and the
// version of the orca-bots that printed it.
func (g Guide) Print(version string) string {
	// The two lines of its own, the two empty lines, and the body's.
	lines := strings.Count(g.Body, "\n") + 4
	return StartPrefix + " " + g.Name + ", " + strconv.Itoa(lines) + " lines -->\n\n" +
		g.Body + "\n" + EndPrefix + " " + g.Name + ", from orca-bots " + version + " -->\n"
}

// load reads the guides of a file system that holds them at skill-guides/<name>.md.
func load(fsys fs.FS) ([]Guide, error) {
	files, err := fs.Glob(fsys, "skill-guides/*.md")
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	guides := make([]Guide, 0, len(files))
	for _, file := range files {
		text, err := fs.ReadFile(fsys, file)
		if err != nil {
			return nil, err
		}
		g, err := parse(strings.TrimSuffix(path.Base(file), ".md"), string(text))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		guides = append(guides, g)
	}
	return guides, nil
}

// frontKeys are the keys of a guide's frontmatter. All but the summary are what a harness reads about the skill:
// scripts/skill_stubs.py copies them into the skill's SKILL.md. The summary is for `orca-bots skills list` alone.
var frontKeys = []string{"name", "summary", "description", "argument-hint", "allowed-tools"}

// The form of a guide's frontmatter. scripts/skill_stubs.py reads the same files with the same rules, and
// testdata/guides.json holds the cases that both are tested with. Neither uses a YAML library, so each value is
// held to a form that every YAML reader takes one way.
var (
	frontKey = regexp.MustCompile(`^([a-z][a-z-]*):(.*)$`)
	nameForm = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	quoted   = regexp.MustCompile(`^"(?:[^"\\]|\\.)*"$`)
	toolItem = regexp.MustCompile(`^  - (\S(?:.*\S)?)$`)
	// blockMarks are the marks that start a text which runs over the lines under its key.
	blockMarks = []string{">-", ">", "|", "|-"}
)

// yamlStart holds each character that makes YAML read the start of a plain text as something else.
const yamlStart = "[]{}\"'&*!%@`|>#?,:-"

// plain reports whether every YAML reader takes the text as one plain value.
func plain(text string) bool {
	return !strings.ContainsRune(yamlStart, rune(text[0])) && !strings.Contains(text, ": ") &&
		!strings.Contains(text, " #") && !strings.HasSuffix(text, ":")
}

// parse reads one guide file: a frontmatter, and then the guide. This package uses the name and the summary. It
// holds the rest of the frontmatter to its form, so that this reader and the script that writes the stubs refuse
// the same files. The name must be the file's, so that the name which a stub asks for is the name of the guide.
func parse(name, text string) (Guide, error) {
	if strings.Contains(text, "\r") {
		return Guide{}, fmt.Errorf("the file holds a carriage return, and a guide has Unix line ends")
	}
	const fence = "---\n"
	rest, opened := strings.CutPrefix(text, fence)
	front, body, closed := strings.Cut(rest, "\n"+fence)
	if !opened || !closed {
		return Guide{}, fmt.Errorf("the file does not start with a frontmatter between two lines of ---")
	}
	// Each key's value, and after it the lines under the key that go on with it: a text over several lines, or
	// the items of a list.
	fields := map[string][]string{}
	key := ""
	for _, line := range strings.Split(front, "\n") {
		if top := frontKey.FindStringSubmatch(line); top != nil {
			key = top[1]
			if !slices.Contains(frontKeys, key) {
				return Guide{}, fmt.Errorf("the frontmatter key %s is not one of %s", key, strings.Join(frontKeys, ", "))
			}
			if _, twice := fields[key]; twice {
				return Guide{}, fmt.Errorf("the frontmatter has %s twice", key)
			}
			fields[key] = []string{strings.TrimSpace(top[2])}
			continue
		}
		if key == "" || !strings.HasPrefix(line, " ") {
			return Guide{}, fmt.Errorf("the frontmatter line %q starts no key and continues none", line)
		}
		fields[key] = append(fields[key], line)
	}
	// one returns the value of a key that is there, has a value, and is one line.
	one := func(key string) (string, error) {
		lines := fields[key]
		if len(lines) == 0 || lines[0] == "" {
			return "", fmt.Errorf("the frontmatter has no %s", key)
		}
		if len(lines) != 1 {
			return "", fmt.Errorf("the frontmatter's %s is more than one line", key)
		}
		return lines[0], nil
	}
	if got := fields["name"]; len(got) != 1 || got[0] != name || !nameForm.MatchString(name) {
		return Guide{}, fmt.Errorf("the name %q is not the file's name, %q", strings.Join(got, " "), name)
	}
	summary, err := one("summary")
	if err != nil {
		return Guide{}, err
	}
	// The description is a line, or a text that runs over the lines under its key.
	description := fields["description"]
	switch {
	case len(description) == 0 || description[0] == "":
		return Guide{}, fmt.Errorf("the frontmatter has no description")
	case slices.Contains(blockMarks, description[0]):
		if len(description) < 2 {
			return Guide{}, fmt.Errorf("the description has no text under it")
		}
	case len(description) > 1:
		return Guide{}, fmt.Errorf("a description that starts on its key's line goes on to the next")
	}
	if _, given := fields["argument-hint"]; given {
		hint, err := one("argument-hint")
		if err != nil {
			return Guide{}, err
		}
		if !quoted.MatchString(hint) {
			return Guide{}, fmt.Errorf("the argument-hint is not one text in double quotes")
		}
	}
	if tools, given := fields["allowed-tools"]; given {
		if tools[0] != "" || len(tools) < 2 {
			return Guide{}, fmt.Errorf("allowed-tools is a list, with each item on a line of its own under the key")
		}
		for _, line := range tools[1:] {
			if item := toolItem.FindStringSubmatch(line); item == nil || !plain(item[1]) {
				return Guide{}, fmt.Errorf("the allowed-tools line %q is not `  - <text>`, with a text that YAML reads as it is written", line)
			}
		}
	}

	body = strings.Trim(body, "\n")
	if body == "" {
		return Guide{}, fmt.Errorf("the guide is empty")
	}
	// The stub's title is the guide's first heading of the first level. A line of a command that starts with a
	// hash is no heading.
	titled, fenced := false, false
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, StartPrefix) || strings.HasPrefix(line, EndPrefix) {
			return Guide{}, fmt.Errorf("the line %q starts as the first or the last line of a printed guide does", line)
		}
		switch {
		case strings.HasPrefix(strings.TrimLeft(line, " \t"), "```"):
			fenced = !fenced
		case !fenced && strings.HasPrefix(line, "# ") && strings.TrimSpace(line[2:]) != "":
			titled = true
		}
	}
	if !titled {
		return Guide{}, fmt.Errorf("the guide has no heading of the first level, outside a fenced block")
	}
	return Guide{Name: name, Summary: summary, Body: body + "\n"}, nil
}
