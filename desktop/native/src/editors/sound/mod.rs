//! Native Sound Editor (SDD-026, D-166: playback plays engine-rendered SoundPreview only;
//! zero audio mixing or DSP in Rust).

use std::sync::mpsc::Sender;

use slint::{ComponentHandle, ModelRc, SharedString, VecModel};

use crate::{
    AppWindow, Request,
    json::Value,
    media::{
        audio::{AudioEngine, AudioFormat, AudioSink, RenderedAudio},
        mic::{MicRecorder, MicSource},
    },
    screens::send_rpc,
};

/// Parametric EQ band display & command payload.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct EqBand {
    pub index: i32,
    pub freq_hz: f64,
    pub gain_db: f64,
    pub q: f64,
}

/// Loudness metrics parsed from `service.SoundAnalyze`.
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct LoudnessMetrics {
    pub integrated_lufs: f64,
    pub true_peak_dbtp: f64,
    pub lra_lu: f64,
}

impl LoudnessMetrics {
    pub fn from_json(body: &Value) -> Self {
        Self {
            integrated_lufs: body
                .get("integrated_lufs")
                .and_then(Value::as_f64)
                .unwrap_or(0.0),
            true_peak_dbtp: body
                .get("true_peak_dbtp")
                .and_then(Value::as_f64)
                .unwrap_or(0.0),
            lra_lu: body.get("lra_lu").and_then(Value::as_f64).unwrap_or(0.0),
        }
    }
}

/// Monitoring switches for punch-in recording (epic 131).
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub struct PunchInMonitor {
    pub hear_mix: bool,
    pub hear_microphone: bool,
}

/// Engine-rendered SoundPreview player state (swaps cleanly at playhead on edit).
pub struct SoundPreviewController<S: AudioSink> {
    pub engine: AudioEngine<S>,
    pub updating_preview: bool,
    pub playhead_ms: u64,
}

impl<S: AudioSink> SoundPreviewController<S> {
    pub fn new(sink: S) -> Self {
        Self {
            engine: AudioEngine::new(sink),
            updating_preview: false,
            playhead_ms: 0,
        }
    }

    pub fn mark_edit_invalidated(&mut self) {
        self.updating_preview = true;
    }

    pub fn swap_rendered_preview(&mut self, wav_bytes: &[u8], resume: bool) -> Result<(), String> {
        let rendered = RenderedAudio::from_wav_bytes(wav_bytes)?;
        self.engine.load_rendered(rendered)?;
        self.updating_preview = false;
        if resume {
            self.engine.play_from_ms(self.playhead_ms)?;
        }
        Ok(())
    }
}

pub fn op_eq_band_set(track_id: &str, band: EqBand) -> Value {
    Value::object(vec![
        ("op", Value::from("sound.eq_set")),
        (
            "args",
            Value::object(vec![
                ("track_id", Value::from(track_id)),
                ("band", Value::from(band.index)),
                ("freq_hz", Value::from(band.freq_hz)),
                ("gain_db", Value::from(band.gain_db)),
                ("q", Value::from(band.q)),
            ]),
        ),
    ])
}

pub fn op_clip_trim_fade(
    clip_id: &str,
    start_ms: i64,
    end_ms: i64,
    fade_in_ms: i64,
    fade_out_ms: i64,
) -> Value {
    Value::object(vec![
        ("op", Value::from("sound.clip_trim")),
        (
            "args",
            Value::object(vec![
                ("clip_id", Value::from(clip_id)),
                ("start_ms", Value::from(start_ms)),
                ("end_ms", Value::from(end_ms)),
                ("fade_in_ms", Value::from(fade_in_ms)),
                ("fade_out_ms", Value::from(fade_out_ms)),
            ]),
        ),
    ])
}

pub fn op_normalize_lufs(target_lufs: f64) -> Value {
    Value::object(vec![
        ("op", Value::from("sound.master_set")),
        (
            "args",
            Value::object(vec![("target_lufs", Value::from(target_lufs))]),
        ),
    ])
}

pub fn build_sound_export_request(
    sound_id: &str,
    format: &str,
    save_to_assets: bool,
    send_to_video_project_id: &str,
) -> Value {
    let mut fields = vec![
        ("sound_id", Value::from(sound_id)),
        ("format", Value::from(format)),
        ("save_to_library", Value::from(save_to_assets)),
    ];
    if !send_to_video_project_id.is_empty() {
        fields.push(("project_id", Value::from(send_to_video_project_id)));
    }
    Value::object(fields)
}

/// Runs a complete punch-in take on a `MicSource`, guaranteeing handle release on finish.
pub fn record_punch_in_take<M: MicSource>(
    source: M,
    format: AudioFormat,
    polls: usize,
) -> Result<(Vec<u8>, f32), String> {
    let mut recorder = MicRecorder::new(source, format);
    recorder.start()?;
    let mut peak_level = 0.0f32;
    for _ in 0..polls {
        let lvl = recorder.poll_chunk()?;
        peak_level = peak_level.max(lvl);
    }
    let wav = recorder.stop_and_encode_wav();
    Ok((wav, peak_level))
}

pub fn load(app: &AppWindow, sender: &Sender<Request>) {
    send_rpc(
        app,
        sender,
        "sound.list",
        Value::object(vec![("limit", Value::from(30))]),
    );
}

pub fn clear(app: &AppWindow) {
    app.set_sound_doc_id("".into());
    app.set_sound_doc_name("".into());
    app.set_sound_doc_revision(0);
    app.set_sound_loudness("".into());
    app.set_sound_tracks(ModelRc::default());
    app.set_sound_status("".into());
    app.set_sound_updating_preview(false);
    app.set_sound_recording(false);
}

