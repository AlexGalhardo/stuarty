//! The agent chat dock (design 03): a session of a hosted agent on one project (SDD-017), with the skill and the
//! tool in use always visible and every permission request answered by the person.

use std::time::Duration;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{Textarea, TextareaState};
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::{Disableable, Selectable, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Div, Entity, SharedString, Window, div, px};
use serde::Deserialize;
use serde_json::{Value, json};

use crate::api::{ApiError, encode};
use crate::load::{self, Load};
use crate::state::{self, AgentStatus};
use crate::theme::{MONO, Palette, palette};
use crate::ui::{Tone, badge, card, empty, muted};
use crate::{app, ui};

const WIDTH: f32 = 352.;
const POLL_EVERY: Duration = Duration::from_millis(1200);
const PAGE: usize = 200;

#[derive(Debug, Clone, Deserialize)]
struct Profile {
	name: String,
}

#[derive(Debug, Clone, Deserialize)]
struct Suggestion {
	name: String,
	title: String,
	args: Vec<String>,
	#[serde(default)]
	found: bool,
	#[serde(default)]
	found_path: String,
}

#[derive(Debug, Clone, Deserialize)]
struct Profiles {
	#[serde(default)]
	profiles: Vec<Profile>,
	#[serde(default)]
	suggestions: Vec<Suggestion>,
	available: bool,
}

#[derive(Debug, Clone, Deserialize)]
struct Project {
	id: String,
	name: String,
}

#[derive(Deserialize)]
struct Projects {
	projects: Vec<Project>,
}

#[derive(Debug, Clone, Deserialize)]
struct Session {
	id: String,
	profile: String,
	state: String,
	#[serde(default)]
	live: bool,
	#[serde(default)]
	budget_left_micros: Option<i64>,
	#[serde(default)]
	budget_currency: String,
}

#[derive(Deserialize)]
struct Sessions {
	sessions: Vec<Session>,
}

#[derive(Debug, Clone, Deserialize)]
struct Tool {
	title: String,
	status: String,
	#[serde(default)]
	tool_call_id: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
struct Permission {
	request_id: String,
	title: String,
	detail: Option<PermissionDetail>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
struct PermissionDetail {
	operations: Vec<String>,
}

#[derive(Debug, Clone, Deserialize)]
struct Event {
	seq: i64,
	kind: String,
	#[serde(default)]
	text: String,
	#[serde(default)]
	append: bool,
	tool: Option<Tool>,
	permission: Option<Permission>,
	skill: Option<SkillRef>,
}

#[derive(Debug, Clone, Deserialize)]
struct SkillRef {
	name: String,
}

#[derive(Deserialize)]
struct Transcript {
	session: Session,
	#[serde(default)]
	events: Vec<Event>,
}

#[derive(Deserialize)]
struct ActivityTool {
	title: String,
	#[serde(default)]
	technical_name: String,
}

#[derive(Deserialize)]
struct SkillSlot {
	#[serde(default)]
	name: String,
}

#[derive(Deserialize)]
struct Activity {
	state: String,
	skill: SkillSlot,
	tool: Option<ActivityTool>,
}

/// One block of the conversation.
#[derive(Debug, PartialEq)]
enum Entry {
	Person(String),
	Agent(String),
	Tool {
		call: String,
		title: String,
		status: String,
	},
	Skill(String),
	Notice(String),
}

#[derive(Default)]
struct Conversation {
	entries: Vec<Entry>,
	/// Permission requests with no answer yet.
	asking: Vec<Permission>,
	last: i64,
}

impl Conversation {
	fn push(&mut self, event: Event) {
		if event.seq <= self.last {
			return;
		}

		self.last = event.seq;

		match event.kind.as_str() {
			"user_message" => self.entries.push(Entry::Person(event.text)),
			"agent_message" => match self.entries.last_mut() {
				// The agent streams its answer in pieces.
				Some(Entry::Agent(text)) if event.append => text.push_str(&event.text),
				_ => self.entries.push(Entry::Agent(event.text)),
			},
			"tool_call" => {
				let Some(tool) = event.tool else { return };
				let known = self.entries.iter_mut().find_map(|entry| match entry {
					Entry::Tool { call, title, status } if *call == tool.tool_call_id && !call.is_empty() => {
						Some((title, status))
					}
					_ => None,
				});

				match known {
					Some((title, status)) => {
						*status = tool.status;
						if !tool.title.is_empty() {
							*title = tool.title;
						}
					}
					None => self.entries.push(Entry::Tool {
						call: tool.tool_call_id,
						title: tool.title,
						status: tool.status,
					}),
				}
			}
			"skill_loaded" => {
				if let Some(skill) = event.skill {
					self.entries.push(Entry::Skill(skill.name));
				}
			}
			"notice" => self.entries.push(Entry::Notice(event.text)),
			"permission_request" => self.asking.extend(event.permission),
			"permission_answer" => {
				if let Some(answered) = event.permission {
					self.asking.retain(|asked| asked.request_id != answered.request_id);
				}
			}
			_ => {}
		}
	}
}

pub struct ChatDock {
	open: bool,
	polling: bool,
	session_gen: u64,
	refreshing: bool,
	refresh_gen: u64,
	profiles: Load<Profiles>,
	projects: Vec<Project>,
	project: Option<Project>,
	profile: Option<String>,
	session: Option<Session>,
	conversation: Conversation,
	input: Entity<TextareaState>,
	busy: bool,
	error: Option<ApiError>,
}

impl ChatDock {
	pub fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
		let input = cx
			.new(|cx| TextareaState::new(window, cx).placeholder("Ask the agent to edit, caption or prepare a post…"));

