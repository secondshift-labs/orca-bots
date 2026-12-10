# Releasing orca-bots

release-please cuts every release from `main`, in `.github/workflows/release.yml`. `mise run release` merges the release, after it checks the versions and the skills' stubs on the release pull request. Nothing is tagged, released, or written into `.release-please-manifest.json` by hand.

orca-bots has no release gate of the kind that gadfly's bench gives: its skills hold no review method to measure. `mise run check` on each commit is the whole check.

## The flow

1. Each push to `main` runs `release.yml`. release-please opens or updates the release pull request on the branch `release-please--branches--main`. That pull request bumps `.release-please-manifest.json`, `CHANGELOG.md`, and every file under `extra-files` in `release-please-config.json`: `package.json`, both plugin manifests, and every `skills/*/SKILL.md`.
2. Run `mise run release -- --dry-run`, then `mise run release`. The task fetches `main` and the release branch, checks that the branch contains `main` and that its version has no tag yet, runs `scripts/check_versions.py` and `scripts/skill_stubs.py` on the branch's head, and pushes that head to `main` as a fast-forward. GitHub marks the release pull request as merged.
3. That push runs `release.yml` again. release-please tags `vX.Y.Z` at the release commit and creates the GitHub Release as a draft, with the changelog section as its notes.
4. The `check` job of the same run runs `mise run check` on the release commit. It is the workflow `ci.yml`, called from `release.yml`, with a token that only reads.
5. The `goreleaser` job then builds the `orca-bots` binary for Linux and macOS on `amd64` and `arm64`, signs and notarizes the macOS binaries, adds the four archives, `checksums.txt` and `install.sh` to the draft, and publishes it. `.goreleaser.yaml` holds its config. This job holds the signing keys, so it runs no test and installs only Go and goreleaser.
6. The `attest` job then downloads the four archives from the release, checks each against `checksums.txt`, and attests it with `actions/attest`. `orca-bots update` verifies that attestation before it installs an archive. The job holds no signing key and reads no secret, and it is skipped while the repository is private, where GitHub offers no attestation. Between step 5 and the end of this job, the release is public with no attestation of its build. A machine that has installed a release with one refuses it until then, and a command that updates by itself tries again a day later.

The release is public only after step 5. Until then `gh release view` and the download URLs give the release before it, so `orca-bots update`, its notice and `install.sh` never see a release with no archives.

Daily work lands through pull requests with **Rebase and merge**, as [CONTRIBUTING.md](../CONTRIBUTING.md) describes. The release pull request is the exception: you MUST merge it with `mise run release`.

The first release is `0.1.0`: the manifest starts at `0.0.0`, and the first `feat:` commit bumps the minor version.

## Commit subjects

release-please reads the commit subjects on `main` since the last release. The subject decides the version bump and the changelog entry:

- `feat:` bumps the minor version, under Features.
- `fix:`, `perf:`, and `revert:` bump the patch version, under Bug Fixes, Performance Improvements, and Reverts.
- `!` after the type, as in `feat!:`, or a `BREAKING CHANGE:` footer bumps the major version.
- `docs`, `style`, `refactor`, `test`, `build`, `ci`, and `chore` cut no release and get no changelog entry. `changelog-sections` in `release-please-config.json` sets this.

Pick the type for what a user of orca-bots would notice. The commit-msg hook in `lefthook.yml` refuses a subject that is not a Conventional Commit. Run `mise exec -- lefthook install` once per clone to enable it.

## Trying the build

`mise exec -- goreleaser release --snapshot --clean` builds the four archives into `dist/` and publishes nothing. The macOS binaries of a snapshot are not signed, because the signing secrets exist only in the `release` environment.

`mise run check` runs `goreleaser check`, which reads `.goreleaser.yaml` and builds nothing. `mise.toml` pins the goreleaser that `release.yml` runs, and a test fails when the two versions differ. To move to a new goreleaser, change both, and run a snapshot build.

## One-time setup

The owner runs these steps once.

