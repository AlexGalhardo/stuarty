# SDD-026: Audio documents and the Sound Editor

- Status: Draft (2026-11-28). Written by epic 118 before its code.
- Depends on: ADR-0038 (a document of its own kind on the same core), ADR-0002, ADR-0003, ADR-0011, ADR-0031, ADR-0032, ADR-0053; SDD-000 (names), SDD-002 (the form of a command catalogue), SDD-003 (the surfaces), SDD-004 section 7 (the audio processors and the loudness meter), SDD-005 (persistence), SDD-007 (security), SDD-012 (the UI), SDD-021 (the model this one follows)
- Implements: PRD-004 sound requirements as listed by epic 118; author decision D-160 (product feedback of 2026-11-27)
- Owner area: epic 118 (`core/audio/`, `engine/audio/`, `engine/export/sound*.go`, `service/sound*.go`, the `audio` adapters of `web/app/`, `web/resources/js/sound-editor/`)

## Contents

1. Overview
2. The document
3. The catalogue
4. The batch machinery
5. The effects and the render
6. Loudness and the lint
7. Export
8. Storage
9. The service and the surfaces
10. Standalone and project use
11. Errors and limits
12. Tests
13. Decisions of this SDD

## 1. Overview

An audio document is a mix: tracks of clips (a slice of a sound file placed on a time line), an effect chain per track and one for the master, volume and pan envelopes, markers that are also the chapters of a podcast, and a loudness target. It is the third kind of document of the product, after the timeline and the image (ADR-0038). It is edited by the same kind of command (a named operation with a JSON Schema, applied in an atomic batch with a base revision, an idempotency key, a dry run, a log, undo and redo, checkpoints), in its own registry of domain `audio` so that a video or an image batch can never reach it.

The edit is **non-destructive**: a clip names a file by its content hash and a range of it; the file is never changed. What a person hears and what is exported are made by the same Go code (`engine/audio`), so a preview and an export of one revision are the same samples. The browser plays the rendered mix and draws the waveform, the spectrogram and the meters from numbers the service computed; it decides nothing (SDD-012 section 1).

Out of scope: MIDI, synthesizers, third-party plugins (VST3, AU, CLAP: a native binary of unknown origin conflicts with SDD-007), music notation, neural denoising and stem separation (they need a dependency the author has not approved; the noise reduction of SDD-004 section 7.1 is the one shipped).

## 2. The document

```json
{
  "schema_version": 1,
  "id": "aud_3c5v8n2w6d",
  "name": "Episode 12",
  "sample_rate": 48000,
  "tracks": [
    {
      "id": "atk_a1b2c3d4e5", "name": "Voice", "kind": "voice", "order": 0,
      "gain_db": 0, "pan": 0, "mute": false, "solo": false,
      "volume": [{"at": 0, "value": 0}], "pan_env": [],
      "fx": [{"id": "afx_f6g7h8j9k0", "kind": "compressor", "enabled": true, "params": {"ratio": 3}}],
      "clips": [
        {
          "id": "acl_m1n2p3q4r5", "asset": "sha256:...", "start": 0, "source_in": 0, "length": 480000,
          "gain_db": 0, "fade_in": 480, "fade_out": 480, "reverse": false, "speed": 1000
        }
      ]
    }
  ],
  "master": {"fx": [], "gain_db": 0, "target_lufs": -16, "ceiling_dbtp": -1},
  "markers": [{"id": "amk_s1t2v3w4x5", "at": 0, "name": "Intro", "chapter": true}],
  "assets": {"sha256:...": {"name": "take-1.wav", "frames": 480000, "channels": 2, "sample_rate": 48000}}
}
```

