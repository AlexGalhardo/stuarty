# Desktop

Stuarty Desktop is a standalone native Rust + Slint application (`desktop/native/`) backed by a private Go workspace bridge (`desktop/nativebridge/`) over inherited stdin/stdout pipes (ADR-0055, SDD-027). It embeds no browser or WebView runtime, spawns no `stuarty` HTTP server process, and binds zero TCP/UDP sockets on normal launch.

The legacy Wails v3 WebView shell (`desktop/shell/app`) was retired in epic 133 and remains preserved on branch `legacy/wails-v3-webview`. The web/CLI/MCP/Docker server binary (`web/cmd/app` + `web/resources/`) remains fully supported alongside the native desktop application.

## Layout

| Path | What it is |
| --- | --- |
| `native/` | Standalone Rust + Slint desktop executable (`stuarty-desktop`), linking `stuarty-renderer` directly for GPU preview presentation, native audio/microphone I/O, all studio screens, editors, tray state machine and updater UI (SDD-027) |
| `nativebridge/` | Private Go helper (`stuarty-nativebridge`) talking over inherited stdin/stdout pipes to `service.Service`, `desktop/service`, `desktop/update` and ephemeral OAuth loopback listeners (`127.0.0.1:0` only during an explicit Connect flow) |
| `service/` | Background mode settings (`background.json` in the user config folder) and `Registrar` for per-user start-at-sign-in (`HKCU\...\Run` on Windows; in-memory fake for tests) |
| `update/` | Signed auto-updater client (SDD-009 §10.5): off by default, Ed25519 + SHA-256 verification, watchdog rollback |
| `packaging/` | Unsigned desktop installers (D-033, SDD-009 §10.4): `windows/stuarty-desktop.iss` (Inno Setup), `macos/build-dmg.sh` (`.dmg` + `.app.zip`), `linux/build-deb.sh` (`.deb`), `linux/build-appimage.sh` (`.AppImage`) |
| `shell/` | Shared desktop Go helpers (`reveal.go`, lifecycle/update/launch policies) kept for compatibility and tests |
| `detect/` | Historical webview detection harness and results (`results/`) |

## Build and test

From the repository root:

```text
go test ./desktop/...
go build -o dist/stuarty-nativebridge.exe ./desktop/nativebridge/cmd/stuarty-nativebridge
cd desktop/native && cargo fmt --check && cargo clippy --locked --all-targets -- -D warnings && cargo test --locked && cargo deny check
cd desktop/native && cargo build --release --locked
```

Place `stuarty-desktop` and `stuarty-nativebridge` in the same folder (alongside pinned LGPL `ffmpeg`/`ffprobe` and `licenses/`). A development build without a release version refuses `~/.stuarty` with `E_INVALID_STATE` until `STUARTY_HOME` points to a separate folder (SDD-007 §3.10).