1. In the repository settings, open Actions, then General. Under Workflow permissions, select "Allow GitHub Actions to create and approve pull requests". release-please opens its pull request with `GITHUB_TOKEN` and fails without it.
2. In each clone, run `mise install` and `mise exec -- lefthook install`.
3. In the repository settings, open Environments and create one named `release`. Under Deployment branches and tags, allow `main` alone. The `goreleaser` job runs in it, so a workflow on another branch cannot read its secrets.
4. In that environment, set five secrets. They SHOULD be orca-bots' own, and not gadfly's or loupe's: revoking one project's credentials then leaves the other's releases alone. The forms are the ones that gadfly's and loupe's releases use.
   - `MACOS_SIGN_P12`: the base64 of a `.p12` file that holds a Developer ID Application certificate, its private key, and the full chain up to Apple Root CA.
   - `MACOS_SIGN_PASSWORD`: the password of that file.
   - `MACOS_NOTARY_KEY`: the base64 of an App Store Connect API key, which is a `.p8` file.
   - `MACOS_NOTARY_KEY_ID`: that key's id.
   - `MACOS_NOTARY_ISSUER_ID`: the issuer id that the App Store Connect keys page shows.

   The `.p12` MUST include Apple Root CA. Without it the signature names no Apple root, `codesign --verify` rejects the binary, and macOS stops it when it starts. Export the file with `openssl pkcs12 -export -legacy` from OpenSSL 3. The `openssl` that macOS ships is LibreSSL, which rejects `-legacy`.

   The secrets MUST be secrets of the environment, and MUST NOT be secrets of the repository, which a workflow on any branch can read. The job stops before it builds anything when one of the five is empty. The certificate MUST belong to the same Apple team for every release: `orca-bots update` refuses a new binary that the running one's team did not sign.
5. Make the repository public before the first release that is to carry an attestation: the `attest` job is skipped on a private one. Once this flow is on `main`, turn on immutable releases: in the repository settings, go to the Releases section and select Enable release immutability. A published release then takes no new file and its tag cannot move. It applies to releases that are published afterward.
6. In the repository settings, open Pages, and under Build and deployment set Source to GitHub Actions. The workflow `pages.yml` then publishes the `install.sh` of `main` at `https://secondshift-labs.github.io/orca-bots/install.sh`, at each change of that file on `main`. Start it once by hand, from the Actions page, so that the address answers before the first release. Then open Environments, `github-pages`, and check that its deployment branches are `main` alone.
7. In the repository settings, under General, Pull Requests, allow **Rebase and merge** alone, and turn on "Automatically delete head branches". gadfly allows squash merges too. orca-bots does not: each commit reaches `main` as it was written, and release-please reads the subject of each one. Create the label `spec`, which the **Draft spec** issue template sets. release-please creates its own labels, `autorelease: pending` and `autorelease: tagged`, at its first pull request.
8. After the first release, check it: `gh release view vX.Y.Z --json isDraft,isImmutable,assets --jq '{isDraft, isImmutable, assets: [.assets[].name]}'` MUST show `isDraft: false`, `isImmutable: true`, four archives, `checksums.txt` and `install.sh`. Download one archive, and `gh attestation verify <the archive> --repo secondshift-labs/orca-bots` MUST pass.

A pull request opened with `GITHUB_TOKEN` starts no workflow, so the release pull request shows no checks. `mise run release` is its check.

## Recovering

- **`mise run release` says the branch is behind `main`.** The workflow has not refreshed the release pull request yet. Wait for the run on `main`'s newest push, then try again.
- **`mise run release` says a check failed.** `main` has not moved. A version line or a stub on the release branch is wrong: fix it on `main` through a pull request, wait for the release pull request to refresh, and run it again.
- **The `check` job or the `goreleaser` job failed, and the cause is outside the commit,** such as a secret that is empty or a service that was down. The release is still a draft, and `orca-bots update` and `install.sh` do not see a draft. Mend the cause and re-run the failed jobs from the workflow run's page. goreleaser adds to the same draft, and replaces a file that an earlier attempt uploaded.
- **The `attest` job failed.** The release is public by then, with no attestation of its build. Re-run the failed job from the workflow run's page: it attests the archives that the release holds.
- **The `pages` workflow failed.** Nothing was published, and the address serves what it served before. Start the failed job again from the run's page, or start the workflow by hand from the Actions page.
- **One of those jobs failed, and the cause is in the commit,** such as a test, `.goreleaser.yaml` or the workflow. A re-run uses the same commit and the same workflow file, so it fails the same way. Fix forward: land the fix on `main` with a `fix:` subject, so that release-please opens the next patch release, and release that one. The draft of the failed version stays a draft. You MUST NOT publish it by hand: it has no archives, so `orca-bots update` would find a release that it cannot install.
- **A release went out wrong.** You MUST NOT move or delete its tag. Fix forward and cut the next patch release. `orca-bots update` skips a release whose binary failed on a machine, and installs the next one.
- **A commit with no recognized type reached `main`.** It gets no changelog entry and no bump. If it should have bumped the version, a maintainer pushes an empty commit with the right subject straight to `main`, such as `git commit --allow-empty -m "fix: <summary>"`.
