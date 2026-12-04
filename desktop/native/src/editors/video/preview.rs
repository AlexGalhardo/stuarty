//! Preview viewport, safe-area guide and thin-client canvas transform/crop gestures.

use slint::Image;

use crate::{json::Value, media::frame::NativeRenderer};

/// Safe-area rectangle reported by `PlanWindow.SafeArea` (normalized `[0.0, 1.0]`).
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct SafeAreaGuide {
    pub visible: bool,
    pub top: f32,
    pub right: f32,
    pub bottom: f32,
    pub left: f32,
}

impl Default for SafeAreaGuide {
    fn default() -> Self {
        Self {
            visible: true,
            top: 0.10,
            right: 0.08,
            bottom: 0.18,
            left: 0.08,
        }
    }
}

/// Preview viewport state (thin view model; pixels come strictly from `NativeRenderer`).
#[derive(Clone, Debug)]
pub struct PreviewViewport {
    pub width: u32,
    pub height: u32,
    pub zoom: f32,
    pub playing: bool,
    pub playhead_frame: i64,
    pub safe_area: SafeAreaGuide,
}

impl Default for PreviewViewport {
    fn default() -> Self {
        Self {
            width: 360,
            height: 640,
            zoom: 1.0,
            playing: false,
            playhead_frame: 0,
            safe_area: SafeAreaGuide::default(),
        }
    }
}

impl PreviewViewport {
    /// Renders a `core/plan` render input through the single native `stuarty-renderer`.
    pub fn render_plan(
        &self,
        renderer: &NativeRenderer,
        plan_json: &[u8],
    ) -> Result<Image, String> {
        renderer
            .render_slint_image(plan_json, self.width, self.height)
            .map_err(|e| format!("{e:?}"))
    }

    /// Translates a canvas drag/resize/rotate gesture into an `item.transform` operation
    /// for `service.Service.Edit` — zero geometry or layout rules live in Rust.
    pub fn build_transform_op(
        item_id: &str,
        cx: f64,
        cy: f64,
        scale: f64,
        rotation_deg: f64,
    ) -> Value {
        Value::object(vec![
            ("op", Value::from("item.transform")),
            (
                "args",
                Value::object(vec![
                    ("item_id", Value::from(item_id)),
                    ("x", Value::from(cx)),
                    ("y", Value::from(cy)),
                    ("scale", Value::from(scale)),
                    ("rotation", Value::from(rotation_deg)),
                ]),
            ),
        ])
    }

    /// Translates canvas crop handle drag coordinates into an `item.crop` operation.
    pub fn build_crop_op(item_id: &str, x: f64, y: f64, w: f64, h: f64) -> Value {
        Value::object(vec![
            ("op", Value::from("item.crop")),
            (
                "args",
                Value::object(vec![
                    ("item_id", Value::from(item_id)),
                    ("x", Value::from(x)),
                    ("y", Value::from(y)),
                    ("w", Value::from(w)),
                    ("h", Value::from(h)),
                ]),
            ),
        ])
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn preview_renders_plan_via_native_renderer_and_emits_transform_crop_ops() {
        i_slint_backend_testing::init_no_event_loop();
        let viewport = PreviewViewport {
            width: 64,
            height: 36,
            ..Default::default()
        };
        let renderer = NativeRenderer::default();
        let plan = br##"{"version":1,"output":{"width":64,"height":36,"scale":1},"plan":{"frame":0,"width":64,"height":36,"background":"#15161c","transparent":false,"layers":[]}}"##;
        let image = viewport.render_plan(&renderer, plan).unwrap();
        assert_eq!(image.size().width, 64);
        assert_eq!(image.size().height, 36);

        let transform = PreviewViewport::build_transform_op("clip-1", 540.0, 960.0, 1.15, 12.0);
        assert_eq!(transform.str_field("op"), "item.transform");
        assert_eq!(
            transform.get("args").unwrap().str_field("item_id"),
            "clip-1"
        );

        let crop = PreviewViewport::build_crop_op("clip-1", 0.1, 0.1, 0.8, 0.8);
        assert_eq!(crop.str_field("op"), "item.crop");
        assert_eq!(crop.get("args").unwrap().str_field("item_id"), "clip-1");
    }
}
