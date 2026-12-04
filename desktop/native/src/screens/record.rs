//! Screen Recording studio and native `WDA_EXCLUDEFROMCAPTURE` Teleprompter (epic 132).

use std::sync::mpsc::Sender;

use slint::{ComponentHandle, ModelRc, SharedString, VecModel};

use crate::{AppWindow, Request, json::Value};

use super::send_rpc;

/// Win32 `WDA_EXCLUDEFROMCAPTURE` constant (Windows 10 2004+).
pub const WDA_EXCLUDEFROMCAPTURE: u32 = 0x0000_0011;

#[cfg(windows)]
#[link(name = "user32")]
unsafe extern "system" {
    fn SetWindowDisplayAffinity(hwnd: isize, dw_affinity: u32) -> i32;
}

/// Applies `SetWindowDisplayAffinity(WDA_EXCLUDEFROMCAPTURE)` to a native Windows HWND
/// so the always-on-top Teleprompter window is invisible to screen capture.
#[allow(dead_code)]
pub fn exclude_teleprompter_from_capture(hwnd: isize) -> Result<bool, String> {
    if hwnd == 0 {
        return Err("teleprompter HWND is null".into());
    }
    #[cfg(windows)]
    {
        // SAFETY: `hwnd` is a non-null native window handle owned by this process;
        // `SetWindowDisplayAffinity` validates the handle and returns 0 on failure.
        let ok = unsafe { SetWindowDisplayAffinity(hwnd, WDA_EXCLUDEFROMCAPTURE) };
        Ok(ok != 0)
    }
    #[cfg(not(windows))]
    {
        let _ = hwnd;
        Ok(false)
    }
}

pub fn build_recording_start(format: &str, source_id: &str, project_id: &str) -> Value {
    let mut fields = vec![
        ("format", Value::from(format)),
        ("source_id", Value::from(source_id)),
    ];
    if !project_id.is_empty() {
        fields.push(("project_id", Value::from(project_id)));
    }
    Value::object(fields)
}

pub fn build_recording_move_to_project(recording_id: &str, project_id: &str) -> Value {
    Value::object(vec![
        ("recording_id", Value::from(recording_id)),
        ("project_id", Value::from(project_id)),
    ])
}

pub fn load(app: &AppWindow, sender: &Sender<Request>) {
    send_rpc(app, sender, "recording.sources", Value::object(vec![]));
}

pub fn clear(app: &AppWindow) {
    app.set_recording_active(false);
    app.set_recording_id("".into());
    app.set_recording_status("".into());
    app.set_recording_sources(ModelRc::default());
    app.set_teleprompter_open(false);
}

pub fn wire(app: &AppWindow, sender: &Sender<Request>) {
    let weak = app.as_weak();
    let send = sender.clone();
    app.on_record_start(move |format, source| {
        if let Some(app) = weak.upgrade() {
            let pid = app.get_active_project().id.to_string();
            send_rpc(
                &app,
                &send,
                "recording.start",
                build_recording_start(&format, &source, &pid),
            );
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_record_stop(move || {
        if let Some(app) = weak.upgrade() {
            let rid = app.get_recording_id().to_string();
            if !rid.is_empty() {
                send_rpc(
                    &app,
                    &send,
                    "recording.stop",
                    Value::object(vec![("recording_id", Value::from(rid))]),
                );
            }
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_record_attach_project(move |project_id| {
        if let Some(app) = weak.upgrade() {
            let rid = app.get_recording_id().to_string();
            if !rid.is_empty() && !project_id.trim().is_empty() {
                send_rpc(
                    &app,
                    &send,
                    "recording.confirm",
                    build_recording_move_to_project(&rid, project_id.trim()),
                );
            }
        }
    });
}

pub fn apply(app: &AppWindow, method: &str, body: &Value) -> bool {
    match method {
        "recording.sources" => {
            let sources = body
                .get("sources")
                .and_then(Value::as_array)
                .map(|arr| {
                    arr.iter()
                        .map(|s| SharedString::from(s.str_field("name")))
                        .collect::<Vec<_>>()
                })
                .unwrap_or_default();
            app.set_recording_sources(ModelRc::new(VecModel::from(sources)));
            true
        }
        "recording.start" => {
            app.set_recording_active(true);
            app.set_recording_id(body.str_field("id").into());
            app.set_recording_status("Recording active".into());
            true
        }
        "recording.stop" | "recording.cancel" => {
            app.set_recording_active(false);
            app.set_recording_status(format!("Recording: {}", body.str_field("state")).into());
            true
        }
        "recording.confirm" => {
            app.set_recording_status("Attached to project".into());
            true
        }
        _ => false,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::mpsc;

    #[test]
    fn record_builds_format_start_attach_and_validates_teleprompter_exclusion() {
        i_slint_backend_testing::init_no_event_loop();
        let app = AppWindow::new().unwrap();
        let (tx, rx) = mpsc::channel();
        wire(&app, &tx);

        app.invoke_record_start("9:16".into(), "display:0".into());
        let req = rx.try_recv().unwrap();
        assert_eq!(req.fields[0], "recording.start");
        let sent = crate::json::parse(&req.fields[1]).unwrap();
        assert_eq!(sent.str_field("format"), "9:16");
        assert_eq!(sent.str_field("source_id"), "display:0");

        let mv = build_recording_move_to_project("rec_1", "prj_1");
        assert_eq!(mv.str_field("project_id"), "prj_1");

        // Null HWND must fail cleanly instead of panicking or issuing an invalid call.
        assert!(exclude_teleprompter_from_capture(0).is_err());
        assert_eq!(WDA_EXCLUDEFROMCAPTURE, 0x11);
    }
}
