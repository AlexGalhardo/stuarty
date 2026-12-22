//! The editor of one skill or prompt: what is loaded, what was typed and the writes.

use std::path::PathBuf;

use gpui_kit::component::input::{InputState, TextareaState};
use gpui_kit::{Context, Entity, SharedString, Window};
use serde_json::{Value, json};

use super::library::{self, Finding, Prompt, Skill};
use super::{SkillsScreen, Tab};
use crate::api::{ApiError, encode};
use crate::load::{self, Load};
use crate::screens::approvals::common::{body, csv, done, failed, input, set_body, set_text, text, textarea};
use crate::state::{self, DocumentHeader};

const TEMPLATE: &str = "# What this skill does\n\n1. First step.\n2. Never publish or call a paid API without an \
                        approval request.\n";

#[derive(Debug, Clone)]
pub enum Document {
	Skill(Skill),
	Prompt(Prompt),
}

/// What the editor holds.
#[derive(Debug, Default)]
pub enum Open {
	#[default]
	Nothing,
	/// A new skill or prompt, not written yet.
	New,
	Existing {
		name: String,
		doc: Load<Box<Document>>,
	},
}

/// The answer of a render: the variables replaced.
#[derive(serde::Deserialize)]
struct Rendered {
	#[serde(default)]
	rendered: String,
}

pub struct Editor {
	pub open: Open,
	pub name: Entity<InputState>,
	pub description: Entity<InputState>,
	/// Allowed tools of a skill, tags of a prompt.
	pub extra: Entity<InputState>,
	pub body: Entity<TextareaState>,
	pub defaults: Entity<TextareaState>,
	/// One input per variable of a prompt, to try it.
	pub values: Vec<(String, Entity<InputState>)>,
	pub rendered: Option<SharedString>,
	/// Where the last export went.
	pub exported: Option<PathBuf>,
	pub saving: bool,
	pub problem: Option<SharedString>,
}

impl Editor {
	pub fn new(window: &mut Window, cx: &mut Context<SkillsScreen>) -> Self {
		Self {
			open: Open::Nothing,
			name: input(window, cx, "lower-case-with-dashes", ""),
			description: input(window, cx, "What it does and when to use it", ""),
			extra: input(window, cx, "", ""),
			body: textarea(window, cx, "The text the agent reads", ""),
			defaults: textarea(window, cx, "variable=default value, one per line", ""),
			values: Vec::new(),
			rendered: None,
			exported: None,
			saving: false,
			problem: None,
		}
	}

	pub fn is_closed(&self) -> bool {
		matches!(self.open, Open::Nothing)
	}

	pub fn close(&mut self) {
		self.open = Open::Nothing;
		self.values.clear();
		self.rendered = None;
		self.exported = None;
		self.problem = None;
	}

	pub fn name(&self) -> Option<&str> {
		match &self.open {
			Open::Existing { name, .. } => Some(name),
			Open::Nothing | Open::New => None,
		}
	}

	/// Reports whether the person has typed unsaved edits in the open skill or prompt.
	pub fn is_dirty(&self, tab: Tab, cx: &gpui_kit::App) -> bool {
		match &self.open {
			Open::Nothing => false,
			Open::New => {
				let default_body = if tab == Tab::Prompts { "" } else { TEMPLATE };
				!text(&self.name, cx).is_empty()
					|| !text(&self.description, cx).is_empty()
					|| !text(&self.extra, cx).is_empty()
					|| body(&self.body, cx) != default_body
					|| (tab == Tab::Prompts && !body(&self.defaults, cx).is_empty())
			}
			Open::Existing {
				doc: Load::Ready(doc), ..
			} => match doc.as_ref() {
				Document::Skill(skill) => {
					text(&self.description, cx) != skill.entry.description
						|| text(&self.extra, cx) != skill.allowed_tools
						|| body(&self.body, cx) != skill.body
				}
				Document::Prompt(prompt) => {
					let defaults = prompt
						.defaults
						.iter()
						.map(|(k, v)| format!("{k}={v}"))
						.collect::<Vec<_>>()
						.join("\n");
					text(&self.description, cx) != prompt.entry.description
						|| text(&self.extra, cx) != prompt.entry.tags.join(", ")
						|| body(&self.body, cx) != prompt.body
						|| body(&self.defaults, cx) != defaults
				}
			},
			Open::Existing { .. } => false,
		}
	}
}

