#!/usr/bin/env bash
# Builds the macOS disk image of the desktop application (SDD-009 section 10.4, P3-REL-003). Runs on macOS:
# hdiutil, sips and iconutil are part of the system.
#
#   build-dmg.sh <stuarty-desktop for darwin> <stuarty-nativebridge for darwin> <version> <amd64|arm64> <output directory>
#
# The image holds "Stuarty.app", whose executable is the standalone native Rust + Slint desktop application,
# with its private pipe helper (stuarty-nativebridge; no HTTP server and no WebView runtime, ADR-0055 / SDD-027)
# next to it, and a link to /Applications. The application has an ad hoc signature, with no certificate and no
# notarization (D-033): Gatekeeper warns at first open; allow it in System Settings, Privacy & Security, or run:
# xattr -dr com.apple.quarantine "/Applications/Stuarty.app"
#
# It also writes stuarty-desktop_<version>_darwin_<arch>.app.zip: a zip that holds exactly one
# "Stuarty.app" at its top level, the artifact the launcher installs updates from (SDD-009 section
# 10.5 item 6, the name the update feed expects).
set -euo pipefail

[ $# -eq 5 ] || { echo "usage: build-dmg.sh <desktop binary> <bridge binary> <version> <amd64|arm64> <output directory>" >&2; exit 2; }
desktop="$1" bridge="$2" version="$3" arch="$4" out="$5"
case "$arch" in amd64 | arm64) ;; *) echo "build-dmg: unknown architecture $arch" >&2; exit 2 ;; esac
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo="$(cd "$here/../../.." && pwd)"
[ -f "$desktop" ] || { echo "build-dmg: no desktop binary at $desktop" >&2; exit 1; }
[ -f "$bridge" ] || { echo "build-dmg: no bridge binary at $bridge" >&2; exit 1; }

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
stage="$work/stage"
app="$stage/Stuarty.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources" "$out"

install -m 0755 "$desktop" "$app/Contents/MacOS/stuarty-desktop"
install -m 0755 "$bridge" "$app/Contents/MacOS/stuarty-nativebridge"
install -m 0644 "$repo/LICENSE.md" "$app/Contents/Resources/LICENSE.md"
install -m 0644 "$repo/THIRD_PARTY_NOTICES.md" "$app/Contents/Resources/THIRD_PARTY_NOTICES.md"
cp -R "$repo/licenses" "$app/Contents/Resources/licenses"
install -m 0644 "$repo/desktop/native/licenses/Slint-Royalty-free-2.0.txt" "$app/Contents/Resources/licenses/Slint-Royalty-free-2.0.txt"
sed "s/@VERSION@/${version}/g" "$here/Info.plist" >"$app/Contents/Info.plist"
ln -s /Applications "$stage/Applications"

iconset="$work/stuarty.iconset"
mkdir -p "$iconset"
png="$repo/.config/installers/assets/stuarty.png"
for size in 16 32 64 128 256; do
	sips -z "$size" "$size" "$png" --out "$iconset/icon_${size}x${size}.png" >/dev/null
done
cp "$iconset/icon_32x32.png" "$iconset/icon_16x16@2x.png"
cp "$iconset/icon_64x64.png" "$iconset/icon_32x32@2x.png"
cp "$iconset/icon_256x256.png" "$iconset/icon_128x128@2x.png"
rm "$iconset/icon_64x64.png"
iconutil -c icns "$iconset" -o "$app/Contents/Resources/stuarty.icns"

# The Go linker signs only the arm64 executable, not the bundle, and macOS reports such a bundle as damaged
# once it is downloaded. Nested code is signed first. Only Mach-O programs may be in Contents/MacOS: the
# signature of a script is kept in extended attributes, which the zip of the update does not carry.
xattr -cr "$app"
codesign --force --sign - --identifier com.stuarty.nativebridge "$app/Contents/MacOS/stuarty-nativebridge"
codesign --force --sign - "$app"
codesign --verify --deep --strict "$app"

dmg="$out/stuarty-desktop-${version//./-}-${arch}.dmg"
rm -f "$dmg"
hdiutil create -quiet -volname "Stuarty" -srcfolder "$stage" -ov -format UDZO "$dmg"

zip="$out/stuarty-desktop_${version}_darwin_${arch}.app.zip"
rm -f "$zip"
# ditto keeps the executable bits and the bundle layout; --keepParent puts the .app at the top of the zip.
# Without --norsrc and --noextattr it adds "._" files, which the launcher extracts as files the seal of the
# signature does not know.
ditto -c -k --norsrc --noextattr --keepParent "$app" "$zip"
echo "$dmg"
echo "$zip"
