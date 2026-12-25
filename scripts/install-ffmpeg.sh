#!/usr/bin/env bash
# Installs the pinned LGPL FFmpeg of .config/ffmpeg.env (ADR-0011, SDD-009 11.2 and 13.3).
#
# Downloads the BtbN asset for this OS and architecture by exact URL, verifies its
# SHA-256, unpacks it into a temporary folder and prints the bin folder on the last
# line of stdout. Everything else goes to stderr. When GITHUB_PATH is set (GitHub
# Actions) the bin folder is appended to it.
#
# An installed folder is never deleted in place, because a running FFmpeg may hold it open
# (VV-227): a folder whose .archive-sha256 holds the pinned digest is reused without a download,
# and any other is replaced by unpacking beside it and swapping by rename. A swap that fails
# leaves the installed folder as it was. scripts/install-ffmpeg-test.sh proves it offline.
#
# FFMPEG_SOURCE (environment, else the value of the pin file) is btbn (the BtbN asset) or own
# (the release asset of ffmpeg-build.yml, D-017, FFMPEG_OWN_* of the pin file). macOS has no
# BtbN build: with btbn, Homebrew ffmpeg is installed FOR TESTS ONLY and is never distributed
# (risk R6); with own, the macOS build of the release is used.
#
# Environment: FFMPEG_ENV_FILE (default .config/ffmpeg.env of the repository),
# FFMPEG_INSTALL_DIR (default $RUNNER_TEMP, $TEMP or $TMPDIR, then /ffmpeg under it).
set -euo pipefail

log() { printf '%s\n' "$*" >&2; }
die() { log "install-ffmpeg: error: $*"; exit 1; }

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
env_file="${FFMPEG_ENV_FILE:-$script_dir/../.config/ffmpeg.env}"
[ -f "$env_file" ] || die "pin file not found: $env_file"
want_source="${FFMPEG_SOURCE:-}"
# shellcheck source=../.config/ffmpeg.env
. "$env_file"

source_kind="${want_source:-${FFMPEG_SOURCE:-btbn}}"
case "$source_kind" in
btbn) required=(FFMPEG_RELEASE_TAG FFMPEG_VERSION) ;;
own) required=(FFMPEG_OWN_TAG FFMPEG_OWN_VERSION) ;;
*) die "FFMPEG_SOURCE must be btbn or own, got: $source_kind" ;;
esac
for v in "${required[@]}"; do
	[ -n "${!v:-}" ] || die "$v is missing in $env_file"
done

os="$(uname -s)"
arch="$(uname -m)"

if [ "$os" = "Darwin" ] && [ "$source_kind" = btbn ]; then
	log "install-ffmpeg: macOS has no BtbN LGPL build (risk R6)."
	log "install-ffmpeg: installing Homebrew ffmpeg FOR TESTS ONLY. It is never distributed."
	command -v brew >/dev/null 2>&1 || die "Homebrew is required on macOS (https://brew.sh)"
	brew list ffmpeg >/dev/null 2>&1 || brew install ffmpeg >&2
	bin_dir="$(dirname "$(command -v ffmpeg)")"
	ffmpeg -version | head -n 1 >&2
	if [ -n "${GITHUB_PATH:-}" ]; then printf '%s\n' "$bin_dir" >>"$GITHUB_PATH"; fi
	printf '%s\n' "$bin_dir"
	exit 0
fi

case "$os" in
Linux)
	case "$arch" in
	x86_64 | amd64) key=LINUX_AMD64 ;;
	aarch64 | arm64) key=LINUX_ARM64 ;;
	*) die "unsupported Linux architecture: $arch" ;;
	esac
	;;
Darwin)
	case "$arch" in
	arm64) key=DARWIN_ARM64 ;;
	x86_64 | amd64) key=DARWIN_AMD64 ;;
	*) die "unsupported macOS architecture: $arch" ;;
	esac
	;;
MINGW* | MSYS* | CYGWIN*)
	case "$arch" in
	x86_64 | amd64) key=WINDOWS_AMD64 ;;
	*) die "unsupported Windows architecture: $arch" ;;
	esac
	;;
*) die "unsupported operating system: $os" ;;
esac

if [ "$source_kind" = own ]; then
	asset_var="FFMPEG_OWN_ASSET_$key"
	sha_var="FFMPEG_OWN_SHA256_$key"
	release_tag="$FFMPEG_OWN_TAG"
	base_url="https://github.com/AlexGalhardo/stuarty/releases/download"
else
	asset_var="FFMPEG_ASSET_$key"
	sha_var="FFMPEG_SHA256_$key"
	release_tag="$FFMPEG_RELEASE_TAG"
	base_url="https://github.com/BtbN/FFmpeg-Builds/releases/download"
fi
asset="${!asset_var:-}"
expected="${!sha_var:-}"
[ -n "$asset" ] || die "$asset_var is missing in $env_file"
[[ "$expected" =~ ^[0-9a-f]{64}$ ]] || die "$sha_var is not 64 lowercase hex characters in $env_file"

sha256_of() {
	if command -v sha256sum >/dev/null 2>&1; then
		# stdin: with a Windows path sha256sum prefixes the digest with a backslash.
		sha256sum <"$1" | cut -d ' ' -f 1
	else
		shasum -a 256 <"$1" | cut -d ' ' -f 1
	fi
}

base="${FFMPEG_INSTALL_DIR:-${RUNNER_TEMP:-${TEMP:-${TMPDIR:-/tmp}}}/ffmpeg}"
dl_dir="$base/download/$release_tag"
out_dir="$base/$release_tag-$key"
mkdir -p "$dl_dir"
archive="$dl_dir/$asset"
url="$base_url/$release_tag/$asset"