- **Time is whole samples** of the document rate (`sample_rate` 48000, the default, or 44100). Every position and length (`start`, `source_in`, `length`, `fade_in`, `fade_out`, `at`) is an `int64`, so no edit drifts and two machines agree. The render always runs at 48 kHz (section 5): a source of another rate is resampled to 48 kHz when the service decodes it, and the positions of a 44.1 kHz document are converted to 48 kHz frames, rounded half up. A second is 1 000 milliseconds and `at_ms` arguments are rounded half up to a sample.
- **Tracks** have a `kind` (`voice`, `music`, `sfx`, `bus`) that picks defaults only (the preset a track offers, the lint rules that apply), never behaviour; at most 16. A `bus` track holds no clips: it is where the effect chain of a group would sit and is kept for the order of the mix, not routed in this epic. Gain is in dB (-60 to +24, rounded to 0.1), pan is -100 (left) to 100 (right) in whole steps, by a balance law: the channel on the side of the pan keeps its level and the other falls by a quarter of a cosine, so the centre is untouched.
- **Clips** (at most 500 in a document, 200 per track). `speed` is in thousandths (500 to 2 000; 1 000 is the speed of the file): a change of speed changes the pitch, as a tape does (no time stretch ships in this epic; SDD-004 section 6 has the `atempo` of the video core when that is wanted). Two clips of one track may overlap only through a crossfade: the overlap is the crossfade, and its length is that of the shorter fade.
- **Envelopes** are lists of points `{at, value}` sorted by `at`, at most 256 per lane; `volume` in dB (-60 to 24) and `pan_env` in -100 to 100. Between points the value is linear (in dB for the volume); before the first and after the last it is the nearest point. An empty lane means "use the constant `gain_db` or `pan`"; a lane with points replaces the constant.
- **Effects** (`fx`, at most 12 per chain): `{id, kind, enabled, params}`, `params` holding only the values that differ from the default. The kinds are `eq`, `compressor`, `deesser`, `gate`, `noise_reduction`, `limiter` (the six processors of SDD-004 section 7.1, same names and parameters) and the two of this epic, `reverb` and `delay`.
- **The master** has its chain, a `gain_db` trim, the `target_lufs` (-70 to 0, or null for none) and the `ceiling_dbtp` (-12 to 0, default -1).
- **Markers** (at most 200) are named points; `chapter: true` makes one a chapter of the exported file.
- **`assets`** is the table of the files the clips use, by content hash: name, length in frames, channels and rate, as the caller knows them (`Env.Asset`). A file that is not a ready audio asset (or a video, whose audio is used) is `E_NOT_FOUND` for `clip.add`.

The canonical form (struct field order, no zero values that have a default) is the one stored and hashed (`doc_sha256`).

## 3. The catalogue

The registry of domain `audio` (`core/audio`, schemas in `core/schema/audio/`). Every command has scope `edit`; the arguments are structs with the tags of SDD-002 section A.2. 33 commands:

| Group | Commands |
| --- | --- |
| document | `audio.create` (`name`, `sample_rate`; used by the service on a new document), `audio.set` (`name`) |
| track | `track.add`, `track.update`, `track.move`, `track.remove`, `track.solo`, `track.mute` |
| clip | `clip.add`, `clip.move`, `clip.trim`, `clip.slip`, `clip.split`, `clip.delete`, `clip.duplicate`, `clip.set_gain`, `clip.set_fade`, `clip.crossfade`, `clip.reverse`, `clip.set_speed`, `clip.remove_silences` |
| envelope | `envelope.set_point`, `envelope.remove_point` |
| effects | `fx.add`, `fx.set`, `fx.move`, `fx.remove`, `fx.apply_preset` |
| master | `master.set_target_lufs`, `loudness.normalize` |
| marker | `marker.add`, `marker.set`, `marker.remove` |

Rules that hold for all of them:

- A command names an object by id (`track_id`, `clip_id`, `fx_id`, `marker_id`); an unknown id is `E_NOT_FOUND` with `path`, a locked track (`track.update` with `locked`) refuses edits of its clips with `E_INVALID_STATE`.
- `clip.split` makes two clips that together play exactly what the one played (the second keeps the fade out, the first the fade in), the new one with a new id and `effective.clip_id`. `clip.trim` moves one edge (`edge` `start` or `end`, `to` a sample of the time line); `ripple: true` moves every later clip of the track by the same amount. `clip.slip` moves the content under a fixed window (`source_in` by `by` samples, clamped to the file). `clip.delete` takes `ripple`.
- `clip.remove_silences` splits a clip at every stretch quieter than `threshold_db` (default -45) and longer than `min_ms` (default 400), keeps `keep_ms` (default 120) of each side and deletes the silence, closing the gap (`ripple` defaults to true). It needs the levels of the file, which the core cannot read: `Env.Silences(hash, from, to, threshold_db, min_samples)` gives the ranges (a ready service measures with `engine/audio`). Without it the command is `E_INVALID_STATE`.
- `loudness.normalize` takes `target_lufs` or a `preset` (`youtube` -14, `podcast_stereo` -16, `podcast_mono` -19, `broadcast` -23), sets the master target and ensures a ceiling of at most -1 dBTP. It writes the target, not a gain: the render measures the mix and applies the gain (section 6), so the document stays right when the clips change.
- `fx.apply_preset` takes `target` (a track id or `master`) and `preset` (`voice`, `voice_with_music`, `podcast`, `clean_noisy_room`, `studio`, `broadcast`, `room_rescue`: the chains of `core/timeline` presets, SDD-002 C.83 and C.91, and `warm_room`, `smooth_deesser` for the new kinds); it replaces the chain of the target.
- `effective` reports what was really done (`clip_id`, the rounded values, the ids made).

