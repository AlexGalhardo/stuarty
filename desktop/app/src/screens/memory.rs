//! Memory, the third part of Agent Studio (design 11): the facts agents read before they work. The person reads,
//! writes, keeps and deletes them.

#[cfg(test)]
mod tests;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{Input, InputEvent, InputState, Textarea, TextareaState};
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::{Disableable, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, App, Context, Entity, SharedString, Subscription, Window, div, px, relative};
use serde::Deserialize;
use serde_json::{Value, json};

use super::approvals::common::{body, column, confirm, csv, done, failed, input, set_body, set_text, text, textarea};
use super::history::clock::Clock;
use super::skills::library::{self, Entry};
use super::skills::studio_header;
use crate::api::{ApiError, encode};
use crate::app::navigate;
use crate::load::{self, Load};
use crate::route::Route;
use crate::theme::palette;
use crate::ui::Named as _;
use crate::ui::{Tone, badge, card, empty, failure, field, loading, muted};

const WORKSPACE: &str = "workspace";

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
struct Note {
	entry: Entry,
	body: String,
}

#[derive(Debug, Clone, Deserialize)]
struct Project {
	id: String,
	name: String,
}

#[derive(Deserialize)]
struct Projects {
	#[serde(default)]
	projects: Vec<Project>,
}

/// What the form on the right holds.
enum Open {
	Nothing,
	New,
	Note { name: String, note: Load<Box<Note>> },
}

pub struct MemoryScreen {
	notes: Load<Vec<Entry>>,
	projects: Vec<Project>,
	clock: Clock,
	filter: Entity<InputState>,
	open: Open,
	description: Entity<InputState>,
	tags: Entity<InputState>,
	body: Entity<TextareaState>,
	/// `workspace` or the id of a project.
	scope: String,
	busy: bool,
	_filtering: Subscription,
}

impl MemoryScreen {
	pub fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
		let filter = input(window, cx, "Filter notes…", "");
		let filtering = cx.subscribe(&filter, |_, _, event: &InputEvent, cx| {
			if matches!(event, InputEvent::Change) {
				cx.notify();
			}
		});
		let screen = Self {
			notes: Load::Loading,
			projects: Vec::new(),
			clock: Clock::default(),
			filter,
			open: Open::Nothing,
			description: input(window, cx, "One line that says the fact", ""),
			tags: input(window, cx, "captions, reels", ""),
			body: textarea(window, cx, "What was learned, and from what", ""),
			scope: WORKSPACE.to_owned(),
			busy: false,
			_filtering: filtering,
		};

