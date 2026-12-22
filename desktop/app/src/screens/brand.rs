//! The brand kit (design 10): the colours, fonts and logo that templates and agents use.

mod dialogs;
mod kit;
#[cfg(test)]
mod live;

use std::path::PathBuf;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::notification::Notification;
use gpui_kit::component::{Sizable, StyledExt, WindowExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{
	AnyElement, App, Context, Div, Hsla, ObjectFit, PathPromptOptions, SharedString, Window, div, img, px, rgb,
};
use serde::Deserialize;
use serde_json::{Value, json};

use self::kit::{INK, Kit, PAPER, readability, rgb_of, title};
use super::projects::format::explain;
use super::projects::thumbs::Thumbs;
use crate::api::{ApiError, Client, encode};
use crate::load::{self, Load};
use crate::state;
use crate::theme::{FONT, MONO, palette};
use crate::ui::{Tone, badge, card, empty, failure, loading, muted, page, page_header, row};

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

			// The screen may be gone by the time the file window closes.
			let _ = screen.update_in(cx, |_, window, cx| {
				let written = serde_json::to_vec_pretty(&kit)
					.map_err(std::io::Error::from)
					.and_then(|json| std::fs::write(&path, json));
				let note = match written {
					Ok(()) => Notification::success(format!("Saved to {}", path.display())),
					Err(error) => Notification::error(format!("The file was not written: {error}")),
				};
				window.push_notification(note, cx);
			});
		})
		.detach();
	}

	fn swatch(&self, name: &str, hex: &str, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let value = rgb_of(hex);
		let fill: Hsla = value.map_or(p.raised, |v| rgb(v).into());
		let note = value.map(|v| {
			let (ratio, level, light_text) = readability(v);
			let tone = if ratio >= 4.5 { Tone::Success } else { Tone::Warning };
			(tone, format!("{level} {ratio:.1}:1"), light_text)
		});
		let text: Hsla = match &note {
			Some((_, _, true)) => rgb(PAPER).into(),
			_ => rgb(INK).into(),
		};
		let (edit, remove) = (name.to_owned(), name.to_owned());

		v_flex()
			.min_w_0()
			.gap_2()
			.p(px(10.))
			.rounded(px(8.))
			.border_1()
			.border_color(p.border)
			.bg(p.raised)
			.child(
				div()
					.h(px(56.))
					.flex()
					.items_center()
					.justify_center()
					.rounded(px(6.))
					.border_1()
					.border_color(p.border)
					.bg(fill)
					.text_color(text)
					.font_semibold()
					.child("Aa"),
			)
			.child(div().font_semibold().truncate().child(title(name)))
			.child(
				h_flex()
					.justify_between()
					.gap_1()
					.child(crate::ui::mono(hex.to_owned()).text_color(p.muted))
					.children(note.map(|(tone, label, _)| badge(tone, label, cx))),
			)
			.child(
				h_flex()
					.gap_1()
					.child(
						Button::new(SharedString::from(format!("edit-{name}")))
							.ghost()
							.xsmall()
							.label("Edit")
							.on_click(
								cx.listener(move |screen, _, window, cx| screen.colour(Some(edit.clone()), window, cx)),
							),
					)
					.child(
						Button::new(SharedString::from(format!("remove-{name}")))
							.ghost()
							.xsmall()
							.label("Remove")
							.on_click(cx.listener(move |screen, _, window, cx| {
								let name = remove.clone();
								screen.save(
									move |kit| {
										kit.colors.remove(&name);
									},
									window,
									cx,
								);
							})),
					),
			)
	}

	fn colours(&self, kit: &Kit, cx: &mut Context<Self>) -> Div {
		let swatches: Vec<Div> = kit
			.colors
			.iter()
			.map(|(name, hex)| self.swatch(name, hex, cx))
			.collect();

		card(cx)
			.child(
				h_flex()
					.justify_between()
					.child(div().font_semibold().child("Brand Colour Palette"))
					.child(badge(Tone::Success, "Used by templates and agents", cx)),
			)
			.map(|this| {
				if swatches.is_empty() {
					this.child(empty(
						IconName::Palette,
						"No colours yet",
						"Add the colours your videos, thumbnails and posts use.",
						cx,
					))
				} else {
					this.child(div().grid().grid_cols(5).gap(px(12.)).children(swatches))
				}
			})
	}

	/// A sample line in a face this app has loaded; other faces are only named.
	fn sample(
		face: &'static str,
		weight: f32,
		text: &'static str,
		about: String,
		origin: &'static str,
		cx: &App,
	) -> Div {
		let p = palette(cx);

		row(cx)
			.bg(p.background)
			.justify_between()
			.child(
				v_flex()
					.min_w_0()
					.child(
						div()
							.font_family(face)
							.font_weight(gpui_kit::FontWeight(weight))
							.text_size(px(if weight >= 700. { 17. } else { 14. }))
							.child(text),
					)
					.child(muted(about, cx)),
			)
			.child(badge(Tone::Neutral, origin, cx))
	}

	fn typography(&self, data: &Data, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let loaded = |family: &str| data.bundled.iter().any(|f| f.family == family);
		let mut samples = Vec::new();

		if loaded(FONT) {
			for (weight, text, role) in [
				(700., "Five Filming Mistakes", "Thumbnail display"),
				(700., "LIGHT FROM THE FRONT", "Vertical captions"),
				(400., "Clear, readable editorial prose.", "Body and subtitles"),
			] {
				let about = format!("{role} \u{b7} {FONT} {weight:.0}");
				samples.push(Self::sample(FONT, weight, text, about, "Bundled", cx));
			}
		}

		if loaded(MONO) {
			let about = format!("Timecodes and specs \u{b7} {MONO} 500");
			samples.push(Self::sample(
				MONO,
				500.,
				"1080x1920 \u{b7} 30fps \u{b7} -14 LUFS",
				about,
				"Bundled",
				cx,
			));
		}

		let others = data
			.bundled
			.iter()
			.filter(|f| f.family != FONT && f.family != MONO)
			.map(|f| f.family.clone())
			.collect::<Vec<_>>()
			.join(", ");

		let brand: Vec<Div> = data
			.kit
			.fonts
			.iter()
			.map(|(family, font)| {
				let weights = font
					.files
					.iter()
					.map(|f| f.weight.to_string())
					.collect::<Vec<_>>()
					.join(", ");
				let removed = family.clone();

				row(cx)
					.bg(p.background)
					.justify_between()
					.child(
						v_flex()
							.min_w_0()
							.child(div().font_semibold().child(family.clone()))
							.child(muted(format!("Brand font \u{b7} weights {weights}"), cx)),
					)
					.child(
						Button::new(SharedString::from(format!("remove-font-{family}")))
							.ghost()
							.small()
							.label("Remove")
							.on_click(cx.listener(move |screen, _, window, cx| {
								let family = removed.clone();
								screen.save(
									move |kit| {
										kit.fonts.remove(&family);
									},
									window,
									cx,
								);
							})),
					)
			})
			.collect();

		card(cx)
			.child(
				h_flex()
					.justify_between()
					.child(div().font_semibold().child("Typography Pairing"))
					.child(
						Button::new("add-font")
							.outline()
							.small()
							.icon(IconName::Plus)
							.label("Add font")
							.on_click(cx.listener(|_, _, window, cx| {
								let refresh = Self::refresher(cx);
								dialogs::open_font(window, cx, refresh);
							})),
					),
			)
			.children(brand)
			.children(samples)
			.children((!others.is_empty()).then(|| muted(format!("Also bundled: {others}."), cx)))
	}

	fn logos(&self, kit: &Kit, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let picture = self.thumbs.get(&kit.logo);
		let tile = |background: u32, label: &'static str, ink: u32| {
			let text: Hsla = rgb(ink).into();

			v_flex()
				.flex_1()
				.h(px(110.))
				.items_center()
				.justify_center()
				.gap_2()
				.rounded(px(6.))
				.border_1()
				.border_color(p.border)
				.bg(rgb(background))
				.children(
					picture
						.clone()
						.map(|image| img(image).h(px(60.)).w(px(140.)).object_fit(ObjectFit::Contain)),
				)
				.child(div().text_size(px(12.)).text_color(text.opacity(0.7)).child(label))
		};
		let has_logo = !kit.logo.is_empty();

		card(cx)
			.child(
				h_flex()
					.justify_between()
					.child(div().font_semibold().child("Logo and watermark"))
					.child(
						h_flex()
							.gap_2()
							.when(has_logo, |this| {
								this.child(Button::new("remove-logo").ghost().small().label("Remove").on_click(
									cx.listener(|screen, _, window, cx| {
										screen.save(|kit| kit.logo.clear(), window, cx);
									}),
								))
							})
							.child(
								Button::new("upload-logo")
									.outline()
									.small()
									.icon(IconName::Upload)
									.label("Upload logo")
									.on_click(cx.listener(|screen, _, window, cx| screen.choose_logo(window, cx))),
							),
					),
			)
			.map(|this| {
				if has_logo {
					this.child(
						h_flex()
							.gap_3()
							.child(tile(INK, "On dark", PAPER))
							.child(tile(0xFAF9F5, "On light", INK)),
					)
				} else {
					this.child(empty(
						IconName::Image,
						"No logo yet",
						"A PNG with a transparent background works on both canvases.",
						cx,
					))
				}
			})
	}

	fn content(&self, data: &Data, cx: &mut Context<Self>) -> AnyElement {
		v_flex()
			.gap_4()
			.child(self.colours(&data.kit, cx))
			.child(
				h_flex()
					.items_start()
					.gap_4()
					.child(self.typography(data, cx).flex_1().min_w_0())
					.child(self.logos(&data.kit, cx).w(px(440.)).flex_shrink_0()),
			)
			.into_any_element()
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
