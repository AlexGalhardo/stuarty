pub mod export;
pub mod model;

use std::sync::mpsc::Sender;

use slint::{ComponentHandle, ModelRc, SharedString, VecModel};

use crate::{AppWindow, Request, json::Value, screens::send_rpc};

/// Normalized brush / spot-heal stroke collected live in Slint and committed on pointer-up
/// (SDD-012 §24.16).
#[derive(Clone, Debug, Default, PartialEq)]
pub struct StrokeCollector {
    points: Vec<(f64, f64)>,
}

impl StrokeCollector {
    pub fn push_normalized(&mut self, nx: f64, ny: f64) {
        self.points.push((nx.clamp(0.0, 1.0), ny.clamp(0.0, 1.0)));
    }

    pub fn commit_brush_mask_op(&mut self, layer_id: &str, radius: f64, erase: bool) -> Value {
        let pts = self
            .points
            .drain(..)
            .map(|(x, y)| Value::Array(vec![Value::from(x), Value::from(y)]))
            .collect();
        Value::object(vec![
            ("op", Value::from("mask.brush_stroke")),
            (
                "args",
                Value::object(vec![
                    ("layer_id", Value::from(layer_id)),
                    ("radius", Value::from(radius)),
                    ("erase", Value::from(erase)),
                    ("points", Value::Array(pts)),
                ]),
            ),
        ])
    }

    pub fn commit_spot_heal_op(&mut self, layer_id: &str, radius: f64) -> Value {
        let pts = self
            .points
            .drain(..)
            .map(|(x, y)| Value::Array(vec![Value::from(x), Value::from(y)]))
            .collect();
        Value::object(vec![
            ("op", Value::from("layer.spot_heal")),
            (
                "args",
                Value::object(vec![
                    ("layer_id", Value::from(layer_id)),
                    ("radius", Value::from(radius)),
                    ("points", Value::Array(pts)),
                ]),
            ),
        ])
    }
}

pub fn op_magic_resize(width: i32, height: i32) -> Value {
    Value::object(vec![
        ("op", Value::from("canvas.magic_resize")),
        (
            "args",
            Value::object(vec![
                ("width", Value::from(width)),
                ("height", Value::from(height)),
            ]),
        ),
    ])
}

pub fn op_curved_text(text: &str, curve_arc: f64, color: &str) -> Value {
    Value::object(vec![
        ("op", Value::from("layer.add_text")),
        (
            "args",
            Value::object(vec![
                ("text", Value::from(text)),
                ("curve_arc", Value::from(curve_arc)),
                ("color", Value::from(color)),
            ]),
        ),
    ])
}

pub fn op_gradient_fill(layer_id: &str, kind: &str, angle: f64, from: &str, to: &str) -> Value {
    Value::object(vec![
        ("op", Value::from("layer.gradient_set")),
        (
            "args",
            Value::object(vec![
                ("layer_id", Value::from(layer_id)),
                ("kind", Value::from(kind)),
                ("angle", Value::from(angle)),
                (
                    "stops",
                    Value::Array(vec![
                        Value::object(vec![
                            ("offset", Value::from(0)),
                            ("color", Value::from(from)),
                        ]),
                        Value::object(vec![
                            ("offset", Value::from(1000)),
                            ("color", Value::from(to)),
                        ]),
                    ]),
                ),
            ]),
        ),
    ])
}

pub fn op_vector_frame(shape: &str, x: f64, y: f64, w: f64, h: f64) -> Value {
    Value::object(vec![
        ("op", Value::from("layer.add_frame")),
        (
            "args",
            Value::object(vec![
                ("shape", Value::from(shape)),
                ("x", Value::from(x)),
                ("y", Value::from(y)),
                ("w", Value::from(w)),
                ("h", Value::from(h)),
            ]),
        ),
    ])
}

pub fn op_lut_set(layer_id: &str, lut_asset: &str, intensity: f64) -> Value {
    Value::object(vec![
        ("op", Value::from("layer.lut_set")),
        (
            "args",
            Value::object(vec![
                ("layer_id", Value::from(layer_id)),
                ("asset", Value::from(lut_asset)),
                ("intensity", Value::from(intensity)),
            ]),
        ),
    ])
}

pub fn load(app: &AppWindow, sender: &Sender<Request>) {
    send_rpc(
        app,
        sender,
        "image.list",
        Value::object(vec![("limit", Value::from(30))]),
    );
}

pub fn clear(app: &AppWindow) {
    app.set_image_doc_id("".into());
    app.set_image_doc_name("".into());
    app.set_image_doc_revision(0);
    app.set_image_doc_size("".into());
    app.set_image_layers(ModelRc::default());
    app.set_image_status("".into());
}

