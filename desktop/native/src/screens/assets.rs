use std::sync::mpsc::Sender;

use slint::{ComponentHandle, Model, ModelRc, SharedString, VecModel};

use crate::{AllocationView, AppWindow, AssetItemView, Request, Route, json::Value};

use super::send_rpc;

pub fn current_section(route: Route) -> &'static str {
    match route {
        Route::AssetsVideo => "video",
        Route::AssetsImage => "visual",
        Route::AssetsSound => "audio",
        _ => "video",
    }
}

pub fn load_section(app: &AppWindow, sender: &Sender<Request>, section: &str, text: &str) {
    let mut fields = vec![
        ("section", Value::from(section)),
        ("limit", Value::from(100)),
    ];
    if !text.trim().is_empty() {
        fields.push(("text", Value::from(text.trim())));
    }
    send_rpc(app, sender, "asset.list", Value::object(fields));
}

pub fn clear(app: &AppWindow) {
    app.set_assets(ModelRc::default());
    app.set_asset_summary("".into());
    app.set_selected_asset_hash("".into());
    app.set_selected_asset_name("".into());
    app.set_asset_allocations(ModelRc::default());
    app.set_copy_modal_open(false);
    app.set_pending_import_paths(ModelRc::default());
}

pub fn wire(app: &AppWindow, sender: &Sender<Request>) {
    let weak = app.as_weak();
    let send = sender.clone();
    app.on_assets_search(move |query| {
        if let Some(app) = weak.upgrade() {
            let section = current_section(app.get_route());
            load_section(&app, &send, section, &query);
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_assets_pick_files(move || {
        if let Some(app) = weak.upgrade() {
            let filter = match app.get_route() {
                Route::AssetsVideo => "*.mp4;*.mov;*.mkv;*.webm",
                Route::AssetsImage => "*.png;*.jpg;*.jpeg;*.webp;*.cube",
                Route::AssetsSound => "*.wav;*.mp3;*.flac;*.ogg;*.m4a",
                _ => "*.*",
            };
            send_rpc(
                &app,
                &send,
                "dialog.pick_files",
                Value::object(vec![
                    ("title", Value::from("Import files into Stuarty")),
                    ("filter", Value::from(filter)),
                    ("multi", Value::from(true)),
                ]),
            );
        }
    });

    let weak = app.as_weak();
    app.on_assets_queue_drop(move |path| {
        if let Some(app) = weak.upgrade() {
            let trimmed = path.trim();
            if !trimmed.is_empty() {
                queue_paths_for_modal(&app, &[trimmed.to_owned()]);
            }
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_assets_confirm_import(move |save_to_library| {
        if let Some(app) = weak.upgrade() {
            let pending = app.get_pending_import_paths();
            let mut paths = Vec::with_capacity(pending.row_count());
            for i in 0..pending.row_count() {
                if let Some(p) = pending.row_data(i) {
                    paths.push(Value::from(p.as_str()));
                }
            }
            app.set_copy_modal_open(false);
            app.set_pending_import_paths(ModelRc::default());
            if paths.is_empty() {
                return;
            }
            let mut fields = vec![
                ("paths", Value::Array(paths)),
                ("save_to_library", Value::from(save_to_library)),
                ("wait_ms", Value::from(15000)),
            ];
            let pid = app.get_active_project().id.to_string();
            if !pid.is_empty() && !save_to_library {
                fields.push(("project_id", Value::from(pid)));
            }
            send_rpc(&app, &send, "asset.import", Value::object(fields));
        }
    });

    let weak = app.as_weak();
    app.on_assets_cancel_import(move || {
        if let Some(app) = weak.upgrade() {
            app.set_copy_modal_open(false);
            app.set_pending_import_paths(ModelRc::default());
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_asset_select(move |hash| {
        if let Some(app) = weak.upgrade() {
            app.set_selected_asset_hash(hash.clone());
            send_rpc(
                &app,
                &send,
                "asset.get",
                Value::object(vec![("hash", Value::from(hash.as_str()))]),
            );
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_asset_double_click(move |hash| {
        if let Some(app) = weak.upgrade() {
            app.set_selected_asset_hash(hash.clone());
            send_rpc(
                &app,
                &send,
                "asset.get",
                Value::object(vec![("hash", Value::from(hash.as_str()))]),
            );
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_asset_rename(move |hash, name| {
        if let Some(app) = weak.upgrade() {
            send_rpc(
                &app,
                &send,
                "asset.rename",
                Value::object(vec![
                    ("hash", Value::from(hash.as_str())),
                    ("name", Value::from(name.trim())),
                ]),
            );
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_asset_reveal(move |hash| {
        if let Some(app) = weak.upgrade() {
            send_rpc(
                &app,
                &send,
                "asset.reveal",
                Value::object(vec![("hash", Value::from(hash.as_str()))]),
            );
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_asset_unlink(move |hash| {
        if let Some(app) = weak.upgrade() {
            send_rpc(
                &app,
                &send,
                "asset.unlink",
                Value::object(vec![("hash", Value::from(hash.as_str()))]),
            );
        }
    });
}

pub fn queue_paths_for_modal(app: &AppWindow, paths: &[String]) {
    if paths.is_empty() {
        return;
    }
    let rows: Vec<SharedString> = paths.iter().map(SharedString::from).collect();
    app.set_pending_import_paths(ModelRc::new(VecModel::from(rows)));
    app.set_copy_modal_open(true);
}

pub fn apply(app: &AppWindow, sender: &Sender<Request>, method: &str, body: &Value) -> bool {
    match method {
        "dialog.pick_files" => {
            let paths = body
                .get("paths")
                .and_then(Value::as_array)
                .map(|arr| {
                    arr.iter()
                        .filter_map(Value::as_str)
                        .map(ToOwned::to_owned)
                        .collect::<Vec<_>>()
                })
                .unwrap_or_default();
            queue_paths_for_modal(app, &paths);
            true
        }
        "asset.list" => {
            apply_asset_list(app, body);
            true
        }
        "asset.get" => {
            apply_asset_detail(app, body);
            true
        }
        "asset.import" | "asset.rename" | "asset.unlink" => {
            let section = current_section(app.get_route());
            load_section(app, sender, section, &app.get_asset_search());
            true
        }
        "asset.reveal" => true,
        _ => false,
    }
}

pub fn apply_asset_list(app: &AppWindow, body: &Value) {
    let count = body.i64_field("file_count");
    let size = body.str_field("total_size_text");
    app.set_asset_summary(format!("{count} files · {size}").into());
    let rows = body
        .get("assets")
        .and_then(Value::as_array)
        .map(|arr| {
            arr.iter()
                .map(|a| {
                    let tags = a
                        .get("tags")
                        .and_then(Value::as_array)
                        .map(|ts| {
                            ts.iter()
                                .filter_map(Value::as_str)
                                .collect::<Vec<_>>()
                                .join(", ")
                        })
                        .unwrap_or_default();
                    let origin = a
                        .get("origin")
                        .map(|o| o.str_field("kind"))
                        .unwrap_or_default();
                    let projects = a.i64_field("projects") as i32;
                    AssetItemView {
                        hash: a.str_field("hash").into(),
                        name: a.str_field("name").into(),
                        kind: a.str_field("kind").into(),
                        sound_kind: a.str_field("sound_kind").into(),
                        size_text: a.str_field("size_text").into(),
                        origin: origin.into(),
                        tags: tags.into(),
                        reusable: a.bool_field("reusable"),
                        allocations_count: projects,
                        library_only: projects == 0,
                    }
                })
                .collect::<Vec<_>>()
        })
        .unwrap_or_default();
    app.set_assets(ModelRc::new(VecModel::from(rows)));
}

pub fn apply_asset_detail(app: &AppWindow, body: &Value) {
    app.set_selected_asset_hash(body.str_field("hash").into());
    app.set_selected_asset_name(body.str_field("name").into());
    let allocs = body
        .get("allocations")
        .and_then(Value::as_array)
        .map(|arr| {
            arr.iter()
                .map(|al| AllocationView {
                    project_id: al.str_field("project_id").into(),
                    project_name: al.str_field("project_name").into(),
                    target_kind: al.str_field("target_kind").into(),
                    target_title: al.str_field("target_title").into(),
                })
                .collect::<Vec<_>>()
        })
        .unwrap_or_default();
    app.set_asset_allocations(ModelRc::new(VecModel::from(allocs)));
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::json;
    use std::sync::mpsc;

    #[test]
    fn assets_drop_opens_copy_modal_and_dispatches_import() {
        i_slint_backend_testing::init_no_event_loop();
        let app = AppWindow::new().unwrap();
        let (tx, rx) = mpsc::channel();
        wire(&app, &tx);

        app.invoke_assets_queue_drop("C:\\media\\clip.mp4".into());
        assert!(app.get_copy_modal_open());
        assert_eq!(app.get_pending_import_paths().row_count(), 1);

        app.invoke_assets_confirm_import(true);
        assert!(!app.get_copy_modal_open());
        let req = rx.try_recv().unwrap();
        assert_eq!(req.operation, "call");
        assert_eq!(req.fields[0], "asset.import");
        let sent = json::parse(&req.fields[1]).unwrap();
        assert!(sent.bool_field("save_to_library"));
    }

    #[test]
    fn assets_list_and_allocations_populate_view_models() {
        i_slint_backend_testing::init_no_event_loop();
        let app = AppWindow::new().unwrap();
        let list = json::parse(
            r#"{"file_count":1,"total_size_text":"2.4 MB","assets":[{"hash":"sha256:abc","name":"hero.png","kind":"image","size_text":"2.4 MB","projects":1,"tags":["thumb"],"origin":{"kind":"uploaded"}}]}"#,
        )
        .unwrap();
        apply_asset_list(&app, &list);
        assert_eq!(app.get_assets().row_count(), 1);
        assert_eq!(
            app.get_assets().row_data(0).unwrap().name.as_str(),
            "hero.png"
        );

        let detail = json::parse(
            r#"{"hash":"sha256:abc","name":"hero.png","allocations":[{"project_id":"p1","project_name":"Launch","target_kind":"image","target_title":"Thumb"}]}"#,
        )
        .unwrap();
        apply_asset_detail(&app, &detail);
        assert_eq!(app.get_asset_allocations().row_count(), 1);
        assert_eq!(
            app.get_asset_allocations()
                .row_data(0)
                .unwrap()
                .project_name
                .as_str(),
            "Launch"
        );
    }
}
