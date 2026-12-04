use std::sync::mpsc::Sender;

use slint::{ComponentHandle, ModelRc, VecModel};

use crate::{AppWindow, Request, TextDocView, TextRevisionView, json::Value};

use super::send_rpc;

pub fn load_list(app: &AppWindow, sender: &Sender<Request>, kind: &str) {
    let mut fields = vec![("limit", Value::from(50))];
    let pid = app.get_active_project().id.to_string();
    if !pid.is_empty() {
        fields.push(("project_id", Value::from(pid)));
    }
    if !kind.is_empty() && kind != "all" {
        fields.push(("text_kind", Value::from(kind)));
    }
    send_rpc(app, sender, "text.list", Value::object(fields));
}

pub fn clear(app: &AppWindow) {
    app.set_writing_docs(ModelRc::default());
    app.set_selected_text_id("".into());
    app.set_writing_title("".into());
    app.set_writing_body("".into());
    app.set_writing_note("".into());
    app.set_writing_revisions(ModelRc::default());
}

pub fn wire(app: &AppWindow, sender: &Sender<Request>) {
    let weak = app.as_weak();
    let send = sender.clone();
    app.on_writing_filter(move |kind| {
        if let Some(app) = weak.upgrade() {
            load_list(&app, &send, &kind);
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_writing_select(move |project_id, item_id| {
        if let Some(app) = weak.upgrade() {
            app.set_selected_text_id(item_id.clone());
            let mut active = app.get_active_project();
            if active.id.is_empty() {
                active.id = project_id.clone();
                app.set_active_project(active);
            }
            send_rpc(
                &app,
                &send,
                "text.get",
                Value::object(vec![
                    ("project_id", Value::from(project_id.as_str())),
                    ("item_id", Value::from(item_id.as_str())),
                ]),
            );
        }
    });

    let weak = app.as_weak();
    app.on_writing_new(move || {
        if let Some(app) = weak.upgrade() {
            app.set_selected_text_id("".into());
            app.set_writing_title("".into());
            app.set_writing_body("".into());
            app.set_writing_note("".into());
            app.set_writing_revisions(ModelRc::default());
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_writing_save(move |title, kind, body| {
        if let Some(app) = weak.upgrade() {
            let project_id = app.get_active_project().id.to_string();
            let item_id = app.get_selected_text_id().to_string();
            let mut fields = vec![
                ("project_id", Value::from(project_id)),
                ("text", Value::from(body.as_str())),
            ];
            if item_id.is_empty() {
                fields.push(("title", Value::from(title.trim())));
                fields.push(("text_kind", Value::from(kind.as_str())));
            } else {
                fields.push(("item_id", Value::from(item_id)));
            }
            send_rpc(&app, &send, "text.write", Value::object(fields));
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_writing_revert(move |rev| {
        if let Some(app) = weak.upgrade() {
            send_rpc(
                &app,
                &send,
                "text.revert",
                Value::object(vec![
                    (
                        "project_id",
                        Value::from(app.get_active_project().id.as_str()),
                    ),
                    ("item_id", Value::from(app.get_selected_text_id().as_str())),
                    ("revision", Value::from(rev)),
                ]),
            );
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_writing_check_post(move || {
        if let Some(app) = weak.upgrade() {
            send_rpc(
                &app,
                &send,
                "post.check",
                Value::object(vec![
                    (
                        "project_id",
                        Value::from(app.get_active_project().id.as_str()),
                    ),
                    ("item_id", Value::from(app.get_selected_text_id().as_str())),
                ]),
            );
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_writing_request_draft(move |instruction| {
        if let Some(app) = weak.upgrade() {
            send_rpc(
                &app,
                &send,
                "text.draft",
                Value::object(vec![
                    (
                        "project_id",
                        Value::from(app.get_active_project().id.as_str()),
                    ),
                    ("item_id", Value::from(app.get_selected_text_id().as_str())),
                    ("instruction", Value::from(instruction.trim())),
                ]),
            );
        }
    });
}

pub fn apply(app: &AppWindow, sender: &Sender<Request>, method: &str, body: &Value) -> bool {
    match method {
        "text.list" => {
            let rows = body
                .get("texts")
                .and_then(Value::as_array)
                .map(|arr| {
                    arr.iter()
                        .map(|t| TextDocView {
                            id: t.str_field("id").into(),
                            project_id: t.str_field("project_id").into(),
                            project_name: t.str_field("project_name").into(),
                            title: t.str_field("title").into(),
                            text_kind: t.str_field("text_kind").into(),
                            words: t.i64_field("words") as i32,
                            reading_minutes: t.i64_field("reading_minutes") as i32,
                            revision: t.i64_field("revision") as i32,
                            updated_at: t.str_field("updated_at").into(),
                        })
                        .collect::<Vec<_>>()
                })
                .unwrap_or_default();
            app.set_writing_docs(ModelRc::new(VecModel::from(rows)));
            true
        }
        "text.get" => {
            if let Some(item) = body.get("item") {
                app.set_selected_text_id(item.str_field("id").into());
                app.set_writing_title(item.str_field("title").into());
                app.set_writing_kind(item.str_field("text_kind").into());
            }
            app.set_writing_body(body.str_field("body").into());
            send_rpc(
                app,
                sender,
                "text.revisions",
                Value::object(vec![
                    ("project_id", Value::from(body.str_field("project_id"))),
                    ("item_id", Value::from(app.get_selected_text_id().as_str())),
                ]),
            );
            true
        }
        "text.write" | "text.revert" => {
            if let Some(item) = body.get("item") {
                app.set_selected_text_id(item.str_field("id").into());
                app.set_writing_title(item.str_field("title").into());
            }
            app.set_writing_note(body.str_field("text").into());
            load_list(app, sender, "");
            true
        }
        "text.revisions" => {
            let rows = body
                .get("revisions")
                .and_then(Value::as_array)
                .map(|arr| {
                    arr.iter()
                        .map(|r| TextRevisionView {
                            revision: r.i64_field("revision") as i32,
                            actor: r.str_field("actor").into(),
                            source: r.str_field("source").into(),
                            created_at: r.str_field("created_at").into(),
                        })
                        .collect::<Vec<_>>()
                })
                .unwrap_or_default();
            app.set_writing_revisions(ModelRc::new(VecModel::from(rows)));
            true
        }
        "post.check" => {
            app.set_writing_note(body.str_field("text").into());
            true
        }
        "text.draft" => {
            let state = body.str_field("state");
            app.set_writing_note(format!("AI draft job: {state}").into());
            true
        }
        _ => false,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{ProjectSummary, json};
    use slint::Model;
    use std::sync::mpsc;

    #[test]
    fn writing_creates_saves_and_lists_revisions() {
        i_slint_backend_testing::init_no_event_loop();
        let app = AppWindow::new().unwrap();
        let (tx, rx) = mpsc::channel();
        wire(&app, &tx);
        app.set_active_project(ProjectSummary {
            id: "p1".into(),
            name: "Launch".into(),
            ..Default::default()
        });

        app.invoke_writing_save("Hook".into(), "script".into(), "Hello creators!".into());
        let req = rx.try_recv().unwrap();
        assert_eq!(req.fields[0], "text.write");
        let sent = json::parse(&req.fields[1]).unwrap();
        assert_eq!(sent.str_field("title"), "Hook");
        assert_eq!(sent.str_field("text_kind"), "script");

        let revs = json::parse(
            r#"{"revisions":[{"revision":2,"actor":"local:ui","source":"write","created_at":"2026-12-04T10:00:00Z"},{"revision":1,"actor":"local:ui","source":"created","created_at":"2026-12-04T09:00:00Z"}]}"#,
        )
        .unwrap();
        assert!(apply(&app, &tx, "text.revisions", &revs));
        assert_eq!(app.get_writing_revisions().row_count(), 2);
    }
}
