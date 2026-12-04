//! Audio-master A/V synchronization clock (epic 129).

/// Tolerance window for A/V sync (epic 129 AC3: ±30 ms across 60 s).
pub const SYNC_TOLERANCE_MS: i64 = 30;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum FrameSyncDecision {
    /// Video frame matches audio clock within tolerance: present now.
    Present,
    /// Video frame is ahead of audio clock: hold previous frame until due.
    Hold,
    /// Video frame is behind audio clock past tolerance: drop late frame cleanly.
    DropLate,
}

/// Master playback clock driven exclusively by the audio sink's played-sample counter.
#[derive(Clone, Debug)]
pub struct AudioMasterClock {
    sample_rate: u32,
    origin_ms: u64,
    played_frames: u64,
    playing: bool,
}

impl AudioMasterClock {
    pub fn new(sample_rate: u32) -> Self {
        Self {
            sample_rate: sample_rate.max(1),
            origin_ms: 0,
            played_frames: 0,
            playing: false,
        }
    }

    pub fn play_from_ms(&mut self, position_ms: u64) {
        self.origin_ms = position_ms;
        self.played_frames = 0;
        self.playing = true;
    }

    pub fn pause(&mut self) {
        self.origin_ms = self.position_ms();
        self.played_frames = 0;
        self.playing = false;
    }

    pub fn seek_ms(&mut self, position_ms: u64) {
        self.origin_ms = position_ms;
        self.played_frames = 0;
    }

    pub fn is_playing(&self) -> bool {
        self.playing
    }

    /// Updates the master clock from the audio device's hardware/fake sample counter.
    pub fn update_played_frames(&mut self, played_frames: u64) {
        if self.playing {
            self.played_frames = played_frames;
        }
    }

    /// Current master clock position in milliseconds.
    pub fn position_ms(&self) -> u64 {
        let delta_ms = (u128::from(self.played_frames) * 1000) / u128::from(self.sample_rate);
        self.origin_ms.saturating_add(delta_ms as u64)
    }

    /// Target video frame index at the given fps.
    pub fn target_video_frame(&self, fps_num: u64, fps_den: u64) -> u64 {
        let den = fps_den.max(1);
        let ms = u128::from(self.position_ms());
        ((ms * u128::from(fps_num)) / (1000 * u128::from(den))) as u64
    }

    /// Decides whether a video frame timestamped at `frame_pts_ms` should present, hold or drop.
    pub fn sync_decision(&self, frame_pts_ms: u64) -> FrameSyncDecision {
        let master = self.position_ms() as i64;
        let diff = (frame_pts_ms as i64) - master;
        if diff < -SYNC_TOLERANCE_MS {
            FrameSyncDecision::DropLate
        } else if diff > SYNC_TOLERANCE_MS {
            FrameSyncDecision::Hold
        } else {
            FrameSyncDecision::Present
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn clock_stays_within_30ms_across_60_seconds_at_60fps() {
        let sample_rate = 48_000u32;
        let mut clock = AudioMasterClock::new(sample_rate);
        clock.play_from_ms(0);

        let mut max_drift_ms = 0i64;
        // Simulate 60 seconds in 1/60 s video ticks (800 audio frames per tick at 48 kHz).
        for tick in 0..=3600u64 {
            clock.update_played_frames(tick * 800);
            let expected_ms = (tick * 1000) / 60;
            let actual_ms = clock.position_ms();
            let drift = (actual_ms as i64 - expected_ms as i64).abs();
            max_drift_ms = max_drift_ms.max(drift);
            assert_eq!(clock.sync_decision(expected_ms), FrameSyncDecision::Present);
        }
        assert!(
            max_drift_ms <= SYNC_TOLERANCE_MS,
            "drift {max_drift_ms} ms exceeded tolerance"
        );
        assert!(max_drift_ms <= 1);
    }

    #[test]
    fn clock_drops_late_frames_and_holds_early_frames() {
        let mut clock = AudioMasterClock::new(48_000);
        clock.play_from_ms(1_000);
        clock.update_played_frames(48_000); // 2000 ms
        assert_eq!(clock.position_ms(), 2_000);
        assert_eq!(clock.sync_decision(1_950), FrameSyncDecision::DropLate);
        assert_eq!(clock.sync_decision(2_000), FrameSyncDecision::Present);
        assert_eq!(clock.sync_decision(2_060), FrameSyncDecision::Hold);
        assert_eq!(clock.target_video_frame(30, 1), 60);
    }
}