		Self {
			open: false,
			polling: false,
			session_gen: 0,
			refreshing: false,
			refresh_gen: 0,
			profiles: Load::Loading,
			projects: Vec::new(),
			project: None,
			profile: None,
			session: None,
			conversation: Conversation::default(),
			input,
			busy: false,
			error: None,
		}
	}

	pub fn set_open(&mut self, open: bool, project: Option<String>, window: &mut Window, cx: &mut Context<Self>) {
		self.open = open;

		if open {
			self.reload(project, cx);

			if !self.polling {
				self.polling = true;
				self.poll(window, cx);
			}
		}

		cx.notify();
	}

	fn reload(&mut self, wanted: Option<String>, cx: &mut Context<Self>) {
		load::call(
			cx,
			|client| {
				let profiles: Profiles = client.get("/agents/profiles")?;
				let projects: Projects = client.get("/projects")?;

				Ok((profiles, projects.projects))
			},
			move |dock, result, cx| match result {
				Ok((profiles, projects)) => {
					let current = dock.project.as_ref().map(|p| p.id.clone());
					let wanted = wanted.or(current);
					dock.project = projects
						.iter()
						.find(|p| Some(&p.id) == wanted.as_ref())
						.or_else(|| projects.first())
						.cloned();
					dock.projects = projects;

					if !profiles.profiles.iter().any(|p| Some(&p.name) == dock.profile.as_ref()) {
						dock.profile = profiles.profiles.first().map(|p| p.name.clone());
					}

					dock.profiles = Load::Ready(profiles);
					dock.find_session(cx);
				}
				Err(error) => dock.profiles = Load::Failed(error),
			},
		);
	}

	fn next_session_gen(&mut self) -> u64 {
		self.session_gen = self.session_gen.wrapping_add(1);
		self.reset_refresh();
		self.session_gen
	}

	fn apply_found_session(&mut self, generation: u64, profile: &str, result: Result<Sessions, ApiError>) -> bool {
		if self.session_gen != generation {
			return false;
		}

		match result {
			Ok(found) => {
				self.session = found.sessions.into_iter().find(|s| s.profile == profile);
				true
			}
			Err(error) => {
				self.error = Some(error);
				false
			}
		}
	}

	fn reset_refresh(&mut self) {
		self.refresh_gen = self.refresh_gen.wrapping_add(1);
		self.refreshing = false;
	}

	fn try_begin_refresh(&mut self) -> Option<(String, i64, u64)> {
		if self.refreshing {
			return None;
		}
		let id = self.session.as_ref().map(|s| s.id.clone())?;
		self.refreshing = true;
		self.refresh_gen = self.refresh_gen.wrapping_add(1);
		Some((id, self.conversation.last, self.refresh_gen))
	}

	fn finish_refresh(&mut self, generation: u64, id: &str) -> bool {
		if self.refresh_gen != generation {
			return false;
		}
		self.refreshing = false;
		self.session.as_ref().is_some_and(|s| s.id == id)
	}

