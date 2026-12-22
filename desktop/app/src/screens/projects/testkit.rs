//! A window signed in to a real server, for the tests that drive views. They are ignored by default; run them
//! against a throwaway workspace with `STUARTY_HOME`, `STUARTY_BIN`, `STUARTY_ADDR` and
//! `STUARTY_DESKTOP_LOGIN=user:password` set: `cargo test -- --ignored --test-threads=1`.

// A test stops at the first thing that is not there.
#![allow(clippy::expect_used)]

use std::time::{SystemTime, UNIX_EPOCH};

use gpui_kit::component::{Root, ThemeMode, WindowExt};
use gpui_kit::prelude::*;
use gpui_kit::{Context, TestAppContext, VisualTestContext, Window, div};
use serde_json::{Value, json};

use crate::api::Client;
use crate::state::{self, AppState};
use crate::theme;

struct Blank;

impl Render for Blank {
	fn render(&mut self, _: &mut Window, _: &mut Context<Self>) -> impl IntoElement {
		div()
	}
}

pub fn window(cx: &mut TestAppContext) -> (Client, &mut VisualTestContext) {
	let login = std::env::var("STUARTY_DESKTOP_LOGIN").expect("STUARTY_DESKTOP_LOGIN is set");
	let (user, password) = login.split_once(':').expect("user:password");
	let client = Client::connect().expect("a server");
	client
		.auth_post::<Value>("/account/login", &json!({"identity": user, "password": password}))
		.expect("a sign-in");

	cx.update(|cx| {
		gpui_kit::init(cx);
		theme::init(ThemeMode::Dark, cx);
		cx.set_global(AppState::default());
		state::set_client(cx, Some(client.clone()));
	});

	let (_, visual) = cx.add_window_view(|window, cx| Root::new(cx.new(|_| Blank), window, cx));

	(client, visual)
}

/// A name the server accepts, not used by an earlier run.
pub fn unique(prefix: &str) -> String {
	let now = SystemTime::now().duration_since(UNIX_EPOCH).unwrap_or_default();

	format!("{prefix} {}", now.as_millis() % 1_000_000_000)
}

pub fn dialog_open(cx: &mut VisualTestContext) -> bool {
	cx.run_until_parked();
	cx.update(|window, cx| window.has_active_dialog(cx))
}
