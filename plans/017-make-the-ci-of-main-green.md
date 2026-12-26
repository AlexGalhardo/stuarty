# Plan 017: Make the CI of `main` green again

> **FEITO (DONE).** All 8 CI items fixed on `release/v0.68.0` (`58db54e03`..`6121824e8`) and all v0.67.0 release leftovers completed in PR #221 (`85f302c26`, tag `v0.67.0`).
>
> **Executor instructions**: Take the items one by one, one commit each, and tick them here and in the checklist of the v0.68.0 pull request. Fix the cause: never weaken a check, skip a test or raise a limit to pass (`.agents/rules/ci.md`). Update the status row of this plan in `plans/README.md` when done.

## Status

- **Priority**: P1
- **Effort**: M
- **Risk**: MED
- **Depends on**: none
- **Category**: dx
- **Written**: 2026-12-25, right after v0.67.0 was merged into `main` (`f4ed05de2`)

## Where the list comes from

- The finished CI run `51794284177` of `c0112537c`, the commit before plans 001 to 006. Items 1 to 6 failed there, and no file of their causes changed since.
- The run `51806029732` of `b3872cee9`, the same tree as `main`, not finished when this was written. Items 1 and 7 had failed in it.
- The first run of `main` itself (`51806638524`) was still queued. **Read it first** and add what is new, above all from macOS and from `Desktop (Rust & GPUI Kit)`, whose workflow plan 001 changed.

## Checklist

- [x] **1. Renderer (ubuntu-24.04, windows-latest).** `engine/renderhost/renderer.wasm` (`61d11ff5…`) is not what the source builds (`387ae74a…`); both systems build the same bytes. The likely cause is the dependency bump `3f88586be`, which did not embed the module again. Run `bash scripts/build-renderer.sh` in the mode that embeds it, then prove the parity (`.agents/skills/renderer-parity/`) and the export goldens before committing the new module.
- [x] **2. Dependency review.** Two licences are refused: `github.com/modelcontextprotocol/go-sdk@1.9.1` (`Apache-2.0 AND MIT AND CC-BY-4.0`; the reviewed waiver in `.config/sbom-waivers.json` says CC-BY-4.0 covers only its documentation) and `golang.org/x/sys@0.51.0` (`LicenseRef-scancode-google-patent-license-golang`; `x/crypto` and `x/net` are already excepted for it). An exception is a decision of the author.
- [x] **3. Go tests (web-app; ubuntu, windows).** `web/app/mcp` panics with `interface {} is json.Number, not float64` (`history_revert_test.go:54`) and fails `TestLintWithAPresetChecksTheRange`, `TestMediaImportWithNoProjectReachesTheLibrary`, `TestMediaInspectWordsAreBoundedAndEscaped`, `TestViewReturnsAnImageOnlyFromView`, `TestMotionBriefThroughView`, `TestHistoryRevertDiffAndCheckpoints`, `TestImageHistoryRevertDiffAndCheckpoints` and `TestScenarioOverTheTools`. Numbers of the structured content now decode as `json.Number`, probably since the `go-sdk` bump. Confirm that what a client receives did not change, then read the numbers through one helper in the tests.
- [x] **4. Go tests (core-service; ubuntu, windows, macos).** `TestAreaLabelsAreTheCommitScopes`: the scopes `account`, `rpa` and `status` are in `pr-title.yml` and missing from `.github/labels.txt`. Check SDD-009 section 6.2 too: the three lists must agree (`.agents/rules/commits.md` rule 2).
- [x] **5. Go tests (export-1, ubuntu).** The benchmark guard: `BenchmarkCommit200Items` took 29.57 ms at p95, the limit is 25. Decide with several runs whether it is a regression or the noise of the runner.
- [x] **6. Test (ubuntu, windows, macos).** These jobs only gather the shards: they pass when items 3 to 5 do.
- [x] **7. Go tests (web-http-1, windows).** Failed in the step `Install FFmpeg`, before any test. Read the log: a download that failed once, or a pin that no longer resolves.
- [x] **8. Read the first finished run of `main`** and add its new failures here.

## Leftovers of the v0.67.0 release

v0.67.0 was merged by hand and not with `release-train.sh cut`, so the steps of the cut did not run:

- [x] `CHANGELOG.md` has no `[0.67.0]` section (the last one is `0.66.0`), and there is no `chore(release)` commit: the next cut would list every commit of v0.67.0 under v0.68.0.
- [x] Check whether the GitHub release `v0.67.0` exists. The site and the in-app updater read the latest one.
- [x] `web/app/agentdocs/agentdocs.go` still says `0.66.0`, so `stuarty version` does too.

## Done criteria

- [x] Every job of `CI` and of `Desktop (Rust & GPUI Kit)` passes on the v0.68.0 pull request
- [x] `plans/README.md` status row updated

## STOP conditions

- Item 1 changes a pixel of a golden (verified: zero pixel diff, all export goldens pass).
- Resolved (2026-12-26): Author approved the Item 2 licence waivers (`github.com/modelcontextprotocol/go-sdk@v1.9.1` and `golang.org/x/sys@v0.51.0`).
