use std::{cell::RefCell, rc::Rc, sync::mpsc::Sender};

use slint::{ComponentHandle, ModelRc, VecModel};

use crate::{ActivityRowView, AppWindow, Request, Route, json::Value};

use super::send_rpc;

#[derive(Default)]
struct HistoryState {
    project_id: String,
    actor_kind: String,
    domain: String,
    next_cursor: String,
}

pub fn load(
    app: &AppWindow,
    sender: &Sender<Request>,
    project_id: &str,
    actor_kind: &str,
    domain: &str,
    cursor: &str,
) {
    let mut fields = vec![("limit", Value::from(40))];
    if !project_id.is_empty() {
        fields.push(("project_id", Value::from(project_id)));
    }
    if !actor_kind.is_empty() && actor_kind != "all" {
        fields.push(("actor_kind", Value::from(actor_kind)));
    }
    if !domain.is_empty() && domain != "all" {
        fields.push(("domain", Value::from(domain)));
    }
    if !cursor.is_empty() {
        fields.push(("cursor", Value::from(cursor)));
    }
    let scope = if project_id.is_empty() {
        "Global workspace history".to_owned()
    } else {
        format!("Project history · {}", app.get_active_project().name)
    };
    app.set_history_scope(scope.into());
    send_rpc(app, sender, "activity.list", Value::object(fields));
}

pub fn clear(app: &AppWindow) {
    app.set_history_entries(ModelRc::default());
    app.set_history_has_more(false);
    app.set_history_scope("".into());
}

pub fn wire(app: &AppWindow, sender: &Sender<Request>) {
    let state = Rc::new(RefCell::new(HistoryState {
        actor_kind: "all".into(),
        domain: "all".into(),
        ..Default::default()
    }));

    let weak = app.as_weak();
    let send = sender.clone();
    let st = Rc::clone(&state);
    app.on_history_filter(move |actor, domain| {
        if let Some(app) = weak.upgrade() {
            let mut s = st.borrow_mut();
            s.actor_kind = actor.to_string();
            s.domain = domain.to_string();
            s.next_cursor.clear();
            load(&app, &send, &s.project_id, &s.actor_kind, &s.domain, "");
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    let st = Rc::clone(&state);
    app.on_history_load_more(move || {
        if let Some(app) = weak.upgrade() {
            let s = st.borrow();
            if !s.next_cursor.is_empty() {
                load(
                    &app,
                    &send,
                    &s.project_id,
                    &s.actor_kind,
                    &s.domain,
                    &s.next_cursor,
                );
            }
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    let st = Rc::clone(&state);
    app.on_history_open_project(move || {
        if let Some(app) = weak.upgrade() {
            let pid = app.get_active_project().id.to_string();
            let mut s = st.borrow_mut();
            s.project_id = pid.clone();
            s.next_cursor.clear();
            app.invoke_navigate(Route::History);
            load(&app, &send, &pid, &s.actor_kind, &s.domain, "");
        }
    });
}

pub fn apply(app: &AppWindow, method: &str, body: &Value) -> bool {
    if method != "activity.list" {
        return false;
    }
    let rows = body
        .get("entries")
        .and_then(Value::as_array)
        .map(|arr| {
            arr.iter()
                .map(|e| ActivityRowView {
                    id: e.str_field("id").into(),
                    at: e.str_field("at").into(),
                    actor_label: e.str_field("actor_label").into(),
                    actor_kind: e.str_field("actor_kind").into(),
                    domain: e.str_field("domain").into(),
                    action: e.str_field("action").into(),
                    project_name: e.str_field("project_name").into(),
                    subject_kind: e.str_field("subject_kind").into(),
                })
                .collect::<Vec<_>>()
        })
        .unwrap_or_default();
    let has_more = body
        .get("next_cursor")
        .and_then(Value::as_str)
        .is_some_and(|c| !c.is_empty());
    app.set_history_entries(ModelRc::new(VecModel::from(rows)));
    app.set_history_has_more(has_more);
    true
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::json;
    use slint::Model;
    use std::sync::mpsc;

    #[test]
    fn history_filters_by_actor_and_domain_and_renders_plain_text() {
        i_slint_backend_testing::init_no_event_loop();
        let app = AppWindow::new().unwrap();
        let (tx, rx) = mpsc::channel();
        wire(&app, &tx);

        app.invoke_history_filter("agent".into(), "writing".into());
        let req = rx.try_recv().unwrap();
        assert_eq!(req.fields[0], "activity.list");
        let sent = json::parse(&req.fields[1]).unwrap();
        assert_eq!(sent.str_field("actor_kind"), "agent");
        assert_eq!(sent.str_field("domain"), "writing");

        let reply = json::parse(
            r#"{"entries":[{"id":"1","at":"2026-12-04T12:00:00Z","actor_label":"<b>Agent</b>","actor_kind":"agent","domain":"writing","action":"text.write","project_name":"Launch","subject_kind":"text"}],"next_cursor":"abc"}"#,
        )
        .unwrap();
        assert!(apply(&app, "activity.list", &reply));
        assert_eq!(app.get_history_entries().row_count(), 1);
        assert_eq!(
            app.get_history_entries()
                .row_data(0)
                .unwrap()
                .actor_label
                .as_str(),
            "<b>Agent</b>"
        );
        assert!(app.get_history_has_more());
    }
}
