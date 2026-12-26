#!/usr/bin/env bash
# Runs the 21 live-server GPUI desktop screen integration tests (`screens::`) against a fresh local
# `stuarty` server in a disposable workspace, with no outbound network access.
set -euo pipefail

repo="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d "${TMPDIR:-${TEMP:-/tmp}}/stuarty-desktop-live.XXXXXX")"
server_pid=""
hook_pid=""

cleanup() {
	if [ -n "$server_pid" ]; then kill "$server_pid" 2>/dev/null || true; fi
	if [ -n "$hook_pid" ]; then kill "$hook_pid" 2>/dev/null || true; fi
	wait 2>/dev/null || true
	rm -rf "$work"
}
trap cleanup EXIT

exe=""
case "$(uname -s)" in
MINGW* | MSYS* | CYGWIN*) exe=".exe" ;;
esac

bin="$work/stuarty${exe}"
home="$work/home"
blog_dir="$work/blog"
mkdir -p "$home" "$blog_dir"

echo "Building stuarty server..."
(cd "$repo" && go build -o "$bin" ./web/cmd/app)

# Minimal valid 1x1 PNG fixture (no external media needed).
png="$work/fixture.png"
base64 -d <<'EOF' >"$png"
iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGP4z8AAAAMBAQDJ/pLvAAAAAElFTkSuQmCC
EOF

# Loopback 200 OK receiver on 127.0.0.1:7924 for screens::webhooks::tests.
cat >"$work/hook.go" <<'EOF'
package main

import (
	"io"
	"net/http"
	"os"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
	})
	if err := http.ListenAndServe("127.0.0.1:7924", mux); err != nil {
		os.Exit(1)
	}
}
EOF
(cd "$work" && go build -o "$work/hook${exe}" hook.go)
"$work/hook${exe}" &
hook_pid=$!

export STUARTY_HOME="$home"
export STUARTY_BIN="$bin"
export STUARTY_TEST_IMAGE="$png"
export STUARTY_DESKTOP_LOGIN="quality:Correct-Horse-9"
export STUARTY_MIN_FREE_BYTES=1
blog_path="$blog_dir"
if command -v cygpath >/dev/null 2>&1; then
	blog_path="$(cygpath -w "$blog_dir")"
	export STUARTY_HOME="$(cygpath -w "$home")"
	export STUARTY_BIN="$(cygpath -w "$bin")"
	export STUARTY_TEST_IMAGE="$(cygpath -w "$png")"
fi

STUARTY_PORT=0 "$bin" serve >"$work/server.log" 2>&1 &
server_pid=$!

# Wait for runtime.json and token.
for _ in $(seq 1 60); do
	if [ -f "$home/runtime.json" ] && [ -f "$home/token" ]; then
		break
	fi
	sleep 0.25
done
if [ ! -f "$home/runtime.json" ] || [ ! -f "$home/token" ]; then
	echo "server did not start:" >&2
	cat "$work/server.log" >&2 || true
	exit 1
fi

addr="$(sed -n 's/.*"addr"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$home/runtime.json")"
token="$(tr -d '\r\n' <"$home/token")"
base="http://${addr}"

# Wait for /up.
for _ in $(seq 1 40); do
	if curl -fsS "${base}/up" >/dev/null 2>&1; then break; fi
	sleep 0.2
done

# Create local account + unlock session (/auth/launch sets the cookie on a 303 redirect).
cookies="$work/cookies.txt"
launch="$(curl -fsS -H "Authorization: Bearer ${token}" -X POST "${base}/api/v1/system/launch" | sed -n 's/.*"url"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')"
curl -sS -c "$cookies" -b "$cookies" "$launch" >/dev/null
curl -fsS -c "$cookies" -b "$cookies" -H "Content-Type: application/json" \
	-H "Origin: ${base}" -X POST "${base}/auth/account/create" \
	-d '{"username":"quality","email":"qa@stuarty.local","password":"Correct-Horse-9","confirmation":"Correct-Horse-9"}' >/dev/null
