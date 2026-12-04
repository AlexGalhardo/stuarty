#!/usr/bin/env bash
# Checks the Debian package of the desktop application without installing it (the dependencies of the
# window, GTK and WebKitGTK, are large and a CI runner has no screen). SDD-009 section 10.4.
#
#   smoke-test.sh <stuarty-desktop_..._linux_amd64.deb>
set -euo pipefail

[ $# -eq 1 ] || { echo "usage: smoke-test.sh <package>" >&2; exit 2; }
deb="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"

pass() { echo "ok: $*"; }
fail() { echo "smoke test failed: $*" >&2; exit 1; }

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
dpkg-deb -x "$deb" "$work"

[ "$(dpkg-deb -f "$deb" Package)" = stuarty-desktop ] || fail "the package name is not stuarty-desktop"
if dpkg-deb -f "$deb" Depends | grep -q libwebkit2gtk; then
	fail "the standalone native package must not depend on WebKitGTK"
fi
pass "the control file names the package and drops WebKitGTK"

lib="$work/usr/lib/stuarty-desktop"
[ -x "$lib/stuarty-desktop" ] && [ -x "$lib/stuarty-nativebridge" ] || fail "the application and the native bridge are not both in $lib"
[ ! -e "$lib/stuarty" ] || fail "the package must not bundle legacy stuarty HTTP server in $lib"
[ -L "$work/usr/bin/stuarty-desktop" ] || fail "no /usr/bin/stuarty-desktop link"
[ ! -e "$work/usr/bin/stuarty" ] || fail "the package must not own /usr/bin/stuarty (the server package does)"
[ -f "$work/usr/share/doc/stuarty-desktop/licenses/Slint-Royalty-free-2.0.txt" ] || fail "no Slint licence text"
pass "the standalone native application and pipe helper sit in one folder, and /usr/bin/stuarty is left to the server package"

entry="$work/usr/share/applications/stuarty-desktop.desktop"
[ -f "$entry" ] || fail "no desktop entry"
[ -f "$work/usr/share/icons/hicolor/256x256/apps/stuarty-desktop.png" ] || fail "no icon"
if command -v desktop-file-validate >/dev/null 2>&1; then
	desktop-file-validate "$entry" || fail "the desktop entry is not valid"
	pass "desktop-file-validate accepts the entry"
fi

echo "smoke test passed"