pub fn wire(app: &AppWindow, sender: &Sender<Request>) {
    let weak = app.as_weak();
    let send = sender.clone();
    app.on_image_create_blank(move |name, width, height| {
        if let Some(app) = weak.upgrade() {
            send_rpc(
                &app,
                &send,
                "image.create",
                Value::object(vec![
                    ("name", Value::from(name.trim())),
                    ("width", Value::from(width.max(64))),
                    ("height", Value::from(height.max(64))),
                    ("background", Value::from("#15161c")),
                ]),
            );
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_image_add_text(move |text| {
        if let Some(app) = weak.upgrade() {
            let id = app.get_image_doc_id().to_string();
            if id.is_empty() || text.trim().is_empty() {
                return;
            }
            send_rpc(
                &app,
                &send,
                "image.edit",
                Value::object(vec![
                    ("image_id", Value::from(id)),
                    ("base_revision", Value::from(app.get_image_doc_revision())),
                    (
                        "operations",
                        Value::Array(vec![Value::object(vec![
                            ("op", Value::from("layer.add_text")),
                            (
                                "args",
                                Value::object(vec![
                                    ("text", Value::from(text.trim())),
                                    (
                                        "style",
                                        Value::object(vec![
                                            ("font_family", Value::from("Inter")),
                                            ("size", Value::from(72)),
                                            ("color", Value::from("#FFFFFF")),
                                        ]),
                                    ),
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
    app.on_image_undo(move || {
        if let Some(app) = weak.upgrade() {
            let id = app.get_image_doc_id().to_string();
            if !id.is_empty() {
                send_rpc(
                    &app,
                    &send,
                    "image.undo",
                    Value::object(vec![("image_id", Value::from(id))]),
                );
            }
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_image_redo(move || {
        if let Some(app) = weak.upgrade() {
            let id = app.get_image_doc_id().to_string();
            if !id.is_empty() {
                send_rpc(
                    &app,
                    &send,
                    "image.redo",
                    Value::object(vec![("image_id", Value::from(id))]),
                );
            }
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_image_export_run(move |format| {
        if let Some(app) = weak.upgrade() {
            let id = app.get_image_doc_id().to_string();
            if !id.is_empty() {
                let fmt = export::ImageExportFormat::parse(&format);
                send_rpc(
                    &app,
                    &send,
                    "image.export",
                    export::build_export_request(&id, fmt, 90),
                );
            }
        }
    });
}

pub fn apply(app: &AppWindow, _sender: &Sender<Request>, method: &str, body: &Value) -> bool {
    match method {
        "image.create" => {
            app.set_image_doc_id(body.str_field("image_id").into());
            app.set_image_doc_name(body.str_field("name").into());
            app.set_image_doc_revision(body.i64_field("revision") as i32);
            let w = body.i64_field("width");
            let h = body.i64_field("height");
            app.set_image_doc_size(format!("{w}x{h}").into());
            app.set_image_status(format!("Created {w}x{h} canvas").into());
            app.set_image_layers(ModelRc::new(VecModel::from(vec![SharedString::from(
                "Background",
            )])));
            true
        }
        "image.edit" | "image.undo" | "image.redo" | "image.revert" => {
            let rev = body.i64_field("revision");
            app.set_image_doc_revision(rev as i32);
            app.set_image_status(format!("Committed image revision r{rev}").into());
            true
        }
        "image.export" => {
            let fmt = body.str_field("format");
            let bytes = body.i64_field("bytes");
            app.set_image_status(format!("Exported {fmt} ({bytes} bytes)").into());
            true
        }
        "image.list" => true,
        _ => false,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn image_editor_ops_cover_magic_resize_gradients_curved_text_frames_luts_and_brush() {
        let mut brush = StrokeCollector::default();
        brush.push_normalized(0.2, 0.3);
        brush.push_normalized(1.5, -0.2);
        let mask_op = brush.commit_brush_mask_op("lyr_1", 18.0, false);
        assert_eq!(mask_op.str_field("op"), "mask.brush_stroke");
        assert_eq!(
            mask_op
                .get("args")
                .unwrap()
                .get("points")
                .unwrap()
                .as_array()
                .unwrap()
                .len(),
            2
        );

        let mut heal = StrokeCollector::default();
        heal.push_normalized(0.5, 0.5);
        assert_eq!(
            heal.commit_spot_heal_op("lyr_1", 12.0).str_field("op"),
            "layer.spot_heal"
        );

        assert_eq!(
            op_magic_resize(1080, 1920).str_field("op"),
            "canvas.magic_resize"
        );
        assert_eq!(
            op_curved_text("STUARTY", 45.0, "#ffffff").str_field("op"),
            "layer.add_text"
        );
        assert_eq!(
            op_gradient_fill("lyr_1", "linear", 90.0, "#5b5dea", "#15161c").str_field("op"),
            "layer.gradient_set"
        );
        assert_eq!(
            op_vector_frame("circle", 100.0, 100.0, 400.0, 400.0).str_field("op"),
            "layer.add_frame"
        );
        assert_eq!(
            op_lut_set("lyr_1", "sha256:lut", 0.75).str_field("op"),
            "layer.lut_set"
        );
    }
}