curl -fsS -c "$cookies" -b "$cookies" -H "Content-Type: application/json" \
	-H "Origin: ${base}" -X POST "${base}/auth/account/login" \
	-d '{"identity":"quality","password":"Correct-Horse-9","remember_me":true}' >/dev/null

api() {
	local method="$1" path="$2" body="${3:-}" out code
	out="$work/resp.json"
	if [ -n "$body" ]; then
		code="$(curl -sS -o "$out" -w '%{http_code}' -b "$cookies" -H "Content-Type: application/json" -H "Origin: ${base}" -X "$method" "${base}${path}" -d "$body")"
	else
		code="$(curl -sS -o "$out" -w '%{http_code}' -b "$cookies" -H "Origin: ${base}" -X "$method" "${base}${path}")"
	fi
	if [ "$code" -lt 200 ] || [ "$code" -ge 300 ]; then
		echo "API ${method} ${path} failed (${code}): $(cat "$out")" >&2
		return 1
	fi
	cat "$out"
}

echo "Seeding workspace fixtures..."
goal='"description":"A seeded project created by the automated GPUI live integration test runner for studio verification.","goal":{"specific":"Verify every desktop studio screen end to end","measurable":"All twenty-one live screen tests pass cleanly","achievable":"Uses only the local server and seeded fixtures","relevant":"Guards the native GPUI Kit desktop release train","time_bound":"Completes within a single CI test run","due":"2027-01-15"}'

vid_id="$(api POST /api/v1/projects "{\"name\":\"Live video project\",\"kind\":\"video\",${goal}}" \
	| grep -oE 'prj_[a-z0-9]+' | head -n 1)"
api POST "/api/v1/projects/${vid_id}/items" '{"kind":"timeline","title":"Cut","preset":"9:16","fps":30}' >/dev/null
api POST "/api/v1/projects/${vid_id}/edit" '{"base_revision":0,"operations":[{"op":"track.add","args":{"kind":"visual","name":"V2"}}]}' >/dev/null
api POST "/api/v1/projects/${vid_id}/edit" '{"base_revision":1,"operations":[{"op":"track.add","args":{"kind":"audio","name":"A2"}}]}' >/dev/null

txt_id="$(api POST /api/v1/projects "{\"name\":\"Live text project\",\"kind\":\"text\",${goal}}" \
	| grep -oE 'prj_[a-z0-9]+' | head -n 1)"
item_id="$(api POST "/api/v1/projects/${txt_id}/texts" '{"title":"Live blog post","text_kind":"post","text":"---\ntitle: Live blog post\n---\n\nSeeded body for live screen tests."}' \
	| grep -oE 'pit_[a-z0-9]+' | head -n 1)"

blog_json="$(printf '%s' "$blog_path" | sed 's/\\/\\\\\\\\/g')"
conn_id="$(api POST /api/v1/connections \
	"{\"kind\":\"blog_files\",\"label\":\"Local blog\",\"endpoint\":\"${base}\",\"accepts\":[\"text\",\"image\"],\"secret\":\"{\\\"folder\\\":\\\"${blog_json}\\\"}\"}" \
	| grep -oE 'con_[a-z0-9]+' | head -n 1)"

for n in 1 2; do
	pub_id="$(api POST /api/v1/publications \
		"{\"project_id\":\"${txt_id}\",\"post\":\"${item_id}\",\"title\":\"Live post ${n}\",\"text\":\"Seeded post\",\"targets\":[{\"connection_id\":\"${conn_id}\",\"at\":\"2027-01-15T09:00\",\"zone\":\"UTC\",\"fields\":{\"visibility\":\"public\"}}]}" \
		| grep -oE 'pub_[a-z0-9]+' | head -n 1)"
	api POST "/api/v1/publications/${pub_id}/schedule" '{"zone":"UTC"}' >/dev/null
done

api PUT /api/v1/cost/ceilings '{"currency":"USD","per_day_micros":5000000,"per_item_micros":5000000}' >/dev/null

echo "Running 21 live-server GPUI screen tests..."
cargo test --manifest-path "$repo/desktop/app/Cargo.toml" --locked --lib screens:: -- --ignored --test-threads=1
