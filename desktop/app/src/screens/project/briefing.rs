//! The brief of a project: the guided questions of the server, or its Markdown edited by hand.

use std::collections::HashMap;
use std::rc::Rc;

use gpui_kit::component::button::Button;
use gpui_kit::component::input::{Input, InputState, Textarea, TextareaState};
use gpui_kit::component::{Selectable, Sizable, WindowExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, Context, Entity, SharedString, Window, div, px};
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::api::encode;
use crate::load::{self, Load};
use crate::screens::projects::dialog::{self, Submit};
use crate::screens::projects::format::{explain, field_errors};
use crate::theme::palette;
use crate::ui::{field, loading, muted};

#[cfg(test)]
#[path = "briefing_live.rs"]
pub(super) mod live;

type Saved = Rc<dyn Fn(&mut Window, &mut App)>;

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
struct Question {
	id: String,
	text: String,
	kind: String,
	required: bool,
	options: Vec<String>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default)]
struct Answer {
	id: String,
	value: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default)]
struct Questions {
	questions: Vec<Question>,
	answers: Vec<Answer>,
	has_brief: bool,
	guided: bool,
}

enum Control {
	Line(Entity<InputState>),
	Area(Entity<TextareaState>),
	/// The chosen option, empty when none is.
	Choice(String),
}

struct Guided {
	project: String,
	questions: Load<Questions>,
	controls: HashMap<String, Control>,
	errors: Vec<(String, String)>,
	error: Option<String>,
	busy: bool,
	saved: Saved,
}

pub fn open_guided(
	project: String,
	window: &mut Window,
	cx: &mut App,
	saved: impl Fn(&mut Window, &mut App) + 'static,
) {
	let view = cx.new(|cx| {
		let path = format!("/briefing/questions?project_id={}", encode(&project));

		load::call_in(
			window,
			cx,
			move |client| client.get::<Questions>(&path),
			|view: &mut Guided, result, window, cx| view.ask(result.into(), window, cx),
		);

		Guided {
			project,
			questions: Load::Loading,
			controls: HashMap::new(),
			errors: Vec::new(),
			error: None,
			busy: false,
			saved: Rc::new(saved),
		}
	});

	dialog::open(window, cx, "Guided briefing", 620., view);
}

impl Guided {
	fn ask(&mut self, questions: Load<Questions>, window: &mut Window, cx: &mut Context<Self>) {
		if let Load::Ready(found) = &questions {
			for question in &found.questions {
				let value = found
					.answers
					.iter()
					.find(|a| a.id == question.id)
					.map(|a| a.value.clone())
					.unwrap_or_default();
				let control = match question.kind.as_str() {
					"choice" => Control::Choice(value),
					"text" => {
						Control::Area(cx.new(|cx| TextareaState::new(window, cx).auto_grow(1, 3).default_value(value)))
					}
					kind => {
						let hint = if kind == "date" { "YYYY-MM-DD" } else { "A number" };

						Control::Line(cx.new(|cx| InputState::new(window, cx).placeholder(hint).default_value(value)))
					}
				};

				self.controls.insert(question.id.clone(), control);
			}
		}

		self.questions = questions;
	}

	fn answers(&self, cx: &Context<Self>) -> Map<String, Value> {
		self.controls
			.iter()
			.filter_map(|(id, control)| {
				let value = match control {
					Control::Line(state) => state.read(cx).value().trim().to_owned(),
					Control::Area(state) => state.read(cx).value().trim().to_owned(),
					Control::Choice(value) => value.clone(),
				};

				(!value.is_empty()).then(|| (id.clone(), Value::String(value)))
			})
			.collect()
	}
}

impl Submit for Guided {
	fn submit(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		if self.busy || self.questions.ready().is_none() {
			return;
		}

		self.busy = true;
		self.error = None;
		self.errors.clear();

		let body = json!({"answers": self.answers(cx), "replace": true});
		let path = format!("/projects/{}/briefing", encode(&self.project));

		load::call_in(
			window,
			cx,
			move |client| client.put::<Value>(&path, &body),
			|view, result, window, cx| {
				view.busy = false;

				match result {
					Ok(_) => {
						window.close_dialog(cx);
						(view.saved)(window, cx);
					}
					Err(error) => {
						view.errors = field_errors(&error);
						view.error = Some(explain(&error));
					}
				}
			},
		);
		cx.notify();
	}
}

