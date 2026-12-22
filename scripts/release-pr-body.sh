#!/usr/bin/env bash
# Synchronizes the description (overview) of a release pull request (release/vX.Y.Z*)
# so it matches the exact GitHub Release changelog notes for tag vX.Y.Z (Keep a
# Changelog 1.1.0: Added, Changed, Removed, Fixed, Security, with commit links).
#
# Usage:
#   bash scripts/release-pr-body.sh vX.Y.Z [--branch release/vX.Y.Z] [--pr N] [--stdout]
set -euo pipefail

URL="https://github.com/AlexGalhardo/stuarty"

usage() {
	echo "usage: release-pr-body.sh vX.Y.Z [--branch <branch>] [--pr <number>] [--stdout]" >&2
	exit 1
}

[ $# -ge 1 ] || usage
version="$1"
shift

case "$version" in
v[0-9]*.[0-9]*.[0-9]*) ;;
*)
	echo "release-pr-body: version must look like vX.Y.Z, got $version" >&2
	exit 1
	;;
esac

branch=""
pr=""
stdout_only=0

while [ $# -gt 0 ]; do
	case "$1" in
	--branch)
		shift
		branch="${1:?--branch requires a value}"
		;;
	--pr)
		shift
		pr="${1:?--pr requires a value}"
		;;
	--stdout)
		stdout_only=1
		;;
	*)
		usage
		;;
	esac
	shift
done

if [ -z "$branch" ]; then
	current_branch="$(git rev-parse --abbrev-ref HEAD 2>/dev/null || true)"
	case "$current_branch" in
	release/v*) branch="$current_branch" ;;
	*) branch="release/$version" ;;
	esac
fi

ver_num="${version#v}"

extract_from_changelog() {
	if [ ! -f CHANGELOG.md ]; then
		return 1
	fi
	awk -v v="$ver_num" '
		index($0, "## [" v "]") == 1 { found = 1; next }
		found && index($0, "## [") == 1 { exit }
		found && /^\[[^]]+\]: / { exit }
		found
	' CHANGELOG.md | sed '/./,$!d'
}

generate_from_git_log() {
	local range="$1"
	local added="" changed="" removed="" fixed="" security=""
	local sha short subject body line type scope bang desc first rest entry section

	while IFS= read -r sha; do
		[ -n "$sha" ] || continue
		short="${sha:0:7}"
		subject="$(git show -s --format='%s' "$sha")"
		body="$(git show -s --format='%b' "$sha")"

		case "$subject" in
		chore\(release\)* | Merge\ *) continue ;;
		esac

		# Parse Conventional Commit header: type[(scope)][!]: description
		if ! printf '%s\n' "$subject" | grep -qE '^[a-z]+(\([^)]+\))?!?: .+'; then
			continue
		fi

		type="${subject%%[:(!]*}"
		rest="${subject#"$type"}"
		scope=""
		if [[ "$rest" == \(* ]]; then
			scope="${rest#\(}"
			scope="${scope%%\)*}"
			rest="${subject#"$type($scope)"}"
		fi
		bang=""
		if [[ "$rest" == !:* ]]; then
			bang="!"
			desc="${rest#!: }"
		else
			desc="${rest#: }"
		fi

		# Escape '<' as cliff.toml does and uppercase the first ASCII letter.
		desc="${desc//</\\<}"
		first="$(printf '%s' "${desc:0:1}" | tr '[:lower:]' '[:upper:]')"
		desc="${first}${desc:1}"

		entry="- "
		if [ -n "$bang" ] || printf '%s\n' "$body" | grep -qE '^BREAKING[ -]CHANGE:'; then
			entry+="**BREAKING:** "
		fi
		if [ -n "$scope" ]; then
			entry+="**${scope}:** "
		fi
		entry+="${desc} ([${short}](${URL}/commit/${sha}))"

		section=""
		if printf '%s\n' "$body" | grep -qE '^Security:' || [ "$scope" = "security" ]; then
			section="security"
		elif [ -n "$bang" ] || printf '%s\n' "$body" | grep -qE '^BREAKING[ -]CHANGE:'; then
			section="changed"
		elif printf '%s\n' "$body" | grep -qE '^Removed:' || [ "$type" = "revert" ]; then
			section="removed"
		elif [ "$type" = "feat" ]; then
			section="added"
		elif [ "$type" = "fix" ]; then
			section="fixed"
		else
			continue
		fi

		case "$section" in
		added) added+="${entry}"$'\n' ;;
		changed) changed+="${entry}"$'\n' ;;
		removed) removed+="${entry}"$'\n' ;;
		fixed) fixed+="${entry}"$'\n' ;;
		security) security+="${entry}"$'\n' ;;
		esac
	done < <(git rev-list --reverse --no-merges "$range")

	local emitted=0
	if [ -n "$added" ]; then
		printf '### Added\n\n%s\n' "$added"
		emitted=1
	fi
	if [ -n "$changed" ]; then
		printf '### Changed\n\n%s\n' "$changed"
		emitted=1
	fi
	if [ -n "$removed" ]; then
		printf '### Removed\n\n%s\n' "$removed"
		emitted=1
	fi
	if [ -n "$fixed" ]; then
		printf '### Fixed\n\n%s\n' "$fixed"
		emitted=1
	fi
	if [ -n "$security" ]; then
		printf '### Security\n\n%s\n' "$security"
		emitted=1
	fi
	if [ "$emitted" -eq 0 ]; then
		printf '### Changed\n\n- Maintenance release (no user-facing changes).\n'
	fi
}

