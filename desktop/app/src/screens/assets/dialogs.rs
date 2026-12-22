//! Renaming a file, and its description and rights note.

use std::rc::Rc;

use gpui_kit::component::input::{Input, InputState};
use gpui_kit::component::{WindowExt, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, Context, Entity, Window, div, px};
use serde_json::{Value, json};

use super::model::{Asset, asset_path};
use crate::load;
use crate::screens::projects::dialog::{self, Submit};
use crate::screens::projects::format::explain;
use crate::theme::palette;
use crate::ui::field;

#[cfg(test)]
#[path = "dialogs_live.rs"]
pub(super) mod live;

type Saved = Rc<dyn Fn(&mut App)>;

#[derive(Debug, Clone, Copy, PartialEq)]
enum What {
	Name,
	Description,
}

struct EditAsset {
	what: What,
	hash: String,
	first: Entity<InputState>,
	/// The rights note, only with the description.
	second: Entity<InputState>,
	error: Option<String>,
	busy: bool,
	saved: Saved,
}

fn open(what: What, asset: &Asset, window: &mut Window, cx: &mut App, saved: impl Fn(&mut App) + 'static) {
	let (first, title) = match what {
		What::Name => (asset.name.clone(), "Rename file"),
		What::Description => (asset.description.clone(), "Description and rights"),
	};
	let (hash, rights) = (asset.hash.clone(), asset.origin.rights_note.clone());
	let view = cx.new(|cx| EditAsset {
		what,
		hash,
		first: cx.new(|cx| InputState::new(window, cx).default_value(first)),
		second: cx.new(|cx| {
			InputState::new(window, cx)
				.placeholder("For example: owned, commercial use allowed")
				.default_value(rights)
		}),
		error: None,
		busy: false,
		saved: Rc::new(saved),
	});

	dialog::open(window, cx, title, 480., view);
}

pub fn rename(asset: &Asset, window: &mut Window, cx: &mut App, saved: impl Fn(&mut App) + 'static) {
	open(What::Name, asset, window, cx, saved);
}

pub fn describe(asset: &Asset, window: &mut Window, cx: &mut App, saved: impl Fn(&mut App) + 'static) {
	open(What::Description, asset, window, cx, saved);
}

impl Submit for EditAsset {
	fn submit(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		if self.busy {
			return;
		}

		self.busy = true;
		self.error = None;

		let what = self.what;
		let first = self.first.read(cx).value().trim().to_owned();
		let second = self.second.read(cx).value().trim().to_owned();
		let path = asset_path(&self.hash);

		load::call_in(
			window,
			cx,
			move |client| match what {
				What::Name => client.post::<Value>(&format!("{path}/rename"), &json!({"name": first})),
				What::Description => client.put::<Value>(&path, &json!({"description": first, "rights_note": second})),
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

impl Render for EditAsset {
	fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let p = palette(cx);
		let fields = dialog::body(window);
		let fields = match self.what {
			What::Name => fields.child(field("Name", Input::new(&self.first), cx)),
			What::Description => fields
				.child(field("Description", Input::new(&self.first), cx))
				.child(field("Rights note", Input::new(&self.second), cx)),
		};
		let submit = dialog::submit_button("Save", cx);
		let error = self.error.clone().map(|text| {
			div()
				.text_size(px(12.))
				.text_color(p.danger)
				.child(text)
				.into_any_element()
		});

		v_flex()
			.gap_2()
			.child(fields)
			.child(dialog::footer(Some((submit, self.busy)), error))
	}
}
