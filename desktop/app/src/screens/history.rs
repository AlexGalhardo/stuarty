//! Activity History (design 15): what the person and the agents did, what each revision changed, and the way back.

pub mod clock;
mod detail;
mod model;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{Input, InputEvent, InputState};
use gpui_kit::component::{Icon, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, Context, Entity, SharedString, Window, div, px};
use serde_json::{Value, json};

use self::clock::Clock;
use self::model::{Detail, Document, Entry};
use super::approvals::common::{column, done, failed, input, segmented, text};
use crate::api::{ApiError, encode};
use crate::load::{self, Load};
use crate::state;
use crate::theme::{MONO, palette};
use crate::ui::Named as _;
use crate::ui::{Tone, badge, empty, failure, loading, muted};

const ACTORS: [(&str, &str); 3] = [("all", "All actors"), ("human", "You"), ("agent", "Agents only")];

struct Log {
	entries: Vec<Entry>,
	next: Option<String>,
}

pub struct HistoryScreen {
	clock: Clock,
	/// Index into [`ACTORS`].
	actors: usize,
	log: Load<Log>,
	filter: Entity<InputState>,
	/// The id of the entry whose detail is shown.
	selected: Option<String>,
	detail: Load<Detail>,
	/// Whether the name of a checkpoint is being asked.
	naming: bool,
	name: Entity<InputState>,
	busy: bool,
}

impl HistoryScreen {
	pub fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
		let filter = input(window, cx, "Filter by command or project…", "");
		cx.subscribe(&filter, |_, _, _: &InputEvent, cx| cx.notify()).detach();
		let screen = Self {
			clock: Clock::default(),
			actors: 0,
			log: Load::Loading,
			filter,
			selected: None,
			detail: Load::Loading,
			naming: false,
			name: input(window, cx, "Name of the checkpoint", ""),
			busy: false,
		};