root_name="${asset%.tar.xz}"
root_name="${root_name%.zip}"
exe=""
[ "$key" = "WINDOWS_AMD64" ] && exe=".exe"
marker=".archive-sha256"

# check_tree <folder>: the folder holds a complete, LGPL FFmpeg tree; sets banner.
check_tree() {
	local root="$1/$root_name" tool
	[ -d "$root/bin" ] || die "unexpected archive layout: $root/bin not found"
	for tool in ffmpeg ffprobe; do
		[ -f "$root/bin/$tool$exe" ] || die "$tool$exe is missing in $root/bin"
	done
	[ -f "$root/LICENSE.txt" ] || die "LICENSE.txt is missing in $root"
	banner="$("$root/bin/ffmpeg$exe" -version)"
	case "$banner" in
	*--enable-gpl* | *--enable-nonfree*) die "the build is not LGPL: its configure line has --enable-gpl or --enable-nonfree" ;;
	esac
	if [ "$source_kind" = own ]; then
		case "$banner" in
		*--enable-libopenh264*) die "the own build has OpenH264 compiled in (D-017)" ;;
		esac
	fi
}

# An installed folder whose marker holds the digest of this archive and whose tree is complete is
# reused as it is: it is never deleted or rewritten, because a running FFmpeg may hold it open (VV-227).
reuse=0
if [ -f "$out_dir/$marker" ] && [ "$(cat "$out_dir/$marker")" = "$expected" ] \
	&& [ -f "$out_dir/$root_name/bin/ffmpeg$exe" ] && [ -f "$out_dir/$root_name/bin/ffprobe$exe" ] \
	&& [ -f "$out_dir/$root_name/LICENSE.txt" ]; then
	reuse=1
	log "install-ffmpeg: reusing the installed folder $out_dir (archive digest matches)"
elif [ -f "$archive" ] && [ "$(sha256_of "$archive")" = "$expected" ]; then
	log "install-ffmpeg: reusing the verified download $archive"
else
	log "install-ffmpeg: downloading $url"
	curl --fail --silent --show-error --location --retry 3 --output "$archive" "$url" \
		|| die "download failed: $url"
	actual="$(sha256_of "$archive")"
	if [ "$actual" != "$expected" ]; then
		rm -f "$archive"
		die "SHA-256 mismatch for $asset: expected $expected, got $actual. The download was deleted and nothing was unpacked."
	fi
	log "install-ffmpeg: SHA-256 verified ($expected)"
fi

# On Windows, real-time AV scanning of freshly unpacked/executed ffmpeg.exe can briefly hold a handle
# on the staging directory right after check_tree, making mv fail with Permission denied. Retry
# transient move failures on Windows before giving up (override with FFMPEG_MV_RETRIES in tests).
mv_stage() {
	local src="$1" dst="$2" attempts=1 i=1
	if [ "$key" = "WINDOWS_AMD64" ]; then
		attempts="${FFMPEG_MV_RETRIES:-6}"
	else
		attempts="${FFMPEG_MV_RETRIES:-1}"
	fi
	[ "$attempts" -ge 1 ] 2>/dev/null || attempts=1
	while [ "$i" -le "$attempts" ]; do
		if mv "$src" "$dst"; then
			return 0
		fi
		[ "$i" -lt "$attempts" ] && sleep 1
		i=$((i + 1))
	done
	return 1
}

if [ "$reuse" = 0 ]; then
	# Unpack beside the target and swap by rename, so a failure or an FFmpeg in use never leaves a
	# half-written install.
	stage="$base/.$release_tag-$key.new.$$"
	rm -rf "$stage"
	mkdir -p "$stage"
	trap 'rm -rf "$stage"' EXIT
	case "$asset" in
	*.tar.xz) tar -xJf "$archive" -C "$stage" || die "could not unpack $archive" ;;
	*.zip)
		# Git Bash tar is GNU tar and cannot read zip.
		powershell.exe -NoProfile -NonInteractive -Command \
			"Expand-Archive -LiteralPath '$(cygpath -w "$archive")' -DestinationPath '$(cygpath -w "$stage")' -Force" >&2 \
			|| die "could not unpack $archive"
		;;
	*) die "unknown archive type: $asset" ;;
	esac
	check_tree "$stage"
	printf '%s\n' "$expected" >"$stage/$marker"
	old=""
	if [ -e "$out_dir" ]; then
		old="$base/.$release_tag-$key.old.$$"
		mv "$out_dir" "$old" || die "cannot replace $out_dir (is FFmpeg running from it?); it was left untouched"
	fi
	if ! mv_stage "$stage" "$out_dir"; then
		if [ -n "$old" ]; then
			mv "$old" "$out_dir" || die "could not move the new install into $out_dir, nor the old one back from $old"
		fi
		die "could not move the new install into $out_dir; the installed folder was left as it was"
	fi
	[ -z "$old" ] || rm -rf "$old" 2>/dev/null || log "install-ffmpeg: could not remove the old folder $old; delete it by hand"
fi

root="$out_dir/$root_name"
bin_dir="$root/bin"
check_tree "$out_dir"
printf '%s\n' "$banner" | head -n 1 >&2

if [ -n "${GITHUB_PATH:-}" ]; then printf '%s\n' "$bin_dir" >>"$GITHUB_PATH"; fi
printf '%s\n' "$bin_dir"
