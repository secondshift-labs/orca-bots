package bot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/secondshift-labs/orca-bots/internal/orca"
	"github.com/secondshift-labs/orca-bots/internal/proc"
	"github.com/secondshift-labs/orca-bots/internal/settings"
)

// The longest that one call to Orca and one call to git may take.
const (
	orcaLimit = time.Minute
	gitLimit  = time.Minute
)

// Env is what the bot commands read from the process.
type Env struct {
	Run      proc.Runner
	Settings settings.Env
	// Out receives what a command prints, and Err what a precheck says on stderr.
	Out, Err io.Writer
	// Executable gives the path of the binary that runs. It is os.Executable when it is nil.
	Executable func() (string, error)
	// Version is the version of the binary that runs. Setup and Update say so when it is no release: the
	// automations then name a file that no update of orca-bots replaces.
	Version string
	// IsRelease reports whether a version is a release's. Nil takes every version as one.
	IsRelease func(version string) bool
	// UpdateDue reports whether a newer orca-bots is there to install. A daily precheck asks it. Nil means
	// that none is.
	UpdateDue func(ctx context.Context) (bool, error)
}

func (e Env) say(format string, args ...any) {
	if e.Out != nil {
		_, _ = fmt.Fprintf(e.Out, format, args...)
	}
}

// Refusal is a step that a command will not do, with what to do in its place.
type Refusal struct {
	Msg string
	Fix string
}

func (r *Refusal) Error() string { return r.Msg }

// DefaultsUnreadable is a source of a bot's defaults that is there and cannot be read, such as a gadfly flavor
// that gadfly cannot read, with what mends it. The bot's own commands stop on it, so that none of them compares
// the automations with the built-in values, or writes those over the ones that the source sets. The last step of
// `orca-bots update` warns and goes on past it: the binary and the plugin did install.
type DefaultsUnreadable struct {
	Msg string
	Fix string
}

func (e *DefaultsUnreadable) Error() string { return e.Msg }

// Config is what the commands read of a bot's settings, with the path of the binary that runs.
type Config struct {
	// Name is the bot's name in Orca, and Project and ProjectFolder its project, which have no text for a bot
	// with none.
	Name, Project, ProjectFolder string
	// Names and Schedules hold each automation's name and schedule, by its kind.
	Names, Schedules map[string]string
	PrecheckSeconds  int
	StatusRuns       int
	// Binary is the full path of the orca-bots that runs.
	Binary string
}

// Settings reads a bot's settings: the file, then the bot's defaults, then the built-in values. ctx bounds the
// reading of the defaults.
func Settings(ctx context.Context, s *Spec, env Env) (*settings.Settings, error) {
	set, err := settings.Load(env.Settings, s.Keys())
	if err != nil {
		return nil, err
	}
	if s.Defaults != nil {
		defaults, err := s.Defaults(ctx, env)
		if err != nil {
			var unreadable *DefaultsUnreadable
			if !errors.As(err, &unreadable) {
				err = &DefaultsUnreadable{Msg: err.Error()}
			}
			return nil, err
		}
		set.Under(defaults)
	}
	return set, nil
}

// Load reads a bot's settings.
func Load(ctx context.Context, s *Spec, env Env) (Config, error) {
	set, err := Settings(ctx, s, env)
	if err != nil {
		return Config{}, err
	}
	c := Config{Names: map[string]string{}, Schedules: map[string]string{}}
	text := func(name string, into *string) {
		if err == nil {
			*into, err = set.Text(s.key(name))
		}
	}
	whole := func(name string, into *int) {
		if err == nil {
			*into, err = set.Int(s.key(name))
		}
	}
	text("name", &c.Name)
	if s.Project != "" {
		text("project", &c.Project)
		text("projectFolder", &c.ProjectFolder)
	}
	for _, a := range s.Automations {
		var name, schedule string
		text(a.Kind+"Name", &name)
		text(a.Kind+"Schedule", &schedule)
		c.Names[a.Kind], c.Schedules[a.Kind] = name, schedule
	}
	whole("precheckSeconds", &c.PrecheckSeconds)
	whole("statusRuns", &c.StatusRuns)
	if err != nil {
		return Config{}, err
	}
	c.ProjectFolder = settings.ExpandHome(c.ProjectFolder, env.Settings.Home)
	executable := env.Executable
	if executable == nil {
		executable = os.Executable
	}
	if c.Binary, err = executable(); err != nil {
		return Config{}, fmt.Errorf("find the path of the orca-bots that runs: %w", err)
	}
	return c, nil
}

