//! Every screen must open and draw with no server: it shows the failure and offers to try again, never panics.

use gpui_kit::component::ThemeMode;
use gpui_kit::prelude::*;
use gpui_kit::{AnyView, Context, TestAppContext, Window, div};
use stuarty_desktop::route::{NAVIGATION, Route};
use stuarty_desktop::state::AppState;
use stuarty_desktop::{screens, theme};

struct Host(AnyView);

impl Render for Host {
	fn render(&mut self, _: &mut Window, _: &mut Context<Self>) -> impl IntoElement {
		div().size_full().child(self.0.clone())
	}
}

#[gpui_kit::test]
fn every_screen_renders_without_a_server(cx: &mut TestAppContext) {
	cx.update(|cx| {
		gpui_kit::init(cx);
		theme::init(ThemeMode::Dark, cx);
		cx.set_global(AppState::default());
	});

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