impl Render for Guided {
	fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let p = palette(cx);
		let submit = dialog::submit_button("Save brief", cx);
		let error = self.error.clone().map(|text| {
			div()
				.text_size(px(12.))
				.text_color(p.danger)
				.child(text)
				.into_any_element()
		});

		let fields = dialog::body(window);
		let fields = match &self.questions {
			Load::Loading => fields.child(loading(cx)),
			Load::Failed(failed) => fields.child(div().text_color(p.danger).child(explain(failed))),
			Load::Ready(found) => fields
				.children(
					(found.has_brief && !found.guided)
						.then(|| muted("Saving replaces the text of the current brief.", cx).text_color(p.warning)),
				)
				.children(found.questions.iter().map(|question| {
					let required = if question.required { "" } else { " (optional)" };
					let label = format!("{}{required}", question.text);
					let wrong = self
						.errors
						.iter()
						.find(|(path, _)| path.ends_with(question.id.as_str()))
						.map(|(_, message)| div().text_size(px(12.)).text_color(p.danger).child(message.clone()));
					let control = match self.controls.get(&question.id) {
						Some(Control::Line(state)) => Input::new(state).into_any_element(),
						Some(Control::Area(state)) => Textarea::new(state).into_any_element(),
						Some(Control::Choice(chosen)) => h_flex()
							.gap_1()
							.flex_wrap()
							.children(question.options.iter().map(|option| {
								let (id, value) = (question.id.clone(), option.clone());

								Button::new(SharedString::from(format!("{id}-{option}")))
									.small()
									.outline()
									.label(option.clone())
									.selected(chosen == option)
									.on_click(cx.listener(move |view, _, _, cx| {
										view.controls.insert(id.clone(), Control::Choice(value.clone()));
										cx.notify();
									}))
							}))
							.into_any_element(),
						None => div().into_any_element(),
					};

					field(label, control, cx).children(wrong)
				})),
		};

		v_flex()
			.gap_2()
			.child(fields)
			.child(dialog::footer(Some((submit, self.busy)), error))
	}
}

struct BriefText {
	project: String,
	text: Entity<TextareaState>,
	error: Option<String>,
	busy: bool,
	saved: Saved,
}

pub fn open_text(
	project: String,
	current: String,
	window: &mut Window,
	cx: &mut App,
	saved: impl Fn(&mut Window, &mut App) + 'static,
) {
	let view = cx.new(|cx| BriefText {
		project,
		text: cx.new(|cx| {
			TextareaState::new(window, cx)
				.placeholder("What to make, for whom and by when (Markdown)")
				.rows(14)
				.default_value(current)
		}),
		error: None,
		busy: false,
		saved: Rc::new(saved),
	});

	dialog::open(window, cx, "Edit brief", 640., view);
}

impl Submit for BriefText {
	fn submit(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		if self.busy {
			return;
		}

		self.busy = true;
		self.error = None;

		let body = json!({"text": self.text.read(cx).value().to_string()});
		let path = format!("/projects/{}/brief", encode(&self.project));

		load::call_in(
			window,
			cx,
			move |client| client.put::<Value>(&path, &body),
			|view, result, window, cx| {
				view.busy = false;

				match result {
					Ok(_) => {
						window.close_dialog(cx);
						(view.saved)(window, cx);
					}
					Err(error) => view.error = Some(explain(&error)),
				}
			},
		);
		cx.notify();
	}
}

impl Render for BriefText {
	fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let p = palette(cx);
		let submit = dialog::submit_button("Save brief", cx);
		let error = self.error.clone().map(|text| {
			div()
				.text_size(px(12.))
				.text_color(p.danger)
				.child(text)
				.into_any_element()
		});

		v_flex()
			.gap_2()
			.child(dialog::body(window).child(Textarea::new(&self.text).h(px(320.))))
			.child(dialog::footer(Some((submit, self.busy)), error))
	}
}
