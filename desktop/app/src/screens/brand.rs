//! The brand kit (design 10): the colours, fonts and logo that templates and agents use.

mod dialogs;
mod kit;
#[cfg(test)]
mod live;
mod view;

use std::path::PathBuf;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::notification::Notification;
use gpui_kit::component::{WindowExt, h_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, Context, PathPromptOptions, Window};
use serde::Deserialize;
use serde_json::{Value, json};

use self::kit::Kit;
use super::projects::format::explain;
use super::projects::thumbs::Thumbs;
use crate::api::{ApiError, Client, encode};
use crate::load::{self, Load};
use crate::state;
use crate::ui::{failure, loading, page, page_header};

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
struct Family {
	family: String,
	weights: Vec<u16>,
}

struct Data {
	kit: Kit,
	bundled: Vec<Family>,
}

fn read(client: &Client) -> Result<Data, ApiError> {
	#[derive(Deserialize)]
	struct Fonts {
		#[serde(default)]
		fonts: Vec<Family>,
	}

	Ok(Data {
		kit: client.get("/brand-kit")?,
		bundled: client.get::<Fonts>("/fonts")?.fonts,
	})
}

/// Applies `edit` to the kit the server holds now, not to the copy on screen: an agent or an earlier change may
/// have moved it, and a save replaces all of it.
fn change_kit(client: &Client, edit: impl FnOnce(&mut Kit)) -> Result<(), ApiError> {
	let mut kit: Kit = client.get("/brand-kit")?;
	edit(&mut kit);

	client.put::<Value>("/brand-kit", &kit).map(drop)
}

/// Imports an image into the library and makes it the logo.
fn upload_logo(client: &Client, path: &str) -> Result<(), ApiError> {
	let imported: Value = client.post("/assets/import", &json!({"paths": [path], "wait_ms": 20_000}))?;
	let asset = imported.pointer("/assets/0");

	let logo = asset
		.and_then(|a| a.get("hash"))
		.and_then(Value::as_str)
		.ok_or_else(|| {
			let why = asset
				.and_then(|a| a.pointer("/error/message"))
				.and_then(Value::as_str)
				.unwrap_or("the file was not imported");
			ApiError::Offline(why.to_owned())
		})?
		.to_owned();

	change_kit(client, |kit| kit.logo = logo)
}

pub struct BrandScreen {
	data: Load<Data>,
	thumbs: Thumbs,
}

impl BrandScreen {
	pub fn new(_window: &mut Window, cx: &mut Context<Self>) -> Self {
		let mut screen = Self {
			data: Load::Loading,
			thumbs: Thumbs::default(),
		};
		screen.reload(cx);
		screen
	}

	pub fn release_resources(&mut self, window: &mut Window, cx: &mut App) {
		self.thumbs.clear(window, cx);
	}

	fn reload(&mut self, cx: &mut Context<Self>) {
		load::call(cx, read, |screen, result, cx| {
			// A failed refresh keeps the kit already on screen.
			if result.is_err() && screen.data.ready().is_some() {
				return;
			}

			screen.data = result.into();
			screen.load_logo(cx);

			let next = screen
				.data
				.ready()
				.filter(|d| d.kit.colors.is_empty())
				.map(|_| "Add your first colour".into());
			state::set_next_step(cx, next);
		});
	}

	fn load_logo(&mut self, cx: &mut Context<Self>) {
		let Some(hash) = self.data.ready().map(|d| d.kit.logo.clone()).filter(|h| !h.is_empty()) else {
			return;
		};
		let path = format!("/assets/{}/thumbnail", encode(&hash));

		self.thumbs.request(
			hash,
			cx,
			move |client| client.get_bytes(&path),
			|screen| &mut screen.thumbs,
		);
	}

	/// Reloads from a dialog, which may outlive this screen.
	fn refresher(cx: &mut Context<Self>) -> impl Fn(&mut App) + use<> {
		let screen = cx.entity().downgrade();

		move |cx| {
			// Nothing to refresh when the person already left the screen.
			let _ = screen.update(cx, |screen, cx| screen.reload(cx));
		}
	}

