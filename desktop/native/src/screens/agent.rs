//! Skills (curated + third-party provenance), Prompts and Memory screens (epic 132).

use std::sync::mpsc::Sender;

use slint::{ComponentHandle, ModelRc, SharedString, VecModel};

use crate::{AppWindow, Request, json::Value};

use super::send_rpc;

pub fn load(app: &AppWindow, sender: &Sender<Request>) {
    send_rpc(app, sender, "skill.list", Value::object(vec![]));
}

pub fn clear(app: &AppWindow) {
    app.set_agent_skills(ModelRc::default());
    app.set_agent_prompts(ModelRc::default());
    app.set_agent_memories(ModelRc::default());
}

pub fn wire(app: &AppWindow, sender: &Sender<Request>) {
    let weak = app.as_weak();
    let send = sender.clone();
    app.on_agent_refresh_tab(move |tab| {
        if let Some(app) = weak.upgrade() {
            let method = match tab.as_str() {
                "prompts" => "prompt.list",
                "memory" => "memory.list",
                _ => "skill.list",
            };
            send_rpc(&app, &send, method, Value::object(vec![]));
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_agent_save_memory(move |title, body| {
        if let Some(app) = weak.upgrade() {
            if title.trim().is_empty() {
                return;
            }
            send_rpc(
                &app,
                &send,
                "memory.write",
                Value::object(vec![
                    ("description", Value::from(title.trim())),
                    ("body", Value::from(body.as_str())),
                ]),
            );
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_agent_review_skill(move |name| {
        if let Some(app) = weak.upgrade() {
            send_rpc(
                &app,
                &send,
                "skill.mark_reviewed",
                Value::object(vec![("name", Value::from(name.as_str()))]),
            );
        }
    });
}

pub fn apply(app: &AppWindow, sender: &Sender<Request>, method: &str, body: &Value) -> bool {
    match method {
        "skill.list" => {
            let items = parse_library_entries(body, "skill");
            app.set_agent_skills(ModelRc::new(VecModel::from(items)));
            true
        }
        "prompt.list" => {
            let items = parse_library_entries(body, "prompt");
            app.set_agent_prompts(ModelRc::new(VecModel::from(items)));
            true
        }
        "memory.list" => {
            let items = parse_library_entries(body, "memory");
            app.set_agent_memories(ModelRc::new(VecModel::from(items)));
            true
        }
        "memory.write" => {
            send_rpc(app, sender, "memory.list", Value::object(vec![]));
            true
        }
        "skill.mark_reviewed" => {
            send_rpc(app, sender, "skill.list", Value::object(vec![]));
            true
        }
        _ => false,
    }
}

fn parse_library_entries(body: &Value, fallback_kind: &str) -> Vec<SharedString> {
    body.get("entries")
        .and_then(Value::as_array)
        .map(|arr| {
            arr.iter()
                .map(|e| {
                    let title = e.str_field("title");
                    let name = e.str_field("name");
                    let provenance = e.str_field("provenance");
                    let label = if title.is_empty() { name } else { title };
                    let tag = if provenance.is_empty() {
                        fallback_kind.to_owned()
                    } else {
                        provenance
                    };
                    SharedString::from(format!("{label} · [{tag}]"))
                })
                .collect()
        })
        .unwrap_or_default()
}

#[cfg(test)]
mod tests {
    use super::*;
    use slint::Model;
    use std::sync::mpsc;

    #[test]
    fn agent_library_displays_skill_provenance_and_saves_memory() {
        i_slint_backend_testing::init_no_event_loop();
        let app = AppWindow::new().unwrap();
        let (tx, rx) = mpsc::channel();
        wire(&app, &tx);

        let list = crate::json::parse(
            r#"{"entries":[{"name":"briefing","title":"Guided Briefing","provenance":"curated"},{"name":"custom","title":"Third-party Hook","provenance":"third_party"}]}"#,
        )
        .unwrap();
        assert!(apply(&app, &tx, "skill.list", &list));
        assert_eq!(app.get_agent_skills().row_count(), 2);
        assert!(
            app.get_agent_skills()
                .row_data(1)
                .unwrap()
                .as_str()
                .contains("third_party")
        );

        app.invoke_agent_save_memory("Voice".into(), "Keep videos concise.".into());
        let req = rx.try_recv().unwrap();
        assert_eq!(req.fields[0], "memory.write");
    }
}
