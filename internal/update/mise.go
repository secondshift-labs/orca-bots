package update

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/sys/unix"

	"github.com/secondshift-labs/orca-bots/internal/proc"
)

// miseName is mise's name for orca-bots where no marker gives another one.
const miseName = "github:secondshift-labs/orca-bots"

// miseRepo is the repository that the backend of orca-bots' mise install names, whatever the backend: github,
// aqua or ubi. GitHub reads a repository's name in any case, and so does the comparison.
const miseRepo = "secondshift-labs/orca-bots"

// miseMarkers are the files that mise writes into the folder of each tool that it installs, as mise's guide
// for tools that update themselves names them: .mise.backend.toml in the tool's folder of the default layout,
// and .mise-install.toml in each install's folder of the identity layout. name is the key that holds the
// name which mise's config gives the tool, an alias too, and backend the key that holds its backend.
var miseMarkers = []struct{ file, name, backend string }{
	{".mise.backend.toml", "short", "full"},
	{".mise-install.toml", "requested_as", "backend"},
}

// markerMax is the most of a marker that readMarker reads. mise writes a few lines.
const markerMax = 64 << 10

// toolName is what a name from a marker or from mise must look like to go into a command that a person runs,
// so that a marker which somebody else wrote puts no shell syntax in it.
var toolName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9@:/._+-]*$`)

// plainPath is what a folder must look like to go into a command that a person runs as it is: an absolute path with
// no character that a shell reads.
var plainPath = regexp.MustCompile(`^/[A-Za-z0-9@:/._+-]*$`)

// shellWord is the absolute folder dir as a word in a command that a person runs: as it is where it is a plainPath,
// and otherwise in single quotes, as for a space or a letter outside ASCII. It returns false for a folder that single
// quotes do not carry the same in every shell, one with a quote or a backslash, or that does not print as it is, one
// with a control or format character or that is not UTF-8.
func shellWord(dir string) (string, bool) {
	if plainPath.MatchString(dir) {
		return dir, true
	}
	if !filepath.IsAbs(dir) || !utf8.ValidString(dir) || strings.ContainsAny(dir, `'\`) || strings.IndexFunc(dir, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return "", false
	}
	return "'" + dir + "'", true
}

// miseLimit is how long one call of mise may take. `mise outdated` asks the network for the latest versions.
const miseLimit = 10 * time.Second

// miseCopy is what orca-bots knows of a binary that mise installed: the name that mise's config gives orca-bots,
// and its backend, each checked to hold a tool's name and nothing more.
type miseCopy struct {
	name, backend string
}

// The marker that miseInstall found above a binary.
const (
	noMarker = iota
	// ownMarker: a marker of orca-bots' own install.
	ownMarker
	// otherMarker: a marker of another tool's install, in which somebody put orca-bots.
	otherMarker
)

// installedBy names the tool that installed the binary at a resolved path, mise or Homebrew, or gives no
// text, and for mise what its marker says. Such a binary is the tool's to replace, and the tool puts its own
// back.
//
// Homebrew is checked first, and on its own: a marker above its Cellar says nothing of it. mise is recognized
// by its markers, which it writes wherever MISE_DATA_DIR or MISE_INSTALLS_DIR puts the install, in either
// layout. A marker whose backend identifies no tool says nothing, and the look goes on above it. Without orca-bots'
// own marker, as from a mise that writes none, a path under mise's installs folder, or in the folder that mise
// names after orca-bots' backend and repository, counts. Another tool's marker never lifts that: anybody who can
// write a folder above the binary can put one there, and the path still says that mise replaces the binary.
func installedBy(path string) (string, miseCopy) {
	// Homebrew keeps what it installs in its Cellar, and the path is resolved through the link in its bin
	// folder. A binary that somebody put into Homebrew's bin folder by hand is not Homebrew's.
	if strings.Contains(path, "/Cellar/") {
		return "Homebrew", miseCopy{}
	}
	if mc, found := miseInstall(path); found == ownMarker {
		return "mise", mc
	}
	if strings.Contains(path, "/mise/installs/") || strings.Contains(path, "/installs/github-secondshift-labs-orca-bots/") {
		return "mise", miseCopy{name: miseName, backend: miseName}
	}
	return "", miseCopy{}
}

