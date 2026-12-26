//! Every screen must open and draw with no server: it shows the failure and offers to try again, never panics.

use gpui_kit::component::{Root, ThemeMode};
use gpui_kit::prelude::*;
use gpui_kit::test::TestWindowExt;
use gpui_kit::{AnyView, Context, SharedString, TestAppContext, Window, div};
use stuarty_desktop::route::{NAVIGATION, Route};
use stuarty_desktop::screens::auth::{AccountState, AuthView};
use stuarty_desktop::state::AppState;
use stuarty_desktop::{screens, theme};

struct Host(AnyView);

impl Render for Host {
	fn render(&mut self, _: &mut Window, _: &mut Context<Self>) -> impl IntoElement {
		div().size_full().child(self.0.clone())
	}
}

fn init_app(cx: &mut TestAppContext) {
	cx.update(|cx| {
		gpui_kit::init(cx);
		theme::init(ThemeMode::Dark, cx);
		cx.set_global(AppState::default());
	});
}

#[gpui_kit::test]
fn every_screen_renders_without_a_server(cx: &mut TestAppContext) {
	init_app(cx);

	let routes = NAVIGATION.iter().flat_map(|(_, routes)| routes.iter().cloned()).chain([
		Route::Settings,
		Route::Account,
		Route::Project("p1".to_owned()),
		Route::Video(Some("p1".to_owned())),
		Route::Image(Some("i1".to_owned())),
		Route::Sound(Some("a1".to_owned())),
	]);

	for route in routes {
		cx.add_window(|window, cx| Host(screens::build(&route, window, cx)));
		cx.run_until_parked();
	}
}

#[gpui_kit::test]
fn auth_view_renders_create_signin_two_factor_and_recover_steps(cx: &mut TestAppContext) {
	init_app(cx);

	// Create step.
	let (_, visual) = cx.add_window_view(|window, cx| {
		let view = cx.new(|cx| AuthView::new(AccountState::none(), window, cx));
		Root::new(view, window, cx)
	});
	visual.update(|window, cx| window.render_frame(cx));
	visual.run_until_parked();

	// SignIn step, then click "I forgot my password" ("other") to render Recover step.
	let (_, visual) = cx.add_window_view(|window, cx| {
		let view = cx.new(|cx| AuthView::new(AccountState::locked("alice".to_owned()), window, cx));
		Root::new(view, window, cx)
	});
	visual.update(|window, cx| {
		window.render_frame(cx);
		window.click(SharedString::from("other"), cx);
	});
	visual.run_until_parked();
	visual.update(|window, cx| window.render_frame(cx));

	// TwoFactor step.
	let (_, visual) = cx.add_window_view(|window, cx| {
		let view = cx.new(|cx| AuthView::new(AccountState::two_factor("alice".to_owned()), window, cx));
		Root::new(view, window, cx)
	});
	visual.update(|window, cx| window.render_frame(cx));
	visual.run_until_parked();
}

#[gpui_kit::test]
fn settings_screen_renders_updates_diagnostics_and_system_sub_tabs(cx: &mut TestAppContext) {
	init_app(cx);

	let (_, visual) = cx.add_window_view(|window, cx| {
		let screen = screens::build(&Route::Settings, window, cx);
		Root::new(cx.new(|_| Host(screen)), window, cx)
	});
	visual.run_until_parked();

	for section_id in [
		"section-Updates",
		"section-Diagnostics & Reports",
		"section-Workspace & system",
		"section-Tools & transcription",
	] {
		visual.update(|window, cx| {
			window.render_frame(cx);
			window.click(SharedString::from(section_id), cx);
		});
		visual.run_until_parked();
		visual.update(|window, cx| window.render_frame(cx));
	}
}
