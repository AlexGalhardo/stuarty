//! Connections (AI/Social/Drive/Figma/MCPs), Webhooks, Local Models (consent-gated) and API Keys (epic 132).

use std::sync::mpsc::Sender;

use slint::{ComponentHandle, ModelRc, SharedString, VecModel};

use crate::{AppWindow, Request, json::Value};

use super::send_rpc;

pub fn load(app: &AppWindow, sender: &Sender<Request>) {
    send_rpc(app, sender, "connection.list", Value::object(vec![]));
}

pub fn clear(app: &AppWindow) {
    app.set_connections_list(ModelRc::default());
    app.set_local_models_list(ModelRc::default());
    app.set_local_models_consent(false);
    app.set_api_keys_list(ModelRc::default());
    app.set_one_time_api_key("".into());
}

pub fn wire(app: &AppWindow, sender: &Sender<Request>) {
    let weak = app.as_weak();
    let send = sender.clone();
    app.on_connect_refresh_local_models(move || {
        if let Some(app) = weak.upgrade() {
            send_rpc(&app, &send, "tools.status", Value::object(vec![]));
        }
    });

    // Security invariant (SDD-007 T-314): zero download requests before explicit person consent.
    let weak = app.as_weak();
    let send = sender.clone();
    app.on_connect_install_local_model(move |tool_id| {
        if let Some(app) = weak.upgrade() {
            if !app.get_local_models_consent() {
                app.set_error_message(
                    "Explicit consent is required before downloading local models.".into(),
                );
                return;
            }
            send_rpc(
                &app,
                &send,
                "tools.install",
                Value::object(vec![
                    ("tool", Value::from(tool_id.as_str())),
                    ("consent", Value::from(true)),
                ]),
            );
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_connect_create_api_key(move |name| {
        if let Some(app) = weak.upgrade() {
            if name.trim().is_empty() {
                return;
            }
            send_rpc(
                &app,
                &send,
                "key.create",
                Value::object(vec![
                    ("name", Value::from(name.trim())),
                    ("scopes", Value::Array(vec![Value::from("read")])),
                ]),
            );
        }
    });

    let weak = app.as_weak();
    app.on_connect_clear_one_time_key(move || {
        if let Some(app) = weak.upgrade() {
            app.set_one_time_api_key("".into());
        }
    });
}

pub fn apply(app: &AppWindow, sender: &Sender<Request>, method: &str, body: &Value) -> bool {
    match method {
        "connection.list" => {
            let rows = body
                .get("connections")
                .and_then(Value::as_array)
                .map(|arr| {
                    arr.iter()
                        .map(|c| {
                            SharedString::from(format!(
                                "{} · {} · {}",
                                c.str_field("name"),
                                c.str_field("kind"),
                                c.str_field("state")
                            ))
                        })
                        .collect::<Vec<_>>()
                })
                .unwrap_or_default();
            app.set_connections_list(ModelRc::new(VecModel::from(rows)));
            send_rpc(app, sender, "key.list", Value::object(vec![]));
            true
        }
        "tools.status" => {
            let text = body.str_field("text");
            let items = if text.is_empty() {
                vec![SharedString::from(
                    "Local tools checked (0 downloads initiated)",
                )]
            } else {
                vec![SharedString::from(text)]
            };
            app.set_local_models_list(ModelRc::new(VecModel::from(items)));
            true
        }
        "key.list" => {
            let rows = body
                .get("keys")
                .and_then(Value::as_array)
                .map(|arr| {
                    arr.iter()
                        .map(|k| {
                            SharedString::from(format!(
                                "{} ({})",
                                k.str_field("name"),
                                k.str_field("prefix")
                            ))
                        })
                        .collect::<Vec<_>>()
                })
                .unwrap_or_default();
            app.set_api_keys_list(ModelRc::new(VecModel::from(rows)));
            true
        }
        "key.create" => {
            // One-time display only; never persisted in UI after dismissal.
            app.set_one_time_api_key(body.str_field("secret").into());
            send_rpc(app, sender, "key.list", Value::object(vec![]));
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
    fn connect_blocks_local_model_install_without_consent_and_shows_api_key_once() {
        i_slint_backend_testing::init_no_event_loop();
        let app = AppWindow::new().unwrap();
        let (tx, rx) = mpsc::channel();
        wire(&app, &tx);

        // 0 requests before explicit consent.
        app.set_local_models_consent(false);
        app.invoke_connect_install_local_model("whisper".into());
        assert!(rx.try_recv().is_err());
        assert!(!app.get_error_message().is_empty());

        // With consent, install dispatches.
        app.set_local_models_consent(true);
        app.invoke_connect_install_local_model("whisper".into());
        let req = rx.try_recv().unwrap();
        assert_eq!(req.fields[0], "tools.install");

        // API key secret shown once and cleared on dismiss.
        let reply = crate::json::parse(r#"{"secret":"stuarty_secret_once"}"#).unwrap();
        app.set_busy(false);
        assert!(apply(&app, &tx, "key.create", &reply));
        assert_eq!(app.get_one_time_api_key().as_str(), "stuarty_secret_once");
        app.invoke_connect_clear_one_time_key();
        assert!(app.get_one_time_api_key().is_empty());
    }
}
