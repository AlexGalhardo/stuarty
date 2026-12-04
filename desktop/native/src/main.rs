#![cfg_attr(all(windows, not(debug_assertions)), windows_subsystem = "windows")]

use std::{
    cell::{Cell, RefCell},
    rc::Rc,
    sync::mpsc::{self, Sender},
    thread,
    time::Duration,
};

use slint::{ComponentHandle, ModelRc, Timer, TimerMode};

mod bridge;
#[allow(dead_code)]
mod editors;
mod i18n;
mod json;
#[allow(dead_code)]
mod media;
mod screens;
#[allow(dead_code)]
mod tray;
#[allow(dead_code)]
mod updater;

slint::include_modules!();

pub struct Request {
    pub operation: &'static str,
    pub fields: Vec<String>,
}

fn start_worker(app: slint::Weak<AppWindow>) -> (Sender<Request>, thread::JoinHandle<()>) {
    let (sender, receiver) = mpsc::channel::<Request>();
    let worker_sender = sender.clone();
    let worker = thread::spawn(move || {
        let mut bridge: Option<bridge::Bridge> = None;
        for request in receiver {
            if request.operation == "shutdown" {
                break;
            }
            let result = (|| {
                if bridge.is_none() {
                    bridge = Some(bridge::Bridge::start()?);
                }
                let mut fields = Vec::with_capacity(request.fields.len() + 1);
                fields.push(request.operation);
                fields.extend(request.fields.iter().map(String::as_str));
                bridge.as_mut().expect("bridge started").request(&fields)
            })();
            let reply = match result {
                Ok(reply) => reply,
                Err(_) => {
                    bridge = None;
                    vec!["error".into(), "E_NATIVE_BRIDGE".into()]
                }
            };
            let send_clone = worker_sender.clone();
            let method = (request.operation == "call")
                .then(|| request.fields.first().cloned())
                .flatten();
            if app
                .upgrade_in_event_loop(move |app| {
                    apply_reply(
                        &app,
                        &send_clone,
                        request.operation,
                        method.as_deref(),
                        &reply,
                    )
                })
                .is_err()
            {
                return;
            }
        }
    });
    (sender, worker)
}

pub fn set_request(
    app: &AppWindow,
    sender: &Sender<Request>,
    op: &'static str,
    fields: Vec<String>,
) {
    if app.get_busy() {
        return;
    }
    app.set_busy(true);
    if !matches!(op, "status" | "activity" | "home") {
        app.set_error_message("".into());
    }
    let method = (op == "call").then(|| fields.first().cloned()).flatten();
    if sender
        .send(Request {
            operation: op,
            fields,
        })
        .is_err()
    {
        app.set_busy(false);
        apply_reply(
            app,
            sender,
            op,
            method.as_deref(),
            &["error".into(), "E_NATIVE_BRIDGE".into()],
        );
    }
}

fn apply_reply(
    app: &AppWindow,
    sender: &Sender<Request>,
    op: &str,
    method: Option<&str>,
    reply: &[String],
) {
    app.set_busy(false);
    match reply {
        [status, payload] if status == "ok" && op == "call" => {
            if let Some(m) = method {
                match json::parse(payload) {
                    Ok(value) => screens::apply_rpc_reply(app, sender, m, &value),
                    Err(_) => app.set_error_message(
                        i18n::error(app.get_portuguese(), op, "E_NATIVE_BRIDGE", &[]).into(),
                    ),
                }
            }
        }
        [status, key, former, user] if status == "ok" && op == "create" => {
            app.set_recovery_value(key.into());
            app.set_identity(user.into());
            if !former.is_empty() {
                let copy = i18n::tr(app.get_portuguese(), "ui.account.recovery.formerFolder")
                    .replace("{path}", former);
                app.set_former_copy(copy.into());
            }
            app.set_screen(Screen::KeySaved);
        }
        [status, projects @ ..] if status == "ok" && op == "home" => {
            screens::home::apply_recent(app, projects);
        }
        [status, state, user, path, revision] if status == "ok" => {
            if op == "open" {
                app.set_can_cancel_switch(false);
            }
            app.set_identity(user.into());
            app.set_workspace_path(path.into());
            let projects_changed = app.get_project_revision().as_str() != revision;
            app.set_project_revision(revision.into());
            match state.as_str() {
                "none" => app.set_screen(Screen::Create),
                "locked" => {
                    clear_workspace_view(app);
                    app.set_screen(Screen::Login);
                }
                "unlocked" => {
                    if app.get_screen() != Screen::Unlocked {
                        app.set_screen(Screen::Unlocked);
                        app.invoke_navigate(Route::Home);
                    } else if projects_changed && app.get_route() == Route::Home {
                        app.invoke_navigate(Route::Home);
                    }
                }
                _ => app.set_screen(Screen::Unavailable),
            }
        }
        [status, code, details @ ..] if status == "error" => {
            if code == "E_NATIVE_BRIDGE" || (op == "open" && app.get_screen() == Screen::Starting) {
                clear_workspace_view(app);
                app.set_can_cancel_switch(false);
                app.set_screen(Screen::Unavailable);
            } else if code == "E_LOCKED" && app.get_screen() == Screen::Unlocked {
                clear_workspace_view(app);
                app.set_screen(Screen::Login);
            }
            app.set_error_message(i18n::error(app.get_portuguese(), op, code, details).into());
        }
        _ => {
            clear_workspace_view(app);
            app.set_screen(Screen::Unavailable);
            app.set_error_message(
                i18n::error(app.get_portuguese(), op, "E_NATIVE_BRIDGE", &[]).into(),
            );
        }
    }
}

