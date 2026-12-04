use std::sync::mpsc::Sender;

use slint::{ComponentHandle, Model, ModelRc, VecModel};

use crate::{
    AppWindow, BriefQuestionView, ProjectItemView, ProjectSummary, Request, Route,
    WorkflowStepView, json::Value,
};

use super::send_rpc;

pub fn load_list(app: &AppWindow, sender: &Sender<Request>, query: &str) {
    let mut fields = vec![("limit", Value::from(50))];
    if !query.trim().is_empty() {
        fields.push(("query", Value::from(query.trim())));
    }
    send_rpc(app, sender, "project.list", Value::object(fields));
}

pub fn load_detail(app: &AppWindow, sender: &Sender<Request>, project_id: &str) {
    send_rpc(
        app,
        sender,
        "project.describe",
        Value::object(vec![("project_id", Value::from(project_id))]),
    );
}

pub fn load_briefing(app: &AppWindow, sender: &Sender<Request>, project_id: &str) {
    let mut fields = Vec::new();
    if !project_id.is_empty() {
        fields.push(("project_id", Value::from(project_id)));
    }
    send_rpc(app, sender, "briefing.questions", Value::object(fields));
}

pub fn step_target_route(target: &str) -> Route {
    match target {
        "briefing" => Route::Briefing,
        "script" | "writing" => Route::Writing,
        "editing" | "finishing" => Route::VideoEditor,
        "recording" | "assets" => Route::AssetsVideo,
        "history" => Route::History,
        _ => Route::ProjectDetail,
    }
}

pub fn clear(app: &AppWindow) {
    app.set_projects(ModelRc::default());
    app.set_active_project(ProjectSummary::default());
    app.set_active_steps(ModelRc::default());
    app.set_active_items(ModelRc::default());
    app.set_briefing_questions(ModelRc::default());
    app.set_free_brief("".into());
}

