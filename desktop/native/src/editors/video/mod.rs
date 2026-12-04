pub mod history;
pub mod inspector;
pub mod keymap;
pub mod preview;
pub mod timeline;

use std::sync::mpsc::Sender;

use slint::{ComponentHandle, ModelRc, SharedString, VecModel};

use crate::{AppWindow, Request, VideoClipView, VideoRevisionView, json::Value, screens::send_rpc};

pub fn load(app: &AppWindow, sender: &Sender<Request>) {
    send_rpc(
        app,
        sender,
        "video.export_presets",
        Value::object(vec![("codecs", Value::from(true))]),
    );
}

pub fn clear(app: &AppWindow) {
    app.set_video_project_id("".into());
    app.set_video_title("".into());
    app.set_video_revision(0);
    app.set_video_clips(ModelRc::default());
    app.set_video_revisions(ModelRc::default());
    app.set_video_checkpoints(ModelRc::default());
    app.set_video_presets(ModelRc::default());
    app.set_video_status("".into());
}

pub fn wire(app: &AppWindow, sender: &Sender<Request>) {
    let weak = app.as_weak();
    let send = sender.clone();
    app.on_video_new_standalone(move |name, preset| {
        if let Some(app) = weak.upgrade() {
            send_rpc(
                &app,
                &send,
                "video.standalone_create",
                Value::object(vec![
                    ("name", Value::from(name.trim())),
                    ("preset", Value::from(preset.as_str())),
                    ("fps", Value::from("30")),
                ]),
            );
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_video_undo(move || {
        if let Some(app) = weak.upgrade() {
            let pid = app.get_video_project_id().to_string();
            if !pid.is_empty() {
                send_rpc(
                    &app,
                    &send,
                    "video.undo",
                    Value::object(vec![("project_id", Value::from(pid))]),
                );
            }
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_video_redo(move || {
        if let Some(app) = weak.upgrade() {
            let pid = app.get_video_project_id().to_string();
            if !pid.is_empty() {
                send_rpc(
                    &app,
                    &send,
                    "video.redo",
                    Value::object(vec![("project_id", Value::from(pid))]),
                );
            }
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_video_add_text_track(move || {
        if let Some(app) = weak.upgrade() {
            let pid = app.get_video_project_id().to_string();
            if pid.is_empty() {
                return;
            }
            send_rpc(
                &app,
                &send,
                "video.edit",
                Value::object(vec![
                    ("project_id", Value::from(pid)),
                    ("base_revision", Value::from(app.get_video_revision())),
                    (
                        "operations",
                        Value::Array(vec![Value::object(vec![
                            ("op", Value::from("track.add")),
                            (
                                "args",
                                Value::object(vec![
                                    ("kind", Value::from("visual")),
                                    ("name", Value::from("Captions")),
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
    app.on_video_create_checkpoint(move |name| {
        if let Some(app) = weak.upgrade() {
            let pid = app.get_video_project_id().to_string();
            if !pid.is_empty() && !name.trim().is_empty() {
                send_rpc(
                    &app,
                    &send,
                    "video.checkpoint_create",
                    Value::object(vec![
                        ("project_id", Value::from(pid)),
                        ("name", Value::from(name.trim())),
                    ]),
                );
            }
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_video_revert_checkpoint(move |name| {
        if let Some(app) = weak.upgrade() {
            let pid = app.get_video_project_id().to_string();
            if !pid.is_empty() && !name.trim().is_empty() {
                send_rpc(
                    &app,
                    &send,
                    "video.history_revert",
                    Value::object(vec![
                        ("project_id", Value::from(pid)),
                        ("checkpoint", Value::from(name.trim())),
                    ]),
                );
            }
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_video_promote_project(move |name| {
        if let Some(app) = weak.upgrade() {
            let pid = app.get_video_project_id().to_string();
            if pid.is_empty() || name.trim().is_empty() {
                return;
            }
            send_rpc(
                &app,
                &send,
                "video.standalone_promote",
                Value::object(vec![
                    ("project_id", Value::from(pid)),
                    ("name", Value::from(name.trim())),
                    (
                        "description",
                        Value::from("Promoted from native standalone video editor."),
                    ),
                    ("kind", Value::from("video")),
                    (
                        "goal",
                        Value::object(vec![
                            ("specific", Value::from("Deliver edited video")),
                            ("measurable", Value::from("Final exported MP4")),
                            (
                                "achievable",
                                Value::from("Edited in Stuarty native desktop"),
                            ),
                            ("relevant", Value::from("Creator publication")),
                            ("time_bound", Value::from("Scheduled release")),
                            ("due", Value::from("2027-12-31")),
                        ]),
                    ),
                ]),
            );
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_video_export_start(move |preset| {
        if let Some(app) = weak.upgrade() {
            let pid = app.get_video_project_id().to_string();
            if pid.is_empty() {
                return;
            }
            send_rpc(
                &app,
                &send,
                "job.start",
                Value::object(vec![
                    ("project_id", Value::from(pid)),
                    ("kind", Value::from("export")),
                    (
                        "args",
                        Value::object(vec![("preset", Value::from(preset.as_str()))]),
                    ),
                ]),
            );
        }
    });
}

pub fn apply(app: &AppWindow, sender: &Sender<Request>, method: &str, body: &Value) -> bool {
    match method {
        "video.standalone_create" => {
            let pid = body.str_field("project_id");
            app.set_video_project_id(pid.clone().into());
            app.set_video_title(body.str_field("name").into());
            app.set_video_revision(body.i64_field("revision") as i32);
            app.set_video_status(
                format!("Standalone ready · r{}", body.i64_field("revision")).into(),
            );
            app.set_video_clips(ModelRc::new(VecModel::from(vec![VideoClipView {
                id: "track-v1".into(),
                track: "V1".into(),
                label: body.str_field("name").into(),
                range: "00:00 → 00:10".into(),
            }])));
            send_rpc(
                app,
                sender,
                "video.history_list",
                Value::object(vec![("project_id", Value::from(pid))]),
            );
            true
        }
        "video.edit" | "video.undo" | "video.redo" | "video.history_revert" => {
            let rev = body.i64_field("revision");
            app.set_video_revision(rev as i32);
            app.set_video_status(format!("Committed revision r{rev}").into());
            let pid = app.get_video_project_id().to_string();
            if !pid.is_empty() {
                send_rpc(
                    app,
                    sender,
                    "video.history_list",
                    Value::object(vec![("project_id", Value::from(pid))]),
                );
            }
            true
        }
        "video.history_list" => {
            let rows = history::parse_revisions(body)
                .into_iter()
                .map(|r| VideoRevisionView {
                    revision: r.revision as i32,
                    kind: r.kind.into(),
                    actor: r.actor.into(),
                    summary: r.summary.into(),
                })
                .collect::<Vec<_>>();
            app.set_video_revisions(ModelRc::new(VecModel::from(rows)));
            true
        }
        "video.checkpoint_create" => {
            let pid = app.get_video_project_id().to_string();
            send_rpc(
                app,
                sender,
                "video.checkpoint_list",
                Value::object(vec![("project_id", Value::from(pid))]),
            );
            true
        }
        "video.checkpoint_list" => {
            let names: Vec<SharedString> = history::parse_checkpoints(body)
                .into_iter()
                .map(|c| SharedString::from(format!("{} (r{})", c.name, c.revision)))
                .collect();
            app.set_video_checkpoints(ModelRc::new(VecModel::from(names)));
            true
        }
        "video.export_presets" => {
            let presets = body
                .get("presets")
                .and_then(Value::as_array)
                .map(|arr| {
                    arr.iter()
                        .map(|p| SharedString::from(p.str_field("id")))
                        .collect::<Vec<_>>()
                })
                .unwrap_or_default();
            app.set_video_presets(ModelRc::new(VecModel::from(presets)));
            true
        }
        "video.standalone_promote" => {
            app.set_video_title(body.str_field("name").into());
            app.set_video_status("Promoted to project".into());
            true
        }
        "job.start" => {
            app.set_video_status(format!("Export job: {}", body.str_field("state")).into());
            true
        }
        _ => false,
    }
}
