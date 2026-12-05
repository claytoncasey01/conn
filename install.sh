#!/bin/sh
# Installs conn, and Conn.app on macOS, from a release, checked against its checksums. No sudo.
#
#   curl -fsSL https://github.com/claytoncasey01/conn/releases/latest/download/install.sh | sh
#
# Option, after sh -s --: --cli-only installs the command-line tool only.
# Environment:
#   CONN_INSTALL_VERSION  the release tag to install (default: the latest)
#   CONN_INSTALL_DIR      where the binary goes (default: $HOME/.local/bin)
#   CONN_INSTALL_APP_DIR  where Conn.app goes, on macOS (default: $HOME/Applications)
#   CONN_INSTALL_BASE     releases (default: https://github.com/claytoncasey01/conn/releases)
#
# Everything is inside main, run on the last line, so a cut-short download runs nothing.
set -eu

connect_seconds_max=20
small_seconds_max=60
download_seconds_max=600

fail() {
	printf 'install: %s\n' "$1" >&2
	exit 1
}

platform() {
	case $(uname -s) in
	Darwin) os=darwin ;;
	Linux) os=linux ;;
	*) fail "$(uname -s) is not supported: conn is built for macOS and Linux" ;;
	esac

	case $(uname -m) in
	x86_64 | amd64) arch=amd64 ;;
	arm64 | aarch64) arch=arm64 ;;
	*) fail "$(uname -m) is not supported: conn is built for amd64 and arm64" ;;
	esac

	printf '%s %s\n' "$os" "$arch"
}

latest_tag() {
	final=$(curl -fsSL --connect-timeout "$connect_seconds_max" --max-time "$small_seconds_max" \
		-o /dev/null -w '%{url_effective}' "$1/latest") ||
		fail "could not find the latest release at $1/latest"
	tag=${final##*/}

	case $tag in
	v[0-9]*) printf '%s\n' "$tag" ;;
	*) fail "$1/latest did not lead to a release (it ended in '$tag')" ;;
	esac
}

sha256_of() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d ' ' -f 1
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | cut -d ' ' -f 1
	else
		fail "neither sha256sum nor shasum is installed, so the download cannot be checked"
	fi
}

# The first letter is bracketed so the pattern does not match a process that merely holds it.
app_is_running() {
	command -v pgrep >/dev/null 2>&1 || return 0

	if pgrep -u "$(id -u)" -f '[C]onn\.app/Contents/MacOS/conn-app' >/dev/null 2>&1; then
		fail "Conn is running: quit Conn first (Cmd-Q) and run the installer again. Use --cli-only to update just the command-line tool. Nothing was installed."
	fi
}

# Only a 404 for checksums-app.txt means no app; curl -f cannot tell it, so -w gives the status.
fetch_app() {
	app_zip=Conn_darwin_universal.zip
	app_ready=no

	sums_url=$base/download/$tag/checksums-app.txt
	tool_note="the command-line tool is installed; the app was not"
	code=$(curl -sSL --connect-timeout "$connect_seconds_max" --max-time "$small_seconds_max" \
		-o "$scratch/checksums-app.txt" -w '%{http_code}' "$sums_url") ||
		fail "could not download $sums_url ($tool_note)"

	case $code in
	200) ;;
	404)
		rm -f "$scratch/checksums-app.txt"
		printf 'this release has no app; installed the command-line tool only\n'
		return 0
		;;
	*) fail "$sums_url answered HTTP $code ($tool_note)" ;;
	esac

	command -v unzip >/dev/null 2>&1 ||
		fail "unzip is required to install the app ($tool_note; use --cli-only to skip the app)"

	curl -fsSL --connect-timeout "$connect_seconds_max" --max-time "$download_seconds_max" \
		-o "$scratch/$app_zip" "$base/download/$tag/$app_zip" ||
		fail "could not download $base/download/$tag/$app_zip"

	want=$(awk -v name="$app_zip" '$2 == name { print $1 }' "$scratch/checksums-app.txt")
	[ -n "$want" ] || fail "checksums-app.txt has no line for $app_zip"

	got=$(sha256_of "$scratch/$app_zip")
	[ "$got" = "$want" ] || fail "the app download does not match its checksum (got $got, want $want): the app was not installed"

	mkdir "$scratch/app"
	unzip -q "$scratch/$app_zip" -d "$scratch/app" || fail "could not unpack $app_zip"
	[ -x "$scratch/app/Conn.app/Contents/MacOS/conn-app" ] ||
		fail "Conn.app/Contents/MacOS/conn-app in $app_zip is not an executable program"

	app_ready=yes
}

