pub mod agent;
pub mod approvals;
pub mod assets;
pub mod brandkit;
pub mod chat;
pub mod connect;
pub mod history;
pub mod home;
pub mod projects;
pub mod publish;
pub mod record;
pub mod system;
pub mod writing;

use std::sync::mpsc::Sender;

use crate::{AppWindow, Request, Route, json::Value};

pub fn send_rpc(app: &AppWindow, sender: &Sender<Request>, method: &str, payload: Value) {
    crate::set_request(
        app,
        sender,
        "call",
        vec![method.to_owned(), payload.to_json_string()],
    );
}

pub fn wire_all(app: &AppWindow, sender: &Sender<Request>) {
    projects::wire(app, sender);
    assets::wire(app, sender);
    brandkit::wire(app, sender);
    writing::wire(app, sender);
    history::wire(app, sender);
    record::wire(app, sender);
    chat::wire(app, sender);
    agent::wire(app, sender);
    approvals::wire(app, sender);
    publish::wire(app, sender);
    connect::wire(app, sender);
    system::wire(app, sender);
    crate::editors::video::wire(app, sender);
    crate::editors::image::wire(app, sender);
    crate::editors::sound::wire(app, sender);
}

pub fn clear_all(app: &AppWindow) {
    projects::clear(app);
    assets::clear(app);
    brandkit::clear(app);
    writing::clear(app);
    history::clear(app);
    record::clear(app);
    chat::clear(app);
    agent::clear(app);
    approvals::clear(app);
    publish::clear(app);
    connect::clear(app);
    system::clear(app);
    crate::editors::video::clear(app);
    crate::editors::image::clear(app);
    crate::editors::sound::clear(app);
}

pub fn load_for_route(app: &AppWindow, sender: &Sender<Request>, route: Route) {
    match route {
        Route::Home => home::load(app, sender),
        Route::Projects => projects::load_list(app, sender, ""),
        Route::ProjectDetail => {
            let id = app.get_active_project().id.to_string();
            if !id.is_empty() {
                projects::load_detail(app, sender, &id);
            }
        }
        Route::Briefing => {
            let id = app.get_active_project().id.to_string();
            projects::load_briefing(app, sender, &id);
        }
        Route::VideoEditor => crate::editors::video::load(app, sender),
        Route::ImageEditor => crate::editors::image::load(app, sender),
        Route::SoundEditor => crate::editors::sound::load(app, sender),
        Route::Record => record::load(app, sender),
        Route::Chat => chat::load(app, sender),
        Route::Agent => agent::load(app, sender),
        Route::Approvals => approvals::load(app, sender),
        Route::Publish => publish::load(app, sender),
        Route::Connections => connect::load(app, sender),
        Route::AssetsVideo => assets::load_section(app, sender, "video", ""),
        Route::AssetsImage => assets::load_section(app, sender, "visual", ""),
        Route::AssetsSound => assets::load_section(app, sender, "audio", ""),
        Route::BrandKit => brandkit::load(app, sender),
        Route::Writing => writing::load_list(app, sender, ""),
        Route::History => history::load(app, sender, "", "all", "all", ""),
        Route::Settings => system::load(app, sender),
    }
}

pub fn apply_rpc_reply(app: &AppWindow, sender: &Sender<Request>, method: &str, body: &Value) {
    if projects::apply(app, sender, method, body)
        || assets::apply(app, sender, method, body)
        || brandkit::apply(app, method, body)
        || writing::apply(app, sender, method, body)
        || record::apply(app, method, body)
        || chat::apply(app, method, body)
        || agent::apply(app, sender, method, body)
        || approvals::apply(app, sender, method, body)
        || publish::apply(app, method, body)
        || connect::apply(app, sender, method, body)
        || system::apply(app, method, body)
        || crate::editors::video::apply(app, sender, method, body)
        || crate::editors::image::apply(app, sender, method, body)
        || crate::editors::sound::apply(app, sender, method, body)
    {
        return;
    }
    history::apply(app, method, body);
}
