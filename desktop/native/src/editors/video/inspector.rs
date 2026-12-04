//! Video Editor Inspector, Color Wheels, Audio FX, Captions and Transcript Edit-by-Text.

use crate::json::Value;

pub fn op_color_wheels(item_id: &str, lift: f64, gamma: f64, gain: f64) -> Value {
    Value::object(vec![
        ("op", Value::from("grade.set")),
        (
            "args",
            Value::object(vec![
                ("item_id", Value::from(item_id)),
                ("lift", Value::from(lift)),
                ("gamma", Value::from(gamma)),
                ("gain", Value::from(gain)),
            ]),
        ),
    ])
}

pub fn op_audio_fx(item_id: &str, gain_db: f64, noise_reduction: bool) -> Value {
    Value::object(vec![
        ("op", Value::from("audio.fx_set")),
        (
            "args",
            Value::object(vec![
                ("item_id", Value::from(item_id)),
                ("gain_db", Value::from(gain_db)),
                ("noise_reduction", Value::from(noise_reduction)),
            ]),
        ),
    ])
}

pub fn op_caption_style(item_id: &str, preset: &str, font_size: i32) -> Value {
    Value::object(vec![
        ("op", Value::from("caption.style_set")),
        (
            "args",
            Value::object(vec![
                ("item_id", Value::from(item_id)),
                ("preset", Value::from(preset)),
                ("font_size", Value::from(font_size)),
            ]),
        ),
    ])
}

pub fn op_transition(item_id: &str, kind: &str, duration_ms: i64) -> Value {
    Value::object(vec![
        ("op", Value::from("transition.set")),
        (
            "args",
            Value::object(vec![
                ("item_id", Value::from(item_id)),
                ("kind", Value::from(kind)),
                ("duration_ms", Value::from(duration_ms)),
            ]),
        ),
    ])
}

pub fn op_transcript_delete_range(asset_id: &str, start_word: i32, end_word: i32) -> Value {
    Value::object(vec![
        ("op", Value::from("transcript.delete_range")),
        (
            "args",
            Value::object(vec![
                ("asset_id", Value::from(asset_id)),
                ("start_word", Value::from(start_word)),
                ("end_word", Value::from(end_word)),
            ]),
        ),
    ])
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::editors::video::keymap::{Keymap, VideoAction};

    #[test]
    fn inspector_builds_color_audio_caption_transition_and_transcript_ops() {
        assert_eq!(
            op_color_wheels("c1", -0.05, 1.0, 1.1).str_field("op"),
            "grade.set"
        );
        assert_eq!(
            op_audio_fx("c1", -3.0, true).str_field("op"),
            "audio.fx_set"
        );
        assert_eq!(
            op_caption_style("cap1", "bold-pop", 42).str_field("op"),
            "caption.style_set"
        );
        assert_eq!(
            op_transition("c1", "crossfade", 350).str_field("op"),
            "transition.set"
        );
        assert_eq!(
            op_transcript_delete_range("a1", 4, 7).str_field("op"),
            "transcript.delete_range"
        );
    }

    #[test]
    fn inspector_keymap_matches_capcut_defaults_and_supports_rebinding_and_bilingual_palette() {
        let mut km = Keymap::default();
        assert_eq!(km.resolve("Space"), Some(VideoAction::PlayPause));
        assert_eq!(km.resolve("Ctrl+B"), Some(VideoAction::SplitAtPlayhead));
        assert_eq!(km.resolve("Ctrl+Z"), Some(VideoAction::Undo));
        assert_eq!(km.resolve("Ctrl+Shift+Z"), Some(VideoAction::Redo));
        assert_eq!(km.resolve("Ctrl+K"), Some(VideoAction::CommandPalette));
        assert_eq!(km.resolve("?"), Some(VideoAction::ShortcutCheatSheet));

        km.rebind(VideoAction::SplitAtPlayhead, "S");
        assert_eq!(km.resolve("S"), Some(VideoAction::SplitAtPlayhead));

        assert!(!km.search_palette("split", false).is_empty());
        assert!(!km.search_palette("dividir", true).is_empty());
    }
}