fn clear_workspace_view(app: &AppWindow) {
    app.set_recent(ModelRc::default());
    app.set_recovery_value("".into());
    app.set_former_copy("".into());
    screens::clear_all(app);
    app.invoke_reset_history();
}

pub fn wire_navigation(app: &AppWindow, sender: &Sender<Request>) {
    let history = Rc::new(RefCell::new(Vec::new()));
    let remembered = Rc::clone(&history);
    let weak = app.as_weak();
    let send = sender.clone();
    app.on_navigate(move |route| {
        if let Some(app) = weak.upgrade() {
            if app.get_route() != route {
                remembered.borrow_mut().push(app.get_route());
                app.set_can_go_back(true);
                app.set_route(route);
            }
            screens::load_for_route(&app, &send, route);
        }
    });
    let remembered = Rc::clone(&history);
    let weak = app.as_weak();
    let send = sender.clone();
    app.on_go_back(move || {
        if let Some(app) = weak.upgrade() {
            let mut previous = remembered.borrow_mut();
            if let Some(route) = previous.pop() {
                app.set_route(route);
                app.set_can_go_back(!previous.is_empty());
                screens::load_for_route(&app, &send, route);
            }
        }
    });
    let weak = app.as_weak();
    app.on_reset_history(move || {
        history.borrow_mut().clear();
        if let Some(app) = weak.upgrade() {
            app.set_can_go_back(false);
            app.set_route(Route::Home);
        }
    });
}

fn wire_account(app: &AppWindow, sender: &Sender<Request>) {
    let previous = Cell::new(Screen::Unavailable);
    let weak = app.as_weak();
    app.on_change_screen(move |screen| {
        let Some(app) = weak.upgrade() else {
            return;
        };
        if app.get_busy() {
            return;
        }
        app.set_error_message("".into());
        if screen == Screen::SwitchWorkspace {
            previous.set(app.get_screen());
            app.set_can_cancel_switch(app.get_screen() != Screen::Unavailable);
        }
        if app.get_screen() == Screen::KeySaved {
            app.set_recovery_value("".into());
            app.set_former_copy("".into());
        }
        if app.get_screen() == Screen::SwitchWorkspace && screen == Screen::Unavailable {
            app.set_screen(previous.get());
            if previous.get() == Screen::Unlocked && app.get_route() == Route::Home {
                app.invoke_navigate(Route::Home);
            }
        } else {
            app.set_screen(screen);
        }
    });
    let weak = app.as_weak();
    let send = sender.clone();
    app.on_submit(move |first, second, third, fourth| {
        let Some(app) = weak.upgrade() else {
            return;
        };
        let (op, args) = match app.get_screen() {
            Screen::Create => ("create", vec![first, second, third, fourth]),
            Screen::Login => ("login", vec![first, second]),
            Screen::Recover => ("recover", vec![first, second, third]),
            Screen::SwitchWorkspace => ("open", vec![first]),
            Screen::Unavailable => ("open", vec!["".into()]),
            _ => return,
        };
        if op == "open" {
            clear_workspace_view(&app);
        }
        set_request(
            &app,
            &send,
            op,
            args.iter().map(ToString::to_string).collect(),
        );
    });
    let weak = app.as_weak();
    let send = sender.clone();
    app.on_lock_workspace(move || {
        if let Some(app) = weak.upgrade() {
            set_request(&app, &send, "lock", vec![]);
        }
    });
}

fn wire_preferences(app: &AppWindow) {
    let weak = app.as_weak();
    app.on_toggle_language(move || {
        if let Some(app) = weak.upgrade() {
            app.set_portuguese(!app.get_portuguese());
            i18n::apply(&app);
        }
    });
    let weak = app.as_weak();
    app.on_dismiss_error(move || {
        if let Some(app) = weak.upgrade() {
            app.set_error_message("".into());
        }
    });
}