# The new bundle is copied next to its place first, so the last step is a rename in one folder.
place_app() {
	app_dir=$1
	staged=$app_dir/.Conn.app.new.$$
	old=$app_dir/.Conn.app.old.$$

	mkdir -p "$app_dir" || fail "could not make $app_dir"
	cp -pR "$scratch/app/Conn.app" "$staged" || {
		rm -rf "$staged"
		fail "could not copy the app into $app_dir"
	}

	if [ -e "$app_dir/Conn.app" ] || [ -L "$app_dir/Conn.app" ]; then
		mv "$app_dir/Conn.app" "$old" || {
			rm -rf "$staged"
			fail "could not move the existing $app_dir/Conn.app aside"
		}
	fi

	if ! mv "$staged" "$app_dir/Conn.app"; then
		rm -rf "$staged"
		[ -e "$old" ] || fail "could not move the app into $app_dir"
		mv "$old" "$app_dir/Conn.app" ||
			fail "could not move the app into $app_dir, and the old one could not be put back: it is at $old"
		fail "could not move the app into $app_dir: the old one was put back"
	fi

	rm -rf "$old"
}

main() {
	cli_only=no
	for arg in "$@"; do
		case $arg in
		--cli-only) cli_only=yes ;;
		-*) fail "unknown option '$arg': the only option is --cli-only" ;;
		esac
	done

	command -v curl >/dev/null 2>&1 || fail "curl is required"
	command -v tar >/dev/null 2>&1 || fail "tar is required"

	base=${CONN_INSTALL_BASE:-https://github.com/claytoncasey01/conn/releases}
	dir=${CONN_INSTALL_DIR:-${HOME:?HOME is not set: set CONN_INSTALL_DIR}/.local/bin}
	# A failure inside $(...) leaves only that subshell, so each is checked here.
	target=$(platform) || exit 1
	os=${target% *}
	arch=${target#* }

	tag=${CONN_INSTALL_VERSION:-}
	if [ -z "$tag" ]; then
		tag=$(latest_tag "$base") || exit 1
	fi

	case $tag in
	v[0-9]*) ;;
	*) fail "'$tag' is not a release tag (they look like v1.2.3)" ;;
	esac

	want_app=no
	if [ "$os" = darwin ]; then
		if [ "$cli_only" = no ]; then
			want_app=yes
		fi
	fi

	if [ "$want_app" = yes ]; then
		app_dir=${CONN_INSTALL_APP_DIR:-${HOME:?HOME is not set: set CONN_INSTALL_APP_DIR}/Applications}
		app_is_running
	fi

	archive=conn_${os}_${arch}.tar.gz
	scratch=$(mktemp -d)
	trap 'rm -rf "$scratch"' EXIT

	printf 'Installing conn %s for %s/%s\n' "$tag" "$os" "$arch"

	curl -fsSL --connect-timeout "$connect_seconds_max" --max-time "$download_seconds_max" \
		-o "$scratch/$archive" "$base/download/$tag/$archive" ||
		fail "could not download $base/download/$tag/$archive"
	curl -fsSL --connect-timeout "$connect_seconds_max" --max-time "$small_seconds_max" \
		-o "$scratch/checksums.txt" "$base/download/$tag/checksums.txt" ||
		fail "could not download $base/download/$tag/checksums.txt"

	want=$(awk -v name="$archive" '$2 == name { print $1 }' "$scratch/checksums.txt")
	[ -n "$want" ] || fail "checksums.txt has no line for $archive"

	got=$(sha256_of "$scratch/$archive")
	[ "$got" = "$want" ] || fail "the download does not match its checksum (got $got, want $want): nothing was installed"

	tar -xzf "$scratch/$archive" -C "$scratch" conn || fail "could not unpack $archive"

	mkdir -p "$dir"
	cp "$scratch/conn" "$dir/.conn.new.$$"
	chmod 755 "$dir/.conn.new.$$"
	mv -f "$dir/.conn.new.$$" "$dir/conn"

	printf 'Installed %s\n' "$("$dir/conn" version)"
	printf '  binary: %s\n' "$dir/conn"

	app_installed=no
	if [ "$want_app" = yes ]; then
		fetch_app
		if [ "$app_ready" = yes ]; then
			place_app "$app_dir"
			printf '  app:    %s\n' "$app_dir/Conn.app"
			app_installed=yes
		fi
	fi

	case ":$PATH:" in
	*":$dir:"*) ;;
	*) printf '  %s is not on your PATH: add it, or run %s directly\n' "$dir" "$dir/conn" ;;
	esac

	if [ "$app_installed" = yes ]; then
		printf 'Open Conn from %s, or start the server with: conn serve\n' "$app_dir"
	else
		printf 'Start it with: conn serve\n'
	fi
}

main "$@"