	fn kit(&self) -> Kit {
		self.data.ready().map(|d| d.kit.clone()).unwrap_or_default()
	}

	fn save(&mut self, edit: impl FnOnce(&mut Kit) + Send + 'static, window: &mut Window, cx: &mut Context<Self>) {
		load::call_in(
			window,
			cx,
			move |client| change_kit(client, edit),
			|screen, result, window, cx| {
				if let Err(error) = result {
					window.push_notification(Notification::error(explain(&error)), cx);
				}

				screen.reload(cx);
			},
		);
	}

	fn colour(&mut self, current: Option<String>, window: &mut Window, cx: &mut Context<Self>) {
		let refresh = Self::refresher(cx);

		dialogs::open_colour(self.kit(), current, window, cx, refresh);
	}

	fn choose_logo(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let chosen = cx.prompt_for_paths(PathPromptOptions {
			files: true,
			directories: false,
			multiple: false,
			prompt: Some("Use as logo".into()),
		});

		cx.spawn_in(window, async move |screen, cx| {
			// Cancelling the file window is not an error.
			let Ok(Ok(Some(paths))) = chosen.await else { return };
			let Some(path) = paths.first().map(|p| p.display().to_string()) else {
				return;
			};

			// The screen may be gone by the time the file window closes.
			let _ = screen.update_in(cx, |_, window, cx| {
				load::call_in(
					window,
					cx,
					move |client| upload_logo(client, &path),
					|screen, result, window, cx| {
						if let Err(error) = result {
							window.push_notification(Notification::error(explain(&error)), cx);
						}

						screen.reload(cx);
					},
				);
			});
		})
		.detach();
	}

	fn export(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let folder = std::env::var_os("USERPROFILE")
			.or_else(|| std::env::var_os("HOME"))
			.map(PathBuf::from)
			.unwrap_or_default();
		let kit = self.kit();
		let chosen = cx.prompt_for_new_path(&folder, Some("brand-kit.json"));

		cx.spawn_in(window, async move |screen, cx| {
			// Cancelling the file window is not an error.
			let Ok(Ok(Some(path))) = chosen.await else { return };

			let target = path.clone();
			let written = cx
				.background_spawn(async move {
					serde_json::to_vec_pretty(&kit)
						.map_err(std::io::Error::from)
						.and_then(|json| std::fs::write(&target, json))
				})
				.await;

			// The screen may be gone by the time the file window closes.
			let _ = screen.update_in(cx, |_, window, cx| {
				let note = match written {
					Ok(()) => Notification::success(format!("Saved to {}", path.display())),
					Err(error) => Notification::error(format!("The file was not written: {error}")),
				};
				window.push_notification(note, cx);
			});
		})
		.detach();
	}
}

impl Render for BrandScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let ready = self.data.ready().is_some();
		let actions = h_flex().gap_2().when(ready, |this| {
			this.child(
				Button::new("export-kit")
					.outline()
					.icon(IconName::Download)
					.label("Export Brand JSON")
					.on_click(cx.listener(|screen, _, window, cx| screen.export(window, cx))),
			)
			.child(
				Button::new("add-colour")
					.primary()
					.icon(IconName::Plus)
					.label("Add color token")
					.on_click(cx.listener(|screen, _, window, cx| screen.colour(None, window, cx))),
			)
		});
		let header = page_header(
			"Brand Kit",
			"Keep colours, typography and the logo consistent across every video, thumbnail and post.",
			actions,
			cx,
		);
		let body = match &self.data {
			Load::Loading => loading(cx).into_any_element(),
			Load::Failed(error) => failure(error, cx.listener(|screen, _, _, cx| screen.reload(cx)), cx),
			Load::Ready(data) => self.content(data, cx),
		};

		page("brand").child(header).child(body)
	}
}