// miseInstall looks for one of mise's markers in each folder above the binary at path, up to the root, as
// mise's guide says. The first marker found decides. It is orca-bots' when its backend names orca-bots'
// repository. The name and the backend that it records stand where they hold a tool's name, and mise's own
// name for orca-bots stands where they do not.
func miseInstall(path string) (miseCopy, int) {
	var owner uint32
	if info, err := os.Stat(path); err == nil {
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			owner = st.Uid
		}
	}
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		for _, m := range miseMarkers {
			data, ok := readMarker(filepath.Join(dir, m.file), owner)
			if !ok {
				continue
			}
			backend := markerValue(data, m.backend)
			repo, ok := markerRepo(backend)
			if !ok {
				// No tool to read: the marker says nothing, and a marker above it, or the path, may.
				continue
			}
			if !strings.EqualFold(repo, miseRepo) {
				return miseCopy{}, otherMarker
			}
			mc := miseCopy{name: miseName, backend: miseName}
			if name := markerValue(data, m.name); toolName.MatchString(name) {
				mc.name = name
			}
			if toolName.MatchString(backend) {
				mc.backend = backend
			}
			return mc, ownMarker
		}
		if filepath.Dir(dir) == dir {
			return miseCopy{}, noMarker
		}
	}
}

// backendKinds are the kinds of backend that mise has, the part of a backend before its colon. A marker of any
// other kind identifies no tool.
var backendKinds = map[string]bool{
	"aqua": true, "asdf": true, "cargo": true, "conda": true, "core": true, "dotnet": true, "forgejo": true,
	"gem": true, "github": true, "gitlab": true, "go": true, "http": true, "npm": true, "pipx": true, "s3": true,
	"spm": true, "ubi": true, "vfox": true,
}

// repoBackends are mise's backends whose tool is a repository, and repoPath is what such a tool looks like:
// owner/name, or more parts, as for a GitLab subgroup or an aqua package.
var (
	repoBackends = map[string]bool{"github": true, "gitlab": true, "forgejo": true, "aqua": true, "ubi": true}
	repoPath     = regexp.MustCompile(`^[A-Za-z0-9_.-]+(/[A-Za-z0-9_.-]+)+$`)
)

// markerRepo returns the tool that a backend of mise's names, such as the repository of
// github:secondshift-labs/orca-bots, aqua:… or ubi:…[exe=orca-bots], or the package of core:node, and false for a
// backend that identifies no tool: none, a kind that is none of mise's backends, or a repository backend with
// no repository. Only a tool that it identifies can say that the binary is another tool's. GitHub reads a
// repository's name in any case, so the caller compares it so.
func markerRepo(backend string) (string, bool) {
	kind, repo, ok := strings.Cut(strings.TrimSpace(backend), ":")
	if !ok || !backendKinds[kind] {
		return "", false
	}
	repo, _, _ = strings.Cut(repo, "[")
	repo, _, _ = strings.Cut(repo, "@")
	repo = strings.TrimSpace(repo)
	if repoBackends[kind] {
		return repo, repoPath.MatchString(repo)
	}
	return repo, toolName.MatchString(repo)
}

// readMarker reads a marker that is a regular file, up to markerMax. It opens the file without blocking, so
// that a pipe or a device in a marker's place cannot hold the command that looked, and without following a link, whose
// target's owner says nothing of who put the link there. Only a marker that owner,
// the binary's owner, or root owns is read: mise writes it as the user that installs the binary, and another
// user who can write a shared folder above the binary could otherwise stop orca-bots from updating it.
func readMarker(path string, owner uint32) ([]byte, bool) {
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0) //nolint:gosec // G304: a fixed name in the binary's own folders.
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	if st, ok := info.Sys().(*syscall.Stat_t); !ok || (st.Uid != owner && st.Uid != 0) || info.Mode().Perm()&0o022 != 0 {
		// A marker that a group or anybody else can write can be changed by somebody who could not write the
		// binary.
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(f, markerMax))
	if err != nil {
		return nil, false
	}
	return data, true
}