## 4. The batch machinery

`audio.ApplyBatch(doc, ops, env)` is the contract of `image.ApplyBatch`: operations in order on one private copy, an error fails the whole batch with `op_index`, the result is pure (the same document, operations and environment give the same result). `Env` carries `NewIDs`, `Asset(hash)`, `Silences` and nothing else.

- **Flat form.** For the diff, the inverse and the conflicts a document is flattened to the object `document` (its own fields), and the collections `tracks` (a track without its clips and effects, with its envelopes), `clips` (with `track`), `fx` (with `target`, `order`) and `markers`, `assets`. The unit of a change is the object (ADR-0006).
- **Undo and redo** apply a stored inverse with `audio.ApplyPrimitives(doc, primitives, guard)`; a primitive whose object another actor changed since is skipped with its reason, as for the image (SDD-021 section 4).
- **Conflicts** (`audio.Conflicts(ops, intervening)`): the first object (track, clip, effect, marker) named by an operation that an intervening change added, updated or removed.
- **Revert, diff and checkpoints** are those of the timeline and the image with the same code and the same rules (SDD-003 section 2.5.1): `SoundRevert`, `SoundDiff`, `SoundCheckpoint*`.
- A `NoOp` batch commits nothing. Idempotency and dry run are the service's, as for video.

## 5. The effects and the render

`engine/audio` renders a document to samples with no I/O but the reading of the source files, which a caller supplies as a `Source` (the decoded PCM of a hash, 48 kHz or the rate of the document, float32 interleaved).

- **Precision.** The mix is made in 64-bit floats; every product goes through `mul` so no fused multiply-add changes a bit between systems (SDD-004 section 7). The output is quantised only when written: a 16-bit file gets triangular dither of one step (a generator seeded by the document id, so two exports have the same bytes), a 24-bit or 32-bit float file none. The render always runs at 48 kHz; a document at 44.1 kHz is converted to 44.1 kHz by FFmpeg when the file is encoded.
- **Order.** Per clip: read, resample to the rate if needed, reverse, speed (cubic interpolation), gain, fades (raised cosine) and crossfades; per track: sum of clips, effect chain, gain and volume envelope, constant-power pan, mute and solo (any solo mutes the tracks not soloed); then the sum of the tracks, the master chain, the master gain and, when `target_lufs` is set, the loudness stage of section 6.
- **EQ** (`eq`): the high-pass, the low-pass and six bands of SDD-004 section 7.1, each band with a `type` (0 bell, 1 low shelf, 2 high shelf) in this epic, so a band is `bN_hz`, `bN_gain_db`, `bN_q`, `bN_type`. The same coefficients (the RBJ cookbook) are used by the curve the UI draws (the service returns `response`: the magnitude in dB at 128 log-spaced frequencies, so the UI computes nothing).
- **Reverb** (`reverb`): a Schroeder reverb of 8 parallel damped comb filters and 4 series all-pass filters per channel, with fixed delay lengths scaled to the rate (the stereo spread of 23 samples); `room` (0 to 1, 0.5), `damping` (0 to 1, 0.5), `mix` (0 to 1, 0.2), `predelay_ms` (0 to 200, 0). **Delay** (`delay`): `time_ms` (1 to 2 000, 350), `feedback` (0 to 0.95, 0.35), `mix` (0 to 1, 0.25), `lowpass_hz` (200 to 20 000, 8 000), no tempo sync.
- **Spectrogram.** `Spectrogram(samples, from, to, bins, columns)` is a short-time Fourier transform with a 2 048-point Hann window, a hop chosen so `columns` fit the range, magnitude in dB scaled to 0..255 over an 80 dB range, frequencies on a log axis; deterministic. **Peaks**: `Peaks(samples, from, to, buckets)` is the min and max of each bucket, in 8 bits.
- **Live FFT and meters.** The spectrum under the playhead is one column of the spectrogram with 64 bands; `SoundAnalyze` returns one point per 100 ms of the mix so that the screen reads the meters and the spectrum at the playhead and measures nothing itself.
- **How long a render is kept.** The waveform, the meters, the spectrogram and the preview of a revision share one render, kept in `cache/sound/<aud id>/`. The render of the current revision is kept for as long as it is current. One of an older revision is removed ten seconds after it was made and after a request last asked for it, never while a render of the document is being made. A file that cannot be removed yet (one that is open, in a system that does not allow it) is tried again.
- **Cost.** A render keeps no more than 64 MiB of floats at once: it works in blocks of 4 096 frames. A document longer than `STUARTY_MAX_IMPORT_SECONDS` (default 14 400, four hours) is `E_LIMIT_EXCEEDED`.

