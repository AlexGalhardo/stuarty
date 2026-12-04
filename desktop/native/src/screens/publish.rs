//! Publishing Calendar (Month / Week / Day view, recurring slots, quiet days, .ics) (epic 132).

use std::sync::mpsc::Sender;

use slint::{ComponentHandle, ModelRc, SharedString, VecModel};

use crate::{AppWindow, Request, json::Value};

use super::send_rpc;

pub fn load(app: &AppWindow, sender: &Sender<Request>) {
    send_rpc(
        app,
        sender,
        "calendar.plan",
        Value::object(vec![
            ("from", Value::from("2026-12-01")),
            ("to", Value::from("2026-12-31")),
        ]),
    );
}

pub fn clear(app: &AppWindow) {
    app.set_publish_view_mode("month".into());
    app.set_publish_selected_day("".into());
    app.set_publish_entries(ModelRc::default());
    app.set_publish_status("".into());
}

pub fn wire(app: &AppWindow, sender: &Sender<Request>) {
    let weak = app.as_weak();
    let send = sender.clone();
    app.on_publish_set_view(move |mode, day| {
        if let Some(app) = weak.upgrade() {
            app.set_publish_view_mode(mode.clone());
            if !day.is_empty() {
                app.set_publish_selected_day(day.clone());
            }
            let (from, to) = if mode.as_str() == "day" && !day.is_empty() {
                (day.to_string(), day.to_string())
            } else {
                ("2026-12-01".to_owned(), "2026-12-31".to_owned())
            };
            send_rpc(
                &app,
                &send,
                "calendar.plan",
                Value::object(vec![("from", Value::from(from)), ("to", Value::from(to))]),
            );
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_publish_toggle_quiet_day(move |day, quiet| {
        if let Some(app) = weak.upgrade() {
            if day.trim().is_empty() {
                return;
            }
            send_rpc(
                &app,
                &send,
                "calendar.quiet_set",
                Value::object(vec![
                    ("date", Value::from(day.trim())),
                    ("quiet", Value::from(quiet)),
                ]),
            );
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_publish_export_ics(move || {
        if let Some(app) = weak.upgrade() {
            send_rpc(
                &app,
                &send,
                "calendar.export",
                Value::object(vec![
                    ("from", Value::from("2026-12-01")),
                    ("to", Value::from("2026-12-31")),
                ]),
            );
        }
    });
}

pub fn apply(app: &AppWindow, method: &str, body: &Value) -> bool {
    match method {
        "calendar.plan" => {
            let days = body
                .get("days")
                .and_then(Value::as_array)
                .map(|arr| {
                    arr.iter()
                        .map(|d| {
                            let date = d.str_field("date");
                            let note = d.str_field("note");
                            let quiet = if d.bool_field("quiet") {
                                " · Quiet"
                            } else {
                                ""
                            };
                            SharedString::from(format!("{date}{quiet} {note}").trim().to_owned())
                        })
                        .collect::<Vec<_>>()
                })
                .unwrap_or_default();
            app.set_publish_entries(ModelRc::new(VecModel::from(days)));
            true
        }
        "calendar.quiet_set" => {
            app.set_publish_status(format!("Updated quiet day: {}", body.str_field("date")).into());
            true
        }
        "calendar.export" => {
            app.set_publish_status("Exported .ics calendar feed".into());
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
    fn publish_switches_to_day_view_toggles_quiet_day_and_exports_ics() {
        i_slint_backend_testing::init_no_event_loop();
        let app = AppWindow::new().unwrap();
        let (tx, rx) = mpsc::channel();
        wire(&app, &tx);

        app.invoke_publish_set_view("day".into(), "2026-12-10".into());
        assert_eq!(app.get_publish_view_mode().as_str(), "day");
        let req = rx.try_recv().unwrap();
        assert_eq!(req.fields[0], "calendar.plan");
        let sent = crate::json::parse(&req.fields[1]).unwrap();
        assert_eq!(sent.str_field("from"), "2026-12-10");
        assert_eq!(sent.str_field("to"), "2026-12-10");

        app.set_busy(false);
        app.invoke_publish_toggle_quiet_day("2026-12-10".into(), true);
        let qreq = rx.try_recv().unwrap();
        assert_eq!(qreq.fields[0], "calendar.quiet_set");

        app.set_busy(false);
        app.invoke_publish_export_ics();
        let ics = rx.try_recv().unwrap();
        assert_eq!(ics.fields[0], "calendar.export");
    }
}
