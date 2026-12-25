//! The media library (design 09): every file once, with its origin, tags and uses.

mod details;
mod dialogs;
#[cfg(test)]
mod live;
mod model;

use std::time::Duration;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::Input;
use gpui_kit::component::input::{InputEvent, InputState};
use gpui_kit::component::notification::Notification;
use gpui_kit::component::tab::{Tab, TabBar};
use gpui_kit::component::{Icon, Selectable, Sizable, StyledExt, WindowExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{
	App, Context, Div, Entity, ExternalPaths, ObjectFit, PathPromptOptions, SharedString, Stateful, Subscription,
	Window, div, img, px,
};
use serde_json::{Value, json};

use self::model::{Asset, Library, asset_path, library, matches};
use super::projects::format::{explain, plural};
use super::projects::generate::{self, Target};
use super::projects::thumbs::Thumbs;
use crate::api::{ApiError, Client};
use crate::load::{self, Load};
use crate::state;
use crate::theme::palette;
use crate::ui::Named as _;
use crate::ui::{Tone, badge, empty, failure, icon_tile, loading, mono, page_header};

/// `""` is every kind.
const KINDS: [(&str, &str); 4] = [
	("", "All"),
	("video", "Videos"),
	("image", "Images"),
	("audio", "Sounds"),
];
const POLL_EVERY: Duration = Duration::from_millis(1500);

pub fn icon_of(asset: &Asset) -> IconName {
	match asset.kind.as_str() {
		"video" => IconName::Film,
		"image" => IconName::Image,
		"audio" => IconName::AudioLines,
		_ => IconName::File,
	}
}

pub struct AssetsScreen {
	library: Load<Library>,
	kind: usize,
	tag: Option<String>,
	search: Entity<InputState>,
	selected: Option<String>,
	/// The chosen file with its uses, which the list does not carry.
	detail: Option<Asset>,
	tag_input: Entity<InputState>,
	thumbs: Thumbs,
	polling: bool,
	_subscriptions: Vec<Subscription>,
}

impl AssetsScreen {
	pub fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
		let search = cx.new(|cx| InputState::new(window, cx).placeholder("Search assets\u{2026}"));
		let tag_input = cx.new(|cx| InputState::new(window, cx).placeholder("New tag"));
		let subscriptions = vec![
			cx.subscribe(&search, |_, _, event: &InputEvent, cx| {
				if matches!(event, InputEvent::Change) {
					cx.notify();
				}
			}),
			cx.subscribe_in(&tag_input, window, |screen, _, event: &InputEvent, window, cx| {
				if matches!(event, InputEvent::PressEnter { .. }) {
					screen.add_tag(window, cx);
				}
			}),
		];

		let mut screen = Self {
			library: Load::Loading,
			kind: 0,
			tag: None,
			search,
			selected: None,
			detail: None,
			tag_input,
			thumbs: Thumbs::default(),
			polling: false,
			_subscriptions: subscriptions,
		};
		state::set_next_step(cx, Some("Import a file, or pick one".into()));
		screen.reload(cx);
		screen
	}

	pub fn release_resources(&mut self, window: &mut Window, cx: &mut App) {
		self.thumbs.clear(window, cx);
	}

	fn reload(&mut self, cx: &mut Context<Self>) {
		load::call(cx, library, |screen, result, cx| {
			// A failed refresh keeps the files already on screen.
			if result.is_err() && screen.library.ready().is_some() {
				return;
			}

			screen.library = result.into();
			screen.load_thumbs(cx);

			let Load::Ready(library) = &screen.library else { return };
			let pending = library.assets.iter().any(Asset::pending);
			let still_there = library.assets.iter().any(|a| Some(&a.hash) == screen.selected.as_ref());
			let first = library.assets.first().map(|a| a.hash.clone());

			if !still_there {
				screen.selected = first;
				screen.detail = None;
			}

			screen.load_detail(cx);

			if pending {
				screen.poll(cx);
			}
		});
	}

	/// Reloads from a dialog, which may outlive this screen.
	fn refresher(cx: &mut Context<Self>) -> impl Fn(&mut App) + use<> {
		let screen = cx.entity().downgrade();

		move |cx| {
			// Nothing to refresh when the person already left the screen.
			let _ = screen.update(cx, |screen, cx| screen.reload(cx));
		}
	}

	/// Reads the list again while the server is still reading a file.
	fn poll(&mut self, cx: &mut Context<Self>) {
		if self.polling {
			return;
		}

		self.polling = true;

		cx.spawn(async move |screen, cx| {
			cx.background_executor().timer(POLL_EVERY).await;
			// The screen may be gone, and then nothing waits for the files.
			let _ = screen.update(cx, |screen, cx| {
				screen.polling = false;
				screen.reload(cx);
			});
		})
		.detach();
	}

	fn load_thumbs(&mut self, cx: &mut Context<Self>) {
		let Load::Ready(library) = &self.library else { return };

		for asset in &library.assets {
			if asset.state == "ready" && matches!(asset.kind.as_str(), "video" | "image") {
				let path = format!("{}/thumbnail", asset_path(&asset.hash));

				self.thumbs.request(
					asset.hash.clone(),
					cx,
					move |client| client.get_bytes(&path),
					|screen| &mut screen.thumbs,
				);
			}
		}
	}

	fn load_detail(&mut self, cx: &mut Context<Self>) {
		let Some(hash) = self.selected.clone() else {
			self.detail = None;
			return;
		};
		let wanted = hash.clone();

		load::call(
			cx,
			move |client| client.get::<Asset>(&asset_path(&hash)),
			move |screen, result, _| {
				// Another file may have been chosen meanwhile.
				if screen.selected.as_ref() == Some(&wanted) {
					screen.detail = result.ok();
				}
			},
		);
	}

	fn select(&mut self, hash: String, cx: &mut Context<Self>) {
		self.selected = Some(hash);
		self.detail = None;
		self.load_detail(cx);
		cx.notify();
	}

	/// Sends a change of one file and reads the library again.
	fn change(
		&mut self,
		job: impl FnOnce(&Client) -> Result<Value, ApiError> + Send + 'static,
		window: &mut Window,
		cx: &mut Context<Self>,
	) {
		load::call_in(window, cx, job, |screen, result, window, cx| {
			if let Err(error) = result {
				window.push_notification(Notification::error(explain(&error)), cx);
			}

			screen.reload(cx);
		});
	}

	fn send(&mut self, path: String, body: Value, window: &mut Window, cx: &mut Context<Self>) {
		self.change(move |client| client.post(&path, &body), window, cx);
	}

	fn put(&mut self, path: String, body: Value, window: &mut Window, cx: &mut Context<Self>) {
		self.change(move |client| client.put(&path, &body), window, cx);
	}

	fn add_tag(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let tag = self.tag_input.read(cx).value().trim().to_owned();
		let Some(hash) = self.selected.clone() else { return };

		if tag.is_empty() {
			return;
		}

		self.tag_input.update(cx, |input, cx| input.set_value("", window, cx));
		let path = format!("{}/tags", asset_path(&hash));
		self.send(path, json!({"add": [tag]}), window, cx);
	}

	fn reveal(&mut self, hash: &str, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("{}/reveal", asset_path(hash));

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>(&path, &json!({})),
			|_, result, window, cx| match result {
				Ok(found) => {
					if let Some(path) = found.get("path").and_then(Value::as_str) {
						cx.reveal_path(std::path::Path::new(path));
					}
				}
				Err(error) => window.push_notification(Notification::error(explain(&error)), cx),
			},
		);
	}

	fn import(&mut self, paths: Vec<String>, window: &mut Window, cx: &mut Context<Self>) {
		if paths.is_empty() {
			return;
		}

		window.push_notification(format!("Importing {}\u{2026}", plural(paths.len(), "file")), cx);

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>("/assets/import", &json!({"paths": paths, "wait_ms": 20_000})),
			|screen, result, window, cx| {
				match result {
					Ok(answer) => {
						let failed = answer.get("failed").and_then(Value::as_u64).unwrap_or(0);

						if failed > 0 {
							let note = format!("{failed} file(s) could not be imported.");
							window.push_notification(Notification::warning(note), cx);
						}
					}
					Err(error) => window.push_notification(Notification::error(explain(&error)), cx),
				}

				screen.reload(cx);
			},
		);
	}

	fn browse(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let chosen = cx.prompt_for_paths(PathPromptOptions {
			files: true,
			directories: false,
			multiple: true,
			prompt: Some("Import".into()),
		});

		cx.spawn_in(window, async move |screen, cx| {
			// Cancelling the file window is not an error.
			let Ok(Ok(Some(paths))) = chosen.await else { return };
			let paths = paths.iter().map(|p| p.display().to_string()).collect();

			// The screen may be gone by the time the file window closes.
			let _ = screen.update_in(cx, |screen, window, cx| screen.import(paths, window, cx));
		})
		.detach();
	}

	fn drop_zone(cx: &mut Context<Self>) -> Div {
		let p = palette(cx);

		h_flex()
			.p_4()
			.gap_3()
			.rounded(px(8.))
			.border_1()
			.border_color(p.accent.opacity(0.7))
			.bg(p.surface)
			.child(icon_tile(IconName::Upload, Tone::Accent, cx))
			.child(
				v_flex()
					.flex_1()
					.min_w_0()
					.child(
						div()
							.font_semibold()
							.child("Drop videos, images or audio anywhere: import once, reuse in any project"),
					)
					.child(crate::ui::muted(
						"Stored on this computer by content hash, so the same file is never kept twice.",
						cx,
					)),
			)
			.child(
				Button::new("generate")
					.outline()
					.icon(IconName::Sparkles)
					.label("Generate with AI")
					.tooltip("A paid generation: you see the cost and approve it first")
					.on_click(|_, window, cx| generate::open(Target::Image, window, cx)),
			)
			.child(
				Button::new("browse")
					.primary()
					.icon(IconName::FolderOpen)
					.label("Browse files")
					.on_click(cx.listener(|screen, _, window, cx| screen.browse(window, cx))),
			)
	}

	fn tile(&self, asset: &Asset, cx: &mut Context<Self>) -> Stateful<Div> {
		let p = palette(cx);
		let selected = self.selected.as_ref() == Some(&asset.hash);
		let hash = asset.hash.clone();
		let picture = div()
			.relative()
			.h(px(104.))
			.rounded(px(6.))
			.overflow_hidden()
			.bg(p.sunken)
			.flex()
			.items_center()
			.justify_center()
			.map(|this| match self.thumbs.get(&asset.hash) {
				Some(image) => this.child(img(image).size_full().object_fit(ObjectFit::Cover)),
				None => this.child(Icon::new(icon_of(asset)).size_8().text_color(p.muted)),
			})
			.child(
				h_flex()
					.absolute()
					.top(px(8.))
					.left(px(8.))
					.right(px(8.))
					.justify_between()
					.child(badge(Tone::Neutral, asset.kind_label(), cx))
					.children((asset.projects > 0).then(|| badge(Tone::Neutral, plural(asset.projects, "use"), cx))),
			);

		v_flex()
			.id(SharedString::from(format!("asset-{}", asset.hash)))
			.named(asset.name.clone())
			.cursor_pointer()
			.min_w_0()
			.gap_2()
			.p(px(10.))
			.rounded(px(8.))
			.border_1()
			.border_color(if selected { p.accent } else { p.border })
			.bg(if selected { p.selected } else { p.surface })
			.child(picture)
			.child(div().font_semibold().truncate().child(asset.name.clone()))
			.child(mono(asset.measures()).truncate().text_color(p.muted))
			.on_click(cx.listener(move |screen, _, _, cx| screen.select(hash.clone(), cx)))
	}

	fn header(&self, library: &Library, cx: &mut Context<Self>) -> Div {
		let count = |kind: &str| {
			library
				.assets
				.iter()
				.filter(|a| kind.is_empty() || a.kind == kind)
				.count()
		};
		let tabs = KINDS.map(|(kind, label)| format!("{label} ({})", count(kind)));
		let subtitle = format!(
			"{} indexed \u{b7} {} on disk",
			plural(library.assets.len(), "local asset"),
			library.total_size_text
		);
		let actions = h_flex()
			.gap_2()
			.child(
				TabBar::new("asset-kind")
					.segmented()
					.selected_index(self.kind)
					.children(tabs.map(|label| Tab::new().label(label)))
					.on_click(cx.listener(|screen, index: &usize, _, cx| {
						screen.kind = *index;
						cx.notify();
					})),
			)
			.child(
				div()
					.w(px(220.))
					.child(Input::new(&self.search).prefix(Icon::new(IconName::Search).size_3())),
			);

		page_header("Media Library", subtitle, actions, cx).flex_wrap()
	}

	fn tag_filter(&self, library: &Library, cx: &mut Context<Self>) -> Option<Div> {
		if library.tags_in_use.is_empty() {
			return None;
		}

		let chips: Vec<Button> = library
			.tags_in_use
			.iter()
			.map(|used| {
				let tag = used.tag.clone();

				Button::new(SharedString::from(format!("filter-{tag}")))
					.outline()
					.xsmall()
					.label(tag.clone())
					.selected(self.tag.as_ref() == Some(&tag))
					.on_click(cx.listener(move |screen, _, _, cx| {
						screen.tag = (screen.tag.as_ref() != Some(&tag)).then(|| tag.clone());
						cx.notify();
					}))
			})
			.collect();

		Some(h_flex().gap_1().flex_wrap().children(chips))
	}

	fn grid(&self, library: &Library, cx: &mut Context<Self>) -> Div {
		let kind = KINDS.get(self.kind).map_or("", |(kind, _)| kind);
		let query = self.search.read(cx).value().to_string();
		let tiles: Vec<Stateful<Div>> = library
			.assets
			.iter()
			.filter(|a| matches(a, kind, self.tag.as_deref(), &query))
			.map(|a| self.tile(a, cx))
			.collect();

		if tiles.is_empty() {
			let (title, hint) = if library.assets.is_empty() {
				("The library is empty", "Drop files here or press Browse files.")
			} else {
				("Nothing matches", "Change the filter or the search.")
			};

			return v_flex().child(empty(IconName::Film, title, hint, cx));
		}

		div().grid().grid_cols(3).gap(px(12.)).children(tiles)
	}
}

impl Render for AssetsScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let main = v_flex()
			.id("assets-main")
			.flex_1()
			.min_w_0()
			.h_full()
			.overflow_y_scroll()
			.p(px(24.))
			.gap(px(14.));
		let (main, drawer) = match &self.library {
			Load::Loading => (main.child(loading(cx)), None),
			Load::Failed(error) => (
				main.child(failure(error, cx.listener(|screen, _, _, cx| screen.reload(cx)), cx)),
				None,
			),
			Load::Ready(library) => {
				let main = main
					.child(self.header(library, cx))
					.child(Self::drop_zone(cx))
					.children(self.tag_filter(library, cx))
					.child(self.grid(library, cx));
				let drawer = self.detail.as_ref().map(|asset| self.drawer(asset, cx));

				(main, drawer)
			}
		};

		h_flex()
			.id("assets")
			.size_full()
			.items_stretch()
			.on_drop(cx.listener(|screen, dropped: &ExternalPaths, window, cx| {
				let paths = dropped.paths().iter().map(|p| p.display().to_string()).collect();
				screen.import(paths, window, cx);
			}))
			.child(main)
			.children(drawer)
	}
}
