//! Native microphone capture for Sound Editor punch-in with guaranteed handle release.

use std::sync::{
    Arc,
    atomic::{AtomicBool, AtomicU32, Ordering},
};

use super::audio::AudioFormat;

/// Hardware-abstracted microphone capture source.
pub trait MicSource: Send {
    fn open(&mut self, format: AudioFormat) -> Result<(), String>;
    fn read_chunk(&mut self, out: &mut Vec<i16>) -> Result<usize, String>;
    fn close(&mut self);
}

/// Manages a punch-in microphone recording take, computes a display-only input level,
/// encodes PCM WAV for `service.SoundImportFile`, and guarantees device release on every exit.
pub struct MicRecorder<M: MicSource> {
    source: M,
    format: AudioFormat,
    active: bool,
    samples: Vec<i16>,
    display_level: f32,
}

impl<M: MicSource> MicRecorder<M> {
    pub fn new(source: M, format: AudioFormat) -> Self {
        Self {
            source,
            format,
            active: false,
            samples: Vec::new(),
            display_level: 0.0,
        }
    }

    pub fn start(&mut self) -> Result<(), String> {
        self.cancel();
        self.source.open(self.format)?;
        self.active = true;
        Ok(())
    }

    pub fn poll_chunk(&mut self) -> Result<f32, String> {
        if !self.active {
            return Ok(0.0);
        }
        let mut chunk = Vec::new();
        match self.source.read_chunk(&mut chunk) {
            Ok(_) => {
                self.display_level = compute_display_level(&chunk);
                self.samples.extend_from_slice(&chunk);
                Ok(self.display_level)
            }
            Err(err) => {
                // Guarantee handle release on any capture error.
                self.release_handle();
                Err(err)
            }
        }
    }

    pub fn display_level(&self) -> f32 {
        self.display_level
    }

    pub fn is_active(&self) -> bool {
        self.active
    }

    /// Stops recording, releases the OS microphone handle, and returns WAV bytes for SoundImportFile.
    pub fn stop_and_encode_wav(&mut self) -> Vec<u8> {
        self.release_handle();
        let wav = encode_pcm16_wav(&self.samples, self.format.sample_rate, self.format.channels);
        self.samples.clear();
        wav
    }

    /// Cancels recording, drops captured PCM, and releases the OS microphone handle.
    pub fn cancel(&mut self) {
        self.release_handle();
        self.samples.clear();
    }

    fn release_handle(&mut self) {
        if self.active {
            self.source.close();
            self.active = false;
            self.display_level = 0.0;
        }
    }
}

impl<M: MicSource> Drop for MicRecorder<M> {
    fn drop(&mut self) {
        self.release_handle();
    }
}

/// Computes display-only normalized peak level `[0.0, 1.0]` for the UI level bar.
pub fn compute_display_level(samples: &[i16]) -> f32 {
    let peak = samples
        .iter()
        .map(|s| i32::from(*s).abs())
        .max()
        .unwrap_or(0);
    (peak as f32 / i16::MAX as f32).clamp(0.0, 1.0)
}

/// Encodes interleaved 16-bit PCM into a standard RIFF/WAVE file for `service.SoundImportFile`.
pub fn encode_pcm16_wav(samples: &[i16], sample_rate: u32, channels: u16) -> Vec<u8> {
    let data_bytes = (samples.len() * 2) as u32;
    let byte_rate = sample_rate * u32::from(channels) * 2;
    let block_align = channels * 2;
    let mut out = Vec::with_capacity(44 + data_bytes as usize);
    out.extend_from_slice(b"RIFF");
    out.extend_from_slice(&(36u32.saturating_add(data_bytes)).to_le_bytes());
    out.extend_from_slice(b"WAVE");
    out.extend_from_slice(b"fmt ");
    out.extend_from_slice(&16u32.to_le_bytes());
    out.extend_from_slice(&1u16.to_le_bytes()); // PCM
    out.extend_from_slice(&channels.to_le_bytes());
    out.extend_from_slice(&sample_rate.to_le_bytes());
    out.extend_from_slice(&byte_rate.to_le_bytes());
    out.extend_from_slice(&block_align.to_le_bytes());
    out.extend_from_slice(&16u16.to_le_bytes());
    out.extend_from_slice(b"data");
    out.extend_from_slice(&data_bytes.to_le_bytes());
    for s in samples {
        out.extend_from_slice(&s.to_le_bytes());
    }
    out
}

