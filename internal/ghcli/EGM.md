# GitHub through gh

## Overview

This package holds orca-bots' calls to GitHub, each made through the `gh` command: the few that an update makes. It is the part of gadfly's package of the same name that `gadfly update` uses, and none of the calls of gadfly's queue. The code is in [ghcli.go](./ghcli.go). Its one caller is `internal/update`. [../update/install.go:Install] [../update/verify.go:attestation]

## Interface

- `Client{Run}` makes the calls through a `proc.Runner`. [ghcli.go:Client]
- `Release(ctx, repo, tag)` returns the tag of a release: the latest one for an empty tag, or the one with that tag, through `gh release view --json tagName`. An error that wraps `ErrNoRelease` says that there is none. [ghcli.go:Release] [ghcli.go:ErrNoRelease]
- `ReleaseDownload(ctx, repo, tag, patterns, dir)` saves the release's files that match the patterns into a folder, with `gh release download --clobber`. [ghcli.go:ReleaseDownload]
- `Attested(ctx, repo, digest)` reports whether GitHub lists an attestation of build provenance for a file's SHA-256 digest. `repo` names the host, as `github.com/owner/name`. [ghcli.go:Attested]
- `AttestationVerify(ctx, repo, file)` checks a file against its attestation of build provenance with `gh attestation verify`. [ghcli.go:AttestationVerify]
- `VerifyChecksum(file, checksums)` compares a file's SHA-256 with its line in a `checksums.txt`, and `Checksum` does the same and returns the digest. [ghcli.go:VerifyChecksum] [ghcli.go:Checksum]

## Invariants

- **A release that is not found is told from a repository that cannot be read.** GitHub answers "not found" for a private repository that the login cannot see. So on `release not found`, `Release` asks `gh api repos/<owner>/<name>` first, and a refusal there is an error that says to check `gh auth status`. [ghcli.go:Release] [ghcli.go:canRead] [ghcli_test.go:TestRelease]
- **Only build provenance counts.** `Attested` asks for the predicate type `https://slsa.dev/provenance/v1`, and `AttestationVerify` passes the same type. GitHub's own attestation of a file of an immutable release says nothing about who built it, and `gh attestation verify` does not count it. A 404 from GitHub is an answer, no attestation, and not an error. [ghcli.go:provenance] [ghcli.go:Attested] [ghcli_test.go:TestAttested]
- **A repository that names its host is asked on that host.** `Attested` and `AttestationVerify` pass `--hostname`, so that `gh` does not take the repository from another host that the user is logged in to. [ghcli.go:Attested] [ghcli.go:AttestationVerify] [ghcli_test.go:TestAttestationVerify]
- **A download has five minutes.** The default limit of `proc` is for an answer, and an archive over a slow line needs more. [ghcli.go:downloadLimit] [ghcli_test.go:TestReleaseDownload]
- A call that ends with a status other than 0 is an error that names the call and the first line that `gh` printed on stderr. [ghcli.go:failed]
- A checksum file that has no line for the file, or a line with another digest, is an error. [ghcli.go:Checksum] [ghcli_test.go:TestVerifyChecksum]

## Side Effects

- Starts `gh`. Every call reads from GitHub. `ReleaseDownload` writes the files into the folder that it is given. [ghcli.go:ReleaseDownload]

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/ghcli/`.
- The tests use a stand-in `gh`. No test calls GitHub.
