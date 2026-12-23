//! Agent Studio (design 11): the skills and prompts the agents read, and the profiles of the agents. Memory is the
//! same studio on its own screen.

mod agents;
mod editor;
pub mod library;
mod side;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{Input, InputEvent, InputState};
use gpui_kit::component::{Disableable, Icon, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, Context, Div, Entity, PathPromptOptions, SharedString, Subscription, Window, div, px};
use serde_json::{Value, json};

use self::agents::Agents;
use self::editor::Editor;
use self::library::Entry;
use super::approvals::common::{column, confirm, done, failed, input, segmented, text};
use super::history::clock::Clock;
use crate::api::ApiError;
use crate::app::navigate;
use crate::load::{self, Load};
use crate::route::Route;
use crate::state;
use crate::theme::{MONO, palette};
use crate::ui::Named as _;
use crate::ui::{badge, empty, failure, loading, muted};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Tab {
	Skills,
	Prompts,
	Agents,
}

const LIST_WIDTH: f32 = 290.;

pub struct SkillsScreen {
	tab: Tab,
	skills: Load<Vec<Entry>>,
	prompts: Load<Vec<Entry>>,
	filter: Entity<InputState>,
	/// The skill or prompt open in the editor.
	editor: Editor,
	agents: Agents,
	busy: bool,
	clock: Clock,
	_filtering: Subscription,
}

/// The column every tab of the studio shares: its title, the way to make something new, the tabs and the filter.
pub fn studio_header(
	selected: usize,
	choose: impl Fn(usize, &mut Window, &mut App) + Clone + 'static,
	new: Button,
	filter: Option<&Entity<InputState>>,
	cx: &App,
) -> Div {
	v_flex()
		.gap_2()
		.flex_shrink_0()
		.child(
			h_flex()
				.justify_between()
				.child(div().text_size(px(16.)).font_semibold().child("Agent Studio"))
				.child(new),
		)
		.child(segmented(
			"studio-tab",
			["Skills", "Prompts", "Agents", "Memory"],
			selected,
			choose,
			cx,
		))
		.children(filter.map(|filter| Input::new(filter).prefix(Icon::new(IconName::Search).size_3())))
}

impl SkillsScreen {
	pub fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
		let filter = input(window, cx, "Filter…", "");
		let filtering = cx.subscribe(&filter, |_, _, event: &InputEvent, cx| {
			if matches!(event, InputEvent::Change) {
				cx.notify();
			}
		});
		let screen = Self {
			tab: Tab::Skills,
			skills: Load::Loading,
			prompts: Load::Loading,
			filter,
			editor: Editor::new(window, cx),
			agents: Agents::new(window, cx),
			busy: false,
			clock: Clock::default(),
			_filtering: filtering,
		};

