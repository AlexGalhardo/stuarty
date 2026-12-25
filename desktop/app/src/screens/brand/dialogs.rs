//! A new or changed colour, and a font file for a family of the kit.

use std::rc::Rc;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::Button;
use gpui_kit::component::input::{Input, InputState};
use gpui_kit::component::tab::{Tab, TabBar};
use gpui_kit::component::{WindowExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, Context, Entity, PathPromptOptions, Window, div, px};
use serde_json::{Value, json};

use super::change_kit;
use super::kit::{FontFile, Kit, title, token};
use crate::load;
use crate::screens::projects::dialog::{self, Submit};
use crate::screens::projects::format::explain;
use crate::theme::palette;
use crate::ui::{field, muted};

#[cfg(test)]
#[path = "dialogs_live.rs"]
pub(super) mod live;

type Saved = Rc<dyn Fn(&mut App)>;

struct Colour {
	kit: Kit,
	/// The token being changed, `None` for a new one.
	current: Option<String>,
	name: Entity<InputState>,
	hex: Entity<InputState>,
	error: Option<String>,
	busy: bool,
	saved: Saved,
}

pub fn open_colour(
	kit: Kit,
	current: Option<String>,
	window: &mut Window,
	cx: &mut App,
	saved: impl Fn(&mut App) + 'static,
) {
	let heading = if current.is_some() {
		"Change colour"
	} else {
		"Add colour token"
	};
	let name = current.as_deref().map(title).unwrap_or_default();
	let hex = current
		.as_ref()
		.and_then(|c| kit.colors.get(c))
		.cloned()
		.unwrap_or_default();
	let view = cx.new(|cx| Colour {
		kit,
		current,
		name: cx.new(|cx| {
			InputState::new(window, cx)
				.placeholder("Primary Indigo")
				.default_value(name)
		}),
		hex: cx.new(|cx| InputState::new(window, cx).placeholder("#5B5DEA").default_value(hex)),
		error: None,
		busy: false,
		saved: Rc::new(saved),
	});

	dialog::open(window, cx, heading, 460., view);
}

impl Submit for Colour {
	fn submit(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		if self.busy {
			return;
		}

		let name = token(&self.name.read(cx).value());
		let hex = self.hex.read(cx).value().trim().to_owned();

		if name.is_empty() {
			self.error = Some("Give the colour a name with letters or digits.".to_owned());
			cx.notify();
			return;
		}

		if self.current.is_none() && self.kit.colors.contains_key(&name) {
			self.error = Some(format!("There is already a colour called {}.", title(&name)));
			cx.notify();
			return;
		}

		let current = self.current.clone();
		self.busy = true;
		self.error = None;

		load::call_in(
			window,
			cx,
			move |client| {
				change_kit(client, |kit| {
					if let Some(current) = current {
						kit.colors.remove(&current);
					}

					kit.colors.insert(name, hex);
				})
			},
			|view, result, window, cx| {
				view.busy = false;

				match result {
					Ok(_) => {
						window.close_dialog(cx);
						(view.saved)(cx);
					}
					Err(error) => view.error = Some(explain(&error)),
				}
			},
		);
		cx.notify();
	}
}

impl Render for Colour {
	fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let p = palette(cx);
		let submit = dialog::submit_button("Save colour", cx);
		let error = self.error.clone().map(|text| {
			div()
				.text_size(px(12.))
				.text_color(p.danger)
				.child(text)
				.into_any_element()
		});

		v_flex()
			.gap_2()
			.child(
				dialog::body(window)
					.child(field("Name", Input::new(&self.name), cx))
					.child(field("Colour (#RRGGBB or #RRGGBBAA)", Input::new(&self.hex), cx)),
			)
			.child(dialog::footer(Some((submit, self.busy)), error))
	}
}

const WEIGHTS: [u16; 6] = [300, 400, 500, 600, 700, 800];

struct FontForm {
	family: Entity<InputState>,
	weight: usize,
	path: Option<String>,
	error: Option<String>,
	busy: bool,
	saved: Saved,
}

pub fn open_font(window: &mut Window, cx: &mut App, saved: impl Fn(&mut App) + 'static) {
	let view = cx.new(|cx| FontForm {
		family: cx.new(|cx| InputState::new(window, cx).placeholder("Brand Sans")),
		weight: 1,
		path: None,
		error: None,
		busy: false,
		saved: Rc::new(saved),
	});

	dialog::open(window, cx, "Add a brand font", 520., view);
}

impl FontForm {
	fn choose(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let chosen = cx.prompt_for_paths(PathPromptOptions {
			files: true,
			directories: false,
			multiple: false,
			prompt: Some("Choose".into()),
		});

		cx.spawn_in(window, async move |view, cx| {
			// Cancelling the file window is not an error.
			let Ok(Ok(Some(paths))) = chosen.await else { return };

			// The dialog may be gone by the time the file window closes.
			let _ = view.update(cx, |view, cx| {
				view.path = paths.first().map(|p| p.display().to_string());
				cx.notify();
			});
		})
		.detach();
	}
}

impl Submit for FontForm {
	fn submit(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		if self.busy {
			return;
		}

		let family = self.family.read(cx).value().trim().to_owned();
		let Some(path) = self.path.clone().filter(|_| !family.is_empty()) else {
			self.error = Some("Name the family and choose a .ttf or .otf file.".to_owned());
			cx.notify();
			return;
		};
		let weight = WEIGHTS.get(self.weight).copied().unwrap_or(400);
		self.busy = true;
		self.error = None;

		load::call_in(
			window,
			cx,
			move |client| {
				let stored: Value = client.post("/fonts", &json!({"path": path}))?;
				let hash = stored
					.get("hash")
					.and_then(Value::as_str)
					.unwrap_or_default()
					.to_owned();

				change_kit(client, |kit| kit.add_font(&family, FontFile { weight, hash }))
			},
			|view, result, window, cx| {
				view.busy = false;

				match result {
					Ok(_) => {
						window.close_dialog(cx);
						(view.saved)(cx);
					}
					Err(error) => view.error = Some(explain(&error)),
				}
			},
		);
		cx.notify();
	}
}

impl Render for FontForm {
	fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let p = palette(cx);
		let weights = TabBar::new("font-weight")
			.segmented()
			.selected_index(self.weight)
			.children(WEIGHTS.map(|w| Tab::new().label(w.to_string())))
			.on_click(cx.listener(|view, index: &usize, _, cx| {
				view.weight = *index;
				cx.notify();
			}));
		let file = self.path.clone().unwrap_or_else(|| "No file chosen".to_owned());
		let submit = dialog::submit_button("Save font", cx);
		let error = self.error.clone().map(|text| {
			div()
				.text_size(px(12.))
				.text_color(p.danger)
				.child(text)
				.into_any_element()
		});

		v_flex()
			.gap_2()
			.child(
				dialog::body(window)
					.child(field("Family name", Input::new(&self.family), cx))
					.child(field("Weight of this file", h_flex().child(weights), cx))
					.child(
						h_flex().child(
							Button::new("choose-font")
								.outline()
								.icon(IconName::FolderOpen)
								.label("Choose font file")
								.on_click(cx.listener(|view, _, window, cx| view.choose(window, cx))),
						),
					)
					.child(muted(file, cx)),
			)
			.child(dialog::footer(Some((submit, self.busy)), error))
	}
}