// markerValue reads one string of mise's marker, which mise writes as key = "value" lines.
func markerValue(data []byte, key string) string {
	for line := range strings.Lines(string(data)) {
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) != key {
			continue
		}
		if s, err := strconv.Unquote(strings.TrimSpace(v)); err == nil {
			return s
		}
	}
	return ""
}

// miseAdvice is how to install the latest release over orca-bots' mise install.
type miseAdvice struct {
	// command installs it.
	command string
	// held says that mise answered that it has nothing newer to install there: no newer release, or one that
	// its minimum_release_age still holds back, which mise's guide says not to install another way. The notice
	// then says nothing, and a refusal still names command, since orca-bots can be current already.
	held bool
	// config is the mise config that command edits, where it is a project's.
	config string
	// version is the release that command installs, as mise reports it: minimum_release_age can make it an
	// earlier one than the latest.
	version string
	// otherwise is the command for an install that no mise config names, where mise could not be asked.
	otherwise string
}

// which says what the command does beyond its name: the release that it installs and the config that it edits.
func (a miseAdvice) which() string {
	var does []string
	if a.version != "" {
		does = append(does, "installs "+a.version)
	}
	if a.config != "" {
		does = append(does, "edits "+a.config)
	}
	if len(does) == 0 {
		return ""
	}
	return ", which " + strings.Join(does, " and ")
}

// notice is the advice as the end of the notice that a release is out: what to run, in backticks.
func (a miseAdvice) notice() string {
	s := "run `" + a.command + "`" + a.which()
	if a.otherwise != "" {
		s += ", or `" + a.otherwise + "` where no mise config names orca-bots"
	}
	return s + ", then `" + finish + "`"
}

// finish is what follows the tool's command: update, with nothing newer to install, brings the plugin and the bots
// to the release that the tool installed.
const finish = "orca-bots update"

// fix is the advice as a refusal's fix.
func (a miseAdvice) fix() string {
	s := a.command + a.which()
	if a.otherwise != "" {
		s += ", or " + a.otherwise + " where no mise config names orca-bots"
	}
	return s + ", then " + finish
}

// guess is the advice where mise cannot be asked: an upgrade that edits the config which names orca-bots where
// it runs, or a first config entry where none names it.
func (mc miseCopy) guess() miseAdvice {
	return miseAdvice{command: "mise upgrade --bump " + mc.name, otherwise: "mise use -g " + mc.backend + "@latest"}
}

// lsEntry is one version that `mise ls --json` lists.
type lsEntry struct {
	InstallPath string `json:"install_path"`
	Source      struct {
		Path string `json:"path"`
	} `json:"source"`
}

// uncheckedLines are how mise says, on stderr, that it could not look a tool up, as its versions say it. It
// still prints {} and exits 0, which would read as nothing to install.
var uncheckedLines = []string{"Could not check ", "Error getting latest version"}

// unchecked reports whether mise said on stderr that it could not look a tool up.
func unchecked(stderr []byte) bool {
	for _, line := range uncheckedLines {
		if strings.Contains(string(stderr), line) {
			return true
		}
	}
	return false
}

// outdatedEntry is one tool that `mise outdated --json` lists. Latest is the release that `mise upgrade --bump`
// would install. Bump is the request that it writes into the config, at the config's precision, such as 3.5 for
// 3.5.2, and null for a request of latest.
type outdatedEntry struct {
	Bump   string `json:"bump"`
	Latest string `json:"latest"`
	Source struct {
		Path string `json:"path"`
	} `json:"source"`
}

// miseView is one place that askMise asks mise from: dir, and whether only the global config counts there.
// upgrade is the command that upgrades orca-bots in the config that mise finds there, up to the name.
type miseView struct {
	dir     string
	global  bool
	upgrade string
}

