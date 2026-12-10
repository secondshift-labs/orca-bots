package ghcli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/secondshift-labs/orca-bots/internal/proc"
	"github.com/secondshift-labs/orca-bots/internal/testutil/standin"
)

func client() Client { return Client{Run: proc.OS{}} }

func TestReleaseDownload(t *testing.T) {
	d := standin.New(t)
	d.Add("gh", standin.Answer{When: []string{"release", "download"}})
	if err := client().ReleaseDownload(context.Background(), "owner/repo", "", []string{"install.sh", "checksums.txt"}, "/tmp/x"); err != nil {
		t.Fatal(err)
	}
	if err := client().ReleaseDownload(context.Background(), "owner/repo", "v1.2.3", []string{"a"}, "/tmp/y"); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"release", "download", "--repo", "owner/repo", "--dir", "/tmp/x", "--clobber", "--pattern", "install.sh", "--pattern", "checksums.txt"},
		{"release", "download", "v1.2.3", "--repo", "owner/repo", "--dir", "/tmp/y", "--clobber", "--pattern", "a"},
	}
	if got := d.Calls("gh"); !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}

	d = standin.New(t)
	d.Add("gh", standin.Answer{Stderr: "release not found\n", Status: 1})
	err := client().ReleaseDownload(context.Background(), "owner/repo", "", nil, "/tmp/x")
	if err == nil || !strings.Contains(err.Error(), "release not found") {
		t.Errorf("err = %v", err)
	}
}

func TestRelease(t *testing.T) {
	d := standin.New(t)
	d.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.4.0"}`})
	for _, tag := range []string{"", "v3.4.0"} {
		got, err := client().Release(context.Background(), "github.com/acme/tool", tag)
		if err != nil || got != "v3.4.0" {
			t.Errorf("Release(%q) = %q, %v", tag, got, err)
		}
	}
	want := [][]string{
		{"release", "view", "--repo", "github.com/acme/tool", "--json", "tagName"},
		{"release", "view", "v3.4.0", "--repo", "github.com/acme/tool", "--json", "tagName"},
	}
	if got := d.Calls("gh"); !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}

	// "Not found" is a missing release only when the login can read the repository.
	d = standin.New(t)
	d.Add("gh",
		standin.Answer{When: []string{"release", "view"}, Stderr: "release not found\n", Status: 1},
		standin.Answer{When: []string{"api"}, Stdout: "acme/tool\n"},
	)
	if _, err := client().Release(context.Background(), "github.com/acme/tool", ""); !errors.Is(err, ErrNoRelease) {
		t.Errorf("err = %v, want ErrNoRelease", err)
	}
	want = [][]string{
		{"release", "view", "--repo", "github.com/acme/tool", "--json", "tagName"},
		{"api", "--hostname", "github.com", "repos/acme/tool", "--jq", ".full_name"},
	}
	if got := d.Calls("gh"); !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}
	// GitHub says the same for a private repository that the login cannot see, which is not a missing release.
	d = standin.New(t)
	d.Add("gh",
		standin.Answer{When: []string{"release", "view"}, Stderr: "release not found\n", Status: 1},
		standin.Answer{When: []string{"api"}, Stderr: "gh: Not Found (HTTP 404)\n", Status: 1},
	)
	_, err := client().Release(context.Background(), "github.com/acme/tool", "")
	if err == nil || errors.Is(err, ErrNoRelease) || !strings.Contains(err.Error(), "gh cannot read github.com/acme/tool") || !strings.Contains(err.Error(), "gh auth status") {
		t.Errorf("err = %v, want one that says that the repository cannot be read", err)
	}
	d = standin.New(t)
	d.Add("gh", standin.Answer{Stderr: "HTTP 401: Bad credentials\n", Status: 1})
	if _, err := client().Release(context.Background(), "github.com/acme/tool", ""); err == nil || errors.Is(err, ErrNoRelease) {
		t.Errorf("err = %v, want a failure that is not a missing release", err)
	}
	d = standin.New(t)
	d.Add("gh", standin.Answer{Stdout: `{}`})
	if _, err := client().Release(context.Background(), "github.com/acme/tool", ""); err == nil {
		t.Error("an answer with no tag gave no error")
	}
}

