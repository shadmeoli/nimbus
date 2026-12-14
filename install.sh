#!/bin/sh
# Install (or update to) the latest Nimbus release on Debian/Ubuntu.
#
#   curl -fsSL https://raw.githubusercontent.com/shadmeoli/nimbus/master/install.sh | sh
#
set -eu

REPO=shadmeoli/nimbus

die() {
	printf 'nimbus install: %s\n' "$*" >&2
	exit 1
}

command -v dpkg >/dev/null 2>&1 && command -v apt-get >/dev/null 2>&1 ||
	die "this installer needs Debian or Ubuntu (apt and dpkg). Other systems: https://github.com/$REPO#build"

if command -v curl >/dev/null 2>&1; then
	fetch() { curl -fsSL "$1"; }
	save() { curl -fL --progress-bar -o "$2" "$1"; }
elif command -v wget >/dev/null 2>&1; then
	fetch() { wget -qO- "$1"; }
	save() { wget -q --show-progress -O "$2" "$1"; }
else
	die "curl or wget is required"
fi

arch=$(dpkg --print-architecture)

echo "Finding the latest Nimbus release…"
release=$(fetch "https://api.github.com/repos/$REPO/releases/latest") ||
	die "couldn't reach GitHub"
url=$(printf '%s\n' "$release" | grep -o "https://[^\"]*_${arch}\.deb" | head -n 1)
[ -n "$url" ] || die "the latest release has no package for $arch computers (see https://github.com/$REPO/releases)"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
chmod 755 "$tmp" # apt reads the file as an unprivileged user
deb="$tmp/${url##*/}"

echo "Downloading ${url##*/}…"
save "$url" "$deb" || die "download failed"

if [ "$(id -u)" -eq 0 ]; then
	sudo=""
elif command -v sudo >/dev/null 2>&1; then
	sudo="sudo"
	echo "Installing (your password may be needed)…"
else
	die "run this as root or install sudo"
fi

$sudo apt-get install -y "$deb"

echo
echo "Installed $(nimbus --version 2>/dev/null || echo nimbus)."
echo "Open Nimbus from your app menu, or run: nimbus"
echo "To open .AppImage files with Nimbus by default, run: nimbus --register"
