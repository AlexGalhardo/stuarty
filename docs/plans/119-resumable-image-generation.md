# 119: Resumable image generation

## Goal

A creator whose computer or server restarts in the middle of an image generation gets the image of the request that was already sent, instead of sending and paying for a second one.

## Context and related decisions

- Author decision D-166, item 3: `image.generate` becomes resumable in an epic of its own.
- SDD-016 section 2.5 rule 5 (the limit of today: a restart runs an image job from the start, which submits again), section 5.1 (the request), sections 6.1 and 6.4 (the image and the video job) and section 6.5 (`image.edit`).
- SDD-015 sections 5 and 6: approval, the job queue, the restart of a job and `Abandon`.
- ADR-0032 (nothing is submitted before an approval) and ADR-0036 (the provider layer). NFR-063 (one adapter for each provider).
- What exists to reuse: `video.generate` saves the task id in its stored input before the first poll and resumes at `Poll` (`service/video_generate.go`). The image adapters of the asynchronous providers submit, poll and fetch inside one `GenerateImages` call, so the job never sees the task id.

## Scope

- Modules: `service/providers/` (a contract for an asynchronous image and the adapters that can use it), `service/` (the jobs `image.generate` and `image.edit` with `generate`, for the providers that submit a task), SDD-015 and SDD-016, the user guide.
- The providers that answer with a task: Higgsfield, fal.ai, Replicate, Luma and Black Forest Labs.

## Out of scope

- Providers that answer with the image in the same request (there is no task to resume).
- Any new provider, model, price or media host; any new route, command, MCP tool or screen.
- Retrying a submission: `Submit` still runs once and an adapter never retries it.
- Adding a host to a connection that already exists.

## Dependencies

- Epic 109, with its review integrated: both change the same adapters and jobs.

## Technical design

1. **Contract.** A second interface beside `ImageGenerator`, modelled on `VideoGenerator`: `SubmitImage` returns what is needed to find the task again and is the only call that spends; `PollImage` and `FetchImage` read only; `CancelImage` says whether the provider confirmed that nothing is charged. A provider implements it or keeps `GenerateImages`; the job asks which one it has. SDD-016 names the members before the code (names are proposals until task 1).
2. **Stored state.** The input of the job gains the task, as for video. It is saved with `SaveInput` before the first poll. A task is the id that `provider.ValidTaskID` accepts. An address of an answer is stored only for Black Forest Labs, whose documentation requires it: it is checked by the same rule as today when it is saved **and** again when it is read, and the key never goes anywhere else. Nothing stored holds a credential, and a value that repeats one is refused.
3. **Run.** With no stored task: check the disk and the approval, submit once, save the task, poll, fetch. With a stored task: never submit, start at the poll. The whole wait has one limit, counted from the submission and not from the restart.
4. **Batches.** A request for several images may need several tasks. Each task is saved when it is submitted. A restart resumes the saved ones and submits only the images that were never submitted, and SDD-016 says what the result is when some of them fail (section 6.2 applies).
5. **Cost.** The reservation and the settlement stay as they are. A restart never reserves or settles a second time. A task that the provider may have charged is recorded even when its image never arrives, as section 2.5 rule 6 says.
6. **Cancel.** `JobCancel` stops the polling and asks the provider to cancel each saved task. A job that waits in the queue after a restart is cancelled with `Abandon`, as a video is.
7. **The window that stays open.** A crash between the answer of the submission and the write of the task still loses it. The specification and the guide say so.

## Tasks

- [x] 1. Amend SDD-015 and SDD-016 (the contract, the stored task, batches, cost, cancel, the window) and replace rule 5 of section 2.5. Verify: `task lint:md` and `go run ./internal/tools/threatcheck` exit 0.
- [x] 2. Add the contract and move the five adapters to it, each with tests against a local fake server. Verify: `go test ./service/providers/...` passes with no network.
- [x] 3. Save the task before the first poll and resume `image.generate` from it, for one image and for a batch. Verify: `go test ./service/... -run 'ImageGenerate|ImageResume'` passes, and the new restart tests fail when the resume is turned off.
- [x] 4. Apply the same to `image.edit` with `generate`, and to cancel and `Abandon`. Verify: `go test ./service/... ./web/app/servicetest/... -run 'ImageEdit|ImageGenerate|Abandon'` passes.
- [ ] 5. Add the security tests of the stored task, update the user guide and run every check. Verify: every command of acceptance criterion 5 exits 0.

## Test strategy

- Adapters: local fake servers that count the submissions, the polls and the cancels; no network and no real key.
- Jobs: a fake provider that counts submissions, and a job that is interrupted before the submission, between the submission and the save, after the save, during a poll, after the last poll and during a batch. Each case checks the number of submissions, the stored task, the reservation, the settlement and the result.
- Security: a stored task or address that was changed by hand reaches no other host, path or credential; a stored value never holds the key.
- Regression: providers that answer at once keep the same behaviour and the same requests.

## Acceptance criteria

1. For each of the five providers, a test restarts an `image.generate` job after its task was saved: the fake server counts **exactly one** submission, the job delivers the image and the ledger holds one cost.
2. A batch that restarts after some of its tasks were submitted submits only the missing ones, and the test shows the count.
3. A cancel after a restart asks the provider to cancel every saved task, and records the cost when the provider does not confirm it (tests of both answers).
4. A changed task id or polling address sends the key to no host or path outside the rules of SDD-016 section 2.5; the `TestSecurity_` tests fail when the check at the read is removed.
5. `go test ./service/providers/... ./service/... ./web/app/servicetest/... ./web/contract/...`, `go test -run TestSecurity_ ./...`, `task lint`, `task test`, `go run ./internal/tools/threatcheck` and `go run ./internal/tools/surfacebudget` exit 0. `tools/list` does not grow.
6. SDD-016 and the guide describe the new behaviour and the window that stays open. No real provider is used by a test, and the hand-off says what was not checked with a real one.

## Risks and mitigation

- **A second charge through a retry.** Mitigation: one function submits, it runs only when there is no stored task, and the tests count the submissions. **STOP** if a provider cannot be resumed from what its official documentation says: that provider keeps `GenerateImages` and the limit of today, and the epic records why.
- **A stored address used as a way out.** Mitigation: ids instead of addresses, the one documented exception is checked when it is saved and when it is read. **STOP** if a provider needs another stored address.
- **A change of the job queue.** **STOP** if resuming needs a change to the queue, to the approval or to the schema of the database.
- **A real call costs money.** No task uses a real provider; a paid check is an action of the author.

## Size

L

## Hand-off for review

The commits, the amended SDDs, the table of the five providers (task, what is stored, how it is cancelled, the official page), the test output with the submission counts, how to run the fake servers, what was not checked with a real provider, and any provider left on `GenerateImages` with the reason.
