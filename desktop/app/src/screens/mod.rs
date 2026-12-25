//! One module per screen. A screen is built when it is opened and dropped when the person leaves it.

mod account;
mod approvals;
mod assets;
pub mod auth;
mod brand;
mod connections;
mod history;
mod home;
mod image;
mod memory;
mod project;
mod projects;
mod publishing;
mod record;
mod settings;
mod skills;
mod sound;
mod video;
mod webhooks;
mod writing;

use gpui_kit::{AnyView, App, AppContext, Context, Render, Window};

use crate::route::Route;

pub fn build(route: &Route, window: &mut Window, cx: &mut App) -> AnyView {
	fn view<V: Render>(
		window: &mut Window,
		cx: &mut App,
		new: impl FnOnce(&mut Window, &mut Context<V>) -> V,
	) -> AnyView {
		cx.new(|cx| new(window, cx)).into()
	}

	match route.clone() {
		Route::Home => view(window, cx, home::HomeScreen::new),
		Route::Projects => view(window, cx, projects::ProjectsScreen::new),
		Route::Project(id) => view(window, cx, |w, cx| project::ProjectScreen::new(id, w, cx)),
		Route::Writing => view(window, cx, writing::WritingScreen::new),
		Route::Record => view(window, cx, record::RecordScreen::new),
		Route::Video(id) => view(window, cx, |w, cx| video::VideoScreen::new(id, w, cx)),
		Route::Image(id) => view(window, cx, |w, cx| image::ImageScreen::new(id, w, cx)),
		Route::Sound(id) => view(window, cx, |w, cx| sound::SoundScreen::new(id, w, cx)),
		Route::History => view(window, cx, history::HistoryScreen::new),
		Route::Assets => view(window, cx, assets::AssetsScreen::new),
		Route::BrandKit => view(window, cx, brand::BrandScreen::new),
		Route::Skills => view(window, cx, skills::SkillsScreen::new),
		Route::Memory => view(window, cx, memory::MemoryScreen::new),
		Route::Approvals => view(window, cx, approvals::ApprovalsScreen::new),
		Route::Publishing => view(window, cx, publishing::PublishingScreen::new),
		Route::Connections => view(window, cx, connections::ConnectionsScreen::new),
		Route::Webhooks => view(window, cx, webhooks::WebhooksScreen::new),
		Route::Settings => view(window, cx, settings::SettingsScreen::new),
		Route::Account => view(window, cx, account::AccountScreen::new),
	}
}

/// Releases decoded GPUI images and textures retained by a screen before it is dropped.
pub fn release(screen: &AnyView, window: &mut Window, cx: &mut App) {
	if let Ok(view) = screen.clone().downcast::<projects::ProjectsScreen>() {
		view.update(cx, |screen, cx| screen.release_resources(window, cx));
	} else if let Ok(view) = screen.clone().downcast::<assets::AssetsScreen>() {
		view.update(cx, |screen, cx| screen.release_resources(window, cx));
	} else if let Ok(view) = screen.clone().downcast::<brand::BrandScreen>() {
		view.update(cx, |screen, cx| screen.release_resources(window, cx));
	} else if let Ok(view) = screen.clone().downcast::<video::VideoScreen>() {
		view.update(cx, |screen, cx| screen.release_resources(window, cx));
	} else if let Ok(view) = screen.clone().downcast::<image::ImageScreen>() {
		view.update(cx, |screen, cx| screen.release_resources(window, cx));
	}
}