	/// Picks up the newest session of the chosen project and agent.
	fn find_session(&mut self, cx: &mut Context<Self>) {
		let generation = self.next_session_gen();
		self.session = None;
		self.conversation = Conversation::default();
		self.error = None;

		let (Some(project), Some(profile)) = (self.project.clone(), self.profile.clone()) else {
			return;
		};

		load::call(
			cx,
			move |client| client.get::<Sessions>(&format!("/projects/{}/chat/sessions", encode(&project.id))),
			move |dock, result, cx| {
				if dock.apply_found_session(generation, &profile, result) {
					dock.refresh(cx);
				}
			},
		);
	}

	fn poll(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		cx.spawn_in(window, async move |dock, cx| {
			loop {
				cx.background_executor().timer(POLL_EVERY).await;

				let going = dock.update_in(cx, |dock, _, cx| {
					// A session at rest says nothing new, and asking would keep the idle lock from closing the studio.
					let working = dock.session.as_ref().is_some_and(|s| s.live && s.state != "idle");

					if dock.open && working && !dock.refreshing {
						dock.refresh(cx);
					}

					dock.open
				});

				match going {
					Ok(true) => {}
					Ok(false) => {
						let _ = dock.update(cx, |dock, _| dock.polling = false);
						break;
					}
					Err(_) => break,
				}
			}
		})
		.detach();
	}

	fn refresh(&mut self, cx: &mut Context<Self>) {
		let Some((id, after, generation)) = self.try_begin_refresh() else {
			return;
		};
		let asked = id.clone();

		load::call(
			cx,
			move |client| {
				let id = encode(&asked);
				let transcript: Transcript =
					client.get(&format!("/chat/sessions/{id}/transcript?after={after}&limit={PAGE}"))?;
				let activity: Activity = client.get(&format!("/chat/sessions/{id}/activity"))?;

				Ok((transcript, activity))
			},
			move |dock, result, cx| {
				// The person may have switched project or agent meanwhile.
				if !dock.finish_refresh(generation, &id) {
					return;
				}

				match result {
					Ok((transcript, activity)) => {
						let full = transcript.events.len() == PAGE;
						transcript
							.events
							.into_iter()
							.for_each(|event| dock.conversation.push(event));

						let agent = dock.profile.clone().unwrap_or_default();
						let asking = !dock.conversation.asking.is_empty();
						let status = AgentStatus {
							agent: agent.into(),
							state: if asking {
								"Waiting for approval".into()
							} else {
								activity.state.into()
							},
							skill: Some(activity.skill.name).filter(|n| !n.is_empty()).map(Into::into),
							tool: activity.tool.map(|tool| {
								if tool.technical_name.is_empty() {
									tool.title
								} else {
									tool.technical_name
								}
								.into()
							}),
						};
						state::update(cx, |state| state.agent = status);
						dock.session = Some(transcript.session);

						if full {
							dock.refresh(cx);
						}
					}
					Err(error) => dock.error = Some(error),
				}
			},
		);
	}

	fn send(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let text = self.input.read(cx).value().trim().to_owned();
		let (Some(project), Some(profile)) = (self.project.clone(), self.profile.clone()) else {
			return;
		};

		if text.is_empty() || self.busy {
			return;
		}

		self.busy = true;
		self.error = None;
		let session = self.session.as_ref().filter(|s| s.live).map(|s| s.id.clone());

		load::call_in(
			window,
			cx,
			move |client| {
				let id = match session {
					Some(id) => id,
					None => {
						client
							.post::<Session>(
								&format!("/projects/{}/chat/sessions", encode(&project.id)),
								&json!({"profile": profile}),
							)?
							.id
					}
				};

				client.post::<Session>(
					&format!("/chat/sessions/{}/messages", encode(&id)),
					&json!({"text": text}),
				)
			},
			|dock, result, window, cx| {
				dock.busy = false;

				match result {
					Ok(session) => {
						if dock.session.as_ref().is_none_or(|s| s.id != session.id) {
							dock.conversation = Conversation::default();
						}

						dock.session = Some(session);
						dock.input.update(cx, |input, cx| input.set_value("", window, cx));
						dock.reset_refresh();
						dock.refresh(cx);
					}
					Err(error) => dock.error = Some(error),
				}
			},
		);
		cx.notify();
	}

