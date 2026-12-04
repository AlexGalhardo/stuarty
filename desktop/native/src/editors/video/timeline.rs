//! Virtualized multi-track timeline culling and thin-client gesture-to-command builders.

use crate::json::Value;

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct TrackItemSnapshot {
    pub id: String,
    pub track_id: String,
    pub track_kind: String,
    pub label: String,
    pub start_ms: i64,
    pub end_ms: i64,
    pub has_keyframes: bool,
    pub has_speed_ramp: bool,
    pub nested_group: bool,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct TimelineViewport {
    pub start_ms: i64,
    pub end_ms: i64,
    pub first_track: usize,
    pub max_tracks: usize,
    pub zoom_px_per_sec: i32,
}

impl Default for TimelineViewport {
    fn default() -> Self {
        Self {
            start_ms: 0,
            end_ms: 30_000,
            first_track: 0,
            max_tracks: 12,
            zoom_px_per_sec: 40,
        }
    }
}

/// Culls clips strictly to the visible viewport time range so Slint renders smoothly at 120 fps.
pub fn cull_visible_items<'a>(
    items: &'a [TrackItemSnapshot],
    viewport: &TimelineViewport,
) -> Vec<&'a TrackItemSnapshot> {
    items
        .iter()
        .filter(|item| item.end_ms >= viewport.start_ms && item.start_ms <= viewport.end_ms)
        .collect()
}

/// Finds the nearest snap guide returned by `service.SnapPoints` within `threshold_ms`.
/// Rust never computes snap points — it only highlights the closest server-supplied guide.
pub fn nearest_snap_guide(
    snap_points_ms: &[i64],
    target_ms: i64,
    threshold_ms: i64,
) -> Option<i64> {
    snap_points_ms
        .iter()
        .copied()
        .filter(|pt| (pt - target_ms).abs() <= threshold_ms)
        .min_by_key(|pt| (pt - target_ms).abs())
}

pub fn op_split(item_id: &str, at_ms: i64) -> Value {
    Value::object(vec![
        ("op", Value::from("clip.split")),
        (
            "args",
            Value::object(vec![
                ("item_id", Value::from(item_id)),
                ("at", Value::from(format!("{at_ms}ms"))),
            ]),
        ),
    ])
}

pub fn op_trim(item_id: &str, start_ms: i64, end_ms: i64) -> Value {
    Value::object(vec![
        ("op", Value::from("clip.trim")),
        (
            "args",
            Value::object(vec![
                ("item_id", Value::from(item_id)),
                ("start", Value::from(format!("{start_ms}ms"))),
                ("end", Value::from(format!("{end_ms}ms"))),
            ]),
        ),
    ])
}

pub fn op_ripple_delete(item_id: &str) -> Value {
    Value::object(vec![
        ("op", Value::from("clip.delete")),
        (
            "args",
            Value::object(vec![
                ("item_id", Value::from(item_id)),
                ("ripple", Value::from(true)),
            ]),
        ),
    ])
}

pub fn op_set_keyframe(item_id: &str, property: &str, at_ms: i64, value: f64) -> Value {
    Value::object(vec![
        ("op", Value::from("keyframe.set")),
        (
            "args",
            Value::object(vec![
                ("item_id", Value::from(item_id)),
                ("property", Value::from(property)),
                ("at", Value::from(format!("{at_ms}ms"))),
                ("value", Value::from(value)),
            ]),
        ),
    ])
}

pub fn op_set_speed_ramp(item_id: &str, rate: f64) -> Value {
    Value::object(vec![
        ("op", Value::from("speed.set")),
        (
            "args",
            Value::object(vec![
                ("item_id", Value::from(item_id)),
                ("rate", Value::from(rate)),
            ]),
        ),
    ])
}

pub fn op_create_nested_group(name: &str, item_ids: &[&str]) -> Value {
    Value::object(vec![
        ("op", Value::from("group.create")),
        (
            "args",
            Value::object(vec![
                ("name", Value::from(name)),
                (
                    "item_ids",
                    Value::Array(item_ids.iter().map(|id| Value::from(*id)).collect()),
                ),
            ]),
        ),
    ])
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn timeline_culls_hundreds_of_clips_and_highlights_server_snap_guides() {
        let mut items = Vec::with_capacity(400);
        for i in 0..400i64 {
            items.push(TrackItemSnapshot {
                id: format!("c{i}"),
                track_id: "v1".into(),
                track_kind: "video".into(),
                label: format!("Clip {i}"),
                start_ms: i * 1_000,
                end_ms: (i + 1) * 1_000,
                has_keyframes: i % 5 == 0,
                has_speed_ramp: i % 7 == 0,
                nested_group: false,
            });
        }
        let vp = TimelineViewport {
            start_ms: 10_000,
            end_ms: 15_000,
            ..Default::default()
        };
        let visible = cull_visible_items(&items, &vp);
        assert_eq!(visible.len(), 7); // clips overlapping [10s..15s]

        let snaps = [0, 5_000, 10_000, 12_480, 20_000];
        assert_eq!(nearest_snap_guide(&snaps, 12_500, 50), Some(12_480));
        assert_eq!(nearest_snap_guide(&snaps, 16_000, 50), None);
    }

    #[test]
    fn timeline_builds_split_trim_ripple_keyframe_speed_and_group_ops() {
        assert_eq!(op_split("c1", 2_500).str_field("op"), "clip.split");
        assert_eq!(op_trim("c1", 500, 3_000).str_field("op"), "clip.trim");
        assert_eq!(op_ripple_delete("c1").str_field("op"), "clip.delete");
        assert_eq!(
            op_set_keyframe("c1", "opacity", 1_000, 0.5).str_field("op"),
            "keyframe.set"
        );
        assert_eq!(op_set_speed_ramp("c1", 1.5).str_field("op"), "speed.set");
        assert_eq!(
            op_create_nested_group("Intro", &["c1", "c2"]).str_field("op"),
            "group.create"
        );
    }
}
