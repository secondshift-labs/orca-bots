#!/bin/sh
# Installs the orca-bots binary from a GitHub release:
#
#   curl -fsSL https://secondshift-labs.github.io/orca-bots/install.sh | sh
#
# Then it runs `orca-bots update --plugins`, which installs or updates the orca-bots plugin, at the same release, for
# each of Claude Code, Codex and Pi on PATH.
#
# It downloads with curl first, as gadfly's and loupe's installers do. GitHub serves a public repository's release to
# anyone, so the script needs neither gh nor a login. It falls back to gh where curl is missing or gets no file, as
# from a copy of this repository that is private.
#
# ORCA_BOTS_VERSION pins a release. ORCA_BOTS_INSTALL_DIR replaces the default directory, $HOME/.local/bin.
# ORCA_BOTS_NO_PLUGINS, like CI, skips the plugins. docs/install.md describes all three.
#
# GitHub Pages serves this file from the main branch, and it installs the latest release. So a change here MUST work
# with the orca-bots of that release, and not only with the one that the change is released with.
#
# All logic runs from main on the last line, so a download cut short runs nothing.

set -eu

repo=github.com/secondshift-labs/orca-bots
releases=https://$repo/releases
issues=https://$repo/issues

tmp=
staged=

fail() {
	printf 'error: %s\nfix: %s\n' "$1" "$2" >&2
	exit 1
}

warn() {
	printf 'warning: %s\n' "$1" >&2
}

cleanup() {
	[ -z "$tmp" ] || rm -rf "$tmp"
	[ -z "$staged" ] || rm -f "$staged"
}

# Downloads one file of a release into $tmp. $1 is the tag, or nothing for the latest release, and $2 is the file.
#
# curl goes first: GitHub serves a public repository's release to anyone. Where curl is missing or gets no file, gh
# downloads the file with the user's login, and gh's own message says what is wrong. curl's message is dropped: it
# is a bare status for a file that is not there, which the lines below say better.
fetch() {
	if [ -n "$1" ]; then
		url=$releases/download/$1/$2
	else
		url=$releases/latest/download/$2
	fi
	if command -v curl >/dev/null 2>&1 &&
		curl -fsSL --proto '=https' --tlsv1.2 --retry 3 -o "$tmp/$2" "$url" 2>/dev/null; then
		return 0
	fi
	rm -f "$tmp/$2"

	command -v gh >/dev/null 2>&1 ||
		fail "could not download $2 with curl, and gh is not on PATH" "Check the network, and check that the release at $releases lists $2. On a machine without curl, install the GitHub CLI from https://cli.github.com, run gh auth login, then run this script again."
	if [ -n "$1" ]; then
		gh release download "$1" --repo "$repo" --dir "$tmp" --clobber --pattern "$2"
	else
		gh release download --repo "$repo" --dir "$tmp" --clobber --pattern "$2"
	fi || fail "could not download $2 from ${1:-the latest release}" "Check gh auth status, and check that the release exists at $releases. A release made in the last few minutes may still be uploading."
	[ -f "$tmp/$2" ] || fail "the release has no file named $2" "Check the release's files at $releases."
}

detect_platform() {
	system=$(uname -s)
	case "$system" in
	Linux) os=linux ;;
	Darwin) os=darwin ;;
	*) fail "orca-bots has no build for $system" "Run this on Linux or macOS." ;;
	esac

	machine=$(uname -m)
	case "$machine" in
	x86_64 | amd64) arch=amd64 ;;
	aarch64 | arm64) arch=arm64 ;;
	*) fail "orca-bots has no build for $machine" "Run this on amd64 or arm64." ;;
	esac
}

choose_dir() {
	dir=${ORCA_BOTS_INSTALL_DIR:-}
	if [ -z "$dir" ]; then
		[ -n "${HOME:-}" ] || fail "HOME is not set" "Set ORCA_BOTS_INSTALL_DIR to the directory to install into."
		dir=$HOME/.local/bin
	fi
	# mv would put the binary inside the directory and report success.
	if [ -d "$dir/orca-bots" ]; then
		fail "$dir/orca-bots is a directory" "Remove it, or set ORCA_BOTS_INSTALL_DIR to another directory."
	fi
}

