//! Native Settings & footer wiring for tray/background service and signed auto-updater (epic 133).

use std::sync::mpsc::Sender;

use slint::ComponentHandle;

use crate::{
    AppWindow, Request,
    json::Value,
    screens::send_rpc,
    tray::TrayController,
    updater::{UpdateStatus, UpdaterController},
};

pub fn load(app: &AppWindow, sender: &Sender<Request>) {
    send_rpc(app, sender, "desktop.service_get", Value::object(vec![]));
}

pub fn wire(app: &AppWindow, sender: &Sender<Request>) {
    let weak = app.as_weak();
    let send = sender.clone();
    app.on_service_save_settings(move |keep_running, start_at_sign_in| {
        if let Some(app) = weak.upgrade() {
            let mut tray = TrayController::new();
            tray.apply_settings(keep_running, start_at_sign_in);
            app.set_service_keep_running(tray.keep_running);
            app.set_service_start_at_sign_in(tray.start_at_sign_in);
            send_rpc(
                &app,
                &send,
                "desktop.service_set",
                Value::object(vec![
                    ("keep_running", Value::Bool(tray.keep_running)),
                    ("start_at_sign_in", Value::Bool(tray.start_at_sign_in)),
                    ("asked", Value::Bool(true)),
                ]),
            );
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_updater_check(move || {
        if let Some(app) = weak.upgrade() {
            let mut up = UpdaterController::new(app.get_app_version().as_str());
            up.auto_check = app.get_updater_auto_check();
            up.begin_check();
            app.set_updater_status("Checking for signed updates...".into());
            send_rpc(
                &app,
                &send,
                "desktop.update_check",
                Value::object(vec![("auto_check", Value::Bool(up.auto_check))]),
            );
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_updater_toggle_auto(move |enabled| {
        if let Some(app) = weak.upgrade() {
            app.set_updater_auto_check(enabled);
            send_rpc(
                &app,
                &send,
                "desktop.update_status",
                Value::object(vec![("auto_check", Value::Bool(enabled))]),
            );
        }
    });
}

pub fn clear(app: &AppWindow) {
    app.set_service_keep_running(false);
    app.set_service_start_at_sign_in(false);
    app.set_updater_status("".into());
}

pub fn apply(app: &AppWindow, method: &str, body: &Value) -> bool {
    match method {
        "desktop.service_get" | "desktop.service_set" => {
            let keep = body
                .get("keep_running")
                .and_then(Value::as_bool)
                .unwrap_or(false);
            let start = body
                .get("start_at_sign_in")
                .and_then(Value::as_bool)
                .unwrap_or(false);
            let mut tray = TrayController::new();
            tray.apply_settings(keep, start);
            app.set_service_keep_running(tray.keep_running);
            app.set_service_start_at_sign_in(tray.start_at_sign_in);
            true
        }
        "desktop.update_status" | "desktop.update_check" => {
            let version = body.str_field("version");
            if !version.is_empty() {
                app.set_app_version(version.as_str().into());
            }
            let state = body.str_field("state");
            let available = body.str_field("available");
            let notes = body.str_field("notes");
            let mut up = UpdaterController::new(&version);
            up.auto_check = body
                .get("auto_check")
                .and_then(Value::as_bool)
                .unwrap_or(app.get_updater_auto_check());
            app.set_updater_auto_check(up.auto_check);
            if state != "idle" {
                up.apply_check_result(&state, &available, &notes);
            }
            let label = match up.status {
                UpdateStatus::Idle => format!("v{} (up to date)", up.current_version),
                UpdateStatus::Checking => "Checking...".into(),
                UpdateStatus::UpToDate => format!("v{} — Up to date", up.current_version),
                UpdateStatus::NotConfigured => {
                    format!("v{} — Local build (no update feed)", up.current_version)
                }
                UpdateStatus::Available { version, .. } => {
                    format!("Update available: v{version}")
                }
                UpdateStatus::Downloading { .. } => {
                    format!("Downloading ({}%)", up.progress_percent())
                }
                UpdateStatus::ReadyToRestart { version } => {
                    format!("v{version} staged — Restart to apply")
                }
                UpdateStatus::RolledBack {
                    previous_version, ..
                } => format!("Rolled back to v{previous_version}"),
                UpdateStatus::Failed(msg) => format!("Update check failed: {msg}"),
            };
            app.set_updater_status(label.into());
            true
        }
        _ => false,
    }
}
