//! The context of a project (name, description and SMART goal), for a new project and for an existing one. The
//! server holds the rules; this form only shows what it says about each field.

use std::rc::Rc;

use gpui_kit::component::input::{Input, InputState, Textarea, TextareaState};
use gpui_kit::component::tab::{Tab, TabBar};
use gpui_kit::component::{h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, Context, Div, Entity, Window, div, px};
use serde_json::{Value, json};

use super::dialog::{self, Submit};
use super::format::{explain, field_errors};
use super::model::{Goal, ProjectDetail, kind_label};
use crate::api::encode;
use crate::load;
use crate::theme::palette;
use crate::ui::{field, muted, overline};

#[cfg(test)]
#[path = "form_live.rs"]
pub(super) mod live;

const KINDS: [&str; 4] = ["video", "image", "text", "undecided"];

type Saved = Rc<dyn Fn(&str, &mut Window, &mut App)>;

enum Mode {
	Create { kind: usize },
	Edit { id: String },
}

pub struct ProjectForm {
	mode: Mode,
	name: Entity<InputState>,
	description: Entity<TextareaState>,
	specific: Entity<TextareaState>,
	measurable: Entity<TextareaState>,
	achievable: Entity<TextareaState>,
	relevant: Entity<TextareaState>,
	time_bound: Entity<TextareaState>,
	due: Entity<InputState>,
	errors: Vec<(String, String)>,
	error: Option<String>,
	busy: bool,
	saved: Saved,
}

/// Opens the form for a new project, starting with `kind` chosen. `saved` receives the id.
pub fn open_new(kind: &str, window: &mut Window, cx: &mut App, saved: impl Fn(&str, &mut Window, &mut App) + 'static) {
	let kind = KINDS.iter().position(|k| *k == kind).unwrap_or(0);
	let form = cx.new(|cx| ProjectForm::new(Mode::Create { kind }, None, Rc::new(saved), window, cx));

	dialog::open(window, cx, "New project", 640., form);
}

pub fn open_edit(
	project: &ProjectDetail,
	window: &mut Window,
	cx: &mut App,
	saved: impl Fn(&str, &mut Window, &mut App) + 'static,
) {
	let mode = Mode::Edit {
		id: project.project_id.clone(),
	};
	let form = cx.new(|cx| ProjectForm::new(mode, Some(project), Rc::new(saved), window, cx));

	dialog::open(window, cx, "Edit project details", 640., form);
}

impl ProjectForm {
	fn new(
		mode: Mode,
		project: Option<&ProjectDetail>,
		saved: Saved,
		window: &mut Window,
		cx: &mut Context<Self>,
	) -> Self {
		let goal = project.map(|p| p.goal.clone()).unwrap_or_default();
		let line = |value: String, hint: &'static str, window: &mut Window, cx: &mut Context<Self>| {
			cx.new(|cx| InputState::new(window, cx).placeholder(hint).default_value(value))
		};
		let area = |value: String, hint: &'static str, window: &mut Window, cx: &mut Context<Self>| {
			cx.new(|cx| {
				TextareaState::new(window, cx)
					.placeholder(hint)
					.auto_grow(2, 4)
					.default_value(value)
			})
		};

		Self {
			mode,
			name: line(
				project.map(|p| p.name.clone()).unwrap_or_default(),
				"4 to 32 letters, digits and spaces",
				window,
				cx,
			),
			description: area(
				project.map(|p| p.description.clone()).unwrap_or_default(),
				"What it is, for whom, and what it makes (64 characters or more)",
				window,
				cx,
			),
			specific: area(goal.specific, "What exactly will it achieve?", window, cx),
			measurable: area(goal.measurable, "How is success counted?", window, cx),
			achievable: area(goal.achievable, "Why can it be done with what you have?", window, cx),
			relevant: area(goal.relevant, "Why does it matter?", window, cx),
			time_bound: area(goal.time_bound, "Schedule and milestones", window, cx),
			due: line(goal.due, "YYYY-MM-DD", window, cx),
			errors: Vec::new(),
			error: None,
			busy: false,
			saved,
		}
	}

	fn body(&self, cx: &Context<Self>) -> Value {
		let line = |state: &Entity<InputState>| state.read(cx).value().trim().to_owned();
		let area = |state: &Entity<TextareaState>| state.read(cx).value().trim().to_owned();
		let goal = Goal {
			specific: area(&self.specific),
			measurable: area(&self.measurable),
			achievable: area(&self.achievable),
			relevant: area(&self.relevant),
			time_bound: area(&self.time_bound),
			due: line(&self.due),
		};

		let mut body = json!({
			"name": line(&self.name),
			"description": area(&self.description),
			"goal": goal,
		});

		if let (Mode::Create { kind }, Some(object)) = (&self.mode, body.as_object_mut()) {
			object.insert("kind".to_owned(), json!(KINDS.get(*kind).unwrap_or(&"undecided")));
		}

		body
	}

	/// The message the server gave about `path`, under its field.
	fn labelled(&self, label: &'static str, path: &str, control: impl IntoElement, cx: &Context<Self>) -> Div {
		let p = palette(cx);
		let wrong = self.errors.iter().find(|(field, _)| field == path);

		field(label, control, cx)
			.children(wrong.map(|(_, message)| div().text_size(px(12.)).text_color(p.danger).child(message.clone())))
	}
}

