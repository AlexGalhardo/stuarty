# Plan 023: Fix the two failing live-server GPUI screen tests and enable them in CI

> **FEITO (DONE).** Fixed and verified (`21 passed; 0 failed` in 14.16s) in `release/v0.68.0`, unblocking Plan 009 Step 3.

## Status

- **Priority**: P1
- **Effort**: S
- **Risk**: LOW
- **Depends on**: plans/009-expand-desktop-auth-updater-and-ci-tests.md
- **Category**: tests
- **Found while executing**: Plan 009 Step 3 live-server verification, 2026-12-26

## Why this matters

When running the 21 ignored live-server GPUI screen integration tests (`screens:: -- --ignored --test-threads=1`), 19 passed and 2 failed:

1. `screens::assets::live::imports_tags_and_renames_a_file` (`desktop/app/src/screens/assets/live.rs:21`) copied `STUARTY_TEST_IMAGE` with a `.svg` extension; the server rejects SVG uploads and preserves the `.svg` extension on rename, breaking `assert_eq!(changed.name, "renamed-by-test.png")`.
2. `screens::publishing::tests::a_person_plans_edits_schedules_and_cancels_a_post` (`desktop/app/src/screens/publishing/tests.rs:25-42`) relied on `PublishingScreen::start_post` auto-selecting `projects.first()`, which held a newly created project without a blog post after `screens::projects::live` ran earlier in the same `--test-threads=1` suite.

## Steps

1. Change `format!("{name}.svg")` to `format!("{name}.png")` in `desktop/app/src/screens/assets/live.rs:21`.
2. In `desktop/app/src/screens/publishing/tests.rs`, explicitly look up the seeded project containing a `text_kind == "post"` via `GET /texts?limit=100` and select it with `screen.choose_project(...)` before saving the post.
3. Add portable `scripts/test-desktop-live.sh` (boots `stuarty serve` with `STUARTY_PORT=0` + loopback webhook receiver on `127.0.0.1:7924`, seeds minimal fixtures, runs all 21 `screens::` tests with `--ignored --test-threads=1`, and tears down cleanly) and wire it into `.github/workflows/desktop.yml` on `ubuntu-24.04`.

**Verify**: `bash scripts/test-desktop-live.sh` → exit 0 (`21 passed; 0 failed`).

## Done criteria

- [x] `bash scripts/test-desktop-live.sh` exits 0 with `21 passed; 0 failed`
- [x] `.github/workflows/desktop.yml` runs `bash scripts/test-desktop-live.sh` on Linux with pinned `actions/setup-go` SHA
- [x] `cargo fmt --manifest-path desktop/app/Cargo.toml --check && cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings` exits 0
- [x] `plans/README.md` status row updated