### 5.1 The live preview in the browser

The page plays the render, through a Web Audio graph, and adds to it only the immediacy of a transport. The epic first imagined a graph that mixed the sources in the browser (`BiquadFilter`, `DynamicsCompressor`, `Convolver` and a gain per track); that is not built, because it would be a second mix in TypeScript, whose filters and gain laws are not those of `engine/audio`: a mix written there breaks "one command core" (SDD-012 section 1, ADR-0002, ADR-0031) and "what is heard is what is exported". Only what keeps both is built:

- **What the graph is.** One `AudioContext`; the `audio` element of `SoundPreview` (the render of the revision on screen, range requests) is its source (`MediaElementAudioSourceNode`), and the destination follows. Nothing is added between them: no filter, no mix, and a gain that stays at one except for the 5 ms ramps at the edges of a scrub burst. The samples that reach the speakers are the ones the service rendered. The graph gives what an element alone does not: a seek that answers at once on a graph already running, the short **scrub burst** (about 80 ms of the render at the point a person drags the playhead to; when it ends, the time is that point again), and a tap for a level. A render that is replaced leaves the graph, and the context is closed with the page.
- **The level** is an `AudioWorklet` (`stuarty-meter`, the file `audio-meter-worklet.js` of the public folder, served from the same origin) that posts the peak of each block it hears. The page draws it as a bar labelled "Preview level" with no number and no unit. It is **a picture of the signal that is playing, not a measurement**: it is never sent, stored, rounded to a figure, put in a result or used by a rule. The loudness, the true peak and the range of a mix, and every figure of an export, are `SoundAnalyze` and `SoundExport` (section 6); the screen has no other source of a figure.
- **After an edit.** The revision changes, and so the preview URL. The page loads the new render on a second element while the first keeps playing; when the new one is ready, it is set to the time of the first and takes over, so a person who is listening hears the edit at the playhead without stopping, and the old element is released. While the new render is not ready, the old one plays: that is the one case where what is heard is not the revision on screen, and the page says "Updating the preview" until it is. A render is a heavy call and a caller has two at once, so the new render is asked for when the edits pause for 400 ms (a run of quick edits makes one), and one the server refuses or fails (`E_QUEUE_FULL`, a 5xx) is asked for again up to three times, 0.8 s, 1.6 s and 2.4 s later; after that the page says the preview could not be loaded, and a press of play asks for it again.
- **What is left to the render.** Solo, mute, a gain, an envelope, an EQ band or an effect change what is heard after the service renders the new revision (the time it takes is the time of a render, under a second for a short mix), because the render is the only mix there is. A live graph that played these before the render would be a second mix: it is not built. The author decided so (D-166, 2026-11-28), and against a preview of the stems summed in the browser too (instant solo and mute, a gap from the export wherever a master effect is not linear).
- **A take** (section 9) can play the mix while it records and show the level of the microphone with the same worklet; see SDD-012 section 26.2.

## 6. Loudness and the lint

The meter is the one of SDD-004 section 7.1 (ITU-R BS.1770-4: K weighting, gated blocks, true peak with 4 times oversampling), extended in this epic with the **momentary** (400 ms) and **short-term** (3 s) loudness, so a screen shows all three and the loudness range (LRA, EBU R128 gating on the short-term values, 10th to 95th percentile).