impl Submit for ProjectForm {
	fn submit(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		if self.busy {
			return;
		}

		self.busy = true;
		self.error = None;
		self.errors.clear();

		let body = self.body(cx);
		let id = match &self.mode {
			Mode::Create { .. } => None,
			Mode::Edit { id } => Some(id.clone()),
		};

		load::call_in(
			window,
			cx,
			move |client| {
				let answer: Value = match &id {
					Some(id) => client.patch(&format!("/projects/{}", encode(id)), &body)?,
					None => client.post("/projects", &body)?,
				};
				let id = answer.get("project_id").and_then(Value::as_str).map(str::to_owned);

				Ok(id.or_else(|| id_of(&answer)).unwrap_or_default())
			},
			|form, result, window, cx| {
				form.busy = false;

				match result {
					Ok(id) => {
						gpui_kit::component::WindowExt::close_dialog(window, cx);
						(form.saved)(&id, window, cx);
					}
					Err(error) => {
						form.errors = field_errors(&error);
						// With field messages on screen the summary would say the first of them twice.
						form.error = form.errors.is_empty().then(|| explain(&error));
					}
				}
			},
		);
		cx.notify();
	}
}

fn id_of(answer: &Value) -> Option<String> {
	answer.get("id").and_then(Value::as_str).map(str::to_owned)
}

impl Render for ProjectForm {
	fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let p = palette(cx);
		let characters = self.description.read(cx).value().trim().chars().count();
		let kinds = match &self.mode {
			Mode::Create { kind } => Some(field(
				"What will it be?",
				h_flex().child(
					TabBar::new("project-kind")
						.segmented()
						.selected_index(*kind)
						.children(KINDS.map(|k| Tab::new().label(kind_label(k))))
						.on_click(cx.listener(|form, index: &usize, _, cx| {
							if let Mode::Create { kind } = &mut form.mode {
								*kind = *index;
							}

							cx.notify();
						})),
				),
				cx,
			)),
			Mode::Edit { .. } => None,
		};
		let action = match self.mode {
			Mode::Create { .. } => "Create project",
			Mode::Edit { .. } => "Save details",
		};

		let fields = dialog::body(window)
			.children(kinds)
			.child(self.labelled("Name", "name", Input::new(&self.name), cx))
			.child(
				self.labelled("Description", "description", Textarea::new(&self.description), cx)
					.child(muted(format!("{characters} of 64 characters at least"), cx)),
			)
			.child(overline("SMART GOAL", cx))
			.child(self.labelled("Specific", "goal.specific", Textarea::new(&self.specific), cx))
			.child(self.labelled("Measurable", "goal.measurable", Textarea::new(&self.measurable), cx))
			.child(self.labelled("Achievable", "goal.achievable", Textarea::new(&self.achievable), cx))
			.child(self.labelled("Relevant", "goal.relevant", Textarea::new(&self.relevant), cx))
			.child(self.labelled("Time-bound", "goal.time_bound", Textarea::new(&self.time_bound), cx))
			.child(self.labelled("Due date", "goal.due", Input::new(&self.due), cx));
		let summary = self
			.error
			.clone()
			.or_else(|| (!self.errors.is_empty()).then(|| format!("{} field(s) need attention.", self.errors.len())));
		let submit = dialog::submit_button(action, cx);

		v_flex().gap_2().child(fields).child(dialog::footer(
			Some((submit, self.busy)),
			summary.map(|text| {
				div()
					.text_size(px(12.))
					.text_color(p.danger)
					.child(text)
					.into_any_element()
			}),
		))
	}
}
