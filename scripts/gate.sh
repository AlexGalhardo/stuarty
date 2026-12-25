#!/usr/bin/env bash
# The full local release gate, used while the pull-request workflows are paused.
# Run it from the repository root (or a worktree root): bash scripts/gate.sh [<tag>]
# (or `task gate -- <tag>`). Each step logs to $TEMP/gate-<tag>/<step>.log; a failing step prints
# `<step>_fail` and its first error lines, the script keeps going and ends with GATE_FAIL=<n>.
# Set STUARTY_TEST_FFMPEG_DIR to an LGPL FFmpeg bin directory so the export tests do not skip.
set -uo pipefail

tag="${1:-local}"
L="${TEMP:-${TMPDIR:-/tmp}}/gate-$tag"
mkdir -p "$L"
fail=0

if [ -z "${STUARTY_TEST_FFMPEG_DIR:-}" ]; then
	echo "ffmpeg: STUARTY_TEST_FFMPEG_DIR unset, export tests may skip"
fi
export STUARTY_MIN_FREE_BYTES=1

step() {
	local name="$1"
	shift
	if "$@" >"$L/$name.log" 2>&1; then
		echo "$name ok"
	else
		echo "${name}_fail"
		grep -iE "error|fail|panic|DATA RACE|^---" "$L/$name.log" | head -20
		fail=$((fail + 1))
	fi
}

for os in linux darwin windows; do
	step "lint_$os" env GOOS=$os golangci-lint run --allow-serial-runners --timeout 25m ./...
done
step tidy go mod tidy -diff
step notices go run ./internal/tools/notices -check
step threat go run ./internal/tools/threatcheck
step ffpins go run ./internal/tools/ffmpegpins -check
step agentdocs go run ./web/cmd/gen-agent-docs --check
if command -v cargo >/dev/null; then
	crates="desktop/app renderer aihelper"
	# The capture helper has a Windows backend only (ADR-0049).
	case "$(uname -s)" in MINGW* | MSYS* | CYGWIN*) crates="$crates capture" ;; esac
	for crate in $crates; do
		step "rust_${crate//\//_}" bash -c "cd $crate && cargo fmt --check && cargo clippy --locked --all-targets -- -D warnings && cargo test --locked && cargo deny check"
	done
	step renderer_build bash scripts/build-renderer.sh verify
else
	echo "rust: cargo not installed, skipped"
fi
step test go test ./... -count=1 -timeout 60m
step race go test -race -short -count=1 -timeout 30m ./core/... ./service/... ./web/app/...
step cover bash -c "go test -count=1 -coverpkg=./... -coverprofile='$L/coverage.out' ./... && go run ./internal/tools/covergate '$L/coverage.out'"

export STUARTY_E2E_HOME="${TEMP:-${TMPDIR:-/tmp}}/gate-e2e-$tag"
export STUARTY_E2E_PORT=3471
step sec go test -run TestSecurity_ ./... -count=1
step md bunx --bun markdownlint-cli2@0.24.1 "**/*.md"
if command -v betterleaks >/dev/null; then
	step leaks betterleaks git --log-opts="origin/main..HEAD"
else
	echo "leaks: betterleaks not installed, skipped"
fi
step site bash -c "cd site && bun run check:last-updated && bun run check:mdx && bun run test:scripts && bun run build && bun run check:built && bun run reference:check && bun run check:command-mentions"
step commits bash .agents/skills/ci-preflight/scripts/check-commits.sh .

echo "GATE_FAIL=$fail"
[ "$fail" -eq 0 ]