		Clock::load(window, cx, |screen, clock, _, _| screen.clock = clock);
		state::set_next_step(cx, Some("Pick a change to see it".into()));
		screen.reload(cx);
		screen
	}

	fn reload(&self, cx: &mut Context<Self>) {
		let actors = ACTORS.get(self.actors).map_or("all", |(id, _)| id);
		let filter = self.actors;

		load::call(
			cx,
			move |client| model::page(client, actors, None),
			move |screen, result, cx| {
				if screen.actors != filter {
					return;
				}

				screen.log = Load::from(result.map(|page| Log {
					entries: page.entries,
					next: page.next_cursor,
				}));

				let still_there = screen.entry().is_some();

				if !still_there {
					let first = screen
						.log
						.ready()
						.and_then(|log| log.entries.first())
						.map(|e| e.id.clone());
					screen.selected = None;

					if let Some(id) = first {
						screen.select(id, cx);
					}
				}
			},
		);
	}

	fn older(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(cursor) = self.log.ready().and_then(|log| log.next.clone()) else {
			return;
		};
		let actors = ACTORS.get(self.actors).map_or("all", |(id, _)| id);
		let (filter, asked) = (self.actors, cursor.clone());

		load::call_in(
			window,
			cx,
			move |client| model::page(client, actors, Some(&cursor)),
			move |screen, result, window, cx| {
				let Load::Ready(log) = &mut screen.log else { return };

				// Another filter, or a second press, may have replaced the page this one follows.
				if screen.actors != filter || log.next.as_ref() != Some(&asked) {
					return;
				}

				match result {
					Ok(page) => {
						log.entries.extend(page.entries);
						log.next = page.next_cursor;
					}
					Err(error) => failed(window, cx, &error),
				}
			},
		);
	}

	fn choose_actors(&mut self, index: usize, cx: &mut Context<Self>) {
		if self.actors != index {
			self.actors = index;
			self.log = Load::Loading;
			self.reload(cx);
			cx.notify();
		}
	}

	fn entry(&self) -> Option<&Entry> {
		let id = self.selected.as_ref()?;

		self.log.ready()?.entries.iter().find(|entry| &entry.id == id)
	}

	fn select(&mut self, id: String, cx: &mut Context<Self>) {
		self.selected = Some(id);
		self.naming = false;
		self.read_detail(cx);
		cx.notify();
	}

	fn read_detail(&mut self, cx: &mut Context<Self>) {
		let Some(document) = self.entry().and_then(Entry::document) else {
			self.detail = Load::Ready(Detail::default());
			return;
		};
		let asked = self.selected.clone();
		self.detail = Load::Loading;

		load::call(
			cx,
			move |client| model::detail(client, &document),
			move |screen, result, _| {
				// Another entry may have been chosen meanwhile.
				if screen.selected == asked {
					screen.detail = Load::from(result);
				}
			},
		);
	}

	/// Runs a write on the chosen document, then reads the log again.
	fn write(
		&mut self,
		window: &mut Window,
		cx: &mut Context<Self>,
		message: String,
		job: impl FnOnce(&crate::api::Client) -> Result<Value, ApiError> + Send + 'static,
	) {
		self.busy = true;
		cx.notify();

		load::call_in(window, cx, job, move |screen, result, window, cx| {
			screen.busy = false;

			match result {
				Ok(_) => {
					screen.naming = false;
					done(window, cx, message);
					screen.read_detail(cx);
					screen.reload(cx);
				}
				Err(error) => failed(window, cx, &error),
			}
		});
	}

	/// Brings the document back to what it was before the chosen revision, as a new revision.
	fn revert(&mut self, document: &Document, window: &mut Window, cx: &mut Context<Self>) {
		let (path, body) = (document.revert_path(), document.revert_body());
		let message = format!("Back to revision {}.", document.revision - 1);

		self.write(window, cx, message, move |client| client.post(&path, &body));
	}

	fn save_checkpoint(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(document) = self.entry().and_then(Entry::document) else {
			return;
		};
		let Some(path) = document.checkpoints_path() else {
			return;
		};
		let mut body = json!({"name": text(&self.name, cx), "revision": document.revision});

		if document.kind == model::Kind::Video {
			body["timeline_id"] = document.id.clone().into();
		}

		self.write(window, cx, "Checkpoint saved.".to_owned(), move |client| {
			client.post(&path, &body)
		});
	}

	fn remove_checkpoint(&mut self, name: &str, window: &mut Window, cx: &mut Context<Self>) {
		let Some(document) = self.entry().and_then(Entry::document) else {
			return;
		};
		let Some(path) = document.checkpoints_path() else {
			return;
		};
		let mut path = format!("{path}/{}", encode(name));

		if document.kind == model::Kind::Video {
			path.push_str(&format!("?timeline_id={}", encode(&document.id)));
		}

		self.write(window, cx, "Checkpoint removed.".to_owned(), move |client| {
			client.delete(&path)
		});
	}

	fn row(&self, entry: &Entry, cx: &mut Context<Self>) -> impl IntoElement + use<> {
		let p = palette(cx);
		let selected = self.selected.as_ref() == Some(&entry.id);
		let agent = entry.actor_kind == "agent";
		let id = entry.id.clone();

		h_flex()
			.id(SharedString::from(format!("entry-{}", entry.id)))
			.named(entry.title())
			.cursor_pointer()
			.flex_shrink_0()
			.gap_3()
			.px(px(14.))
			.py(px(10.))
			.rounded(px(6.))
			.border_1()
			.border_color(if selected { p.agent.opacity(0.6) } else { p.border })
			.bg(if selected { p.selected } else { p.surface })
			.child(div().w(px(62.)).flex_shrink_0().when(entry.revision > 0, |this| {
				this.child(badge(Tone::Neutral, format!("Rev {}", entry.revision), cx).font_family(MONO))
			}))
			.child(div().w(px(110.)).flex_shrink_0().child(h_flex().child(badge(
				if agent { Tone::Agent } else { Tone::Accent },
				entry.who(),
				cx,
			))))
			.child(
				v_flex()
					.flex_1()
					.min_w_0()
					.child(div().truncate().child(entry.title()))
					.child(
						div()
							.font_family(MONO)
							.text_size(px(12.))
							.text_color(if agent { p.agent } else { p.muted })
							.child(entry.action.clone()),
					),
			)
			.child(muted(self.clock.when(&entry.at), cx).font_family(MONO))
			.on_click(cx.listener(move |screen, _, _, cx| screen.select(id.clone(), cx)))
	}

	fn main_column(&self, cx: &mut Context<Self>) -> impl IntoElement + use<> {
		let view = cx.entity().downgrade();
		let choose = move |index: usize, _: &mut Window, cx: &mut App| {
			// The screen may be gone by the time the click lands.
			let _ = view.update(cx, |screen, cx| screen.choose_actors(index, cx));
		};
		let can_name = self
			.entry()
			.and_then(Entry::document)
			.is_some_and(|d| d.checkpoints_path().is_some());

		let header = h_flex()
			.justify_between()
			.items_start()
			.gap_4()
			.child(
				v_flex()
					.gap_1()
					.min_w_0()
					.child(div().text_size(px(24.)).font_bold().child("Activity History"))
					.child(muted(
						"Every change by you or an agent is attributed. Revisions can be compared and undone.",
						cx,
					)),
			)
			.when(can_name, |this| {
				this.child(
					Button::new("checkpoint-new")
						.small()
						.primary()
						.icon(IconName::Plus)
						.label("Create checkpoint")
						.on_click(cx.listener(|screen, _, window, cx| {
							screen.naming = true;
							screen.name.update(cx, |input, cx| input.set_value("", window, cx));
							cx.notify();
						})),
				)
			});
		let filters = h_flex()
			.justify_between()
			.gap_3()
			.child(segmented(
				"actors",
				ACTORS.map(|(_, name)| name),
				self.actors,
				choose,
				cx,
			))
			.child(
				div()
					.w(px(260.))
					.child(Input::new(&self.filter).prefix(Icon::new(IconName::Search).size_3())),
			);
		let list = match &self.log {
			Load::Loading => loading(cx).into_any_element(),
			Load::Failed(error) => failure(error, cx.listener(|screen, _, _, cx| screen.reload(cx)), cx),
			Load::Ready(log) => {
				let query = text(&self.filter, cx);
				let shown: Vec<&Entry> = log.entries.iter().filter(|e| e.matches(&query)).collect();

				if shown.is_empty() {
					empty(
						IconName::RotateCcwClock,
						"Nothing to show",
						"Changes made by you and by agents appear here.",
						cx,
					)
					.into_any_element()
				} else {
					column("history-list")
						.gap_2()
						.children(shown.into_iter().map(|entry| self.row(entry, cx)))
						.when(log.next.is_some(), |this| {
							this.child(
								Button::new("history-older")
									.small()
									.outline()
									.label("Older entries")
									.on_click(cx.listener(|screen, _, window, cx| screen.older(window, cx))),
							)
						})
						.into_any_element()
				}
			}
		};

		v_flex()
			.flex_1()
			.min_w_0()
			.h_full()
			.min_h_0()
			.p(px(24.))
			.gap(px(14.))
			.child(header)
			.child(filters)
			.child(div().flex_1().min_h_0().child(list))
	}
}

impl Render for HistoryScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let p = palette(cx);
		let panel = self.entry().cloned().map(|entry| {
			column("history-detail")
				.w(px(355.))
				.flex_shrink_0()
				.p(px(18.))
				.gap_3()
				.border_l_1()
				.border_color(p.border)
				.bg(p.surface)
				.children(self.detail_panel(&entry, cx))
		});

		h_flex()
			.size_full()
			.items_stretch()
			.child(self.main_column(cx))
			.children(panel)
	}
}

#[cfg(test)]
mod tests;
