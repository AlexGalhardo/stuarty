//! The templates of the library and the dialog that makes a project from one.

use std::rc::Rc;

use gpui_kit::component::input::{Input, InputState};
use gpui_kit::component::{WindowExt, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, Context, Entity, Window, div, px};
use serde::Deserialize;
use serde_json::{Map, Value, json};

use super::dialog::{self, Submit};
use super::model::TimeValue;
use crate::api::{ApiError, Client, encode};
use crate::format::{explain, field_errors, plural};
use crate::load;
use crate::theme::palette;
use crate::ui::{field, muted};

#[cfg(test)]
#[path = "templates_live.rs"]
pub(super) mod live;

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Slot {
	pub name: String,
	pub kind: String,
	pub required: bool,
	pub description: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Template {
	pub template_id: String,
	pub name: String,
	pub description: String,
	pub slots: Vec<Slot>,
	pub width: u32,
	pub height: u32,
	pub duration: TimeValue,
}

pub fn list_templates(client: &Client) -> Result<Vec<Template>, ApiError> {
	#[derive(Deserialize)]
	struct Templates {
		#[serde(default)]
		templates: Vec<Template>,
	}

	Ok(client.get::<Templates>("/templates?limit=100")?.templates)
}

/// `9:16` for 1080 by 1920.
pub fn aspect(width: u32, height: u32) -> String {
	let (mut a, mut b) = (width, height);

	while b != 0 {
		(a, b) = (b, a % b);
	}

	if a == 0 {
		return String::new();
	}

	format!("{}:{}", width / a, height / a)
}

type Created = Rc<dyn Fn(&str, &mut Window, &mut App)>;

struct Instantiate {
	template: Template,
	name: Entity<InputState>,
	/// One input per text slot, by slot name.
	texts: Vec<(Slot, Entity<InputState>)>,
	error: Option<String>,
	busy: bool,
	created: Created,
}

pub fn open_instantiate(
	template: Template,
	window: &mut Window,
	cx: &mut App,
	created: impl Fn(&str, &mut Window, &mut App) + 'static,
) {
	let title = format!("New project from \u{201c}{}\u{201d}", template.name);
	let view = cx.new(|cx| Instantiate::new(template, Rc::new(created), window, cx));

	dialog::open(window, cx, title, 560., view);
}

impl Instantiate {
	fn new(template: Template, created: Created, window: &mut Window, cx: &mut Context<Self>) -> Self {
		let name = cx.new(|cx| InputState::new(window, cx).placeholder("4 to 32 letters, digits and spaces"));
		let texts = template
			.slots
			.iter()
			.filter(|slot| slot.kind == "text")
			.map(|slot| (slot.clone(), cx.new(|cx| InputState::new(window, cx))))
			.collect();

		Self {
			template,
			name,
			texts,
			error: None,
			busy: false,
			created,
		}
	}
}

impl Submit for Instantiate {
	fn submit(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		if self.busy {
			return;
		}

		self.busy = true;
		self.error = None;

		let fill: Map<String, Value> = self
			.texts
			.iter()
			.filter_map(|(slot, input)| {
				let text = input.read(cx).value().trim().to_owned();

				(!text.is_empty()).then(|| (slot.name.clone(), json!({"text": text})))
			})
			.collect();
		let body = json!({"name": self.name.read(cx).value().trim(), "fill": fill});
		let path = format!("/templates/{}/instantiate", encode(&self.template.template_id));

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>(&path, &body),
			|view, result, window, cx| {
				view.busy = false;

				match result {
					Ok(answer) => {
						let id = answer.get("project_id").and_then(Value::as_str).unwrap_or_default();
						let unfilled = answer.get("unfilled").and_then(Value::as_array).map_or(0, Vec::len);
						window.close_dialog(cx);

						if unfilled > 0 {
							window.push_notification(
								format!("Project created. Still to fill: {}.", plural(unfilled, "slot")),
								cx,
							);
						}

						(view.created)(id, window, cx);
					}
					Err(error) => {
						let fields = field_errors(&error);
						view.error = Some(match fields.first() {
							Some((_, message)) => message.clone(),
							None => explain(&error),
						});
					}
				}
			},
		);
		cx.notify();
	}
}

impl Render for Instantiate {
	fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let p = palette(cx);
		let media = self.template.slots.iter().filter(|s| s.kind != "text").count();
		let fields = dialog::body(window)
			.child(muted(self.template.description.clone(), cx))
			.child(field("Project name", Input::new(&self.name), cx))
			.children(self.texts.iter().map(|(slot, input)| {
				let required = if slot.required { "" } else { " (optional)" };

				field(
					format!("{}{required}", slot.name.replace('_', " ")),
					Input::new(input),
					cx,
				)
				.child(muted(slot.description.clone(), cx))
			}))
			.children((media > 0).then(|| {
				muted(
					format!(
						"{} of this template are filled in the editor.",
						plural(media, "media slot")
					),
					cx,
				)
			}));
		let submit = dialog::submit_button("Create project", cx);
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

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn names_the_aspect_of_a_frame() {
		assert_eq!(aspect(1080, 1920), "9:16");
		assert_eq!(aspect(1280, 720), "16:9");
		assert_eq!(aspect(0, 0), "");
	}
}
