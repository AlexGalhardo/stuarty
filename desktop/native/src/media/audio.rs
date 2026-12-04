//! Engine-rendered PCM audio playback sink and ~80 ms scrub burst (D-166: never mix audio in UI).

use super::clock::AudioMasterClock;

/// Duration of one paused-scrub audio burst in milliseconds (SDD-027 / epic 129).
pub const SCRUB_BURST_MS: u64 = 80;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct AudioFormat {
    pub sample_rate: u32,
    pub channels: u16,
}

impl Default for AudioFormat {
    fn default() -> Self {
        Self {
            sample_rate: 48_000,
            channels: 2,
        }
    }
}

/// Hardware-abstracted PCM output sink (implemented natively on OS and with fakes in tests).
pub trait AudioSink: Send {
    fn open(&mut self, format: AudioFormat) -> Result<(), String>;
    fn write_pcm_i16(&mut self, interleaved: &[i16]) -> Result<(), String>;
    fn played_frames(&self) -> u64;
    fn stop(&mut self);
}

/// Engine-rendered PCM buffer parsed from a WAV file produced by `engine/` (`SoundPreview`).
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct RenderedAudio {
    pub format: AudioFormat,
    pub samples: Vec<i16>,
}

impl RenderedAudio {
    pub fn total_frames(&self) -> usize {
        let ch = usize::from(self.format.channels.max(1));
        self.samples.len() / ch
    }

    pub fn duration_ms(&self) -> u64 {
        let frames = self.total_frames() as u128;
        let rate = u128::from(self.format.sample_rate.max(1));
        ((frames * 1000) / rate) as u64
    }

    /// Extracts an interleaved PCM slice for a ~80 ms scrub burst starting at `position_ms`.
    pub fn slice_ms(&self, start_ms: u64, duration_ms: u64) -> &[i16] {
        let ch = usize::from(self.format.channels.max(1));
        let rate = u128::from(self.format.sample_rate.max(1));
        let start_frame = ((u128::from(start_ms) * rate) / 1000) as usize;
        let count_frames = ((u128::from(duration_ms) * rate) / 1000) as usize;
        let start = start_frame.saturating_mul(ch).min(self.samples.len());
        let end = start_frame
            .saturating_add(count_frames)
            .saturating_mul(ch)
            .min(self.samples.len());
        &self.samples[start..end]
    }

    /// Parses a standard uncompressed 16-bit PCM WAV buffer produced by `engine/`.
    pub fn from_wav_bytes(wav: &[u8]) -> Result<Self, String> {
        if wav.len() < 44 || &wav[0..4] != b"RIFF" || &wav[8..12] != b"WAVE" {
            return Err("invalid WAV header".into());
        }
        let mut pos = 12usize;
        let mut channels = 0u16;
        let mut sample_rate = 0u32;
        let mut bits_per_sample = 0u16;
        let mut pcm_data: Option<&[u8]> = None;

        while pos + 8 <= wav.len() {
            let id = &wav[pos..pos + 4];
            let size = u32::from_le_bytes([wav[pos + 4], wav[pos + 5], wav[pos + 6], wav[pos + 7]])
                as usize;
            pos += 8;
            if pos + size > wav.len() {
                return Err("truncated WAV chunk".into());
            }
            let chunk = &wav[pos..pos + size];
            if id == b"fmt " && chunk.len() >= 16 {
                let audio_format = u16::from_le_bytes([chunk[0], chunk[1]]);
                if audio_format != 1 {
                    return Err("only uncompressed PCM WAV is supported".into());
                }
                channels = u16::from_le_bytes([chunk[2], chunk[3]]);
                sample_rate = u32::from_le_bytes([chunk[4], chunk[5], chunk[6], chunk[7]]);
                bits_per_sample = u16::from_le_bytes([chunk[14], chunk[15]]);
            } else if id == b"data" {
                pcm_data = Some(chunk);
            }
            pos += size + (size % 2);
        }
        if channels == 0 || sample_rate == 0 || bits_per_sample != 16 {
            return Err("unsupported WAV PCM format".into());
        }
        let raw = pcm_data.ok_or_else(|| "missing WAV data chunk".to_owned())?;
        let mut samples = Vec::with_capacity(raw.len() / 2);
        for pair in raw.as_chunks::<2>().0 {
            samples.push(i16::from_le_bytes(*pair));
        }
        Ok(Self {
            format: AudioFormat {
                sample_rate,
                channels,
            },
            samples,
        })
    }

    /// Computes a display-only peak meter in `[0.0, 1.0]` for the slice around `position_ms`.
    /// Never stored or used by any domain rule.
    pub fn display_level_at(&self, position_ms: u64) -> f32 {
        let slice = self.slice_ms(position_ms, 20);
        let peak = slice.iter().map(|s| i32::from(*s).abs()).max().unwrap_or(0);
        (peak as f32 / i16::MAX as f32).clamp(0.0, 1.0)
    }
}