generate_notes() {
	local existing
	existing="$(extract_from_changelog || true)"
	if printf '%s\n' "$existing" | grep -q '[^[:space:]]'; then
		printf '%s\n' "$existing"
		return 0
	fi

	# Match release-train.sh and release.yml: commits since the last release on main (or latest v* tag).
	local base=""
	if git rev-parse --verify origin/main >/dev/null 2>&1; then
		base="$(git merge-base origin/main HEAD 2>/dev/null || true)"
	fi
	if [ -z "$base" ]; then
		base="$(git describe --tags --abbrev=0 --match 'v[0-9]*' 2>/dev/null || true)"
	fi
	local range="${base:+${base}..}HEAD"

	local raw=""
	if command -v git-cliff >/dev/null 2>&1; then
		raw="$(git-cliff --config .config/cliff.toml "$range" --tag "$version" --strip all 2>/dev/null | sed '1,2d' | sed '/./,$!d' || true)"
	elif git cliff --version >/dev/null 2>&1; then
		raw="$(git cliff --config .config/cliff.toml "$range" --tag "$version" --strip all 2>/dev/null | sed '1,2d' | sed '/./,$!d' || true)"
	fi

	if printf '%s\n' "$raw" | grep -q '^### '; then
		printf '%s\n' "$raw"
	else
		generate_from_git_log "$range"
	fi
}

body="$(mktemp)"
trap 'rm -f "$body"' EXIT

notes="$(generate_notes)"
# Trim trailing blank lines cleanly so the PR description matches GitHub Release notes byte-for-byte.
printf '%s\n' "$notes" | awk '{ lines[NR] = $0 } END { end = NR; while (end > 0 && lines[end] == "") end--; for (i = 1; i <= end; i++) print lines[i] }' >"$body"

if [ "$stdout_only" -eq 1 ]; then
	cat "$body"
	exit 0
fi

target="$pr"
if [ -z "$target" ]; then
	target="$(gh pr list --head "$branch" --state open --json number --jq '.[0].number // empty' 2>/dev/null || true)"
fi
if [ -z "$target" ]; then
	target="$branch"
fi

gh pr edit "$target" --body-file "$body"
echo "release-pr-body: synced PR description for $target ($version) with release changelog"
