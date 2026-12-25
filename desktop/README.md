# Desktop

Stuarty is a native desktop application built in Rust with [GPUI Kit](https://gpui-kit.com/) (`desktop/app/`, crate `stuarty-desktop`, ADR-0055). It is a thin client over the local `stuarty` Go server: every domain rule lives in `core/` and `service/`, and the desktop UI renders confirmed server state and sends commands over loopback HTTP JSON.

The legacy browser web UI and Wails WebView shell were retired at `v0.66.0` and preserved on the `legacy-web` branch.

## Layout

| Path | What it is |
| --- | --- |
| `app/` | Native Rust GPUI Kit desktop application (`stuarty-desktop`). Starts and supervises `stuarty serve` on loopback, authenticates via the workspace token, and renders the full studio in Light (Paper) and Dark (Ink) themes. |
| `packaging/` | Platform installers built by `.github/workflows/release.yml` and `installers.yml`: Windows Inno Setup (`windows/stuarty-desktop.iss`), Linux `.deb` and AppImage (`linux/`), and macOS `.dmg` (`macos/`). |
| `update/` | Go package holding signed update feed verification logic and release launcher tests. |
| `../capture/` | Native Rust screen and audio capture helper (`stuarty-capture`, ADR-0049) launched by the backend during screen recording. |

## Build and run

From the repository root, build the Go server binary first and then run the GPUI Kit app:

```bash
go build -o dist/stuarty ./web/cmd/app          # dist/stuarty.exe on Windows
STUARTY_BIN="$PWD/dist/stuarty" STUARTY_HOME="$PWD/.dev-home" \
  cargo run --manifest-path desktop/app/Cargo.toml
```

On Windows PowerShell:

```powershell
go build -o dist/stuarty.exe ./web/cmd/app
$env:STUARTY_BIN = "$PWD\dist\stuarty.exe"
$env:STUARTY_HOME = "$PWD\.dev-home"
cargo run --manifest-path desktop/app/Cargo.toml
```

Without `STUARTY_BIN`, `stuarty-desktop` looks for `stuarty` (`stuarty.exe` on Windows) next to its own executable or on `PATH`. Development builds refuse to open the default workspace `~/.stuarty` unless `STUARTY_HOME` is set or `STUARTY_ALLOW_DEFAULT_HOME=1` is passed (SDD-007 section 3.10), so development runs never migrate an installed workspace.

To build the native capture helper alongside the desktop app on Windows:

```bash
cargo build --manifest-path capture/Cargo.toml --locked --release
```

## Verification

Run the mandatory Rust checks before committing changes to `desktop/app/` or `capture/`:

```bash
cargo fmt --manifest-path desktop/app/Cargo.toml --check
cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings
cargo test --manifest-path desktop/app/Cargo.toml --locked
cargo deny --manifest-path desktop/app/Cargo.toml check
```

For the Go packages under `desktop/`:

```bash
go test -short -count=1 ./desktop/...
```