// views are the places that askMise asks mise from, in turn. First the home folder, where only the global
// config counts: a global orca-bots run by its path inside a project that pins orca-bots is the global config's.
// Then the working folder, where a project's config counts too, and from below the home folder its own
// mise.toml as well. Last the home folder again, where its own mise.toml counts, for a working folder outside
// it, with mise's -C so that the command acts there wherever it runs. mise is asked there even where the home folder
// cannot go into a command, with no upgrade, so that its mise.toml is not taken for absent.
func (e Env) views() []miseView {
	home := e.Settings.Home
	views := []miseView{{dir: home, global: true, upgrade: "mise upgrade --global --bump "}, {dir: "", upgrade: "mise upgrade --bump "}}
	wd, err := os.Getwd()
	if !filepath.IsAbs(home) || err != nil {
		return views
	}
	if rel, err := filepath.Rel(home, wd); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return views
	}
	upgrade := ""
	if word, ok := shellWord(home); ok {
		upgrade = "mise -C " + word + " upgrade --bump "
	}
	return append(views, miseView{dir: home, upgrade: upgrade})
}

// askMise asks mise which of its configs asks for the binary at path, and what upgrading it there would
// install, as mise's guide for tools that update themselves says, from each of the views in turn. Where mise
// names the config and then cannot say whether it has a newer release, the command for that config stands,
// with no release. It returns false where mise cannot be asked at all, and the caller guesses.
func (e Env) askMise(ctx context.Context, mc miseCopy, path string) (miseAdvice, bool) {
	found, err := e.Run.LookPath("mise")
	if err != nil || e.overridden(mc.name) {
		return miseAdvice{}, false
	}
	// Every call runs the program that was checked, by its resolved path, so a link that somebody changes after
	// the check runs nothing else.
	mise, ok := trustedProgram(found)
	if !ok {
		return miseAdvice{}, false
	}
	asked := false
	for _, v := range e.views() {
		config, bound, ok := e.miseConfig(ctx, mise, v, mc.name, path)
		if !ok {
			return miseAdvice{}, false
		}
		asked = asked || bound
		if config == "" {
			continue
		}
		if v.upgrade == "" {
			// mise names a config here, and no command that a person runs can name the folder to upgrade it from.
			return miseAdvice{}, false
		}
		if v.global {
			// A project's config that asks for this same copy, where orca-bots runs, selects it there as much as the
			// global config does, and the global command would leave the project's request as it is: mise cannot
			// say which config the command should edit.
			if project, _, ok := e.miseConfig(ctx, mise, miseView{}, mc.name, path); !ok || (project != "" && project != config) {
				return miseAdvice{}, false
			}
		}
		advice := miseAdvice{command: v.upgrade + mc.name}
		// The config's path goes into a line on a terminal, so one with a control character is left out.
		if !v.global && strings.IndexFunc(config, unicode.IsControl) < 0 {
			advice.config = config
		}
		args := []string{"outdated", "--bump", "--json"}
		if v.global {
			args = append(args, "--global")
		}
		res, err := e.Run.Capture(ctx, proc.Cmd{Name: mise, Args: append(args, mc.name), Dir: v.dir, Limit: miseLimit, MaxOutput: 1 << 20})
		var outdated map[string]outdatedEntry
		if err != nil || res.Status != 0 || unchecked(res.Stderr) || json.Unmarshal(res.Stdout, &outdated) != nil {
			return advice, true
		}
		advice.held = true
		for name, o := range outdated {
			if o.Source.Path != config {
				if name == mc.name {
					// mise lists orca-bots from another config than the one that ls named, as where the config
					// changed between the two calls: the answer is not one, and the command stands with no
					// release, and no config that the command would edit.
					advice.held, advice.config = false, ""
				}
				continue
			}
			advice.held = false
			for _, version := range []string{o.Latest, o.Bump} {
				if toolName.MatchString(version) {
					advice.version = version
					break
				}
			}
		}
		return advice, true
	}
	if asked {
		// A config asks for orca-bots, and for another copy than the one that runs, as where a copy runs by its path:
		// mise cannot say which config this copy is, and that none asks for orca-bots would not be so.
		return miseAdvice{}, false
	}
	return miseAdvice{command: "mise use -g " + mc.backend + "@latest"}, true
}