		Clock::load(window, cx, |screen, clock, _, _| screen.clock = clock);
		load::call(
			cx,
			|client| client.get::<Projects>("/projects"),
			|screen, result, _| {
				// Without the list only the names of the projects are missing.
				screen.projects = result.map(|found| found.projects).unwrap_or_default();
			},
		);
		screen.reload(window, cx);
		screen
	}

	fn reload(&self, window: &mut Window, cx: &mut Context<Self>) {
		load::call_in(
			window,
			cx,
			|client| library::list(client, "memory"),
			|screen, result, window, cx| {
				screen.notes = Load::from(result);

				if matches!(screen.open, Open::Nothing)
					&& let Some(first) = screen
						.notes
						.ready()
						.and_then(|notes| notes.first())
						.map(|n| n.name.clone())
				{
					screen.show(first, window, cx);
				}
			},
		);
	}

	fn is_dirty(&self, cx: &App) -> bool {
		match &self.open {
			Open::Nothing => false,
			Open::New => {
				!text(&self.description, cx).is_empty()
					|| !text(&self.tags, cx).is_empty()
					|| !body(&self.body, cx).is_empty()
					|| self.scope != WORKSPACE
			}
			Open::Note {
				note: Load::Ready(note),
				..
			} => {
				let saved_scope = Some(note.entry.scope.as_str())
					.filter(|s| !s.is_empty())
					.unwrap_or(WORKSPACE);
				text(&self.description, cx) != note.entry.description
					|| text(&self.tags, cx) != note.entry.tags.join(", ")
					|| body(&self.body, cx) != note.body
					|| self.scope != saved_scope
			}
			Open::Note { .. } => false,
		}
	}

	fn request_show(&mut self, name: String, window: &mut Window, cx: &mut Context<Self>) {
		if matches!(&self.open, Open::Note { name: open, .. } if *open == name) {
			return;
		}
		if self.is_dirty(cx) {
			confirm(
				window,
				cx,
				"Discard unsaved note changes?",
				"Your edits to this note have not been saved yet.",
				"Discard",
				move |screen, window, cx| screen.show(name.clone(), window, cx),
			);
			return;
		}
		self.show(name, window, cx);
	}

	fn request_new(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		if self.is_dirty(cx) {
			confirm(
				window,
				cx,
				"Discard unsaved note changes?",
				"Your edits to this note have not been saved yet.",
				"Discard",
				|screen, window, cx| screen.start_new(window, cx),
			);
			return;
		}
		self.start_new(window, cx);
	}

	fn show(&mut self, name: String, window: &mut Window, cx: &mut Context<Self>) {
		self.open = Open::Note {
			name: name.clone(),
			note: Load::Loading,
		};
		cx.notify();

		let path = format!("/library/memory/{}", encode(&name));

		load::call_in(
			window,
			cx,
			move |client| client.get::<Note>(&path),
			move |screen, result, window, cx| {
				// The person may have opened another note meanwhile.
				if !matches!(&screen.open, Open::Note { name: open, .. } if *open == name) {
					return;
				}

				if let Ok(note) = &result {
					set_text(&screen.description, &note.entry.description, window, cx);
					set_text(&screen.tags, &note.entry.tags.join(", "), window, cx);
					set_body(&screen.body, &note.body, window, cx);
					screen.scope = Some(note.entry.scope.clone())
						.filter(|scope| !scope.is_empty())
						.unwrap_or_else(|| WORKSPACE.to_owned());
				}

				screen.open = Open::Note {
					name: name.clone(),
					note: Load::from(result.map(Box::new)),
				};
			},
		);
	}

	fn start_new(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		set_text(&self.description, "", window, cx);
		set_text(&self.tags, "", window, cx);
		set_body(&self.body, "", window, cx);
		self.scope = WORKSPACE.to_owned();
		self.open = Open::New;
		cx.notify();
	}

	/// Writes the form; `keep` also keeps or releases the note.
	fn save(&mut self, keep: Option<bool>, window: &mut Window, cx: &mut Context<Self>) {
		let mut request = json!({
			"description": text(&self.description, cx),
			"body": body(&self.body, cx),
			"tags": csv(&text(&self.tags, cx)),
			"scope": self.scope,
		});

		if let Open::Note { name, .. } = &self.open {
			request["name"] = name.clone().into();
		}

		if let Some(keep) = keep {
			request["keep"] = keep.into();
		}

		self.busy = true;
		cx.notify();

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>("/library/memory", &request),
			|screen, result: Result<Value, ApiError>, window, cx| {
				screen.busy = false;

				match result {
					Ok(written) => {
						done(window, cx, "Note saved.");

						if let Some(name) = written["entry"]["name"].as_str() {
							screen.show(name.to_owned(), window, cx);
						}

						screen.reload(window, cx);
					}
					Err(error) => failed(window, cx, &error),
				}
			},
		);
	}

	fn remove(&mut self, name: &str, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/library/memory/{}", encode(name));

		load::call_in(
			window,
			cx,
			move |client| client.delete::<Value>(&path),
			|screen, result, window, cx| {
				match result {
					Ok(_) => {
						done(window, cx, "Note deleted.");
						screen.open = Open::Nothing;
					}
					Err(error) => failed(window, cx, &error),
				}

				screen.reload(window, cx);
			},
		);
	}

	fn scope_name(&self, scope: &str) -> String {
		if scope.is_empty() || scope == WORKSPACE {
			return "Whole workspace".to_owned();
		}

		self.projects
			.iter()
			.find(|project| project.id == scope)
			.map_or_else(|| scope.to_owned(), |project| project.name.clone())
	}

	fn note_card(&self, note: &Entry, cx: &mut Context<Self>) -> impl IntoElement + use<> {
		let p = palette(cx);
		let selected = matches!(&self.open, Open::Note { name, .. } if *name == note.name);
		let name = note.name.clone();
		let mut about = vec![self.scope_name(&note.scope)];
		about.extend(note.tags.iter().cloned());

		v_flex()
			.id(SharedString::from(format!("note-{}", note.name)))
			.named(note.description.clone())
			.cursor_pointer()
			.flex_shrink_0()
			.p(px(11.))
			.gap_1()
			.rounded(px(6.))
			.border_1()
			.border_color(if selected { p.agent.opacity(0.6) } else { p.border })
			.bg(if selected { p.selected } else { p.raised })
			.child(div().text_size(px(13.)).child(note.description.clone()))
			.child(muted(about.join(" · "), cx))
			.when(!note.kept, |this| {
				this.child(h_flex().child(badge(Tone::Warning, "Not kept yet", cx)))
			})
			.on_click(cx.listener(move |screen, _, window, cx| screen.request_show(name.clone(), window, cx)))
	}

	fn list_column(&self, cx: &mut Context<Self>) -> impl IntoElement + use<> {
		let p = palette(cx);
		let view = cx.entity();
		let choose = move |index: usize, window: &mut Window, cx: &mut App| {
			if index == 3 {
				return;
			}
			view.update(cx, |screen, cx| {
				if screen.is_dirty(cx) {
					confirm(
						window,
						cx,
						"Discard unsaved note changes?",
						"Your edits to this note have not been saved yet.",
						"Discard",
						|_, window, cx| navigate(Route::Skills, window, cx),
					);
				} else {
					navigate(Route::Skills, window, cx);
				}
			});
		};
		let new = Button::new("studio-new")
			.small()
			.primary()
			.icon(IconName::Plus)
			.label("New")
			.on_click(cx.listener(|screen, _, window, cx| screen.request_new(window, cx)));
		let header = studio_header(3, choose, new, Some(&self.filter), cx);
		let list: AnyElement = match &self.notes {
			Load::Loading => loading(cx).into_any_element(),
			Load::Failed(error) => failure(
				error,
				cx.listener(|screen, _, window, cx| screen.reload(window, cx)),
				cx,
			),
			Load::Ready(notes) => {
				let query = text(&self.filter, cx);
				let shown: Vec<&Entry> = notes.iter().filter(|note| note.matches(&query)).collect();

				if shown.is_empty() {
					empty(
						IconName::Brain,
						"No notes",
						"Press New to write what agents should remember.",
						cx,
					)
					.into_any_element()
				} else {
					column("memory-list")
						.gap_2()
						.children(shown.into_iter().map(|note| self.note_card(note, cx)))
						.into_any_element()
				}
			}
		};

		v_flex()
			.w(px(290.))
			.flex_shrink_0()
			.h_full()
			.min_h_0()
			.gap_3()
			.p(px(14.))
			.border_r_1()
			.border_color(p.border)
			.bg(p.sunken)
			.child(header)
			.child(div().flex_1().min_h_0().child(list))
	}

	fn pane(&self, cx: &mut Context<Self>) -> AnyElement {
		let p = palette(cx);
		let (existing, entry) = match &self.open {
			Open::Nothing => {
				return div()
					.flex_1()
					.child(empty(
						IconName::Brain,
						"No note open",
						"Choose one on the left, or press New.",
						cx,
					))
					.into_any_element();
			}
			Open::New => (None, None),
			Open::Note { name, note } => match note {
				Load::Loading => return div().flex_1().child(loading(cx)).into_any_element(),
				Load::Failed(error) => {
					let name = name.clone();

					return div()
						.flex_1()
						.p_6()
						.child(failure(
							error,
							cx.listener(move |screen, _, window, cx| screen.show(name.clone(), window, cx)),
							cx,
						))
						.into_any_element();
				}
				Load::Ready(note) => (Some(name.clone()), Some(&note.entry)),
			},
		};

		let view = cx.entity().downgrade();
		let projects = self.projects.clone();
		let scope = self.scope_name(&self.scope);
		let kept = entry.is_some_and(|entry| entry.kept);

		let mut header = h_flex().justify_between().items_start().gap_3().child(
			v_flex()
				.min_w_0()
				.gap_1()
				.child(
					h_flex()
						.gap_2()
						.child(div().text_size(px(18.)).font_bold().child(if existing.is_some() {
							"Memory note"
						} else {
							"New note"
						}))
						.children(entry.map(|entry| {
							if entry.kept {
								badge(Tone::Agent, "Kept", cx)
							} else {
								badge(Tone::Warning, "Not kept yet", cx)
							}
						})),
				)
				.children(entry.map(|entry| {
					let by = if entry.actor_name.is_empty() {
						&entry.actor
					} else {
						&entry.actor_name
					};

					muted(format!("Written by {by} · {}", self.clock.when(&entry.updated_at)), cx)
				})),
		);
		let mut actions = h_flex().gap_2().flex_shrink_0();

		if let Some(name) = existing {
			actions = actions
				.child(
					Button::new("note-delete")
						.small()
						.outline()
						.danger()
						.label("Delete")
						.on_click(cx.listener(move |_, _, window, cx| {
							let name = name.clone();

							confirm(
								window,
								cx,
								"Delete this note?",
								"Agents will no longer read it. This cannot be undone.",
								"Delete",
								move |screen, window, cx| screen.remove(&name, window, cx),
							);
						})),
				)
				.child(
					Button::new("note-keep")
						.small()
						.outline()
						.label(if kept { "Release" } else { "Keep" })
						.tooltip("A kept note cannot be deleted by an agent")
						.disabled(self.busy)
						.on_click(cx.listener(move |screen, _, window, cx| screen.save(Some(!kept), window, cx))),
				);
		}

		header = header.child(
			actions.child(
				Button::new("note-save")
					.small()
					.primary()
					.icon(IconName::Check)
					.label("Save note")
					.loading(self.busy)
					.disabled(self.busy)
					.on_click(cx.listener(|screen, _, window, cx| screen.save(None, window, cx))),
			),
		);

		let form = v_flex()
			.flex_1()
			.min_w_0()
			.h_full()
			.min_h_0()
			.p(px(20.))
			.gap_3()
			.child(header)
			.child(field("Fact", Input::new(&self.description), cx))
			.child(field("Tags, comma separated", Input::new(&self.tags), cx))
			.child(field(
				"Applies to",
				Button::new("note-scope")
					.small()
					.outline()
					.label(scope)
					.dropdown_menu(move |mut menu, _, _| {
						let choices = std::iter::once((WORKSPACE.to_owned(), "Whole workspace".to_owned()))
							.chain(projects.iter().map(|p| (p.id.clone(), p.name.clone())));

						for (id, name) in choices {
							let view = view.clone();

							menu = menu.item(PopupMenuItem::new(name).on_click(move |_, _, cx| {
								// The screen may be left with its menu open.
								let _ = view.update(cx, |screen, cx| {
									screen.scope = id.clone();
									cx.notify();
								});
							}));
						}

						menu
					}),
				cx,
			))
			.child(div().text_size(px(12.)).text_color(p.muted).child("Details"))
			.child(
				div()
					.flex_1()
					.min_h(px(160.))
					.child(Textarea::new(&self.body).h(relative(1.))),
			);

		let side = column("memory-side")
			.w(px(260.))
			.flex_shrink_0()
			.p(px(16.))
			.gap_3()
			.border_l_1()
			.border_color(p.border)
			.bg(p.surface)
			.child(
				card(cx)
					.child(div().font_semibold().child("How memory is used"))
					.child(muted(
						"Agents search these notes before they work. A note an agent wrote waits for you to keep it.",
						cx,
					)),
			);

		h_flex()
			.flex_1()
			.min_w_0()
			.h_full()
			.items_stretch()
			.child(form)
			.child(side)
			.into_any_element()
	}
}

impl Render for MemoryScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		h_flex()
			.size_full()
			.items_stretch()
			.child(self.list_column(cx))
			.child(self.pane(cx))
	}
}