/// High-level playback controller pairing an `AudioSink` with `AudioMasterClock`.
pub struct AudioEngine<S: AudioSink> {
    sink: S,
    clock: AudioMasterClock,
    buffer: Option<RenderedAudio>,
}

impl<S: AudioSink> AudioEngine<S> {
    pub fn new(sink: S) -> Self {
        Self {
            sink,
            clock: AudioMasterClock::new(AudioFormat::default().sample_rate),
            buffer: None,
        }
    }

    pub fn load_rendered(&mut self, audio: RenderedAudio) -> Result<(), String> {
        self.sink.stop();
        self.sink.open(audio.format)?;
        self.clock = AudioMasterClock::new(audio.format.sample_rate);
        self.buffer = Some(audio);
        Ok(())
    }

    pub fn play_from_ms(&mut self, position_ms: u64) -> Result<(), String> {
        let Some(buf) = self.buffer.as_ref() else {
            return Err("no rendered audio loaded".into());
        };
        let remaining = buf.duration_ms().saturating_sub(position_ms);
        let slice = buf.slice_ms(position_ms, remaining);
        self.sink.stop();
        self.sink.open(buf.format)?;
        self.clock.play_from_ms(position_ms);
        self.sink.write_pcm_i16(slice)?;
        self.clock.update_played_frames(self.sink.played_frames());
        Ok(())
    }

    pub fn scrub_burst(&mut self, position_ms: u64) -> Result<usize, String> {
        let Some(buf) = self.buffer.as_ref() else {
            return Ok(0);
        };
        let slice = buf.slice_ms(position_ms, SCRUB_BURST_MS);
        self.sink.stop();
        self.sink.open(buf.format)?;
        self.clock.seek_ms(position_ms);
        self.sink.write_pcm_i16(slice)?;
        Ok(slice.len() / usize::from(buf.format.channels.max(1)))
    }

    pub fn pause(&mut self) {
        self.clock.update_played_frames(self.sink.played_frames());
        self.clock.pause();
        self.sink.stop();
    }

    pub fn poll_clock_ms(&mut self) -> u64 {
        self.clock.update_played_frames(self.sink.played_frames());
        self.clock.position_ms()
    }

    pub fn sink(&self) -> &S {
        &self.sink
    }

    pub fn sink_mut(&mut self) -> &mut S {
        &mut self.sink
    }
}

/// Deterministic in-memory fake audio sink for hardware-free CI tests.
#[derive(Default)]
pub struct FakeAudioSink {
    pub opened_format: Option<AudioFormat>,
    pub written_samples: Vec<i16>,
    pub played: u64,
    pub stop_count: u32,
}

impl AudioSink for FakeAudioSink {
    fn open(&mut self, format: AudioFormat) -> Result<(), String> {
        self.opened_format = Some(format);
        Ok(())
    }

    fn write_pcm_i16(&mut self, interleaved: &[i16]) -> Result<(), String> {
        self.written_samples.extend_from_slice(interleaved);
        Ok(())
    }

    fn played_frames(&self) -> u64 {
        self.played
    }

    fn stop(&mut self) {
        self.stop_count += 1;
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn audio_scrub_burst_emits_80ms_and_updates_clock() {
        let format = AudioFormat {
            sample_rate: 48_000,
            channels: 2,
        };
        // 1 second of rendered stereo PCM
        let samples = vec![4096i16; 48_000 * 2];
        let rendered = RenderedAudio { format, samples };
        let mut engine = AudioEngine::new(FakeAudioSink::default());
        engine.load_rendered(rendered).unwrap();

        let burst_frames = engine.scrub_burst(250).unwrap();
        assert_eq!(burst_frames, 3_840); // 80 ms at 48 kHz
        assert_eq!(engine.sink().written_samples.len(), 3_840 * 2);

        engine.play_from_ms(500).unwrap();
        engine.sink_mut().played = 24_000; // +500 ms
        assert_eq!(engine.poll_clock_ms(), 1_000);
        engine.pause();
        assert!(engine.sink().stop_count >= 2);
    }

    #[test]
    fn audio_parses_wav_and_computes_display_level() {
        let pcm = vec![16_384i16; 960];
        let wav = crate::media::mic::encode_pcm16_wav(&pcm, 48_000, 1);
        let parsed = RenderedAudio::from_wav_bytes(&wav).unwrap();
        assert_eq!(parsed.format.sample_rate, 48_000);
        assert_eq!(parsed.format.channels, 1);
        assert_eq!(parsed.samples.len(), 960);
        let level = parsed.display_level_at(0);
        assert!(level > 0.45 && level < 0.55);
    }
}
