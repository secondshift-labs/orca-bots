package update

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/secondshift-labs/orca-bots/internal/ghcli"
)

var releaseVersion = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)$`)

// isRelease reports whether a version is three numbers and nothing else. A build from a clone carries what
// git describe prints, which is never that.
func isRelease(version string) bool { return releaseVersion.MatchString(version) }

// versionOf turns a tag into its version: the tag without its leading v.
func versionOf(tag string) string { return strings.TrimPrefix(tag, "v") }

// newer reports whether version a is later than version b. A version that is not three numbers is not later
// than anything.
func newer(a, b string) bool {
	x, y := releaseVersion.FindStringSubmatch(a), releaseVersion.FindStringSubmatch(b)
	if x == nil || y == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return false
}

// wanted returns the tag of the release that this machine should be at: the one that the pin names, or the
// latest. pinned says which.
func wanted(ctx context.Context, gh ghcli.Client, pin string) (tag string, pinned bool, err error) {
	if pin != "" {
		tag, err = gh.Release(ctx, Repo, "v"+versionOf(pin))
		if errors.Is(err, ghcli.ErrNoRelease) {
			return "", true, fmt.Errorf("the setting update.version names %s, and orca-bots has no release with that tag", pin)
		}
		return tag, true, err
	}
	tag, err = gh.Release(ctx, Repo, "")
	return tag, false, err
}

// archiveName is the name of a release's archive for one platform.
func archiveName(version, goos, goarch string) string {
	return fmt.Sprintf("orca-bots_%s_%s_%s.tar.gz", version, goos, goarch)
}

// extract takes the orca-bots binary out of a release's archive and returns its path in dir.
func extract(archive, dir string) (string, error) {
	f, err := os.Open(archive)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return "", fmt.Errorf("%s is not a gzip archive: %w", filepath.Base(archive), err)
	}
	tr := tar.NewReader(gz)
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return "", fmt.Errorf("%s holds no file named orca-bots", filepath.Base(archive))
		}
		if err != nil {
			return "", fmt.Errorf("read %s: %w", filepath.Base(archive), err)
		}
		// Only the one file, by its exact name, so that no entry of the archive can name a path of its own.
		if header.Name != binaryName || header.Typeflag != tar.TypeReg {
			continue
		}
		out := filepath.Join(dir, binaryName)
		w, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
		if err != nil {
			return "", err
		}
		_, cerr := io.Copy(w, tr)
		if err := w.Close(); cerr == nil {
			cerr = err
		}
		if cerr != nil {
			return "", fmt.Errorf("extract orca-bots from %s: %w", filepath.Base(archive), cerr)
		}
		return out, nil
	}
}

// IsRelease reports whether a version is a release's: three numbers and nothing else. `orca-bots update`
// refuses any other build, so the steps that follow an update are not reached from one.
func IsRelease(version string) bool { return isRelease(version) }
