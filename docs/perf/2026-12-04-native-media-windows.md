# Native desktop media compose and audio clock measurements (2026-12-04, Windows)

Measured on Windows x86-64 with Rust `1.100.0-x86_64-pc-windows-gnu` and
`stuarty-renderer` compiled at `opt-level = 3`, linked directly into
`desktop/native/` without WebAssembly.

| Metric | Target | Measured | Status |
| --- | --- | --- | --- |
| Paused scrub compose (`640x360`, 1 scaled media layer, `n=15`) | `< 100 ms` p95 (NFR-003) | `p50 = 4.52 ms`, `p95 = 4.77 ms` | Pass |
| Native vs `stuarty-renderer` compose parity (`160x90`, rotated alpha layer) | Byte-identical | 0 differing bytes | Pass |
| Audio-master clock drift (`48 kHz`, 60 s at 60 fps, deterministic fake sink) | `<= 30 ms` | `<= 1 ms` | Pass |
| Paused scrub audio burst (`48 kHz` stereo) | `~80 ms` | `3,840 frames` (`80.0 ms`) | Pass |
| Microphone handle release (stop, cancel, error, drop on fake source) | 1 close per open | 1/1 on all 4 exit paths | Pass |

Not verified on this run: physical audio speaker/microphone hardware round-trip
and FFmpeg decode latency (FFmpeg binary was not installed on PATH in this
environment).
