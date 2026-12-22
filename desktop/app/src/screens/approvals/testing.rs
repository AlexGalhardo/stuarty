//! Drives a screen against a real server, as a person would. These tests are ignored by default; run them with
//! `STUARTY_HOME` (a throwaway workspace), `STUARTY_ADDR` and `STUARTY_DESKTOP_LOGIN=user:password` set, and
//! `cargo test -- --ignored --test-threads=1`.

use gpui_kit::base::Root;
use gpui_kit::component::ThemeMode;
use gpui_kit::test::TestWindowExt;
use gpui_kit::{AppContext, Context, Entity, Render, TestAppContext, VisualTestContext, Window};
use serde_json::{Value, json};

use crate::api::Client;
use crate::state::{self, AppState};
use crate::theme;

/// A client signed in as the person.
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

/// Opens a screen in a headless window, signed in, and waits for what it loads.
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

/// Clicks the element with this id and waits for what it starts.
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