pub fn wire(app: &AppWindow, sender: &Sender<Request>) {
    let weak = app.as_weak();
    let send = sender.clone();
    app.on_sound_create_blank(move |name| {
        if let Some(app) = weak.upgrade() {
            send_rpc(
                &app,
                &send,
                "sound.create",
                Value::object(vec![
                    ("name", Value::from(name.trim())),
                    ("sample_rate", Value::from(48_000)),
                ]),
            );
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_sound_add_track(move |name| {
        if let Some(app) = weak.upgrade() {
            let id = app.get_sound_doc_id().to_string();
            if id.is_empty() {
                return;
            }
            app.set_sound_updating_preview(true);
            send_rpc(
                &app,
                &send,
                "sound.edit",
                Value::object(vec![
                    ("sound_id", Value::from(id)),
                    ("base_revision", Value::from(app.get_sound_doc_revision())),
                    (
                        "operations",
                        Value::Array(vec![Value::object(vec![
                            ("op", Value::from("track.add")),
                            (
                                "args",
                                Value::object(vec![
                                    ("name", Value::from(name.trim())),
                                    ("kind", Value::from("voice")),
                                ]),
                            ),
                        ])]),
                    ),
                ]),
            );
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_sound_undo(move || {
        if let Some(app) = weak.upgrade() {
            let id = app.get_sound_doc_id().to_string();
            if !id.is_empty() {
                send_rpc(
                    &app,
                    &send,
                    "sound.undo",
                    Value::object(vec![("sound_id", Value::from(id))]),
                );
            }
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_sound_redo(move || {
        if let Some(app) = weak.upgrade() {
            let id = app.get_sound_doc_id().to_string();
            if !id.is_empty() {
                send_rpc(
                    &app,
                    &send,
                    "sound.redo",
                    Value::object(vec![("sound_id", Value::from(id))]),
                );
            }
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_sound_export_run(move |format, save_to_assets| {
        if let Some(app) = weak.upgrade() {
            let id = app.get_sound_doc_id().to_string();
            if !id.is_empty() {
                send_rpc(
                    &app,
                    &send,
                    "sound.export",
                    build_sound_export_request(&id, &format, save_to_assets, ""),
                );
            }
        }
    });
}

pub fn apply(app: &AppWindow, _sender: &Sender<Request>, method: &str, body: &Value) -> bool {
    match method {
        "sound.create" => {
            app.set_sound_doc_id(body.str_field("sound_id").into());
            app.set_sound_doc_name(body.str_field("name").into());
            app.set_sound_doc_revision(body.i64_field("revision") as i32);
            app.set_sound_status("Ready (48 kHz engine preview)".into());
            app.set_sound_tracks(ModelRc::new(VecModel::from(vec![SharedString::from(
                "Track 1 · Main",
            )])));
            true
        }
        "sound.edit" | "sound.undo" | "sound.redo" | "sound.revert" => {
            let rev = body.i64_field("revision");
            app.set_sound_doc_revision(rev as i32);
            app.set_sound_updating_preview(false);
            app.set_sound_status(format!("Committed audio revision r{rev}").into());
            true
        }
        "sound.analyze" => {
            let m = LoudnessMetrics::from_json(body);
            app.set_sound_loudness(
                format!(
                    "{:.1} LUFS · {:.1} dBTP · {:.1} LU",
                    m.integrated_lufs, m.true_peak_dbtp, m.lra_lu
                )
                .into(),
            );
            true
        }
        "sound.export" => {
            app.set_sound_status(format!("Exported {}", body.str_field("format")).into());
            true
        }
        "sound.list" => true,
        _ => false,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::media::{
        audio::FakeAudioSink,
        mic::{FakeMicSource, encode_pcm16_wav},
    };
    use std::sync::atomic::Ordering;

    #[test]
    fn sound_preview_swaps_rendered_pcm_and_punch_in_releases_mic() {
        let mut ctrl = SoundPreviewController::new(FakeAudioSink::default());
        ctrl.playhead_ms = 100;
        ctrl.mark_edit_invalidated();
        assert!(ctrl.updating_preview);

        let wav = encode_pcm16_wav(&vec![8_000i16; 48_000], 48_000, 1);
        ctrl.swap_rendered_preview(&wav, true).unwrap();
        assert!(!ctrl.updating_preview);
        assert!(!ctrl.engine.sink().written_samples.is_empty());

        // Fake-mic punch-in recording releases device handle on stop.
        let (src, open, closes) = FakeMicSource::new(vec![Ok(vec![12_000, -12_000, 6_000])]);
        let (recorded_wav, peak) = record_punch_in_take(
            src,
            AudioFormat {
                sample_rate: 48_000,
                channels: 1,
            },
            1,
        )
        .unwrap();
        assert!(!open.load(Ordering::SeqCst));
        assert_eq!(closes.load(Ordering::SeqCst), 1);
        assert!(peak > 0.3);
        assert_eq!(&recorded_wav[0..4], b"RIFF");
    }

    #[test]
    fn sound_builds_eq_trim_normalize_and_export_commands() {
        let eq = op_eq_band_set(
            "trk_1",
            EqBand {
                index: 1,
                freq_hz: 1200.0,
                gain_db: 3.5,
                q: 1.4,
            },
        );
        assert_eq!(eq.str_field("op"), "sound.eq_set");
        assert_eq!(
            op_clip_trim_fade("clp_1", 100, 5_000, 50, 100).str_field("op"),
            "sound.clip_trim"
        );
        assert_eq!(op_normalize_lufs(-14.0).str_field("op"), "sound.master_set");
        let exp = build_sound_export_request("snd_1", "mp3", true, "prj_1");
        assert_eq!(exp.str_field("format"), "mp3");
        assert!(exp.bool_field("save_to_library"));
        assert_eq!(exp.str_field("project_id"), "prj_1");
    }
}