impl SkillsScreen {
	/// Opens an entry: reads it, then puts its text in the form.
	pub(super) fn open(&mut self, name: String, window: &mut Window, cx: &mut Context<Self>) {
		let kind = self.tab;
		self.editor.close();
		self.editor.open = Open::Existing {
			name: name.clone(),
			doc: Load::Loading,
		};
		cx.notify();
		self.read(name, kind, window, cx);
	}

	fn read(&self, name: String, kind: Tab, window: &mut Window, cx: &mut Context<Self>) {
		let asked = name.clone();

		load::call_in(
			window,
			cx,
			move |client| {
				let name = encode(&asked);

				Ok(if kind == Tab::Prompts {
					Document::Prompt(client.get(&format!("/library/prompts/{name}"))?)
				} else {
					Document::Skill(client.get(&format!("/library/skills/{name}"))?)
				})
			},
			move |screen, result: Result<Document, ApiError>, window, cx| {
				// The person may have opened another entry meanwhile.
				if screen.editor.name() != Some(name.as_str()) {
					return;
				}

				if result.is_ok() {
					state::set_document(
						cx,
						Some(DocumentHeader {
							title: name.clone().into(),
							revision: None,
						}),
					);
				}

				screen.editor.open = Open::Existing {
					name: name.clone(),
					doc: Load::from(result.map(Box::new)),
				};
				screen.fill(window, cx);
			},
		);
	}

	fn fill(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Open::Existing {
			doc: Load::Ready(doc), ..
		} = &self.editor.open
		else {
			return;
		};
		let doc = (**doc).clone();
		let (description, extra, source) = match &doc {
			Document::Skill(skill) => (&skill.entry.description, skill.allowed_tools.clone(), &skill.body),
			Document::Prompt(prompt) => (&prompt.entry.description, prompt.entry.tags.join(", "), &prompt.body),
		};

		set_text(&self.editor.description, description, window, cx);
		set_text(&self.editor.extra, &extra, window, cx);
		set_body(&self.editor.body, source, window, cx);

		if let Document::Prompt(prompt) = &doc {
			let defaults = prompt
				.defaults
				.iter()
				.map(|(name, value)| format!("{name}={value}"))
				.collect::<Vec<_>>()
				.join("\n");
			set_body(&self.editor.defaults, &defaults, window, cx);
			self.editor.values = prompt
				.variables
				.iter()
				.map(|variable| {
					let value = prompt.defaults.get(variable).map(String::as_str).unwrap_or_default();

					(variable.clone(), input(window, cx, "Value", value))
				})
				.collect();
		}

		cx.notify();
	}

	pub(super) fn start_new(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let start = if self.tab == Tab::Prompts { "" } else { TEMPLATE };
		self.editor.close();
		self.editor.open = Open::New;
		state::set_document(cx, None);
		set_text(&self.editor.name, "", window, cx);
		set_text(&self.editor.description, "", window, cx);
		set_text(&self.editor.extra, "", window, cx);
		set_body(&self.editor.body, start, window, cx);
		set_body(&self.editor.defaults, "", window, cx);
		cx.notify();
	}

	pub(super) fn save(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let new = matches!(self.editor.open, Open::New);
		let name = match self.editor.name() {
			Some(name) => name.to_owned(),
			None => text(&self.editor.name, cx),
		};

		if name.is_empty() {
			self.editor.problem = Some("Give it a name first.".into());
			cx.notify();
			return;
		}

		// A new entry must not overwrite one of the same name by surprise.
		if new
			&& self
				.entries()
				.ready()
				.is_some_and(|entries| entries.iter().any(|entry| entry.name == name))
		{
			self.editor.problem = Some("That name is taken. Open it to change it.".into());
			cx.notify();
			return;
		}

		let kind = self.tab;
		let description = text(&self.editor.description, cx);
		let extra = text(&self.editor.extra, cx);
		let source = body(&self.editor.body, cx);
		let request = if kind == Tab::Prompts {
			match library::defaults(&body(&self.editor.defaults, cx)) {
				Ok(defaults) => {
					json!({"description": description, "body": source, "tags": csv(&extra), "defaults": defaults})
				}
				Err(problem) => {
					self.editor.problem = Some(problem.into());
					cx.notify();
					return;
				}
			}
		} else {
			let mut request = json!({"description": description, "body": source, "allowed_tools": extra});

			// What the form does not show is sent back as it was, so that saving does not drop it.
			if let Open::Existing {
				doc: Load::Ready(doc), ..
			} = &self.editor.open
				&& let Document::Skill(skill) = &**doc
			{
				request["license"] = skill.license.clone().into();
				request["compatibility"] = skill.compatibility.clone().into();
			}

			request
		};
		let path = if kind == Tab::Prompts {
			format!("/library/prompts/{}", encode(&name))
		} else {
			format!("/library/skills/{}", encode(&name))
		};

		self.editor.saving = true;
		self.editor.problem = None;
		cx.notify();

		load::call_in(
			window,
			cx,
			move |client| client.put::<Value>(&path, &request),
			move |screen, result: Result<Value, ApiError>, window, cx| {
				screen.editor.saving = false;

				match result {
					Ok(_) => {
						done(window, cx, "Saved.");
						screen.open(name.clone(), window, cx);
						screen.reload_lists(window, cx);
					}
					Err(error) => failed(window, cx, &error),
				}
			},
		);
	}