fn main() -> Result<(), slint::PlatformError> {
    let app = AppWindow::new()?;
    app.set_portuguese(std::env::var("LANG").is_ok_and(|lang| lang.starts_with("pt")));
    i18n::apply(&app);

    let (sender, worker) = start_worker(app.as_weak());
    wire_navigation(&app, &sender);
    wire_account(&app, &sender);
    wire_preferences(&app);
    screens::wire_all(&app, &sender);

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_activity(move || {
        if let Some(app) = weak.upgrade()
            && app.get_screen() == Screen::Unlocked
        {
            set_request(&app, &send, "activity", vec![]);
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    let timer = Timer::default();
    timer.start(TimerMode::Repeated, Duration::from_secs(2), move || {
        if let Some(app) = weak.upgrade()
            && app.get_screen() == Screen::Unlocked
        {
            set_request(&app, &send, "status", vec![]);
        }
    });

    set_request(&app, &sender, "open", vec![String::new()]);
    let result = app.run();
    timer.stop();
    drop(timer);
    drop(app);
    let _ = sender.send(Request {
        operation: "shutdown",
        fields: vec![],
    });
    drop(sender);
    let _ = worker.join();
    result
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn theme_uses_documented_light_and_dark_surfaces() {
        i_slint_backend_testing::init_no_event_loop();
        let app = AppWindow::new().unwrap();
        let theme = app.global::<Theme>();
        assert_eq!(theme.get_canvas(), slint::Color::from_rgb_u8(21, 22, 28));
        theme.set_dark(false);
        assert_eq!(theme.get_canvas(), slint::Color::from_rgb_u8(250, 249, 245));
    }

    #[cfg(debug_assertions)]
    #[test]
    fn shell_exposes_language_and_theme_actions_to_assistive_technology() {
        use i_slint_backend_testing::ElementHandle;

        i_slint_backend_testing::init_no_event_loop();
        let app = AppWindow::new().unwrap();
        i18n::apply(&app);
        wire_preferences(&app);
        app.show().unwrap();
        ElementHandle::find_by_accessible_label(&app, "Português (Brasil)")
            .next()
            .expect("language switch has an accessible label")
            .invoke_accessible_default_action();
        assert!(app.get_portuguese());
        let light = i18n::tr(true, "ui.theme.light");
        ElementHandle::find_by_accessible_label(&app, light)
            .next()
            .expect("theme switch updates its accessible label")
            .invoke_accessible_default_action();
        assert!(!app.global::<Theme>().get_dark());
    }

    #[test]
    fn shell_lock_clears_workspace_navigation_and_data() {
        i_slint_backend_testing::init_no_event_loop();
        let app = AppWindow::new().unwrap();
        let (sender, _receiver) = mpsc::channel();
        wire_navigation(&app, &sender);
        app.set_screen(Screen::Unlocked);
        app.invoke_navigate(Route::Settings);
        apply_reply(
            &app,
            &sender,
            "home",
            None,
            &["ok".into(), "Private project".into()],
        );
        assert!(app.get_can_go_back());
        apply_reply(
            &app,
            &sender,
            "lock",
            None,
            &[
                "ok".into(),
                "locked".into(),
                "maker".into(),
                "workspace".into(),
                "0".into(),
            ],
        );
        assert_eq!(app.get_screen(), Screen::Login);
        assert_eq!(app.get_route(), Route::Home);
        assert!(!app.get_can_go_back());
        assert_eq!(slint::Model::row_count(&app.get_recent()), 0);
    }

    #[test]
    fn shell_refreshes_home_when_a_project_event_arrives() {
        i_slint_backend_testing::init_no_event_loop();
        let app = AppWindow::new().unwrap();
        let (sender, receiver) = mpsc::channel();
        wire_navigation(&app, &sender);
        app.set_screen(Screen::Unlocked);
        app.set_project_revision("1".into());
        apply_reply(
            &app,
            &sender,
            "status",
            None,
            &[
                "ok".into(),
                "unlocked".into(),
                "maker".into(),
                "workspace".into(),
                "2".into(),
            ],
        );
        assert_eq!(receiver.try_recv().unwrap().operation, "home");
    }

    #[test]
    fn auth_keeps_recovery_key_only_on_the_one_time_screen() {
        i_slint_backend_testing::init_no_event_loop();
        let app = AppWindow::new().unwrap();
        let (sender, _receiver) = mpsc::channel();
        wire_account(&app, &sender);
        apply_reply(
            &app,
            &sender,
            "create",
            None,
            &["ok".into(), "ACCOUNT-KEY".into(), "".into(), "maker".into()],
        );
        assert_eq!(app.get_screen(), Screen::KeySaved);
        assert_eq!(app.get_recovery_value(), "ACCOUNT-KEY");
        app.invoke_change_screen(Screen::Login);
        assert!(app.get_recovery_value().is_empty());
    }

    #[test]
    fn worker_shuts_down_cleanly_on_shutdown_request() {
        i_slint_backend_testing::init_no_event_loop();
        let app = AppWindow::new().unwrap();
        let (sender, worker) = start_worker(app.as_weak());
        sender
            .send(Request {
                operation: "shutdown",
                fields: vec![],
            })
            .unwrap();
        drop(sender);
        worker.join().unwrap();
    }
}