// plain matches a path that a shell reads as one word with no quoting.
var plain = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// ShellWord writes a path as one word of a command line. Orca runs a precheck as a command line, and a bot
// types the command of a prompt into a shell.
func ShellWord(path string) string {
	if plain.MatchString(path) {
		return path
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

// Wanted is what this binary writes into an automation: its prompt, which is one fixed sentence, and the
// command of its precheck. Both hold the binary's full path, because the PATH of an automation is Orca's. The
// precheck's command also holds the time that Orca gives it, which orca-bots writes in the same edit, so that the
// precheck knows Orca's limit before it reads any setting.
func (c Config) Wanted(s *Spec, kind string) (prompt, precheck string) {
	self := ShellWord(c.Binary)
	return "Run `" + self + " " + s.ID + " print " + kind + "` and follow what it prints.",
		self + " " + s.ID + " precheck " + kind + " --seconds " + strconv.Itoa(c.PrecheckSeconds)
}

// fill puts the settings' values and the binary's path into a shipped text.
func (c Config) fill(s *Spec, env Env, text string) string {
	pairs := []string{
		"{{orcaBots}}", ShellWord(c.Binary),
		"{{bot}}", s.ID,
		"{{botName}}", c.Name,
		"{{project}}", c.Project,
		"{{describe}}", strings.TrimSpace(s.Describe),
		"{{image}}", s.ImageName,
	}
	for _, a := range s.Automations {
		_, check := c.Wanted(s, a.Kind)
		pairs = append(pairs, "{{"+a.Kind+"Name}}", c.Names[a.Kind], "{{"+a.Kind+"Schedule}}", c.Schedules[a.Kind], "{{"+a.Kind+"Check}}", check)
	}
	if s.Words != nil {
		for word, value := range s.Words(env, c) {
			pairs = append(pairs, "{{"+word+"}}", value)
		}
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

// Print returns one of the bot's texts, with the settings' values and the binary's full path in place: the steps
// of a kind of automation, or how to make the bot. It writes nothing and asks Orca nothing.
func Print(ctx context.Context, s *Spec, env Env, name string) (string, error) {
	text := ""
	if name == SetupText {
		text = s.SetupSteps
	}
	for _, a := range s.Automations {
		if a.Kind == name {
			text = a.Steps
		}
	}
	if text == "" {
		return "", &Refusal{Msg: "there is no text named " + strconv.Quote(name), Fix: "the texts are " + strings.Join(s.Texts(), ", ")}
	}
	c, err := Load(ctx, s, env)
	if err != nil {
		return "", err
	}
	return c.fill(s, env, text), nil
}

// WriteImage writes the bot's image to a new file, for a person to give their bot in Orca. Orca makes a bot
// only from its own app, and takes the bot's image there too, so orca-bots hands over the file and sets
// nothing. A file that is already there is left as it is, and is a refusal.
func WriteImage(s *Spec, path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return &Refusal{Msg: path + " is already there, and is left as it is", Fix: "give the name of a file that is not there yet"}
	}
	if err != nil {
		return fmt.Errorf("write the bot's image: %w", err)
	}
	_, werr := f.Write(s.Image)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(path)
		return fmt.Errorf("write the bot's image to %s: %w", path, werr)
	}
	return nil
}

// found is what Orca holds of the bot: the bot itself, its automations by their kind, and its other
// automations, which orca-bots leaves alone.
type found struct {
	bot    *orca.Bot
	autos  map[string]orca.Automation
	others []orca.Automation
}

// find asks Orca for the bot and its automations. A bot that is not there gives a found with no bot.
//
// An automation is the bot's automation of a kind when it has the name that the settings give that kind.
// Where no automation has that name, the one with the id that the state records for the kind is it: an
// automation that its owner renamed in Orca is still orca-bots', and a second one beside it would run twice.
func find(ctx context.Context, s *Spec, client orca.Client, c Config, st State) (found, error) {
	out := found{autos: map[string]orca.Automation{}}
	bots, err := client.Bots(ctx, orcaLimit)
	if err != nil {
		return out, err
	}
	var same []orca.Bot
	for _, b := range bots {
		if b.Name == c.Name {
			same = append(same, b)
		}
	}
	switch len(same) {
	case 0:
		return out, nil
	case 1:
		out.bot = &same[0]
	default:
		return out, &Refusal{Msg: "Orca has " + strconv.Itoa(len(same)) + " bots named " + strconv.Quote(c.Name),
			Fix: "rename all but one of them in Orca, or set " + s.key("name") + " to a name that one bot has"}
	}
	autos, err := client.Automations(ctx, orcaLimit)
	if err != nil {
		return out, err
	}
	var own []orca.Automation
	for _, a := range autos {
		if a.BotID == out.bot.ID {
			own = append(own, a)
		}
	}
	taken := map[string]bool{}
	for _, a := range own {
		for _, kind := range s.Kinds() {
			// Of two automations with one name, the first is orca-bots', and the second is named with the
			// others.
			if _, has := out.autos[kind]; a.Name == c.Names[kind] && !has && !taken[a.ID] {
				out.autos[kind], taken[a.ID] = a, true
			}
		}
	}
	for _, kind := range s.Kinds() {
		if _, has := out.autos[kind]; has || st.Automations[kind] == "" {
			continue
		}
		for _, a := range own {
			// An automation under another name is orca-bots' only while its prompt is still the sentence that
			// orca-bots, or the program that it took the bot over from, writes. With a prompt of its owner's
			// own it was taken back, and orca-bots leaves it alone.
			if a.ID == st.Automations[kind] && !taken[a.ID] && ours(s, kind, a.Prompt) {
				out.autos[kind], taken[a.ID] = a, true
			}
		}
	}
	for _, a := range own {
		if !taken[a.ID] {
			out.others = append(out.others, a)
		}
	}
	return out, nil
}

// ours reports whether a prompt is the one sentence that an orca-bots writes for a kind of the bot's
// automations, with the path of whichever binary wrote it, or one that the bot adopts.
func ours(s *Spec, kind, prompt string) bool {
	if s.Adopts != nil && s.Adopts(kind, prompt) {
		return true
	}
	return Sentence(prompt, " "+s.ID+" print "+kind)
}

// Sentence reports whether a prompt is "Run `<path><rest>` and follow what it prints.", with a path of one line.
func Sentence(prompt, rest string) bool {
	after, found := strings.CutPrefix(strings.TrimSpace(prompt), "Run `")
	if !found {
		return false
	}
	path, found := strings.CutSuffix(after, rest+"` and follow what it prints.")
	return found && path != "" && !strings.Contains(path, "\n")
}

// drift says which values of an automation differ from the ones that this binary writes: its prompt, the
// command of its precheck, and the time that Orca gives that precheck.
type drift struct{ prompt, precheck, limit bool }

func (d drift) any() bool { return d.prompt || d.precheck || d.limit }

// sentence says what differs and what rewrites it: "its prompt differs; `orca-bots <bot> update` rewrites it".
// other says that another program still writes the automation, before orca-bots took the bot over: an update
// then takes it over only once that program lets the bot go, and the sentence promises no rewrite.
func (d drift) sentence(s *Spec, other bool) string {
	var parts []string
	if d.prompt {
		parts = append(parts, "its prompt")
	}
	if d.precheck {
		parts = append(parts, "its precheck")
	}
	if d.limit && !d.precheck {
		// A precheck that differs is rewritten with its time limit, so the limit needs no word of its own.
		parts = append(parts, "its precheck's time limit")
	}
	command := "`orca-bots " + s.ID + " update`"
	what, verb, it := strings.Join(parts, " and "), "differ", "them"
	if len(parts) == 1 {
		verb, it = "differs", "it"
	}
	if other {
		return what + " " + verb + "; another program still writes " + it + ", and " + command + " takes " + it + " over once that program lets the bot go"
	}
	return what + " " + verb + "; " + command + " rewrites " + it
}

// driftOf compares an automation with what this binary writes. The time limit counts too: the settings allow a
// precheck more time only when Orca gives it more.
func (c Config) driftOf(s *Spec, kind string, a orca.Automation) drift {
	wantPrompt, wantPrecheck := c.Wanted(s, kind)
	return drift{prompt: a.Prompt != wantPrompt, precheck: a.Precheck != wantPrecheck, limit: a.PrecheckSeconds != c.PrecheckSeconds}
}

// unreachable words the failure of a call to an Orca that cannot be asked about a bot: one that is not there,
// and one from before bots.
func unreachable(err error) error {
	switch {
	case orca.IsMissing(err):
		return &Refusal{Msg: "Orca does not answer: " + err.Error(), Fix: "start Orca, and run `orca-bots doctor`"}
	case orca.IsUnknown(err):
		return &Refusal{Msg: "this Orca lacks a command that the bot needs: " + err.Error(), Fix: "update Orca, and run `orca-bots doctor`"}
	}
	return err
}

// ownBuild is the line that Setup and Update print after they wrote this binary's path into an automation,
// when the binary is no release. `orca-bots update` replaces a release and refuses any other build, so nothing
// would bring such an automation back to a release by itself.
func ownBuild(s *Spec, env Env, c Config) {
	if env.IsRelease == nil || env.IsRelease(env.Version) {
		return
	}
	env.say("This orca-bots is no release (%s), and the automations now run it at %s. `orca-bots update` does not replace such a build: run `orca-bots %s update` with a released orca-bots to point them at that one.\n", shown(env.Version), c.Binary, s.ID)
}

// adopt runs the bot's Adopt once: when orca-bots has no state for the bot yet.
func adopt(ctx context.Context, s *Spec, env Env) error {
	if s.Adopt == nil {
		return nil
	}
	if _, found, err := ReadState(s, env.Settings); err != nil || found {
		return err
	}
	return s.Adopt(ctx, env)
}

// Setup makes what the bot needs and that is not there yet: the Orca project that its work nests under, and its
// automations, all turned off. It can run again: what it finds, it leaves as it is. It cannot make the bot,
// because Orca makes one only from its own app. With no bot it prints how to make one, and refuses.
func Setup(ctx context.Context, s *Spec, env Env) error {
	if err := adopt(ctx, s, env); err != nil {
		return err
	}
	c, err := Load(ctx, s, env)
	if err != nil {
		return err
	}
	client := orca.Client{Run: env.Run}
	st, _, err := ReadState(s, env.Settings)
	if err != nil {
		return err
	}
	have, err := find(ctx, s, client, c, st)
	if err != nil {
		return unreachable(err)
	}
	if have.bot == nil {
		env.say("%s\n", strings.TrimRight(c.fill(s, env, s.SetupSteps), "\n"))
		return &Refusal{Msg: "Orca has no bot named " + strconv.Quote(c.Name), Fix: "make it as the steps above say, and run `orca-bots " + s.ID + " setup` again"}
	}
	env.say("bot: %s\n", have.bot.Name)

	if s.Project != "" {
		repo, made, err := project(ctx, s, env, client, c)
		if err != nil {
			return err
		}
		how := "found"
		if made {
			how = "created"
		}
		env.say("project: %s at %s (%s)\n", c.Project, repo.Path, how)
	}

	st.Bot = have.bot.Name
	created := 0
	for _, kind := range s.Kinds() {
		name := c.Names[kind]
		if a, there := have.autos[kind]; there {
			st.Automations[kind] = a.ID
			note := "found"
			if a.Name != name {
				note = "found by its id; the setting " + s.key(kind+"Name") + " says " + strconv.Quote(name)
			}
			if d := c.driftOf(s, kind, a); d.any() {
				note += "; " + d.sentence(s, false)
			}
			env.say("automation: %s (%s)\n", a.Name, note)
			continue
		}
		prompt, precheck := c.Wanted(s, kind)
		a, err := client.CreateAutomation(ctx, orcaLimit, orca.NewAutomation{
			Bot: have.bot.Name, Name: name, Prompt: prompt, Schedule: c.Schedules[kind],
			Precheck: precheck, PrecheckSeconds: c.PrecheckSeconds,
		})
		if err != nil {
			return err
		}
		st.Automations[kind] = a.ID
		created++
		env.say("automation: %s (created, turned off, on the schedule %s)\n", name, c.Schedules[kind])
	}
	recordTools(s, env, &st)
	if err := WriteState(s, env.Settings, st); err != nil {
		return err
	}
	if created > 0 {
		env.say("Read each new automation in Orca, and turn it on there.\n")
		ownBuild(s, env, c)
	}
	return nil
}

// project finds the Orca project that the bot's work nests under, by its name, or makes it: a folder of that
// name in the folder of the setting <bot>.projectFolder, as a git repository with one empty commit, which is
// then added to Orca.
func project(ctx context.Context, s *Spec, env Env, client orca.Client, c Config) (repo orca.Repo, made bool, err error) {
	repos, err := client.Repos(ctx, orcaLimit)
	if err != nil {
		return orca.Repo{}, false, unreachable(err)
	}
	var same []orca.Repo
	for _, r := range repos {
		if r.DisplayName == c.Project {
			same = append(same, r)
		}
	}
	switch {
	case len(same) == 1:
		return same[0], false, nil
	case len(same) > 1:
		paths := make([]string, len(same))
		for i, r := range same {
			paths[i] = r.Path
		}
		return orca.Repo{}, false, &Refusal{
			Msg: "Orca has " + strconv.Itoa(len(same)) + " projects named " + strconv.Quote(c.Project) + ": " + strings.Join(paths, ", "),
			Fix: "remove all but one of them from Orca, or set " + s.key("project") + " to a name that one project has",
		}
	}

	folder := filepath.Join(c.ProjectFolder, c.Project)
	entries, err := os.ReadDir(folder)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return orca.Repo{}, false, fmt.Errorf("read %s: %w", folder, err)
	}
	// The folder has to be a repository of its own. One that only lies inside a repository, such as a home
	// folder that is one, is none: Orca would add the repository around it.
	isRepo := err == nil && ownRepo(ctx, env, folder)
	// A folder that holds something and is no git repository is somebody's own.
	if len(entries) > 0 && !isRepo {
		return orca.Repo{}, false, &Refusal{
			Msg: folder + " exists, holds files and is not a git repository",
			Fix: "move it away, or set " + s.key("projectFolder") + " to another folder",
		}
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return orca.Repo{}, false, fmt.Errorf("make %s: %w", folder, err)
	}
	if !isRepo {
		if err := git(ctx, env, folder, "init", "-q", "-b", "main"); err != nil {
			return orca.Repo{}, false, err
		}
	}
	// Orca makes a worktree from a commit, so the project needs one.
	if git(ctx, env, folder, "rev-parse", "--verify", "-q", "HEAD") != nil {
		if err := git(ctx, env, folder, "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "Initial commit"); err != nil {
			return orca.Repo{}, false, err
		}
	}
	repo, err = client.AddRepo(ctx, orcaLimit, folder)
	if err != nil {
		return orca.Repo{}, false, err
	}
	if repo.Path == "" {
		repo.Path = folder
	}
	// Orca gives back the project that it already tracks at a folder, under the name that it has there. The
	// bot's steps look the project up by the name of the setting, so another name is a project that no run
	// finds.
	if repo.DisplayName != "" && repo.DisplayName != c.Project {
		return orca.Repo{}, false, &Refusal{
			Msg: "Orca tracks " + folder + " as the project " + strconv.Quote(repo.DisplayName) + ", and the setting " + s.key("project") + " names " + strconv.Quote(c.Project),
			Fix: "rename the project in Orca, or run `orca-bots settings set " + s.key("project") + " " + ShellWord(repo.DisplayName) + "`",
		}
	}
	return repo, true, nil
}

// ownRepo reports whether a folder is the top folder of a git repository.
func ownRepo(ctx context.Context, env Env, folder string) bool {
	top, err := gitOut(ctx, env, folder, "rev-parse", "--show-toplevel")
	if err != nil || top == "" {
		return false
	}
	return samePath(top, folder)
}

// samePath reports whether two paths name one folder, through any links.
func samePath(a, b string) bool {
	if real, err := filepath.EvalSymlinks(a); err == nil {
		a = real
	}
	if real, err := filepath.EvalSymlinks(b); err == nil {
		b = real
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// git runs one git command in a folder, and returns git's own words when it fails.
func git(ctx context.Context, env Env, folder string, args ...string) error {
	_, err := gitOut(ctx, env, folder, args...)
	return err
}

// gitOut is git, with what the command printed.
func gitOut(ctx context.Context, env Env, folder string, args ...string) (string, error) {
	res, err := env.Run.Capture(ctx, proc.Cmd{Name: "git", Args: append([]string{"-C", folder}, args...), Limit: gitLimit})
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	if res.Status != 0 {
		detail := strings.TrimSpace(string(res.Stderr))
		if detail == "" {
			detail = "exit status " + strconv.Itoa(res.Status)
		}
		return "", fmt.Errorf("git %s failed in %s: %s", strings.Join(args, " "), folder, detail)
	}
	return strings.TrimSpace(string(res.Stdout)), nil
}

// recordTools records the folder of each of the bot's programs that is on PATH. A program that is not found
// keeps the folder that an earlier run recorded.
func recordTools(s *Spec, env Env, st *State) {
	for _, tool := range s.Tools {
		if path, err := env.Run.LookPath(tool); err == nil {
			st.Tools[tool] = filepath.Dir(path)
		}
	}
}

// Stale reports whether an automation's prompt, its precheck or the precheck's time limit differs from what this
// binary writes. With no Orca, an Orca from before bots, no bot of the settings' name or no automation, nothing
// is stale.
func Stale(ctx context.Context, s *Spec, env Env) (bool, error) {
	c, err := Load(ctx, s, env)
	if err != nil {
		return false, err
	}
	st, err := readState(s, env)
	if err != nil {
		return false, err
	}
	have, err := find(ctx, s, orca.Client{Run: env.Run}, c, st)
	if err != nil {
		if orca.IsMissing(err) || orca.IsUnknown(err) {
			return false, nil
		}
		return false, err
	}
	for kind, a := range have.autos {
		if c.driftOf(s, kind, a).any() {
			return true, nil
		}
	}
	return false, nil
}

// Outcome is what Update did.
type Outcome struct {
	// Edited is how many automations it rewrote.
	Edited int
	// Nothing says, in one line, why no automation was looked at: Orca does not answer, the bot is not there,
	// or the bot has no automation of orca-bots. It has no text when at least one was compared.
	Nothing string
}

// Update brings the prompt, the precheck and the precheck's time limit of each automation to what this binary
// writes, and says what it did. It prints the old value of each one that it replaces. An old prompt of several
// lines is one that its owner wrote, and Orca holds the only copy: Update writes it whole into a file of the
// state folder before it asks Orca for the edit, and names that file. It passes Orca the precheck's time limit
// with every edit, because an edit resets that limit, and nothing else. With no Orca, an Orca from before bots,
// no bot of the settings' name or no automation, it does nothing, reports no failure, and says in its outcome
// why nothing was looked at.
func Update(ctx context.Context, s *Spec, env Env) (Outcome, error) {
	if err := adopt(ctx, s, env); err != nil {
		return Outcome{}, err
	}
	c, err := Load(ctx, s, env)
	if err != nil {
		return Outcome{}, err
	}
	client := orca.Client{Run: env.Run}
	st, _, err := ReadState(s, env.Settings)
	if err != nil {
		return Outcome{}, err
	}
	have, err := find(ctx, s, client, c, st)
	switch {
	case orca.IsMissing(err):
		return Outcome{Nothing: "Orca does not answer (" + err.Error() + ")"}, nil
	case orca.IsUnknown(err):
		return Outcome{Nothing: "this Orca has no bots (" + err.Error() + ")"}, nil
	case err != nil:
		return Outcome{}, err
	case have.bot == nil:
		return Outcome{Nothing: "Orca has no bot named " + strconv.Quote(c.Name) + ", which is the name of the setting " + s.key("name")}, nil
	case len(have.autos) == 0:
		names, keys := make([]string, 0, len(s.Automations)), make([]string, 0, len(s.Automations))
		for _, kind := range s.Kinds() {
			names, keys = append(names, strconv.Quote(c.Names[kind])), append(keys, s.key(kind+"Name"))
		}
		return Outcome{Nothing: "the bot " + strconv.Quote(c.Name) + " has no automation named " + strings.Join(names, " or ") +
			", which are the names of the settings " + strings.Join(keys, " and ") + "; `orca-bots " + s.ID + " setup` makes them"}, nil
	}
	st.Bot = have.bot.Name
	out := Outcome{}
	for _, kind := range s.Kinds() {
		a, there := have.autos[kind]
		if !there {
			continue
		}
		st.Automations[kind] = a.ID
		d := c.driftOf(s, kind, a)
		if !d.any() {
			continue
		}
		was, kept := "", ""
		if d.prompt {
			if was, kept, err = oldPrompt(s, env, kind, a.Prompt); err != nil {
				return out, err
			}
		}
		prompt, precheck := c.Wanted(s, kind)
		if err := client.EditAutomation(ctx, orcaLimit, a.ID, prompt, precheck, c.PrecheckSeconds); err != nil {
			// Orca still holds the prompt, so the copy says nothing that Orca does not, and a copy for each
			// run that fails would pile up with no line that names it.
			if kept != "" {
				_ = os.Remove(kept)
			}
			return out, err
		}
		out.Edited++
		env.say("updated the automation %s\n", a.Name)
		if d.prompt {
			env.say("  its prompt was: %s\n", was)
		}
		if d.precheck {
			env.say("  its precheck was: %s\n", shown(a.Precheck))
		}
		if d.limit && a.Precheck != "" {
			env.say("  its precheck's time limit was: %ds, and is now %ds\n", a.PrecheckSeconds, c.PrecheckSeconds)
		}
	}
	recordTools(s, env, &st)
	if out.Edited > 0 {
		ownBuild(s, env, c)
	}
	return out, WriteState(s, env.Settings, st)
}

// oldPrompt returns the words that name an automation's old prompt in Update's report. A prompt of one line is
// written out. One of several lines is its owner's own text: it is written whole into a new file of the state
// folder, and the words give its first line, how many lines follow, and the file. The file is written before
// Orca is asked to replace the prompt, so that a file that cannot be written loses nothing. kept is that file,
// or no text where none was written.
func oldPrompt(s *Spec, env Env, kind, prompt string) (words, kept string, err error) {
	text := strings.TrimSpace(prompt)
	first, rest, more := strings.Cut(text, "\n")
	if !more {
		return shown(first), "", nil
	}
	dir := filepath.Join(settings.StateDir(env.Settings), s.ID+"-replaced")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", fmt.Errorf("keep the old prompt of the %s automation: %w", kind, err)
	}
	file, err := os.CreateTemp(dir, kind+"-prompt-*.md")
	if err != nil {
		return "", "", fmt.Errorf("keep the old prompt of the %s automation: %w", kind, err)
	}
	_, err = file.WriteString(text + "\n")
	if cerr := file.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(file.Name())
		return "", "", fmt.Errorf("keep the old prompt of the %s automation in %s: %w", kind, file.Name(), err)
	}
	return first + " (and " + strconv.Itoa(strings.Count(rest, "\n")+1) + " more lines; the whole prompt is in " + file.Name() + ")", file.Name(), nil
}

// shown writes a text, or the word none for no text.
func shown(text string) string {
	if text == "" {
		return "none"
	}
	return text
}

// Status prints the bot and each of its automations: its schedule, whether it is on, whether its prompt and its
// precheck are the ones that this binary writes, and how many of its last runs the precheck skipped. It names a
// program that is no longer in the folder that the state records, and any other automation of the bot. It only
// reads. Before another program's record of the bot is taken over, it reads that record as the state, and finds
// the automations that the first setup or update will.
func Status(ctx context.Context, s *Spec, env Env) error {
	c, err := Load(ctx, s, env)
	if err != nil {
		return err
	}
	client := orca.Client{Run: env.Run}
	st, err := readState(s, env)
	if err != nil {
		return err
	}
	_, taken, _ := ReadState(s, env.Settings)
	have, err := find(ctx, s, client, c, st)
	if err != nil {
		return unreachable(err)
	}
	if have.bot == nil {
		return &Refusal{Msg: "Orca has no bot named " + strconv.Quote(c.Name), Fix: "`orca-bots " + s.ID + " print setup` says how to make it"}
	}
	paused := ""
	if have.bot.Paused {
		paused = " (paused)"
	}
	env.say("bot: %s%s\n", have.bot.Name, paused)
	for _, kind := range s.Kinds() {
		a, there := have.autos[kind]
		if !there {
			env.say("automation: %s is not there; `orca-bots %s setup` makes it\n", c.Names[kind], s.ID)
			continue
		}
		state := "off"
		if a.Enabled {
			state = "on"
		}
		written := "its prompt and its precheck are current"
		if d := c.driftOf(s, kind, a); d.any() {
			// Before the takeover, a prompt of the other program's is still that program's to write.
			written = d.sentence(s, !taken && s.Adopts != nil && s.Adopts(kind, a.Prompt))
		}
		env.say("automation: %s — %s, on the schedule %s; %s\n", a.Name, state, shown(a.Schedule), written)
		if a.Name != c.Names[kind] {
			env.say("  found by its id: the setting %s says %s\n", s.key(kind+"Name"), strconv.Quote(c.Names[kind]))
		}
		runs, err := client.Runs(ctx, orcaLimit, a.ID, c.StatusRuns)
		if err != nil {
			return err
		}
		skipped := 0
		for _, r := range runs {
			if r.Status == orca.SkippedPrecheck {
				skipped++
			}
		}
		env.say("  its precheck skipped %d of its last %d runs\n", skipped, len(runs))
	}
	for _, a := range have.others {
		env.say("another automation of the bot: %s (orca-bots leaves it alone)\n", a.Name)
	}
	for _, tool := range s.Tools {
		folder, recorded := st.Tools[tool]
		if !recorded {
			continue
		}
		if info, err := os.Stat(filepath.Join(folder, tool)); err != nil || info.IsDir() {
			env.say("%s is no longer in %s, where a precheck looks for it; `orca-bots %s update` records where it is now\n", tool, folder, s.ID)
		}
	}
	return nil
}

// PrecheckPath returns the folders that a precheck adds after the folders of its own PATH. Orca gives a
// precheck a short PATH, which a trial showed to hold gh and git and not orca. The folders are those of the
// setting <bot>.precheckPath, with a leading ~ as the home folder, or else the ones that the state records, or
// that another program recorded before the takeover. A missing state gives none. The settings file's value is read first, and holds when the bot's defaults cannot be
// read: no default is above the file.
func PrecheckPath(ctx context.Context, s *Spec, env Env) []string {
	from := func(set *settings.Settings) []string {
		folders, has, err := set.List(s.key("precheckPath"))
		if err != nil || !has || len(folders) == 0 {
			return nil
		}
		// PATH takes no ~: a program is looked for in the folder as it is written.
		expanded := make([]string, len(folders))
		for i, folder := range folders {
			expanded[i] = settings.ExpandHome(folder, env.Settings.Home)
		}
		return expanded
	}
	if set, err := settings.Load(env.Settings, s.Keys()); err == nil {
		if folders := from(set); folders != nil {
			return folders
		}
	}
	if set, err := Settings(ctx, s, env); err == nil {
		if folders := from(set); folders != nil {
			return folders
		}
	}
	st, err := readState(s, env)
	if err != nil {
		return nil
	}
	var folders []string
	for _, tool := range s.Tools {
		if folder := st.Tools[tool]; folder != "" && !slices.Contains(folders, folder) {
			folders = append(folders, folder)
		}
	}
	return folders
}

// ExtendPath adds, after the folders of this process's PATH, the folders where a precheck finds the programs
// that it calls. The process's PATH is set to the longer list, so that each program that the check starts has
// it too. With no folder to add, PATH stays as it is.
func ExtendPath(ctx context.Context, s *Spec, env Env) {
	folders := PrecheckPath(ctx, s, env)
	if len(folders) == 0 {
		return
	}
	have := filepath.SplitList(os.Getenv("PATH"))
	path := have
	for _, folder := range folders {
		if !slices.Contains(path, folder) {
			path = append(path, folder)
		}
	}
	if len(path) > len(have) {
		_ = os.Setenv("PATH", strings.Join(path, string(os.PathListSeparator)))
	}
}

// budget is the time that a precheck gives itself of the seconds that Orca gives it: a quarter less, and at least
// a second less, so that it runs out before Orca's limit does.
func budget(seconds int) time.Duration {
	limit := time.Duration(seconds) * time.Second
	limit -= max(limit/4, time.Second)
	return max(limit, 500*time.Millisecond)
}

// fileSeconds is the setting <bot>.precheckSeconds as the settings file gives it, or else its built-in value. It
// asks no other program, so it is there before the bot's defaults are read.
func fileSeconds(s *Spec, env Env) int {
	if set, err := settings.Load(env.Settings, s.Keys()); err == nil {
		if n, err := set.Int(s.key("precheckSeconds")); err == nil {
			return n
		}
	}
	key, _ := s.Keys().Find(s.key("precheckSeconds"))
	n, _ := key.Default.(int)
	return n
}

// RunPrecheck is the precheck of one kind of the bot's automations. It reports whether the run goes ahead. No
// fault may skip a run: a fault is printed on Err, and the run goes ahead to meet it where a person reads it.
//
// Orca stops a precheck at its limit, and a stopped precheck skips the run. So the whole precheck counts from its
// start: the reading of the bot's defaults, which can ask another program, and then the bot's check. seconds is
// Orca's limit, as the precheck's command line gives it, and bounds both. An automation that an older orca-bots
// wrote gives none, 0: the reading then has the time that the settings file's <bot>.precheckSeconds, or the
// built-in value, allows, and the check what is left of the time that the value which was read allows. A
// precheck that runs out lets the run go ahead.
func RunPrecheck(ctx context.Context, s *Spec, env Env, kind string, seconds int) (due bool) {
	start := time.Now()
	fault := func(err error) bool {
		if env.Err != nil {
			_, _ = fmt.Fprintf(env.Err, "error: %s\n", err)
		}
		return true
	}
	given := seconds > 0
	if !given {
		seconds = fileSeconds(s, env)
	}
	read, cancelRead := context.WithDeadline(ctx, start.Add(budget(seconds)))
	defer cancelRead()
	ExtendPath(read, s, env)
	c, err := Load(read, s, env)
	if err != nil {
		return fault(err)
	}
	if !given {
		seconds = c.PrecheckSeconds
	}
	deadline := start.Add(budget(seconds))
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	// A limit of nothing would be the runner's own default. The context has run out by then all the same.
	limit := max(time.Until(deadline), time.Millisecond)
	due, err = s.Precheck(ctx, Precheck{
		Kind: kind, Env: env, Config: c, Limit: limit,
		Stale: func(ctx context.Context) (bool, error) { return Stale(ctx, s, env) },
	})
	if err != nil {
		return fault(err)
	}
	return due
}