pub fn wire(app: &AppWindow, sender: &Sender<Request>) {
    let weak = app.as_weak();
    let send = sender.clone();
    app.on_projects_search(move |query| {
        if let Some(app) = weak.upgrade() {
            load_list(&app, &send, &query);
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_projects_refresh(move || {
        if let Some(app) = weak.upgrade() {
            let query = app.get_project_search().to_string();
            load_list(&app, &send, &query);
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_project_open(move |id| {
        if let Some(app) = weak.upgrade() {
            let mut active = app.get_active_project();
            active.id = id.clone();
            app.set_active_project(active);
            app.invoke_navigate(Route::ProjectDetail);
            load_detail(&app, &send, &id);
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_project_create(move |name, desc, kind, goal| {
        if let Some(app) = weak.upgrade() {
            let description = if desc.trim().is_empty() {
                format!("Production project for {}", name.trim())
            } else {
                desc.trim().to_owned()
            };
            let specific = if goal.trim().is_empty() {
                format!("Complete and deliver {}", name.trim())
            } else {
                goal.trim().to_owned()
            };
            let payload = Value::object(vec![
                ("name", Value::from(name.trim())),
                ("description", Value::from(description)),
                ("kind", Value::from(kind.as_str())),
                (
                    "goal",
                    Value::object(vec![
                        ("specific", Value::from(specific)),
                        ("measurable", Value::from("Deliver final production asset")),
                        ("achievable", Value::from("Produce locally inside Stuarty")),
                        ("relevant", Value::from("Serves the studio audience")),
                        ("time_bound", Value::from("Complete within target schedule")),
                        ("due", Value::from("2027-12-31")),
                    ]),
                ),
            ]);
            send_rpc(&app, &send, "project.create", payload);
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_project_trash(move |id| {
        if let Some(app) = weak.upgrade() {
            send_rpc(
                &app,
                &send,
                "project.trash",
                Value::object(vec![("project_id", Value::from(id.as_str()))]),
            );
        }
    });

    let weak = app.as_weak();
    app.on_workflow_step_open(move |target| {
        if let Some(app) = weak.upgrade() {
            app.invoke_navigate(step_target_route(&target));
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_workflow_step_skip(move |step, restore| {
        if let Some(app) = weak.upgrade() {
            let project_id = app.get_active_project().id.to_string();
            send_rpc(
                &app,
                &send,
                "project.step_skip",
                Value::object(vec![
                    ("project_id", Value::from(project_id)),
                    ("step", Value::from(step.as_str())),
                    ("restore", Value::from(restore)),
                ]),
            );
        }
    });

    let weak = app.as_weak();
    app.on_briefing_answer_changed(move |idx, val| {
        if let Some(app) = weak.upgrade() {
            let model = app.get_briefing_questions();
            let mut rows = Vec::with_capacity(model.row_count());
            for i in 0..model.row_count() {
                if let Some(mut row) = model.row_data(i) {
                    if i == idx as usize {
                        row.answer = val.clone();
                    }
                    rows.push(row);
                }
            }
            app.set_briefing_questions(ModelRc::new(VecModel::from(rows)));
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_briefing_submit(move || {
        if let Some(app) = weak.upgrade() {
            let project_id = app.get_active_project().id.to_string();
            let model = app.get_briefing_questions();
            let mut answers = Vec::new();
            for i in 0..model.row_count() {
                if let Some(row) = model.row_data(i) {
                    answers.push((row.id.to_string(), Value::from(row.answer.as_str())));
                }
            }
            let answer_map = Value::Object(answers.into_iter().collect());
            send_rpc(
                &app,
                &send,
                "briefing.answer",
                Value::object(vec![
                    ("project_id", Value::from(project_id)),
                    ("kind", Value::from(app.get_briefing_kind().as_str())),
                    ("answers", answer_map),
                    ("replace", Value::from(true)),
                ]),
            );
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_brief_save_free(move |text| {
        if let Some(app) = weak.upgrade() {
            let project_id = app.get_active_project().id.to_string();
            send_rpc(
                &app,
                &send,
                "brief.set",
                Value::object(vec![
                    ("project_id", Value::from(project_id)),
                    ("text", Value::from(text.as_str())),
                ]),
            );
        }
    });
}

pub fn apply(app: &AppWindow, sender: &Sender<Request>, method: &str, body: &Value) -> bool {
    match method {
        "project.list" => {
            let rows = parse_project_list(body);
            app.set_projects(ModelRc::new(VecModel::from(rows)));
            true
        }
        "project.create" | "project.trash" | "project.restore" => {
            load_list(app, sender, &app.get_project_search());
            true
        }
        "project.describe" => {
            apply_describe(app, body);
            true
        }
        "project.step_skip" => {
            let steps = parse_workflow_steps(body.get("workflow"));
            app.set_active_steps(ModelRc::new(VecModel::from(steps)));
            true
        }
        "briefing.questions" => {
            apply_briefing_questions(app, body);
            let pid = app.get_active_project().id.to_string();
            if !pid.is_empty() {
                send_rpc(
                    app,
                    sender,
                    "brief.get",
                    Value::object(vec![("project_id", Value::from(pid))]),
                );
            }
            true
        }
        "brief.get" | "brief.set" | "briefing.answer" => {
            app.set_free_brief(body.str_field("text").into());
            true
        }
        _ => false,
    }
}

pub fn parse_project_list(body: &Value) -> Vec<ProjectSummary> {
    let Some(items) = body.get("projects").and_then(Value::as_array) else {
        return Vec::new();
    };
    items
        .iter()
        .map(|p| {
            let step_summary = p
                .get("workflow")
                .map(|w| {
                    let done = w.i64_field("done");
                    let total = w.i64_field("total");
                    format!("{done}/{total}")
                })
                .unwrap_or_default();
            ProjectSummary {
                id: p.str_field("project_id").into(),
                name: p.str_field("name").into(),
                kind: p.str_field("kind").into(),
                state: p.str_field("state").into(),
                description: p.str_field("description").into(),
                step_summary: step_summary.into(),
                next_step: p.str_field("next_step").into(),
                updated_at: p.str_field("updated_at").into(),
            }
        })
        .collect()
}

pub fn apply_describe(app: &AppWindow, body: &Value) {
    app.set_active_project(ProjectSummary {
        id: body.str_field("project_id").into(),
        name: body.str_field("name").into(),
        kind: body.str_field("kind").into(),
        state: body.str_field("state").into(),
        description: body.str_field("description").into(),
        step_summary: "".into(),
        next_step: "".into(),
        updated_at: "".into(),
    });
    let steps = parse_workflow_steps(body.get("workflow"));
    app.set_active_steps(ModelRc::new(VecModel::from(steps)));
    let items = body
        .get("items")
        .and_then(Value::as_array)
        .map(|arr| {
            arr.iter()
                .map(|item| ProjectItemView {
                    id: item.str_field("id").into(),
                    kind: item.str_field("kind").into(),
                    title: item.str_field("title").into(),
                    text_kind: item.str_field("text_kind").into(),
                    state: item.str_field("state").into(),
                    updated_at: item.str_field("updated_at").into(),
                })
                .collect::<Vec<_>>()
        })
        .unwrap_or_default();
    app.set_active_items(ModelRc::new(VecModel::from(items)));
}

fn parse_workflow_steps(workflow: Option<&Value>) -> Vec<WorkflowStepView> {
    let Some(steps) = workflow
        .and_then(|w| w.get("steps"))
        .and_then(Value::as_array)
    else {
        return Vec::new();
    };
    steps
        .iter()
        .map(|s| {
            let id = s.str_field("id");
            let label = s.str_field("label");
            WorkflowStepView {
                id: id.clone().into(),
                label: if label.is_empty() {
                    id.clone().into()
                } else {
                    label.into()
                },
                state: s.str_field("state").into(),
                optional: s.bool_field("optional"),
                target: id.into(),
            }
        })
        .collect()
}

pub fn apply_briefing_questions(app: &AppWindow, body: &Value) {
    app.set_briefing_kind(body.str_field("production_kind").into());
    let mut answer_by_id = std::collections::BTreeMap::new();
    if let Some(existing) = body.get("answers").and_then(Value::as_array) {
        for a in existing {
            answer_by_id.insert(a.str_field("id"), a.str_field("value"));
        }
    }
    let rows = body
        .get("questions")
        .and_then(Value::as_array)
        .map(|qs| {
            qs.iter()
                .map(|q| {
                    let id = q.str_field("id");
                    let options = q
                        .get("options")
                        .and_then(Value::as_array)
                        .map(|opts| {
                            opts.iter()
                                .filter_map(Value::as_str)
                                .collect::<Vec<_>>()
                                .join(" / ")
                        })
                        .unwrap_or_default();
                    BriefQuestionView {
                        answer: answer_by_id.get(&id).cloned().unwrap_or_default().into(),
                        id: id.into(),
                        heading: q.str_field("heading").into(),
                        prompt: q.str_field("text").into(),
                        kind: q.str_field("kind").into(),
                        required: q.bool_field("required"),
                        options_hint: options.into(),
                    }
                })
                .collect::<Vec<_>>()
        })
        .unwrap_or_default();
    app.set_briefing_questions(ModelRc::new(VecModel::from(rows)));
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::json;
    use std::sync::mpsc;

    #[test]
    fn projects_workflow_double_click_navigates_to_matching_route() {
        i_slint_backend_testing::init_no_event_loop();
        let app = AppWindow::new().unwrap();
        let (tx, _rx) = mpsc::channel();
        crate::wire_navigation(&app, &tx);
        wire(&app, &tx);

        let desc = json::parse(
            r#"{"project_id":"p1","name":"Launch","kind":"video","state":"active","description":"Intro","workflow":{"steps":[{"id":"briefing","state":"current","optional":false},{"id":"script","state":"pending","optional":true}]},"items":[{"id":"i1","kind":"text","title":"Hook","text_kind":"script","state":"active"}]}"#,
        )
        .unwrap();
        apply_describe(&app, &desc);
        assert_eq!(app.get_active_project().name.as_str(), "Launch");
        assert_eq!(app.get_active_steps().row_count(), 2);

        app.invoke_workflow_step_open("briefing".into());
        assert_eq!(app.get_route(), Route::Briefing);
        app.invoke_workflow_step_open("script".into());
        assert_eq!(app.get_route(), Route::Writing);
    }

    #[test]
    fn projects_briefing_submits_guided_answers_over_bridge() {
        i_slint_backend_testing::init_no_event_loop();
        let app = AppWindow::new().unwrap();
        let (tx, rx) = mpsc::channel();
        wire(&app, &tx);
        app.set_active_project(ProjectSummary {
            id: "p1".into(),
            name: "Launch".into(),
            ..Default::default()
        });
        let qs = json::parse(
            r#"{"production_kind":"short","questions":[{"id":"audience","heading":"Audience","text":"Who watches?","kind":"text","required":true}]}"#,
        )
        .unwrap();
        apply_briefing_questions(&app, &qs);
        app.invoke_briefing_answer_changed(0, "Creators".into());
        app.invoke_briefing_submit();

        let req = rx.try_recv().unwrap();
        assert_eq!(req.operation, "call");
        assert_eq!(req.fields[0], "briefing.answer");
        let sent = json::parse(&req.fields[1]).unwrap();
        assert_eq!(sent.str_field("project_id"), "p1");
        assert_eq!(
            sent.get("answers").unwrap().str_field("audience"),
            "Creators"
        );
    }
}
