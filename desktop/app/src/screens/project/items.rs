//! Adding, renaming and saving the items of a project.

use std::path::PathBuf;
use std::rc::Rc;

use gpui_kit::component::input::{Input, InputState};
use gpui_kit::component::notification::Notification;
use gpui_kit::component::tab::{Tab, TabBar};
use gpui_kit::component::{WindowExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, Context, Entity, Window, div, px};
use serde_json::{Value, json};

use crate::api::encode;
use crate::load;
use crate::screens::projects::dialog::{self, Submit};
use crate::screens::projects::format::explain;
use crate::theme::palette;
use crate::ui::{field, muted};

#[cfg(test)]
#[path = "items_live.rs"]
pub(super) mod live;

type Done = Rc<dyn Fn(&Value, &mut Window, &mut App)>;

const TEXT_KINDS: [(&str, &str); 4] = [
	("script", "Script"),
	("post", "Blog post"),
	("caption", "Caption"),
	("copy", "Copy"),
];
const PRESETS: [&str; 4] = ["9:16", "1:1", "16:9", "4:5"];
const RATES: [&str; 4] = ["24", "25", "30", "60"];

#[derive(Debug, Clone, PartialEq)]
pub enum Kind {
	Text,
	Timeline,
	Rename { item: String },
}

struct ItemForm {
	project: String,
	kind: Kind,
	title: Entity<InputState>,
	/// The text kind, or the preset of a timeline.
	choice: usize,
	rate: usize,
	note: Option<&'static str>,
	error: Option<String>,
	busy: bool,
	done: Done,
}

/// Opens the form for a new text or timeline, or to rename an item. `done` receives the answer of the server.
pub fn open(
	project: String,
	kind: Kind,
	title: String,
	note: Option<&'static str>,
	window: &mut Window,
	cx: &mut App,
	done: impl Fn(&Value, &mut Window, &mut App) + 'static,
) {
	let heading = match kind {
		Kind::Text => "New text",
		Kind::Timeline => "New timeline",
		Kind::Rename { .. } => "Rename item",
	};
	let view = cx.new(|cx| ItemForm {
		project,
		kind,
		title: cx.new(|cx| InputState::new(window, cx).placeholder("Title").default_value(title)),
		choice: 0,
		rate: 2,
		note,
		error: None,
		busy: false,
		done: Rc::new(done),
	});

	dialog::open(window, cx, heading, 480., view);
}

impl ItemForm {
	fn request(&self, cx: &Context<Self>) -> (String, Value) {
		let title = self.title.read(cx).value().trim().to_owned();
		let project = encode(&self.project);

		match &self.kind {
			Kind::Text => {
				let kind = TEXT_KINDS.get(self.choice).map_or("copy", |(kind, _)| kind);

				(
					format!("/projects/{project}/texts"),
					json!({"title": title, "text_kind": kind}),
				)
			}
			Kind::Timeline => (
				format!("/projects/{project}/items"),
				json!({
					"kind": "timeline",
					"title": title,
					"preset": PRESETS.get(self.choice).unwrap_or(&"9:16"),
					"fps": RATES.get(self.rate).unwrap_or(&"30"),
				}),
			),
			Kind::Rename { item } => (
				format!("/projects/{project}/items/{}/rename", encode(item)),
				json!({"title": title}),
			),
		}
	}
}

impl Submit for ItemForm {
	fn submit(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		if self.busy {
			return;
		}

		self.busy = true;
		self.error = None;

		let (path, body) = self.request(cx);

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>(&path, &body),
			|view, result, window, cx| {
				view.busy = false;

				match result {
					Ok(answer) => {
						window.close_dialog(cx);
						(view.done)(&answer, window, cx);
					}
					Err(error) => view.error = Some(explain(&error)),
				}
			},
		);
		cx.notify();
	}
}

impl Render for ItemForm {
	fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let p = palette(cx);
		let mut fields = dialog::body(window)
			.children(self.note.map(|note| muted(note, cx)))
			.child(field("Title", Input::new(&self.title), cx));

		match self.kind {
			Kind::Text => {
				fields = fields.child(field(
					"Kind of text",
					h_flex().child(
						TabBar::new("text-kind")
							.segmented()
							.selected_index(self.choice)
							.children(TEXT_KINDS.map(|(_, label)| Tab::new().label(label)))
							.on_click(cx.listener(|view, index: &usize, _, cx| {
								view.choice = *index;
								cx.notify();
							})),
					),
					cx,
				));
			}
			Kind::Timeline => {
				let presets = TabBar::new("preset")
					.segmented()
					.selected_index(self.choice)
					.children(PRESETS.map(|preset| Tab::new().label(preset)))
					.on_click(cx.listener(|view, index: &usize, _, cx| {
						view.choice = *index;
						cx.notify();
					}));
				let rates = TabBar::new("rate")
					.segmented()
					.selected_index(self.rate)
					.children(RATES.map(|rate| Tab::new().label(rate)))
					.on_click(cx.listener(|view, index: &usize, _, cx| {
						view.rate = *index;
						cx.notify();
					}));

				fields = fields.child(field("Frame", h_flex().child(presets), cx)).child(field(
					"Frames per second",
					h_flex().child(rates),
					cx,
				));
			}
			Kind::Rename { .. } => {}
		}

		let submit = dialog::submit_button(
			match self.kind {
				Kind::Rename { .. } => "Rename",
				Kind::Text | Kind::Timeline => "Add",
			},
			cx,
		);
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

/// Saves the file of an output (the result of an export job) where the person chooses.
pub fn save_output<V: 'static>(job: String, name: &str, window: &mut Window, cx: &mut Context<V>) {
	let folder = std::env::var_os("USERPROFILE")
		.or_else(|| std::env::var_os("HOME"))
		.map(PathBuf::from)
		.unwrap_or_default();
	let chosen = cx.prompt_for_new_path(&folder, Some(name));

	cx.spawn_in(window, async move |view, cx| {
		// Cancelling the file window is not an error.
		let Ok(Ok(Some(path))) = chosen.await else { return };

		// The view may be gone by the time the file window closes.
		let _ = view.update_in(cx, |_, window, cx| {
			let target = path.clone();

			load::call_in(
				window,
				cx,
				move |client| {
					let bytes = client.get_bytes(&format!("/jobs/{}/file", encode(&job)))?;

					Ok(std::fs::write(target, bytes)?)
				},
				move |_, result, window, cx| match result {
					Ok(()) => {
						window.push_notification(Notification::success(format!("Saved to {}", path.display())), cx)
					}
					Err(error) => window.push_notification(Notification::error(explain(&error)), cx),
				},
			);
		});
	})
	.detach();
}