	/// Answers a permission request, or cancels the turn when `request` is `None`.
	fn answer(&mut self, request: Option<(String, &'static str)>, cx: &mut Context<Self>) {
		let Some(id) = self.session.as_ref().map(|s| encode(&s.id)) else {
			return;
		};

		load::call(
			cx,
			move |client| match request {
				Some((request, answer)) => client.post::<Value>(
					&format!("/chat/sessions/{id}/permissions/{}", encode(&request)),
					&json!({"answer": answer}),
				),
				None => client.post::<Value>(&format!("/chat/sessions/{id}/cancel"), &json!({})),
			},
			|dock, result, cx| {
				if let Err(error) = result {
					dock.error = Some(error);
				}

				dock.reset_refresh();
				dock.refresh(cx);
			},
		);
	}

	/// Writes a profile for an agent found on this machine.
	fn add_agent(&mut self, suggestion: Suggestion, cx: &mut Context<Self>) {
		load::call(
			cx,
			move |client| {
				client.put::<Value>(
					&format!("/agents/profiles/{}", encode(&suggestion.name)),
					&json!({"command": suggestion.found_path, "args": suggestion.args}),
				)
			},
			|dock, result, cx| match result {
				Ok(_) => dock.reload(None, cx),
				Err(error) => dock.error = Some(error),
			},
		);
	}

	fn pickers(&self, profiles: &Profiles, cx: &mut Context<Self>) -> Div {
		let dock = cx.entity().downgrade();
		let projects = self.projects.clone();
		let project_name = self
			.project
			.as_ref()
			.map_or_else(|| "Choose a project".to_owned(), |p| p.name.clone());

		v_flex()
			.gap_2()
			.p_3()
			.child(
				h_flex()
					.gap_1()
					.flex_wrap()
					.children(profiles.profiles.iter().map(|profile| {
						let name = profile.name.clone();

						Button::new(SharedString::from(format!("agent-{name}")))
							.small()
							.outline()
							.label(name.clone())
							.selected(self.profile.as_ref() == Some(&name))
							.on_click(cx.listener(move |dock, _, _, cx| {
								dock.profile = Some(name.clone());
								dock.find_session(cx);
								cx.notify();
							}))
					})),
			)
			.child(
				Button::new("chat-project")
					.small()
					.outline()
					.icon(IconName::Folder)
					.label(project_name)
					.dropdown_menu(move |mut menu, _, _| {
						for project in projects.clone() {
							let dock = dock.clone();

							menu = menu.item(PopupMenuItem::new(project.name.clone()).on_click(move |_, _, cx| {
								// The dock may have been dropped with its menu still open.
								let _ = dock.update(cx, |dock, cx| {
									dock.project = Some(project.clone());
									dock.find_session(cx);
									cx.notify();
								});
							}));
						}

						menu
					}),
			)
	}

	fn entry(entry: &Entry, p: Palette, cx: &Context<Self>) -> Div {
		match entry {
			Entry::Person(text) => card(cx)
				.bg(p.selected)
				.border_color(p.accent.opacity(0.6))
				.gap_1()
				.child(
					div()
						.text_size(px(11.))
						.font_semibold()
						.text_color(p.accent_text)
						.child("You"),
				)
				.child(div().child(text.clone())),
			Entry::Agent(text) => card(cx)
				.border_color(p.agent.opacity(0.4))
				.child(div().child(text.clone())),
			Entry::Tool { title, status, .. } => {
				let (mark, color) = match status.as_str() {
					"completed" => ("✓", p.success),
					"failed" => ("✕", p.danger),
					_ => ("…", p.warning),
				};

				h_flex()
					.gap_2()
					.px_2()
					.font_family(MONO)
					.text_size(px(11.))
					.child(div().text_color(color).child(mark))
					.child(div().min_w_0().truncate().child(title.clone()))
			}
			Entry::Skill(name) => h_flex().child(badge(Tone::Agent, format!("Skill: {name}"), cx)),
			Entry::Notice(text) => muted(text.clone(), cx),
		}
	}

	fn permission(&self, asked: &Permission, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let answer = |id: &str, label: &'static str, value: &'static str, cx: &mut Context<Self>| {
			let request = id.to_owned();

			Button::new(SharedString::from(format!("{value}-{id}")))
				.label(label)
				.flex_1()
				.on_click(cx.listener(move |dock, _, _, cx| dock.answer(Some((request.clone(), value)), cx)))
		};

		card(cx)
			.bg(p.warning_soft)
			.border_color(p.warning.opacity(0.6))
			.child(div().font_semibold().text_color(p.warning).child("Approval required"))
			.child(div().child(asked.title.clone()))
			.children(
				asked
					.detail
					.iter()
					.flat_map(|detail| detail.operations.iter())
					.map(|operation| div().font_family(MONO).text_size(px(11.)).child(operation.clone())),
			)
			.child(
				h_flex()
					.gap_2()
					.child(answer(&asked.request_id, "Reject", "reject", cx).outline())
					.child(answer(&asked.request_id, "Approve", "allow", cx).primary()),
			)
	}

	fn conversation_view(&self, profiles: &Profiles, cx: &mut Context<Self>) -> Div {
		if !profiles.available {
			return v_flex().child(empty(
				IconName::Bot,
				"Agents are not available",
				"This server cannot host an agent.",
				cx,
			));
		}

		if profiles.profiles.is_empty() {
			let found: Vec<Suggestion> = profiles.suggestions.iter().filter(|s| s.found).cloned().collect();

			return v_flex()
				.p_3()
				.gap_2()
				.child(empty(
					IconName::Bot,
					"No agent yet",
					"Stuarty runs the coding agent you already have. Add one found on this computer.",
					cx,
				))
				.children(found.into_iter().map(|suggestion| {
					let label = format!("Add {}", suggestion.title);

					Button::new(SharedString::from(label.clone()))
						.label(label)
						.on_click(cx.listener(move |dock, _, _, cx| dock.add_agent(suggestion.clone(), cx)))
				}));
		}

		let p = palette(cx);

		v_flex()
			.gap_2()
			.p_3()
			.children(self.conversation.entries.iter().map(|entry| Self::entry(entry, p, cx)))
			.children(
				self.conversation
					.asking
					.iter()
					.map(|asked| self.permission(asked, cx))
					.collect::<Vec<_>>(),
			)
	}
}

impl Render for ChatDock {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let p = palette(cx);
		let working = self.session.as_ref().is_some_and(|s| s.live && s.state != "idle");
		let budget = self
			.session
			.as_ref()
			.and_then(|s| Some((s.budget_left_micros?, s.budget_currency.clone())))
			.map(|(left, currency)| format!("Budget left: {:.2} {currency}", left as f64 / 1e6));

