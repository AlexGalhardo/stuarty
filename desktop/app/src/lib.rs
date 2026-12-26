//! Stuarty Desktop: the native studio, built with GPUI Kit over the local HTTP API of the Stuarty server.

// The theme is one large `json!` literal.
#![recursion_limit = "256"]

pub mod api;
pub mod app;
pub mod diagnostics;
pub mod format;
pub mod load;
pub mod route;
pub mod screens;
pub mod shell;
pub mod state;
#[cfg(test)]
pub(crate) mod testkit;
pub mod theme;
pub mod ui;
pub mod updater;

use gpui_kit::component::{ThemeMode, TitleBar};
use gpui_kit::prelude::*;
use gpui_kit::{Bounds, WindowBounds, WindowOptions, px, size};

pub use app::Options;

pub fn run(options: Options) {
	diagnostics::install_panic_hook();
	updater::cleanup_in_background();

	gpui_kit::application()
		.with_assets(gpui_kit::assets::AllAssets)
		.run(move |cx| {
			gpui_kit::init(cx);
			theme::init(
				if options.light {
					ThemeMode::Light
				} else {
					ThemeMode::Dark
				},
				cx,
			);
			app::bind_keys(cx);
			cx.on_window_closed(|cx, _| {
				if cx.windows().is_empty() {
					cx.quit();
				}
			})
			.detach();

			let bounds = Bounds::centered(None, size(px(1440.), px(900.)), cx);
			let window_options = WindowOptions {
				window_bounds: Some(WindowBounds::Windowed(bounds)),
				window_min_size: Some(size(px(1100.), px(700.))),
				app_id: Some("stuarty".to_owned()),
				..TitleBar::window_options()
			};

			gpui_kit::open_window(window_options, cx, |window, cx| {
				window.set_window_title("Stuarty");
				cx.new(|cx| app::Studio::new(options, window, cx))
			})
			.detach_and_log_err(cx);
		});
}