// trustedProgram says whether the program at path, through its links, is one that only this user or root can
// change: the file and its folder are owned by one of them, and neither a group nor anybody else can write
// them. It returns the resolved path, which the caller runs. orca-bots runs mise as the user, so a mise that somebody else put on the PATH is not run.
func trustedProgram(path string) (string, bool) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", false
	}
	me := uint32(os.Getuid()) //nolint:gosec // G115: a user id fits.
	// Every folder up to the root counts, since anybody who can write one can rename what is below it. A sticky folder,
	// such as /tmp, lets nobody rename what another user owns.
	for p := resolved; ; p = filepath.Dir(p) {
		info, err := os.Stat(p)
		if err != nil {
			return "", false
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		writable := info.Mode().Perm()&0o022 != 0 && (p == resolved || info.Mode()&os.ModeSticky == 0)
		if !ok || (st.Uid != me && st.Uid != 0) || writable {
			return "", false
		}
		if filepath.Dir(p) == p {
			return resolved, true
		}
	}
}

// simpleName is a tool's name that mise reads from a variable of the session's: MISE_<NAME>_VERSION.
var simpleName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// overridden says whether the session sets MISE_<NAME>_VERSION for the tool that mise's config names name. mise
// then answers with that version in the place of every config, so it cannot name the config that asks for orca-bots.
// The name is checked with its dashes as they are and as underscores.
func (e Env) overridden(name string) bool {
	if e.Settings.Lookup == nil || !simpleName.MatchString(name) {
		return false
	}
	upper := strings.ToUpper(name)
	for _, variable := range []string{"MISE_" + strings.ReplaceAll(upper, "-", "_") + "_VERSION", "MISE_" + upper + "_VERSION"} {
		if value, set := e.Settings.Lookup(variable); set && value != "" {
			return true
		}
	}
	return false
}

// miseConfig returns the config that asks for the install which holds the binary at path, as mise sees it
// from the view, or no text where none does. It returns false where mise could not be asked.
func (e Env) miseConfig(ctx context.Context, mise string, v miseView, name, path string) (config string, bound, ok bool) {
	args := []string{"ls", "--json", name}
	if v.global {
		args = []string{"ls", "--global", "--json", name}
	}
	res, err := e.Run.Capture(ctx, proc.Cmd{Name: mise, Args: args, Dir: v.dir, Limit: miseLimit, MaxOutput: 1 << 20})
	if err != nil || res.Status != 0 {
		return "", false, false
	}
	var entries []lsEntry
	if err := json.Unmarshal(res.Stdout, &entries); err != nil {
		return "", false, false
	}
	// Every entry is read, so that a config that asks for another copy counts in whatever order mise lists it.
	matched := false
	for _, entry := range entries {
		bound = bound || entry.Source.Path != ""
		if matched {
			continue
		}
		install := entry.InstallPath
		if resolved, err := filepath.EvalSymlinks(install); err == nil {
			install = resolved
		}
		if install != "" && strings.HasPrefix(path, install+string(filepath.Separator)) {
			config, matched = entry.Source.Path, true
		}
	}
	return config, bound, true
}

// advice says what installs the latest release over the binary at path that tool installed: Homebrew's
// command, or mise's as mise itself answers, or as orca-bots guesses where mise cannot be asked.
func (e Env) advice(ctx context.Context, tool string, mc miseCopy, path string) miseAdvice {
	if tool == "Homebrew" {
		return miseAdvice{command: "brew upgrade orca-bots"}
	}
	if a, ok := e.askMise(ctx, mc, path); ok {
		return a
	}
	return mc.guess()
}