# Sets version, archive and digest from the one line of checksums.txt that names this platform's archive. With no pin
# the archive name is what gives the version.
find_archive() {
	pattern="^orca-bots_${version:-[^_]+}_${os}_${arch}[.]tar[.]gz$"
	entry=$(awk -v pattern="$pattern" '$2 ~ pattern { n++; line = $1 " " $2 } END { if (n == 1) print line }' "$1")
	[ -n "$entry" ] ||
		fail "checksums.txt does not name exactly one archive for ${os}_${arch}" "Check the release's files at $releases."
	digest=${entry%% *}
	archive=${entry#* }
	version=${archive#orca-bots_}
	version=${version%_"${os}"_"${arch}".tar.gz}
}

# Reads the file from stdin because both tools escape the first field of their output for a path with a backslash.
verify() {
	if command -v sha256sum >/dev/null 2>&1; then
		actual=$(sha256sum <"$1")
	elif command -v shasum >/dev/null 2>&1; then
		actual=$(shasum -a 256 <"$1")
	else
		fail "neither sha256sum nor shasum is on PATH, so the download cannot be verified" "Install one of them, then run this script again."
	fi
	[ "${actual%% *}" = "$digest" ] ||
		fail "the checksum of $archive does not match checksums.txt" "Run this script again. If it fails again, report it at $issues."
}

# Runs the binary before the move, so one that cannot start never replaces one that can. The target directory holds
# the staged copy, because mv is atomic only inside one file system, and a noexec mount fails here too.
install_binary() {
	mkdir -p "$dir" || fail "could not create $dir" "Set ORCA_BOTS_INSTALL_DIR to a directory you can write to."
	# A relative or slash-ended setting would make the PATH checks and the suggested PATH line wrong.
	dir=$(CDPATH='' cd -- "$dir" && pwd) || fail "could not enter $dir" "Set ORCA_BOTS_INSTALL_DIR to a directory you can write to."
	staged=$(mktemp "$dir/.orca-bots.XXXXXX") ||
		fail "could not write to $dir" "Set ORCA_BOTS_INSTALL_DIR to a directory you can write to."
	cp "$tmp/orca-bots" "$staged" || fail "could not write to $dir" "Check the free space in $dir."
	chmod 755 "$staged" || fail "could not make $staged executable" "Check the permissions of $dir."
	installed=$("$staged" --version) ||
		fail "the new binary failed orca-bots --version" "Check that $dir allows executables, or set ORCA_BOTS_INSTALL_DIR to another directory."
	[ "$installed" = "orca-bots $version" ] ||
		fail "the new binary reports '$installed', and the release is $version" "Report it at $issues."
	mv -f "$staged" "$dir/orca-bots" || fail "could not replace $dir/orca-bots" "Check the permissions of $dir."
	staged=
}

warn_about_path() {
	found=$(command -v orca-bots || true)
	# -ef is not POSIX, but dash, bash and zsh all compare the two files with it.
	# shellcheck disable=SC3013
	if [ -n "$found" ] && [ "$found" -ef "$dir/orca-bots" ]; then
		return 0
	fi

	case ":$PATH:" in
	*":$dir:"* | *":$dir/:"*) ;;
	*) warn "$dir is not on your PATH. Add this line to your shell profile: export PATH=\"$dir:\$PATH\"" ;;
	esac

	# command -v in dash and zsh prints a double slash for a PATH entry with a trailing slash.
	case "$found" in
	"" | "$dir/orca-bots" | "$dir//orca-bots") ;;
	*) warn "orca-bots resolves to $found, not $dir/orca-bots. Remove that copy, or put $dir first on your PATH." ;;
	esac
}

# The code that installs the plugin into a harness exists once, in the binary. The binary is already in place, so a
# plugin that fails leaves it there and only changes the exit status.
sync_plugins() {
	if [ -n "${ORCA_BOTS_NO_PLUGINS:-}" ] || [ -n "${CI:-}" ]; then
		return 0
	fi
	"$dir/orca-bots" update --plugins ||
		fail "the orca-bots plugin was not set up in every harness" "Read the lines above, then run: $dir/orca-bots update --plugins"
}

main() {
	detect_platform
	choose_dir

	# EXIT does not run on death by signal in every sh, so a signal exits through it.
	trap cleanup EXIT
	trap 'exit 1' HUP INT TERM
	# macOS mktemp ignores TMPDIR unless the template names the directory.
	tmp=$(mktemp -d "${TMPDIR:-/tmp}/orca-bots.XXXXXX") ||
		fail "could not create a temporary directory" "Set TMPDIR to a directory you can write to."

	version=${ORCA_BOTS_VERSION:-}
	version=${version#v}
	if [ -n "$version" ]; then
		fetch "v$version" checksums.txt
	else
		fetch "" checksums.txt
	fi
	find_archive "$tmp/checksums.txt"

	# By tag, not through latest: a release published since the checksums would have moved latest off this archive.
	fetch "v$version" "$archive"
	verify "$tmp/$archive"
	tar -xzf "$tmp/$archive" -C "$tmp" orca-bots ||
		fail "could not extract orca-bots from $archive" "Run this script again. If it fails again, report it at $issues."

	install_binary

	printf 'Installed %s at %s/orca-bots\n' "$installed" "$dir"
	warn_about_path
	sync_plugins
}

main "$@"
