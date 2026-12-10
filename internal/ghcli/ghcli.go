// Package ghcli holds orca-bots' calls to GitHub, each made through the gh command: the few that an update makes.
package ghcli

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/secondshift-labs/orca-bots/internal/proc"
)

// Client makes gh calls through a Runner.
type Client struct {
	Run proc.Runner
}

// downloadLimit is how long a download of a release's files may take. The default limit of a call is for an
// answer, and an archive over a slow line needs more.
const downloadLimit = 5 * time.Minute

// ReleaseDownload saves a release's files that match the patterns into dir. An empty tag means the latest
// release.
func (c Client) ReleaseDownload(ctx context.Context, repo, tag string, patterns []string, dir string) error {
	args := []string{"release", "download"}
	if tag != "" {
		args = append(args, tag)
	}
	args = append(args, "--repo", repo, "--dir", dir, "--clobber")
	for _, p := range patterns {
		args = append(args, "--pattern", p)
	}
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "gh", Args: args, Limit: downloadLimit})
	if err != nil {
		return err
	}
	if res.Status != 0 {
		return failed("gh release download from "+repo, res)
	}
	return nil
}

// split takes a repository apart into its host and its owner/name. A repository that names no host has none.
func split(repo string) (host, path string) {
	if strings.Count(repo, "/") < 2 {
		return "", repo
	}
	host, path, _ = strings.Cut(repo, "/")
	return host, path
}

// canRead reports, as an error, that the login cannot read a repository. GitHub answers "not found" for a
// private repository that the login cannot see, so a missing release and a missing login look alike without
// this question.
func (c Client) canRead(ctx context.Context, repo string) error {
	host, path := split(repo)
	args := []string{"api"}
	if host != "" {
		args = append(args, "--hostname", host)
	}
	args = append(args, "repos/"+path, "--jq", ".full_name")
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "gh", Args: args})
	if err != nil {
		return err
	}
	if res.Status != 0 {
		return fmt.Errorf("gh cannot read %s, so its releases cannot be seen: check `gh auth status`, and that the account can read the repository: %w", repo, failed("gh api repos/"+path, res))
	}
	return nil
}

// ErrNoRelease reports that the repository has no release, or none with the tag that was asked for.
var ErrNoRelease = errors.New("no such release")

// Release returns the tag of a release of a repository: the latest one for an empty tag, or the one with that
// tag. The error wraps ErrNoRelease when there is none. A repository that the login cannot read is another
// error, which says so.
func (c Client) Release(ctx context.Context, repo, tag string) (string, error) {
	args := []string{"release", "view"}
	if tag != "" {
		args = append(args, tag)
	}
	args = append(args, "--repo", repo, "--json", "tagName")
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "gh", Args: args})
	if err != nil {
		return "", err
	}
	if res.Status != 0 {
		if strings.Contains(string(res.Stderr), "release not found") {
			if err := c.canRead(ctx, repo); err != nil {
				return "", err
			}
			return "", fmt.Errorf("%s: %w", repo, ErrNoRelease)
		}
		return "", failed("gh release view", res)
	}
	var answer struct {
		TagName string `json:"tagName"`
	}
	if err := json.Unmarshal(res.Stdout, &answer); err != nil {
		return "", fmt.Errorf("gh release view printed no JSON: %w", err)
	}
	if answer.TagName == "" {
		return "", fmt.Errorf("gh release view gave no tagName")
	}
	return answer.TagName, nil
}

// provenance is the kind of attestation that orca-bots asks for and verifies: SLSA build provenance, which says
// which workflow built a file. It is the kind that `gh attestation verify` checks when no other is named.
const provenance = "https://slsa.dev/provenance/v1"

// Attested reports whether GitHub lists an attestation of build provenance for the SHA-256 digest of one of
// a repository's files. GitHub answers 404 for a digest that has none, which is an answer and not an error.
// repo names the host, as in github.com/owner/name.
//
// The question names the kind. GitHub lists an attestation of its own for each file of an immutable release,
// which says that the file belongs to the release and nothing about who built it. `gh attestation verify`
// does not count that one, so a file with it alone would read as attested and then fail to verify.
func (c Client) Attested(ctx context.Context, repo, digest string) (bool, error) {
	host, path, ok := strings.Cut(repo, "/")
	if !ok || strings.Count(path, "/") != 1 {
		return false, fmt.Errorf("%q is not host/owner/name", repo)
	}
	call := "repos/" + path + "/attestations/sha256:" + digest
	// A field makes gh send a POST, so the method is named.
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "gh", Args: []string{"api", "--hostname", host, "-X", "GET", call, "-f", "predicate_type=" + provenance}})
	if err != nil {
		return false, err
	}
	if res.Status != 0 {
		if strings.Contains(string(res.Stderr), "HTTP 404") {
			return false, nil
		}
		return false, failed("gh api "+call, res)
	}
	var answer struct {
		Attestations []json.RawMessage `json:"attestations"`
	}
	if err := json.Unmarshal(res.Stdout, &answer); err != nil {
		return false, fmt.Errorf("gh api %s printed no JSON: %w", call, err)
	}
	return len(answer.Attestations) > 0, nil
}

// AttestationVerify checks a file against its attestation of build provenance, with `gh attestation verify`. A file that does not
// pass is an error. It asks the host that repo names, as Attested does, and not the one that gh would pick.
func (c Client) AttestationVerify(ctx context.Context, repo, file string) error {
	host, path := split(repo)
	// The kind is the one that Attested asks about, so that the two never mean two things.
	args := []string{"attestation", "verify", file, "--repo", path, "--predicate-type", provenance}
	if host != "" {
		args = append(args, "--hostname", host)
	}
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "gh", Args: args})
	if err != nil {
		return err
	}
	if res.Status != 0 {
		return failed("gh attestation verify", res)
	}
	return nil
}

// VerifyChecksum compares a file's SHA-256 with the line for its name in a checksums file of the form that
// goreleaser writes: the sum, spaces and the name. A file with no line, and a sum that differs, are errors.
func VerifyChecksum(file, checksums string) error {
	_, err := Checksum(file, checksums)
	return err
}

// Checksum does what VerifyChecksum does, and returns the file's SHA-256 in hexadecimal.
func Checksum(file, checksums string) (string, error) {
	name := filepath.Base(file)
	list, err := os.ReadFile(checksums)
	if err != nil {
		return "", fmt.Errorf("the release has no checksums.txt: %w", err)
	}
	want := ""
	scanner := bufio.NewScanner(bytes.NewReader(list))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			want = fields[0]
		}
	}
	if want == "" {
		return "", fmt.Errorf("checksums.txt of the release has no line for %s", name)
	}
	f, err := os.Open(file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("the release has no %s", name)
		}
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, want) {
		return "", fmt.Errorf("%s of the release does not match checksums.txt: its SHA-256 is %s, and the list has %s", name, got, want)
	}
	return got, nil
}

// failed describes a gh call that exited with a status that the caller did not ask about.
func failed(call string, res proc.Result) error {
	detail := strings.TrimSpace(string(res.Stderr))
	if detail == "" {
		detail = strings.TrimSpace(string(res.Stdout))
	}
	if detail == "" {
		return fmt.Errorf("%s exited with status %d", call, res.Status)
	}
	return fmt.Errorf("%s exited with status %d: %s", call, res.Status, firstLine(detail))
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
