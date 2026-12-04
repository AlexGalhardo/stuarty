# Native desktop development

The Slint desktop opens a local workspace with the same owner and account
manager as the web and command-line surfaces. The Go helper communicates
with the window through private pipes. See [ADR-0055][adr] and [SDD-027][sdd].

## Run

Install the Go and Rust toolchains pinned by the repository and a native
linker for your target. On Windows the default Rust target needs the
MSVC build tools and Windows SDK.

From the repository root on Windows PowerShell:

```powershell
$env:STUARTY_HOME = Join-Path $env:TEMP "stuarty-native-dev"
cargo run --locked --manifest-path desktop/native/Cargo.toml
```

On Linux or macOS:

```sh
STUARTY_HOME="$(mktemp -d)" cargo run --locked --manifest-path desktop/native/Cargo.toml
```

The debug build compiles the Go helper into the Cargo build directory.
The release window locates a packaged `stuarty-nativebridge` executable
beside it. The release layout and signing are part of epic 133. Use a
separate workspace in development, including when trying account
creation and password recovery.

If the system OpenGL driver cannot launch FemtoVG, try the software
renderer by setting `SLINT_BACKEND=winit-software` before launch.

## Checks

Run `go test ./desktop/nativebridge/...` from the repository root. In
this directory run `cargo fmt --check`,
`cargo clippy --locked --all-targets -- -D warnings`,
`cargo test --locked` and `cargo deny check`.

The About screen shows Slint's attribution widget. The application uses
the royalty-free desktop option described in ADR-0055.

[adr]: ../../docs/adrs/0055-native-standalone-desktop-in-slint.md
[sdd]: ../../docs/sdds/027-native-desktop-ui.md
