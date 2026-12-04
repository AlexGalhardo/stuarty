//! Agent Chat dock and bottom Scene Bar (hosted ACP & provider chat, Allow/Deny permissions).

use std::sync::mpsc::Sender;

use slint::{ComponentHandle, ModelRc, SharedString, VecModel};

use crate::{AppWindow, Request, json::Value};

use super::send_rpc;

pub fn frame_untrusted_agent_text(actor: &str, body: &str) -> String {
    format!("[Untrusted · {actor}] {body}")
}

pub fn load(app: &AppWindow, sender: &Sender<Request>) {
    send_rpc(app, sender, "chat.sessions", Value::object(vec![]));
}

pub fn clear(app: &AppWindow) {
    app.set_chat_session_id("".into());
    app.set_chat_messages(ModelRc::default());
    app.set_chat_pending_permission("".into());
    app.set_scene_bar_status("Idle".into());
}

pub fn wire(app: &AppWindow, sender: &Sender<Request>) {
    let weak = app.as_weak();
    let send = sender.clone();
    app.on_chat_send(move |prompt| {
        if let Some(app) = weak.upgrade() {
            let trimmed = prompt.trim();
            if trimmed.is_empty() {
                return;
            }
            let sid = app.get_chat_session_id().to_string();
            if sid.is_empty() {
                send_rpc(
                    &app,
                    &send,
                    "chat.start",
                    Value::object(vec![("message", Value::from(trimmed))]),
                );
            } else {
                send_rpc(
                    &app,
                    &send,
                    "chat.send",
                    Value::object(vec![
                        ("session_id", Value::from(sid)),
                        ("message", Value::from(trimmed)),
                    ]),
                );
            }
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_chat_answer_permission(move |allow| {
        if let Some(app) = weak.upgrade() {
            let sid = app.get_chat_session_id().to_string();
            let req_id = app.get_chat_pending_permission().to_string();
            if !sid.is_empty() && !req_id.is_empty() {
                send_rpc(
                    &app,
                    &send,
                    "chat.permission",
                    Value::object(vec![
                        ("session_id", Value::from(sid)),
                        ("request_id", Value::from(req_id)),
                        ("allow", Value::from(allow)),
                    ]),
                );
                app.set_chat_pending_permission("".into());
            }
        }
    });
}

pub fn apply(app: &AppWindow, method: &str, body: &Value) -> bool {
    match method {
        "chat.sessions" => {
            if let Some(first) = body
                .get("sessions")
                .and_then(Value::as_array)
                .and_then(|arr| arr.first())
            {
                app.set_chat_session_id(first.str_field("id").into());
                app.set_scene_bar_status(format!("Agent: {}", first.str_field("state")).into());
            }
            true
        }
        "chat.start" | "chat.send" | "chat.permission" => {
            let id = body.str_field("id");
            if !id.is_empty() {
                app.set_chat_session_id(id.into());
            }
            let state = body.str_field("state");
            app.set_scene_bar_status(format!("Agent: {state}").into());
            let mut lines = Vec::new();
            if let Some(turns) = body.get("messages").and_then(Value::as_array) {
                for t in turns {
                    lines.push(SharedString::from(frame_untrusted_agent_text(
                        &t.str_field("role"),
                        &t.str_field("text"),
                    )));
                }
            }
            app.set_chat_messages(ModelRc::new(VecModel::from(lines)));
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
    fn chat_frames_untrusted_output_and_enforces_allow_deny_permissions() {
        i_slint_backend_testing::init_no_event_loop();
        let app = AppWindow::new().unwrap();
        let (tx, rx) = mpsc::channel();
        wire(&app, &tx);

        let framed = frame_untrusted_agent_text("agent", "<script>alert(1)</script>");
        assert!(framed.starts_with("[Untrusted · agent]"));
        assert!(framed.contains("<script>alert(1)</script>"));

        app.set_chat_session_id("sess_1".into());
        app.set_chat_pending_permission("perm_9".into());
        app.invoke_chat_answer_permission(false);

        let req = rx.try_recv().unwrap();
        assert_eq!(req.fields[0], "chat.permission");
        let sent = crate::json::parse(&req.fields[1]).unwrap();
        assert!(!sent.bool_field("allow"));
        assert_eq!(sent.str_field("request_id"), "perm_9");
        assert!(app.get_chat_pending_permission().is_empty());
    }
}