		screen.reload_lists(window, cx);
		Clock::load(window, cx, |screen, clock, _, _| screen.clock = clock);
		screen
	}

	fn reload_lists(&self, window: &mut Window, cx: &mut Context<Self>) {
		load::call_in(
			window,
			cx,
			|client| library::list(client, "skills"),
			|screen, result, window, cx| {
				screen.skills = Load::from(result);
				screen.open_first(window, cx);
			},
		);
		load::call_in(
			window,
			cx,
			|client| library::list(client, "prompts"),
			|screen, result, window, cx| {
				screen.prompts = Load::from(result);
				screen.open_first(window, cx);
			},
		);
	}

	fn entries(&self) -> &Load<Vec<Entry>> {
		if self.tab == Tab::Prompts {
			&self.prompts
		} else {
			&self.skills
		}
	}

	/// An empty editor next to a full list says nothing, so the first entry is opened.
	fn open_first(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		if self.tab == Tab::Agents || !self.editor.is_closed() {
			return;
		}

		let first = self
			.entries()
			.ready()
			.and_then(|entries| entries.first())
			.map(|entry| entry.name.clone());

		if let Some(name) = first {
			self.open(name, window, cx);
		}
	}

	fn choose_tab(&mut self, index: usize, window: &mut Window, cx: &mut Context<Self>) {
		let target = match index {
			0 => Some(Tab::Skills),
			1 => Some(Tab::Prompts),
			2 => Some(Tab::Agents),
			_ => None,
		};
		if target == Some(self.tab) {
			return;
		}
		if self.editor.is_dirty(self.tab, cx) {
			confirm(
				window,
				cx,
				"Discard unsaved changes?",
				"Your edits to this entry have not been saved yet.",
				"Discard",
				move |screen, window, cx| screen.apply_tab(index, window, cx),
			);
			return;
		}
		self.apply_tab(index, window, cx);
	}

	fn apply_tab(&mut self, index: usize, window: &mut Window, cx: &mut Context<Self>) {
		let tab = match index {
			0 => Tab::Skills,
			1 => Tab::Prompts,
			2 => Tab::Agents,
			_ => {
				navigate(Route::Memory, window, cx);
				return;
			}
		};

		if tab == self.tab {
			return;
		}

		self.tab = tab;
		self.editor.close();
		state::set_document(cx, None);

		if tab == Tab::Agents {
			self.reload_agents(cx);
		} else {
			self.open_first(window, cx);
		}

		cx.notify();
	}

	fn request_open(&mut self, name: String, window: &mut Window, cx: &mut Context<Self>) {
		if self.editor.name() == Some(name.as_str()) {
			return;
		}
		if self.editor.is_dirty(self.tab, cx) {
			confirm(
				window,
				cx,
				"Discard unsaved changes?",
				"Your edits to this entry have not been saved yet.",
				"Discard",
				move |screen, window, cx| screen.open(name.clone(), window, cx),
			);
			return;
		}
		self.open(name, window, cx);
	}

	fn request_new(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		if self.editor.is_dirty(self.tab, cx) {
			confirm(
				window,
				cx,
				"Discard unsaved changes?",
				"Your edits to this entry have not been saved yet.",
				"Discard",
				|screen, window, cx| screen.start_new(window, cx),
			);
			return;
		}
		self.start_new(window, cx);
	}

	fn import(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let chosen = cx.prompt_for_paths(PathPromptOptions {
			files: true,
			directories: true,
			multiple: false,
			prompt: Some("Import skill".into()),
		});

		cx.spawn_in(window, async move |screen, cx| {
			// A dialog closed with no choice imports nothing.
			let Ok(Ok(Some(paths))) = chosen.await else { return };
			let Some(path) = paths.into_iter().next() else { return };
			let path = path.display().to_string();

			let _ = screen.update_in(cx, |screen, window, cx| screen.import_path(path, false, window, cx));
		})
		.detach();
	}

	/// An imported skill starts unread: the person reads it before an agent may.
	fn import_path(&mut self, path: String, replace: bool, window: &mut Window, cx: &mut Context<Self>) {
		let body = json!({"path": path, "replace": replace});
		self.busy = true;
		cx.notify();

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>("/library/skills/import", &body),
			move |screen, result: Result<Value, ApiError>, window, cx| {
				screen.busy = false;

				match result {
					Ok(imported) => {
						done(window, cx, "Skill imported. Read it, then mark it reviewed.");
						screen.editor.close();
						screen.tab = Tab::Skills;

						if let Some(name) = imported["entry"]["name"].as_str() {
							screen.open(name.to_owned(), window, cx);
						}

						screen.reload_lists(window, cx);
					}
					Err(error) if !replace && error.code() == "E_ID_EXISTS" => confirm(
						window,
						cx,
						"Replace the skill of this name?",
						error.to_string(),
						"Replace",
						move |screen, window, cx| screen.import_path(path.clone(), true, window, cx),
					),
					Err(error) => failed(window, cx, &error),
				}
			},
		);
	}

	fn entry_card(&self, entry: &Entry, cx: &mut Context<Self>) -> impl IntoElement + use<> {
		let p = palette(cx);
		let selected = self.editor.name() == Some(entry.name.as_str());
		let (tone, verdict) = entry.verdict();
		let name = entry.name.clone();
		let note = if entry.tags.is_empty() {
			entry.origin.clone()
		} else {
			entry.tags.join(" · ")
		};

		h_flex()
			.id(SharedString::from(format!("entry-{}", entry.name)))
			.named(entry.name.clone())
			.cursor_pointer()
			.flex_shrink_0()
			.gap_2()
			.items_start()
			.p(px(11.))
			.rounded(px(6.))
			.border_1()
			.border_color(if selected { p.agent.opacity(0.6) } else { p.border })
			.bg(if selected { p.selected } else { p.raised })
			.child(
				v_flex()
					.flex_1()
					.min_w_0()
					.gap_1()
					.child(
						div()
							.truncate()
							.font_family(MONO)
							.text_size(px(12.))
							.font_bold()
							.when(selected, |this| this.text_color(p.agent))
							.child(entry.name.clone()),
					)
					.child(muted(note, cx).truncate()),
			)
			// Only a skill is reviewed: a prompt would read as unread for ever.
			.when(self.tab == Tab::Skills || !entry.error.is_empty(), |this| {
				this.child(badge(tone, verdict, cx))
			})
			.on_click(cx.listener(move |screen, _, window, cx| screen.request_open(name.clone(), window, cx)))
	}

	fn list_column(&self, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let view = cx.entity().downgrade();
		let choose = move |index: usize, window: &mut Window, cx: &mut App| {
			// The screen may be gone by the time the click lands.
			let _ = view.update(cx, |screen, cx| screen.choose_tab(index, window, cx));
		};
		let (selected, new_label) = match self.tab {
			Tab::Skills => (0, "New"),
			Tab::Prompts => (1, "New"),
			Tab::Agents => (2, "New"),
		};
		let new = Button::new("studio-new")
			.small()
			.primary()
			.icon(IconName::Plus)
			.label(new_label)
			.on_click(cx.listener(|screen, _, window, cx| match screen.tab {
				Tab::Agents => screen.new_agent(window, cx),
				Tab::Skills | Tab::Prompts => screen.request_new(window, cx),
			}));
		let filter = (self.tab != Tab::Agents).then_some(&self.filter);
		let header = studio_header(selected, choose, new, filter, cx);
		let body = match self.tab {
			Tab::Agents => self.agent_list(cx),
			Tab::Skills | Tab::Prompts => match self.entries() {
				Load::Loading => loading(cx).into_any_element(),
				Load::Failed(error) => failure(
					error,
					cx.listener(|screen, _, window, cx| screen.reload_lists(window, cx)),
					cx,
				),
				Load::Ready(entries) => {
					let query = text(&self.filter, cx);
					let shown: Vec<Entry> = entries.iter().filter(|e| e.matches(&query)).cloned().collect();

					if shown.is_empty() {
						empty(
							IconName::Sparkles,
							"Nothing here",
							"No entry matches. Press New to write one.",
							cx,
						)
						.into_any_element()
					} else {
						column("studio-list")
							.gap_2()
							.children(shown.iter().map(|entry| self.entry_card(entry, cx)))
							.into_any_element()
					}
				}
			},
		};

		v_flex()
			.w(px(LIST_WIDTH))
			.flex_shrink_0()
			.h_full()
			.min_h_0()
			.gap_3()
			.p(px(14.))
			.border_r_1()
			.border_color(p.border)
			.bg(p.sunken)
			.child(header)
			.child(div().flex_1().min_h_0().child(body))
			.when(self.tab == Tab::Skills, |this| {
				this.child(
					Button::new("skill-import")
						.small()
						.outline()
						.icon(IconName::Download)
						.label("Import a skill folder or archive")
						.loading(self.busy)
						.disabled(self.busy)
						.on_click(cx.listener(|screen, _, window, cx| screen.import(window, cx))),
				)
			})
	}
}

impl Render for SkillsScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let main = match self.tab {
			Tab::Agents => self.agent_pane(cx),
			Tab::Skills | Tab::Prompts => self.editor_pane(cx),
		};

		h_flex()
			.size_full()
			.items_stretch()
			.child(self.list_column(cx))
			.child(main)
	}
}

#[cfg(test)]
mod tests;
