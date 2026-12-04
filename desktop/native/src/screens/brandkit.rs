use std::sync::mpsc::Sender;

use slint::{ComponentHandle, Model, ModelRc, VecModel};

use crate::{AppWindow, BrandColorView, Request, json::Value};

use super::send_rpc;

pub fn load(app: &AppWindow, sender: &Sender<Request>) {
    send_rpc(app, sender, "brandkit.get", Value::object(vec![]));
}

pub fn clear(app: &AppWindow) {
    app.set_brand_logo("".into());
    app.set_brand_colors(ModelRc::default());
    app.set_brand_summary("".into());
}

pub fn wire(app: &AppWindow, sender: &Sender<Request>) {
    let weak = app.as_weak();
    app.on_brand_add_color(move |name, hex| {
        if let Some(app) = weak.upgrade() {
            let clean_name = name.trim().to_owned();
            let clean_hex = hex.trim().to_owned();
            if clean_name.is_empty() || clean_hex.is_empty() {
                return;
            }
            let model = app.get_brand_colors();
            let mut rows = Vec::with_capacity(model.row_count() + 1);
            let mut replaced = false;
            for i in 0..model.row_count() {
                if let Some(mut row) = model.row_data(i) {
                    if row.name.as_str() == clean_name {
                        row.hex = clean_hex.clone().into();
                        replaced = true;
                    }
                    rows.push(row);
                }
            }
            if !replaced {
                rows.push(BrandColorView {
                    name: clean_name.into(),
                    hex: clean_hex.into(),
                });
            }
            app.set_brand_colors(ModelRc::new(VecModel::from(rows)));
        }
    });

    let weak = app.as_weak();
    app.on_brand_remove_color(move |name| {
        if let Some(app) = weak.upgrade() {
            let model = app.get_brand_colors();
            let mut rows = Vec::with_capacity(model.row_count());
            for i in 0..model.row_count() {
                if let Some(row) = model.row_data(i)
                    && row.name != name
                {
                    rows.push(row);
                }
            }
            app.set_brand_colors(ModelRc::new(VecModel::from(rows)));
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_brand_save(move |logo| {
        if let Some(app) = weak.upgrade() {
            let model = app.get_brand_colors();
            let mut colors = std::collections::BTreeMap::new();
            for i in 0..model.row_count() {
                if let Some(row) = model.row_data(i) {
                    colors.insert(row.name.to_string(), Value::from(row.hex.as_str()));
                }
            }
            let mut fields = vec![("colors", Value::Object(colors))];
            if !logo.trim().is_empty() {
                fields.push(("logo", Value::from(logo.trim())));
            }
            send_rpc(&app, &send, "brandkit.set", Value::object(fields));
        }
    });
}

pub fn apply(app: &AppWindow, method: &str, body: &Value) -> bool {
    if !matches!(method, "brandkit.get" | "brandkit.set") {
        return false;
    }
    app.set_brand_logo(body.str_field("logo").into());
    app.set_brand_summary(body.str_field("text").into());
    let rows = body
        .get("colors")
        .and_then(Value::as_object)
        .map(|map| {
            map.iter()
                .map(|(k, v)| BrandColorView {
                    name: k.clone().into(),
                    hex: v.as_str().unwrap_or("").into(),
                })
                .collect::<Vec<_>>()
        })
        .unwrap_or_default();
    app.set_brand_colors(ModelRc::new(VecModel::from(rows)));
    true
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::json;
    use std::sync::mpsc;

    #[test]
    fn brandkit_edits_colors_and_saves_over_bridge() {
        i_slint_backend_testing::init_no_event_loop();
        let app = AppWindow::new().unwrap();
        let (tx, rx) = mpsc::channel();
        wire(&app, &tx);

        app.invoke_brand_add_color("primary".into(), "#5B5DEA".into());
        app.invoke_brand_add_color("accent".into(), "#35A85F".into());
        assert_eq!(app.get_brand_colors().row_count(), 2);

        app.invoke_brand_remove_color("accent".into());
        assert_eq!(app.get_brand_colors().row_count(), 1);

        app.invoke_brand_save("".into());
        let req = rx.try_recv().unwrap();
        assert_eq!(req.fields[0], "brandkit.set");
        let sent = json::parse(&req.fields[1]).unwrap();
        assert_eq!(sent.get("colors").unwrap().str_field("primary"), "#5B5DEA");
    }
}