func TestAttested(t *testing.T) {
	digest := strings.Repeat("ab", 32)
	d := standin.New(t)
	d.Add("gh", standin.Answer{When: []string{"api"}, Stdout: `{"attestations":[{"bundle":{}}]}`})
	has, err := client().Attested(context.Background(), "github.com/acme/tool", digest)
	if err != nil || !has {
		t.Errorf("has %v, err %v", has, err)
	}
	// The question names the kind. GitHub lists an attestation of its own for each file of an immutable
	// release, which `gh attestation verify` does not count as provenance.
	if got := d.Calls("gh"); !reflect.DeepEqual(got, [][]string{{"api", "--hostname", "github.com", "-X", "GET",
		"repos/acme/tool/attestations/sha256:" + digest, "-f", "predicate_type=https://slsa.dev/provenance/v1"}}) {
		t.Errorf("calls = %q", got)
	}
	// 404 is GitHub's answer for a digest that has none.
	d = standin.New(t)
	d.Add("gh", standin.Answer{Stdout: `{"message":"Not Found","status":"404"}`, Stderr: "gh: Not Found (HTTP 404)\n", Status: 1})
	if has, err = client().Attested(context.Background(), "github.com/acme/tool", digest); err != nil || has {
		t.Errorf("a 404: has %v, err %v", has, err)
	}
	d = standin.New(t)
	d.Add("gh", standin.Answer{Stdout: `{"attestations":[]}`})
	if has, err = client().Attested(context.Background(), "github.com/acme/tool", digest); err != nil || has {
		t.Errorf("an empty list: has %v, err %v", has, err)
	}
	// Any other failure is an error, and the caller decides what it means.
	d = standin.New(t)
	d.Add("gh", standin.Answer{Stderr: "gh: Service Unavailable (HTTP 503)\n", Status: 1})
	if _, err = client().Attested(context.Background(), "github.com/acme/tool", digest); err == nil {
		t.Error("a 503 gave no error")
	}
	if _, err = client().Attested(context.Background(), "acme/tool", digest); err == nil {
		t.Error("a repository with no host gave no error")
	}
}

func TestAttestationVerify(t *testing.T) {
	d := standin.New(t)
	d.Add("gh", standin.Answer{When: []string{"attestation", "verify"}})
	if err := client().AttestationVerify(context.Background(), "github.com/acme/tool", "/tmp/a.tar.gz"); err != nil {
		t.Fatal(err)
	}
	// The host goes with the call, so that gh does not ask another one that GH_HOST names.
	if got := d.Calls("gh"); !reflect.DeepEqual(got, [][]string{{"attestation", "verify", "/tmp/a.tar.gz", "--repo", "acme/tool", "--predicate-type", "https://slsa.dev/provenance/v1", "--hostname", "github.com"}}) {
		t.Errorf("calls = %q", got)
	}
	d = standin.New(t)
	d.Add("gh", standin.Answer{Stderr: "verification failed\n", Status: 1})
	if err := client().AttestationVerify(context.Background(), "github.com/acme/tool", "/tmp/a.tar.gz"); err == nil || !strings.Contains(err.Error(), "verification failed") {
		t.Errorf("err = %v", err)
	}
}

func TestVerifyChecksum(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "install.sh")
	if err := os.WriteFile(file, []byte("echo hi\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256([]byte("echo hi\n"))
	sum := hex.EncodeToString(h[:])
	list := filepath.Join(dir, "checksums.txt")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(list, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("0000  other.tar.gz\n" + sum + "  install.sh\n")
	if got, err := Checksum(file, list); err != nil || got != sum {
		t.Errorf("a matching sum: %q, %v", got, err)
	}
	write(strings.ToUpper(sum) + " *install.sh\n")
	if err := VerifyChecksum(file, list); err != nil {
		t.Errorf("an upper-case sum with a binary mark: %v", err)
	}
	write(strings.Repeat("ab", 32) + "  install.sh\n")
	if err := VerifyChecksum(file, list); err == nil || !strings.Contains(err.Error(), "does not match checksums.txt") {
		t.Errorf("a sum that differs: %v", err)
	}
	write(sum + "  other.sh\n")
	if err := VerifyChecksum(file, list); err == nil || !strings.Contains(err.Error(), "no line for install.sh") {
		t.Errorf("no line: %v", err)
	}
	write(sum + "  absent.sh\n")
	if err := VerifyChecksum(filepath.Join(dir, "absent.sh"), list); err == nil || !strings.Contains(err.Error(), "has no absent.sh") {
		t.Errorf("a file that is not there: %v", err)
	}
	if err := VerifyChecksum(file, filepath.Join(dir, "absent.txt")); err == nil || !strings.Contains(err.Error(), "no checksums.txt") {
		t.Errorf("no list: %v", err)
	}
}