/// Deterministic fake microphone for hardware-free CI tests.
pub struct FakeMicSource {
    pub chunks: Vec<Result<Vec<i16>, String>>,
    pub is_open: Arc<AtomicBool>,
    pub close_count: Arc<AtomicU32>,
}

impl FakeMicSource {
    pub fn new(chunks: Vec<Result<Vec<i16>, String>>) -> (Self, Arc<AtomicBool>, Arc<AtomicU32>) {
        let is_open = Arc::new(AtomicBool::new(false));
        let close_count = Arc::new(AtomicU32::new(0));
        (
            Self {
                chunks,
                is_open: Arc::clone(&is_open),
                close_count: Arc::clone(&close_count),
            },
            is_open,
            close_count,
        )
    }
}

impl MicSource for FakeMicSource {
    fn open(&mut self, _format: AudioFormat) -> Result<(), String> {
        self.is_open.store(true, Ordering::SeqCst);
        Ok(())
    }

    fn read_chunk(&mut self, out: &mut Vec<i16>) -> Result<usize, String> {
        if self.chunks.is_empty() {
            return Ok(0);
        }
        let next = self.chunks.remove(0)?;
        let len = next.len();
        out.extend_from_slice(&next);
        Ok(len)
    }

    fn close(&mut self) {
        self.is_open.store(false, Ordering::SeqCst);
        self.close_count.fetch_add(1, Ordering::SeqCst);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn mic_releases_handle_on_stop_cancel_error_and_drop() {
        let fmt = AudioFormat {
            sample_rate: 48_000,
            channels: 1,
        };

        // 1. Stop path encodes valid WAV and closes handle once.
        let (src, open, closes) = FakeMicSource::new(vec![Ok(vec![10_000, -10_000, 5_000])]);
        let mut rec = MicRecorder::new(src, fmt);
        rec.start().unwrap();
        assert!(open.load(Ordering::SeqCst));
        let lvl = rec.poll_chunk().unwrap();
        assert!(lvl > 0.25);
        let wav = rec.stop_and_encode_wav();
        assert!(!open.load(Ordering::SeqCst));
        assert_eq!(closes.load(Ordering::SeqCst), 1);
        assert_eq!(&wav[0..4], b"RIFF");
        assert_eq!(wav.len(), 44 + 6);

        // 2. Cancel path closes handle once.
        let (src, open, closes) = FakeMicSource::new(vec![Ok(vec![100])]);
        let mut rec = MicRecorder::new(src, fmt);
        rec.start().unwrap();
        rec.cancel();
        assert!(!open.load(Ordering::SeqCst));
        assert_eq!(closes.load(Ordering::SeqCst), 1);

        // 3. Error path closes handle immediately.
        let (src, open, closes) = FakeMicSource::new(vec![Err("device unplugged".into())]);
        let mut rec = MicRecorder::new(src, fmt);
        rec.start().unwrap();
        assert!(rec.poll_chunk().is_err());
        assert!(!open.load(Ordering::SeqCst));
        assert_eq!(closes.load(Ordering::SeqCst), 1);

        // 4. Drop path closes handle even if caller forgot to stop.
        let (src, open, closes) = FakeMicSource::new(vec![]);
        {
            let mut rec = MicRecorder::new(src, fmt);
            rec.start().unwrap();
            assert!(open.load(Ordering::SeqCst));
        }
        assert!(!open.load(Ordering::SeqCst));
        assert_eq!(closes.load(Ordering::SeqCst), 1);
    }
}