		let body = match &self.profiles {
			Load::Loading => ui::loading(cx).into_any_element(),
			Load::Failed(error) => ui::failure(error, cx.listener(|dock, _, _, cx| dock.reload(None, cx)), cx),
			Load::Ready(profiles) => {
				let profiles = profiles.clone();

				v_flex()
					.size_full()
					.child(self.pickers(&profiles, cx))
					.child(
						v_flex()
							.id("chat-transcript")
							.flex_1()
							.min_h_0()
							.overflow_y_scroll()
							.child(self.conversation_view(&profiles, cx)),
					)
					.into_any_element()
			}
		};

		v_flex()
			.w(px(WIDTH))
			.flex_shrink_0()
			.h_full()
			.bg(p.surface)
			.border_l_1()
			.border_color(p.border)
			.text_size(px(13.))
			.child(
				h_flex()
					.h(px(44.))
					.flex_shrink_0()
					.px_3()
					.justify_between()
					.border_b_1()
					.border_color(p.border)
					.child(div().font_semibold().text_color(p.agent).child("Agent Chat"))
					.child(
						Button::new("chat-close")
							.tooltip("Close the chat")
							.ghost()
							.small()
							.icon(IconName::Close)
							.on_click(|_, window, cx| app::toggle_chat(window, cx)),
					),
			)
			.child(div().flex_1().min_h_0().child(body))
			.child(
				v_flex()
					.flex_shrink_0()
					.gap_2()
					.p_3()
					.border_t_1()
					.border_color(p.border)
					.children(
						self.error
							.as_ref()
							.map(|error| div().text_size(px(12.)).text_color(p.danger).child(error.to_string())),
					)
					.child(Textarea::new(&self.input).h(px(64.)))
					.child(
						h_flex()
							.justify_between()
							.child(muted(budget.unwrap_or_default(), cx))
							.child(
								h_flex()
									.gap_2()
									.when(working, |this| {
										this.child(
											Button::new("chat-stop")
												.small()
												.outline()
												.label("Stop")
												.on_click(cx.listener(|dock, _, _, cx| dock.answer(None, cx))),
										)
									})
									.child(
										Button::new("chat-send")
											.small()
											.primary()
											.label("Send")
											.loading(self.busy)
											.disabled(self.busy || self.profile.is_none() || self.project.is_none())
											.on_click(cx.listener(|dock, _, window, cx| dock.send(window, cx))),
									),
							),
					),
			)
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	fn event(seq: i64, kind: &str, text: &str) -> Event {
		Event {
			seq,
			kind: kind.to_owned(),
			text: text.to_owned(),
			append: false,
			tool: None,
			permission: None,
			skill: None,
		}
	}