- **Target.** With `target_lufs` set, the render measures the integrated loudness of the mix, applies the gain that brings it to the target (so a result is within 0.5 LU), then limits the true peak to `ceiling_dbtp` with the limiter (lookahead of 1.5 ms, oversampled detection) and measures again; when the limiter took off more than 0.2 LU the gain is raised by that and the limiter runs once more (at most three passes). The result carries `measured` (before) and `final` (after): `integrated_lufs`, `true_peak_dbtp`, `lra`, `target_lufs`, `ceiling_dbtp`, `gain_db`, `passes`.
- **Lint** (`audio.Lint(doc, env)`, findings as SDD-002 section D with codes in SDD-000 section 21): `L_AUDIO_CLIPPING` (the mix has a true peak above -0.1 dBTP), `L_AUDIO_LUFS_TARGET` (the measured loudness is more than 1 LU from the target), `L_AUDIO_DEAD_AIR` (more than 3 s with no clip sounding between the first and the last clip of the document, from the structure alone), `L_AUDIO_MONO_COMPAT` (the mono sum is more than 3 dB under the stereo level: phase problems), `L_AUDIO_EMPTY` (no clip). The ones that need samples take them from `LintEnv.Measure`; without it only the structural ones run.

## 7. Export

`engine/export` (`sound.go`) writes the render to one file:

| Format | Encoder | Notes |
| --- | --- | --- |
| `wav` | the Go writer of `engine/audio` | `bit_depth` 16, 24 or 32 (float); BWF `bext` is not written; chapters are not representable (the file comes with no chapters, and the result says so) |
| `flac` | FFmpeg `flac`, `-compression_level 8` | 16 or 24 bit; Vorbis comments; the FLAC muxer has no chapters, so they are written as the comments `CHAPTERnnn` and `CHAPTERnnnNAME` |
| `mp3` | FFmpeg `libmp3lame` (LGPL), `bitrate_kbps` 96 to 320 (default 192) or `vbr_quality` | ID3v2.3 tags and `CHAP` frames from the ffmetadata file |
| `aac` | FFmpeg `aac`, in an MP4 container, extension `.m4a`, `bitrate_kbps` 64 to 320 (default 192) | iTunes tags, chapters as MP4 chapters |
| `opus` | FFmpeg `libopus` in Ogg, `bitrate_kbps` 24 to 256 (default 96) | Vorbis comments; chapters as `CHAPTERnnn` comments |

For a lossy format the loudness stage limits the true peak 0.5 dB under the ceiling (`LossyHeadroomDB`): an encoder overshoots what it is given by up to a third of a dB, and the file must stay under the ceiling. The render is written first as 32-bit float WAV in the run directory (the "master"), measured, and then FFmpeg encodes it as a separate process through the builder `ffargs` (ADR-0003; LGPL builds only, SDD-007 FF rules). Metadata: `title` (the name), `artist`, `album`, `date`, `comment`, and the chapters from the markers with `chapter: true`, built as an ffmetadata file. The export verifies the file with `ffprobe` (one audio stream, the codec of the format, the rate, the channels, a duration within 20 ms of the render, the chapter count) and returns the measurement of the file. The file is written to `exports/sound/<aud id>/<revision>-<digest>.<ext>` and is deterministic: a test renders twice and compares bytes (the lossy encoders are given `-bitexact`). Options `to_library` registers the file as a Sound Asset (SDD-011 section 14), so the person can use it in the Video Editor.

An export is a bounded render, done within the call, not a job (a deviation from `ImageExport`, which records a job: an audio render of the limit of section 5 takes seconds). It honours the context, so a client that goes away cancels it.

## 8. Storage

`audio_documents`, `audio_operations` and `audio_checkpoints`, with the columns and the rules of the image tables (SDD-005 section 5.13 and 5.14.1) and `sample_rate`, `duration_samples`, `tracks` instead of `width`, `height`, `layers`. The document, `ops`, `inverse` and `diff` of an operation are sealed when local account encryption is on (ADR-0053; the names and chapters are text of the user), bound to their row (SDD-005 section 5.13). Nothing about the samples is stored: the sources are assets by hash, in the content store.

## 9. The service and the surfaces

SDD-000 section 1 lists the operations; their arguments and results are SDD-003 section 2.5.2. In short:

