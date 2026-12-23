//! Agent profiles (SDD-017): the programs or provider models the chat may host. Writing one is a person's act, as it
//! is a command that runs on this computer.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{Input, InputState, Textarea, TextareaState};
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::{Disableable, Selectable, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, Context, Div, Entity, SharedString, Window, div, px};
use serde::Deserialize;
use serde_json::{Value, json};

use super::SkillsScreen;
use crate::api::{ApiError, encode};
use crate::load::{self, Load};
use crate::screens::approvals::common::{
	body, column, confirm, done, failed, input, lines, set_body, set_text, text, textarea,
};
use crate::theme::{MONO, palette};
use crate::ui::Named as _;
use crate::ui::{Tone, badge, card, empty, failure, field, loading, muted};

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Profile {
	pub name: String,
	pub command: String,
	pub args: Vec<String>,
	pub mode: String,
	pub model: String,
	pub connection_id: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Suggestion {
	pub name: String,
	pub title: String,
	pub args: Vec<String>,
	pub found: bool,
	pub found_path: String,
	pub install: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Profiles {
	pub profiles: Vec<Profile>,
	pub suggestions: Vec<Suggestion>,
	pub available: bool,
	pub can_write: bool,
}

#[derive(Debug, Clone, Deserialize)]
pub struct Connection {
	id: String,
	label: String,
	#[serde(default)]
	kind: String,
}

#[derive(Deserialize)]
struct Connections {
	#[serde(default)]
	connections: Vec<Connection>,
}

/// The providers a chat profile may run on (SDD-018).
const CHAT_PROVIDERS: [&str; 3] = ["openai", "openrouter", "anthropic"];

pub struct Agents {
	pub list: Load<(Profiles, Vec<Connection>)>,
	/// The name of the profile in the form, empty for a new one; `None` when the form is closed.
	pub editing: Option<String>,
	/// Whether the profile runs a model of a connection, not a program.
	pub provider: bool,
	pub name: Entity<InputState>,
	pub command: Entity<InputState>,
	pub args: Entity<TextareaState>,
	pub model: Entity<InputState>,
	pub connection: Option<String>,
}

impl Agents {
	pub fn new(window: &mut Window, cx: &mut Context<SkillsScreen>) -> Self {
		Self {
			list: Load::Loading,
			editing: None,
			provider: false,
			name: input(window, cx, "claude-code", ""),
			command: input(window, cx, "A program on the PATH, or its full path", ""),
			args: textarea(window, cx, "One argument per line", ""),
			model: input(window, cx, "Model id", ""),
			connection: None,
		}
	}
}

impl SkillsScreen {
	pub(super) fn reload_agents(&self, cx: &mut Context<Self>) {
		load::call(
			cx,
			|client| {
				let profiles: Profiles = client.get("/agents/profiles")?;
				let connections: Connections = client.get("/connections")?;
				let connections = connections
					.connections
					.into_iter()
					.filter(|c| CHAT_PROVIDERS.contains(&c.kind.as_str()))
					.collect();

				Ok((profiles, connections))
			},
			|screen, result, _| screen.agents.list = Load::from(result),
		);
	}

	pub(super) fn new_agent(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		self.edit_agent(&Profile::default(), window, cx);
	}

	pub(super) fn edit_agent(&mut self, profile: &Profile, window: &mut Window, cx: &mut Context<Self>) {
		set_text(&self.agents.name, &profile.name, window, cx);
		set_text(&self.agents.command, &profile.command, window, cx);
		set_body(&self.agents.args, &profile.args.join("\n"), window, cx);
		set_text(&self.agents.model, &profile.model, window, cx);
		self.agents.provider = !profile.connection_id.is_empty();
		self.agents.connection = Some(profile.connection_id.clone()).filter(|id| !id.is_empty());
		self.agents.editing = Some(profile.name.clone());
		cx.notify();
	}

	fn put_agent(&mut self, name: String, request: Value, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/agents/profiles/{}", encode(&name));
		self.busy = true;
		cx.notify();

		load::call_in(
			window,
			cx,
			move |client| client.put::<Value>(&path, &request),
			|screen, result: Result<Value, ApiError>, window, cx| {
				screen.busy = false;

				match result {
					Ok(_) => {
						screen.agents.editing = None;
						done(window, cx, "Agent saved.");
						screen.reload_agents(cx);
					}
					Err(error) => failed(window, cx, &error),
				}
			},
		);
	}

	pub(super) fn save_agent(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let name = text(&self.agents.name, cx);
		let request = if self.agents.provider {
			json!({"connection_id": self.agents.connection, "model": text(&self.agents.model, cx)})
		} else {
			json!({"command": text(&self.agents.command, cx), "args": lines(&body(&self.agents.args, cx))})
		};

		self.put_agent(name, request, window, cx);
	}

	pub(super) fn remove_agent(&mut self, name: &str, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/agents/profiles/{}", encode(name));

		load::call_in(
			window,
			cx,
			move |client| client.delete::<Value>(&path),
			|screen, result, window, cx| {
				match result {
					Ok(_) => {
						screen.agents.editing = None;
						done(window, cx, "Agent removed.");
					}
					Err(error) => failed(window, cx, &error),
				}

				screen.reload_agents(cx);
			},
		);
	}

	pub(super) fn agent_list(&self, cx: &mut Context<Self>) -> AnyElement {
		let p = palette(cx);

		match &self.agents.list {
			Load::Loading => loading(cx).into_any_element(),
			Load::Failed(error) => failure(error, cx.listener(|screen, _, _, cx| screen.reload_agents(cx)), cx),
			Load::Ready((profiles, _)) => {
				if profiles.profiles.is_empty() {
					return empty(IconName::Bot, "No agent yet", "Add one found on this computer.", cx)
						.into_any_element();
				}

				column("agent-list")
					.gap_2()
					.children(profiles.profiles.iter().map(|profile| {
						let selected = self.agents.editing.as_ref() == Some(&profile.name);
						let chosen = profile.clone();
						let note = if profile.connection_id.is_empty() {
							profile.command.clone()
						} else {
							format!("Model {}", profile.model)
						};

						v_flex()
							.id(SharedString::from(format!("agent-{}", profile.name)))
							.named(profile.name.clone())
							.cursor_pointer()
							.flex_shrink_0()
							.p(px(11.))
							.gap_1()
							.rounded(px(6.))
							.border_1()
							.border_color(if selected { p.agent.opacity(0.6) } else { p.border })
							.bg(if selected { p.selected } else { p.raised })
							.child(
								div()
									.font_family(MONO)
									.text_size(px(12.))
									.font_bold()
									.child(profile.name.clone()),
							)
							.child(muted(note, cx).truncate())
							.on_click(cx.listener(move |screen, _, window, cx| screen.edit_agent(&chosen, window, cx)))
					}))
					.into_any_element()
			}
		}
	}

	fn suggestions(&self, profiles: &Profiles, cx: &mut Context<Self>) -> Div {
		let mut list = card(cx).child(div().font_semibold().child("Agents this computer could host"));

		for suggestion in &profiles.suggestions {
			let added = profiles.profiles.iter().any(|p| p.name == suggestion.name);
			let note = if suggestion.found {
				suggestion.found_path.clone()
			} else {
				format!("Not found. {}", suggestion.install)
			};
			let chosen = suggestion.clone();

			list = list.child(
				h_flex()
					.justify_between()
					.gap_3()
					.child(
						v_flex()
							.min_w_0()
							.child(div().text_size(px(13.)).child(suggestion.title.clone()))
							.child(muted(note, cx)),
					)
					.child(if added {
						badge(Tone::Success, "Added", cx).into_any_element()
					} else {
						Button::new(SharedString::from(format!("suggestion-{}", suggestion.name)))
							.small()
							.outline()
							.label("Add")
							.disabled(!suggestion.found || !profiles.can_write)
							.on_click(cx.listener(move |screen, _, window, cx| {
								let request = json!({"command": chosen.found_path, "args": chosen.args});
								screen.put_agent(chosen.name.clone(), request, window, cx);
							}))
							.into_any_element()
					}),
			);
		}

		list
	}

	fn agent_form(&self, existing: &str, connections: &[Connection], cx: &mut Context<Self>) -> Div {
		let view = cx.entity().downgrade();
		let choices: Vec<(String, String)> = connections
			.iter()
			.map(|c| (c.id.clone(), format!("{} ({})", c.label, c.kind)))
			.collect();
		let chosen = self
			.agents
			.connection
			.as_ref()
			.and_then(|id| choices.iter().find(|(choice, _)| choice == id))
			.map_or_else(|| "Choose a connection".to_owned(), |(_, label)| label.clone());
		let mode = |id: &'static str, label: &'static str, provider: bool, cx: &mut Context<Self>| {
			Button::new(id)
				.small()
				.outline()
				.label(label)
				.selected(self.agents.provider == provider)
				.on_click(cx.listener(move |screen, _, _, cx| {
					screen.agents.provider = provider;
					cx.notify();
				}))
		};

		let mut form = card(cx)
			.child(div().font_semibold().child(if existing.is_empty() {
				"New agent".to_owned()
			} else {
				format!("Agent {existing}")
			}))
			.child(
				h_flex()
					.gap_2()
					.child(mode("agent-mode-program", "A program on this computer", false, cx))
					.child(mode("agent-mode-provider", "A model of a provider", true, cx)),
			)
			.child(field("Name", Input::new(&self.agents.name), cx));

		form = if self.agents.provider {
			form.child(field(
				"Connection",
				Button::new("agent-connection")
					.small()
					.outline()
					.label(chosen)
					.dropdown_menu(move |mut menu, _, _| {
						for (id, label) in choices.clone() {
							let view = view.clone();

							menu = menu.item(PopupMenuItem::new(label).on_click(move |_, _, cx| {
								// The screen may be left with its menu open.
								let _ = view.update(cx, |screen, cx| {
									screen.agents.connection = Some(id.clone());
									cx.notify();
								});
							}));
						}

						menu
					}),
				cx,
			))
			.child(field("Model", Input::new(&self.agents.model), cx))
			.when(connections.is_empty(), |this| {
				this.child(muted(
					"Connect OpenAI, OpenRouter or Anthropic in Connections first.",
					cx,
				))
			})
		} else {
			form.child(field("Command", Input::new(&self.agents.command), cx))
				.child(field("Arguments", Textarea::new(&self.agents.args).h(px(90.)), cx))
				.child(muted("No shell is involved: one argument per line.", cx))
		};

		let removed = existing.to_owned();

		form.child(
			h_flex()
				.justify_between()
				.child(h_flex().when(!existing.is_empty(), |this| {
					this.child(
						Button::new("agent-remove")
							.small()
							.outline()
							.danger()
							.label("Remove")
							.on_click(cx.listener(move |_, _, window, cx| {
								let name = removed.clone();

								confirm(
									window,
									cx,
									"Remove this agent?",
									format!("The chat will no longer offer {name}."),
									"Remove",
									move |screen, window, cx| screen.remove_agent(&name, window, cx),
								);
							})),
					)
				}))
				.child(
					h_flex()
						.gap_2()
						.child(
							Button::new("agent-cancel")
								.small()
								.outline()
								.label("Close")
								.on_click(cx.listener(|screen, _, _, cx| {
									screen.agents.editing = None;
									cx.notify();
								})),
						)
						.child(
							Button::new("agent-save")
								.small()
								.primary()
								.label("Save agent")
								.loading(self.busy)
								.disabled(self.busy)
								.on_click(cx.listener(|screen, _, window, cx| screen.save_agent(window, cx))),
						),
				),
		)
	}

	pub(super) fn agent_pane(&self, cx: &mut Context<Self>) -> AnyElement {
		let mut pane = column("agent-pane").flex_1().min_w_0().p(px(20.)).gap_3();

		pane = pane
			.child(div().text_size(px(18.)).font_bold().child("Agent profiles"))
			.child(muted(
				"Stuarty hosts the agent you already have. A profile is a command that runs on this computer, so only \
				 you write one.",
				cx,
			));

		if let Load::Ready((profiles, connections)) = &self.agents.list {
			let (profiles, connections) = (profiles.clone(), connections.clone());

			if !profiles.available {
				pane = pane.child(muted("This server cannot host an agent.", cx));
			}

			if let Some(existing) = self.agents.editing.clone() {
				pane = pane.child(self.agent_form(&existing, &connections, cx));
			}

			pane = pane.child(self.suggestions(&profiles, cx));
		}

		pane.into_any_element()
	}
}