	/// Marks the skill as read by the person, at exactly the content shown.
	pub(super) fn review(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some((name, skill)) = self.open_skill() else { return };
		let request = json!({"content_hash": skill.content_hash});
		let path = format!("/library/skills/{}/review", encode(&name));
		self.editor.saving = true;
		cx.notify();

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>(&path, &request),
			move |screen, result: Result<Value, ApiError>, window, cx| {
				screen.editor.saving = false;

				match result {
					Ok(_) => {
						done(window, cx, "Marked as reviewed: agents may read it.");
						screen.open(name.clone(), window, cx);
						screen.reload_lists(window, cx);
					}
					Err(error) => failed(window, cx, &error),
				}
			},
		);
	}

	pub(super) fn lint(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		#[derive(serde::Deserialize)]
		struct Linted {
			#[serde(default)]
			findings: Vec<Finding>,
		}

		let Some((name, _)) = self.open_skill() else { return };
		let path = format!("/library/skills/{}/lint", encode(&name));

		load::call_in(
			window,
			cx,
			move |client| client.get::<Linted>(&path),
			move |screen, result, window, cx| match result {
				Ok(linted) => {
					done(window, cx, format!("Lint ran: {} finding(s).", linted.findings.len()));

					if let Open::Existing {
						name: open,
						doc: Load::Ready(doc),
					} = &mut screen.editor.open
						&& *open == name
						&& let Document::Skill(skill) = &mut **doc
					{
						skill.findings = linted.findings;
					}
				}
				Err(error) => failed(window, cx, &error),
			},
		);
	}

	pub(super) fn export(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		#[derive(serde::Deserialize)]
		struct Exported {
			path: String,
		}

		let Some((name, _)) = self.open_skill() else { return };
		let request = json!({"names": [name]});

		load::call_in(
			window,
			cx,
			move |client| client.post::<Exported>("/library/skills/export", &request),
			|screen, result, window, cx| match result {
				Ok(exported) => {
					done(window, cx, format!("Exported to {}", exported.path));
					screen.editor.exported = Some(PathBuf::from(exported.path));
				}
				Err(error) => failed(window, cx, &error),
			},
		);
	}

	/// Replaces the variables of the prompt with what was typed, as the server does for an agent.
	pub(super) fn render_prompt(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(name) = self.editor.name().map(str::to_owned) else {
			return;
		};
		let values: std::collections::BTreeMap<String, String> = self
			.editor
			.values
			.iter()
			.map(|(variable, input)| (variable.clone(), text(input, cx)))
			.filter(|(_, value)| !value.is_empty())
			.collect();
		let request = json!({"values": values});
		let path = format!("/library/prompts/{}/render", encode(&name));

		load::call_in(
			window,
			cx,
			move |client| client.post::<Rendered>(&path, &request),
			|screen, result, window, cx| match result {
				Ok(answer) => screen.editor.rendered = Some(answer.rendered.into()),
				Err(error) => failed(window, cx, &error),
			},
		);
	}

	pub(super) fn open_skill(&self) -> Option<(String, Skill)> {
		let Open::Existing {
			name,
			doc: Load::Ready(doc),
		} = &self.editor.open
		else {
			return None;
		};

		match &**doc {
			Document::Skill(skill) => Some((name.clone(), skill.clone())),
			Document::Prompt(_) => None,
		}
	}
}