- `SoundCreate` (blank, or from an asset `hash`, or a `path` read with the media rules, or a video asset whose audio is used), `SoundList`, `SoundDescribe` (the text view: tracks, clips with times in seconds and samples, effects, markers, loudness target, lint), `SoundEdit`, `SoundUndo`, `SoundRedo`, `SoundRevert`, `SoundDiff`, `SoundCheckpointCreate/List/Rename/Remove`, `SoundExport`, `SoundAnalyze` (loudness, peaks, spectrum), `SoundImportFile` (HTTP only: the bytes of a file or of a microphone take become a document, or a clip on a track of one), and the reads `SoundWaveform`, `SoundSpectrogram`, `SoundPreview`, `SoundHistory`, `SoundFile` (HTTP only).
- HTTP is `/api/v1/audio-docs/...`; the CLI is `sound:*`; MCP serves the domain `audio` through the tools `edit` and `history` (the document is the member `image_id`) and the tool `image` for the rest (SDD-003 section 4.8): a 22nd tool does not fit NFR-020, and no existing tool is closer. The options HTTP and the CLI take as members (the sample rate, the page, the bit depth, the bit rate, the tags, `to_library`, the series and the effect of an analysis) are the one member `options` of the `image` tool, so nothing a person can ask for is out of the reach of an agent (SDD-003 section 2.5.2).
- **A microphone take** is the browser's recording (`MediaRecorder`, WebM or WAV) posted to `SoundImportFile`; the service stores it as an asset (ingest, transcode to WAV) and adds a clip on the track `track_id` at `start` (punch-in: the take is placed at the playhead; the clips it covers are not changed, the take is a new clip on the track, and trimming what lies under it is an edit the person or the agent makes).
- **Network mode.** A document belongs to its owner and is visible to its owner and to an administrator, `E_NOT_FOUND` otherwise; an asset hash the caller cannot see is `E_NOT_FOUND`.
- Every file the product reads or writes follows the existing rules: sizes by `STUARTY_MAX_IMPORT_BYTES` (at most 1 GiB for an upload), paths by the media import rules, no file outside the workspace is served (SDD-007 sections 7 and 8).

## 10. Standalone and project use

`/edit-sound` has no project: a document is created with the owner only, and the page works with zero projects. A document may be linked to a project: `SoundCreate` takes an optional `project_id` (kept in the column `project_id` of `audio_documents`, checked against the projects the caller may see, `E_NOT_FOUND` otherwise), `SoundList` filters by it and `/edit-sound?project=<id>` opens the editor for that project. The link is a property of the document, not a project item: the items of a project (SDD-005 section 5.12) and the workflow steps are the epics of the project domain, and no audio step is added here. Sound Assets (SDD-011 section 14) open in `/edit-sound?asset=<hash>` (double click on a row), which creates a document with one clip on a `voice` track. A project can be text only (D-134): nothing here assumes a video.

## 11. Errors and limits

No new error code is needed: `E_VALIDATION`, `E_NOT_FOUND`, `E_ID_EXISTS`, `E_INVALID_STATE`, `E_TYPE_MISMATCH`, `E_OVERLAP`, `E_OUT_OF_SOURCE`, `E_LIMIT`, `E_REVISION_CONFLICT`, `E_LOCKED`, `E_LIMIT_EXCEEDED`, `E_EXPORT_FAILED` of SDD-000 section 8 cover it (every code has English and pt-BR text, epic 113). Limits: 16 tracks, 500 clips, 200 per track, 256 envelope points per lane, 12 effects per chain, 200 markers, 64 distinct files, 200 operations per batch, `STUARTY_MAX_IMPORT_SECONDS`.

## 12. Tests

- `core/audio`: a valid and an error case for every command (golden), undo-redo inverse proof, fuzz of the batch, conflicts, the lint.
- `engine/audio`: the response of the EQ against the formula, the reduction of the compressor, the reverb tail, the meter against reference signals (a 1 kHz sine at -23 LUFS and the EBU Tech 3341 style checks that can be built from sines), a true peak of an inter-sample peak, the target within 0.5 LU and the ceiling at or under -1.0 dBTP for -14, -16, -19 and -23, byte-identical output on two runs.
- `engine/export`: ffprobe of every format (codec, rate, channels, duration, chapters), skipped with a reason when no FFmpeg is installed.
- Security: sealed names when the workspace is locked, a user of network mode cannot reach another's document, the upload caps, the argv of the new encoders.
- UI: Vitest for the controls and `check:thin-client`, Playwright for the flow of drop, trim, effects, normalise and export.

## 13. Decisions of this SDD

1. The `audio` domain is its own registry and its own tables, not a kind of timeline, so the video tests keep their meaning (as ADR-0038 did for the image).
2. Zero new dependencies: pure Go DSP, FFmpeg as before, the Web Audio API and the canvas in the browser. `nnnoiseless`, `fundsp`, `symphonia` and DeepFilterNet are not used; adding one is a decision of the author.
3. The export is not a job (section 7).
4. A change of speed changes pitch (section 2); a bus track is only an order for now.
5. The MCP surface is `edit`, `history` and `image` with a `domain`, not a new tool (NFR-020).