	#[test]
	fn joins_streamed_text_and_ignores_repeated_events() {
		let mut conversation = Conversation::default();
		conversation.push(event(1, "user_message", "hi"));
		conversation.push(event(2, "agent_message", "Hel"));
		conversation.push(Event {
			append: true,
			..event(3, "agent_message", "lo")
		});
		conversation.push(event(3, "agent_message", "again"));

		assert_eq!(
			conversation.entries,
			[Entry::Person("hi".to_owned()), Entry::Agent("Hello".to_owned())]
		);
	}

	#[test]
	fn an_answered_permission_is_no_longer_asked() {
		let mut conversation = Conversation::default();
		let asked = Permission {
			request_id: "r1".to_owned(),
			..Permission::default()
		};
		conversation.push(Event {
			permission: Some(asked.clone()),
			..event(1, "permission_request", "")
		});
		assert_eq!(conversation.asking.len(), 1);

		conversation.push(Event {
			permission: Some(asked),
			..event(2, "permission_answer", "")
		});
		assert!(conversation.asking.is_empty());
	}

	fn session(id: &str, profile: &str) -> Session {
		Session {
			id: id.to_owned(),
			profile: profile.to_owned(),
			state: "running".to_owned(),
			live: true,
			budget_left_micros: None,
			budget_currency: String::new(),
		}
	}

	#[gpui_kit::test]
	fn ignores_stale_find_session_response_and_skips_overlapping_refresh(cx: &mut gpui_kit::TestAppContext) {
		cx.update(|cx| {
			gpui_kit::init(cx);
			crate::theme::init(gpui_kit::component::ThemeMode::Dark, cx);
		});

		let (dock, cx) = cx.add_window_view(ChatDock::new);

		dock.update(cx, |dock, _| {
			let stale_gen = dock.next_session_gen();
			let current_gen = dock.next_session_gen();
			assert!(current_gen > stale_gen);

			// Current session response arrives first.
			assert!(dock.apply_found_session(
				current_gen,
				"claude",
				Ok(Sessions {
					sessions: vec![session("sess-new", "claude")],
				}),
			));
			assert_eq!(dock.session.as_ref().map(|s| s.id.as_str()), Some("sess-new"));

			// Stale response from an earlier project/profile switch is ignored.
			assert!(!dock.apply_found_session(
				stale_gen,
				"claude",
				Ok(Sessions {
					sessions: vec![session("sess-old", "claude")],
				}),
			));
			assert!(!dock.apply_found_session(stale_gen, "claude", Err(ApiError::Offline("stale".to_owned())),));
			assert_eq!(dock.session.as_ref().map(|s| s.id.as_str()), Some("sess-new"));
			assert!(dock.error.is_none());

			// Overlapping refresh is skipped while refreshing == true.
			let started = dock.try_begin_refresh();
			let Some((id, _, rgen)) = started else {
				panic!("expected first refresh to begin");
			};
			assert!(dock.refreshing);
			assert!(dock.try_begin_refresh().is_none());

			// Completing the refresh clears the guard and allows the next poll.
			assert!(dock.finish_refresh(rgen, &id));
			assert!(!dock.refreshing);

			// Switching sessions invalidates any in-flight refresh callback.
			let Some((id2, _, rgen2)) = dock.try_begin_refresh() else {
				panic!("expected second refresh to begin");
			};
			let _ = dock.next_session_gen();
			assert!(!dock.refreshing);
			assert!(!dock.finish_refresh(rgen2, &id2));
		});
	}
}
