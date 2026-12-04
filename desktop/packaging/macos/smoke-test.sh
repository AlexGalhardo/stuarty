#!/usr/bin/env bash
# Mounts the macOS disk image of the desktop application and checks its content (SDD-009 section 10.4).
# The window is not started: a CI runner has no screen to show it.
#
#   smoke-test.sh <stuarty-desktop_..._darwin_arm64.dmg>
set -euo pipefail

[ $# -eq 1 ] || { echo "usage: smoke-test.sh <disk image>" >&2; exit 2; }
dmg="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"

pass() { echo "ok: $*"; }
fail() { echo "smoke test failed: $*" >&2; exit 1; }

mnt="$(mktemp -d)"
# The image stays busy for a moment after a program ran from it, and an image left attached cannot be
# attached again.
cleanup() {
	for _ in 1 2 3 4 5; do
		hdiutil detach -quiet "$mnt" 2>/dev/null && break
		sleep 1
	done
	if grep -qF "$mnt" <<<"$(mount)"; then hdiutil detach -quiet -force "$mnt" || true; fi
	rmdir "$mnt" 2>/dev/null || true
}
trap cleanup EXIT
hdiutil attach -quiet -nobrowse -readonly -mountpoint "$mnt" "$dmg"

app="$mnt/Stuarty.app"
[ -x "$app/Contents/MacOS/stuarty-desktop" ] || fail "no desktop application in $app"
[ -x "$app/Contents/MacOS/stuarty-nativebridge" ] || fail "no native bridge next to the application"
[ ! -e "$app/Contents/MacOS/stuarty" ] || fail "the bundle must not carry legacy stuarty HTTP server"
plutil -lint "$app/Contents/Info.plist" >/dev/null || fail "Info.plist is not valid"
[ "$(plutil -extract CFBundleExecutable raw "$app/Contents/Info.plist")" = stuarty-desktop ] || fail "CFBundleExecutable is not the desktop application"
[ -f "$app/Contents/Resources/stuarty.icns" ] || fail "no icon"
[ -f "$app/Contents/Resources/licenses/Slint-Royalty-free-2.0.txt" ] || fail "no Slint licence text"
[ -L "$mnt/Applications" ] || fail "no Applications link"
pass "the native desktop application, pipe helper, licences, icon and Applications link are in the image"

codesign --verify --deep --strict "$app" || fail "the signature of the bundle is not valid: macOS would report a download as damaged"
pass "the ad hoc signature of the bundle is valid"

echo "smoke test passed"
