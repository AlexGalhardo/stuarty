//! Shared headless window and login helpers for ignored live-server UI tests.
//! Run against a throwaway workspace with `STUARTY_HOME`, `STUARTY_ADDR` and `STUARTY_DESKTOP_LOGIN=user:password`
//! set: `cargo test -- --ignored --test-threads=1`.

// Live UI tests stop at the first missing precondition.
#![allow(clippy::expect_used)]

use std::time::{SystemTime, UNIX_EPOCH};

use gpui_kit::component::{Root, ThemeMode, WindowExt};
use gpui_kit::prelude::*;
use gpui_kit::test::TestWindowExt;
use gpui_kit::{Context, Entity, TestAppContext, VisualTestContext, Window, div};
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

/// Returns a client signed in as the test user.
pub fn sign_in() -> Client {
	let login = std::env::var("STUARTY_DESKTOP_LOGIN").unwrap_or_default();
	let (user, password) = login.split_once(':').unwrap_or_default();

	assert!(
		std::env::var_os("STUARTY_HOME").is_some() && !password.is_empty(),
		"set STUARTY_HOME and STUARTY_DESKTOP_LOGIN to a throwaway workspace"
	);

	let client = Client::connect().and_then(|client| {
		client.auth_post::<Value>("/account/login", &json!({"identity": user, "password": password}))?;
		Ok(client)
	});

	match client {
		Ok(client) => client,
		Err(error) => panic!("cannot sign in: {error}"),
	}
}

/// Opens a blank headless window signed in to the live server.
pub fn window(cx: &mut TestAppContext) -> (Client, &mut VisualTestContext) {
	let client = sign_in();

	cx.update(|cx| {
		gpui_kit::init(cx);
		theme::init(ThemeMode::Dark, cx);
		cx.set_global(AppState::default());
		state::set_client(cx, Some(client.clone()));
	});

	let (_, visual) = cx.add_window_view(|window, cx| Root::new(cx.new(|_| Blank), window, cx));

	(client, visual)
}

/// Opens a screen in a headless window, signed in, and waits for its initial loads to settle.
pub fn open<V: Render>(
	cx: &mut TestAppContext,
	new: impl FnOnce(&mut Window, &mut Context<V>) -> V + 'static,
) -> (Entity<V>, Client, &mut VisualTestContext) {
	let client = sign_in();
	let signed = client.clone();

	cx.update(|cx| {
		gpui_kit::init(cx);
		theme::init(ThemeMode::Dark, cx);
		cx.set_global(AppState::default());
		state::set_client(cx, Some(signed));
	});

	let mut screen = None;
	let (_, cx) = cx.add_window_view(|window, cx| {
		let view = cx.new(|cx| new(window, cx));
		screen = Some(view.clone());
		Root::new(view, window, cx)
	});
	cx.run_until_parked();

	match screen {
		Some(screen) => (screen, client, cx),
		None => panic!("the window built no screen"),
	}
}

/// Clicks the element with this id and waits for any spawned work to settle.
pub fn click(cx: &mut VisualTestContext, id: impl Into<String>) {
	let id = gpui_kit::SharedString::from(id.into());

	cx.update(|window, cx| {
		window.render_frame(cx);
		window.click(id, cx);
	});
	cx.run_until_parked();
}

/// Replaces the text of an input, as typing would.
pub fn type_into(cx: &mut VisualTestContext, input: &Entity<gpui_kit::component::input::InputState>, value: &str) {
	let value = value.to_owned();

	cx.update(|window, cx| input.update(cx, |input, cx| input.set_value(value, window, cx)));
	cx.run_until_parked();
}

/// Returns a name the server accepts that does not collide with earlier runs.
pub fn unique(prefix: &str) -> String {
	let now = SystemTime::now().duration_since(UNIX_EPOCH).unwrap_or_default();

	format!("{prefix} {}", now.as_millis() % 1_000_000_000)
}

/// Reports whether a dialog is currently open in the test window.
pub fn dialog_open(cx: &mut VisualTestContext) -> bool {
	cx.run_until_parked();
	cx.update(|window, cx| window.has_active_dialog(cx))
}
