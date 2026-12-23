//! The publishing calendar (design 13): what goes out, when and where. Nothing is sent from here without the
//! approval of the person (SDD-020).

mod actions;
mod calendar;
mod detail;
mod form;
mod model;
mod slots;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{InputState, TextareaState};
use gpui_kit::component::{Disableable, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, Context, Entity, Window, div, px};

use self::form::Form;
use self::model::{Data, state_of};
use super::approvals::common::{column, input, segmented, textarea};
use super::history::clock::{Clock, Day};
use crate::app::navigate;
use crate::load::{self, Load};
use crate::route::Route;
use crate::state;
use crate::ui::Named as _;
use crate::ui::{Tone, badge, failure, loading, muted};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum View {
	Day,
	Week,
	Month,
	List,
}

const VIEWS: [(View, &str); 4] = [
	(View::Day, "Day"),
	(View::Week, "Week"),
	(View::Month, "Month"),
	(View::List, "List"),
];

/// What the right column holds.
pub enum Side {
	Day,
	Post(Box<Form>),
	Slots,
}

pub struct PublishingScreen {
	clock: Clock,
	data: Load<Data>,
	view: View,
	/// The day chosen; the month and the week shown are its own.
	selected: Day,
	/// `None` shows every network.
	network: Option<String>,
	side: Side,
	note: Entity<InputState>,
	/// The time typed to schedule a draft or to copy a publication.
	when_date: Entity<InputState>,
	when_time: Entity<InputState>,
	/// The publication and the target being copied to another time.
	duplicating: Option<(String, String)>,
	slot_time: Entity<InputState>,
	slot_weekday: &'static str,
	slot_network: String,
	title: Entity<InputState>,
	caption: Entity<TextareaState>,
	busy: bool,
}

impl PublishingScreen {
	pub fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
		let mut screen = Self {
			clock: Clock::default(),
			data: Load::Loading,
			view: View::Month,
			selected: Clock::default().today(),
			network: None,
			side: Side::Day,
			note: input(window, cx, "Note for this day", ""),
			when_date: input(window, cx, "YYYY-MM-DD", ""),
			when_time: input(window, cx, "HH:MM", "12:00"),
			duplicating: None,
			slot_time: input(window, cx, "HH:MM", "18:00"),
			slot_weekday: "mon",
			slot_network: "youtube".to_owned(),
			title: input(window, cx, "Title", ""),
			caption: textarea(window, cx, "Caption or description", ""),
			busy: false,
		};

		// The days of the calendar are those of the zone of the person, so it is known before the first read.
		Clock::load(window, cx, |screen, clock, window, cx| {
			screen.selected = clock.today();
			screen.clock = clock;
			screen.reload(window, cx);
		});
		state::set_next_step(cx, Some("Plan a post, then approve it".into()));
		screen.select(screen.selected, window, cx);
		screen
	}

	/// First and last day of what the grid shows.
	fn range(&self) -> (Day, Day) {
		match self.view {
			View::Month | View::List => {
				let from = self.selected.first_of_month().monday();
				let next = self.selected.add_months(1);
				let mut until = from.add(35);

				if until < next {
					until = until.add(7);
				}

				(from, until)
			}
			View::Week => (self.selected.monday(), self.selected.monday().add(7)),
			View::Day => (self.selected, self.selected.add(1)),
		}
	}

	fn reload(&self, window: &mut Window, cx: &mut Context<Self>) {
		let (from, until) = self.range();
		let zone = self.clock.zone.clone();

		load::call_in(
			window,
			cx,
			move |client| model::fetch(client, from, until, &zone),
			move |screen, result, window, cx| {
				// The person may have moved to another month meanwhile.
				if screen.range() != (from, until) {
					return;
				}

				screen.data = Load::from(result);
				screen.fill_note(window, cx);
			},
		);
	}

	fn fill_note(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let note = self
			.data
			.ready()
			.and_then(|data| data.day(self.selected))
			.map(|mark| mark.note.clone())
			.unwrap_or_default();

		self.note.update(cx, |input, cx| input.set_value(note, window, cx));
	}

	fn select(&mut self, day: Day, window: &mut Window, cx: &mut Context<Self>) {
		self.selected = day;
		self.side = Side::Day;
		self.duplicating = None;
		let date = day.iso();
		self.when_date.update(cx, |input, cx| input.set_value(date, window, cx));
		self.fill_note(window, cx);
		cx.notify();
	}

	/// Moves to another day and reads its range when the grid no longer shows it.
	fn go(&mut self, day: Day, window: &mut Window, cx: &mut Context<Self>) {
		let shown = self.range();
		self.select(day, window, cx);

		if self.range() != shown {
			self.reload(window, cx);
		}
	}

	fn step(&mut self, direction: i64, window: &mut Window, cx: &mut Context<Self>) {
		let day = match self.view {
			View::Month | View::List => self.selected.add_months(direction),
			View::Week => self.selected.add(7 * direction),
			View::Day => self.selected.add(direction),
		};

		self.go(day, window, cx);
	}

	fn show(&mut self, view: View, window: &mut Window, cx: &mut Context<Self>) {
		self.view = view;
		self.reload(window, cx);
		cx.notify();
	}

	fn period_label(&self) -> String {
		match self.view {
			View::Month | View::List => self.selected.month_label(),
			View::Week => {
				let monday = self.selected.monday();

				format!("{} – {}", monday.label(), monday.add(6).label())
			}
			View::Day => format!("{}, {}", self.selected.label(), self.selected.parts().0),
		}
	}

	fn header(&self, cx: &mut Context<Self>) -> impl IntoElement + use<> {
		h_flex()
			.justify_between()
			.items_start()
			.gap_4()
			.child(
				v_flex()
					.gap_1()
					.min_w_0()
					.child(div().text_size(px(24.)).font_bold().child("Publishing Calendar"))
					.child(muted(
						"Plan every video, short and blog post across your connected accounts.",
						cx,
					)),
			)
			.child(
				h_flex()
					.gap_2()
					.flex_shrink_0()
					.child(
						Button::new("weekly-slots")
							.small()
							.outline()
							.icon(IconName::Clock)
							.label("Weekly slots")
							.on_click(cx.listener(|screen, _, _, cx| {
								screen.side = Side::Slots;
								cx.notify();
							})),
					)
					.child(
						Button::new("export-ics")
							.small()
							.outline()
							.icon(IconName::Download)
							.label("Export .ics")
							.on_click(cx.listener(|screen, _, window, cx| screen.export_ics(window, cx))),
					)
					.child(
						Button::new("new-post")
							.small()
							.primary()
							.icon(IconName::Plus)
							.label("New post")
							.disabled(self.data.ready().is_none())
							.on_click(cx.listener(|screen, _, window, cx| screen.start_post(window, cx))),
					),
			)
	}

	fn toolbar(&self, data: &Data, cx: &mut Context<Self>) -> impl IntoElement + use<> {
		let waiting = data.waiting();
		let filters = data.filters();
		let chosen = self
			.network
			.as_ref()
			.and_then(|name| filters.iter().position(|f| f == name))
			.map_or(0, |index| index + 1);
		let labels: Vec<String> = std::iter::once("All".to_owned())
			.chain(filters.iter().cloned())
			.collect();
		let view = cx.entity().downgrade();
		let filtered = view.clone();
		let pick_network = move |index: usize, _: &mut Window, cx: &mut App| {
			let name = index.checked_sub(1).and_then(|index| filters.get(index)).cloned();
			// The screen may be gone by the time the click lands.
			let _ = filtered.update(cx, |screen, cx| {
				screen.network = name;
				cx.notify();
			});
		};
		let pick_view = move |index: usize, window: &mut Window, cx: &mut App| {
			if let Some((chosen, _)) = VIEWS.get(index) {
				let _ = view.update(cx, |screen, cx| screen.show(*chosen, window, cx));
			}
		};
		let shown = VIEWS.iter().position(|(view, _)| *view == self.view).unwrap_or(2);

		h_flex()
			.justify_between()
			.flex_wrap()
			.gap_3()
			.child(
				h_flex()
					.gap_2()
					.child(
						Button::new("period-back")
							.tooltip("Previous period")
							.small()
							.outline()
							.icon(IconName::ArrowLeft)
							.on_click(cx.listener(|screen, _, window, cx| screen.step(-1, window, cx))),
					)
					.child(
						div()
							.w(px(150.))
							.text_center()
							.font_semibold()
							.child(self.period_label()),
					)
					.child(
						Button::new("period-next")
							.tooltip("Next period")
							.small()
							.outline()
							.icon(IconName::ArrowRight)
							.on_click(cx.listener(|screen, _, window, cx| screen.step(1, window, cx))),
					)
					.child(
						Button::new("period-today")
							.small()
							.outline()
							.label("Today")
							.on_click(cx.listener(|screen, _, window, cx| {
								let today = screen.clock.today();
								screen.go(today, window, cx);
							})),
					)
					.when(waiting > 0, |this| {
						this.child(
							div()
								.id("waiting")
								.named("Waiting for approval")
								.cursor_pointer()
								.child(badge(Tone::Warning, format!("{waiting} waiting for approval"), cx))
								.on_click(|_, window, cx| navigate(Route::Approvals, window, cx)),
						)
					}),
			)
			.child(
				h_flex()
					.gap_2()
					.child(segmented("network", labels, chosen, pick_network, cx))
					.child(segmented("view", VIEWS.map(|(_, name)| name), shown, pick_view, cx)),
			)
	}
}

impl Render for PublishingScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let mut page = v_flex()
			.size_full()
			.min_h_0()
			.p(px(24.))
			.gap(px(14.))
			.child(self.header(cx));

		page = match &self.data {
			Load::Loading => page.child(loading(cx)),
			Load::Failed(error) => page.child(failure(
				error,
				cx.listener(|screen, _, window, cx| screen.reload(window, cx)),
				cx,
			)),
			Load::Ready(data) => {
				// The calendar borrows the data while it registers listeners on the screen.
				let data = data.clone();
				let side = match &self.side {
					Side::Day => self.day_panel(&data, cx),
					Side::Post(form) => self.post_panel(&data, form, cx),
					Side::Slots => self.slots_panel(&data, cx),
				};

				page.child(self.toolbar(&data, cx))
					.when(data.total > data.publications.len(), |this| {
						this.child(muted(
							format!(
								"Only the first {} of {} posts are shown.",
								data.publications.len(),
								data.total
							),
							cx,
						))
					})
					.child(
						h_flex()
							.flex_1()
							.min_h_0()
							.gap(px(16.))
							.items_stretch()
							.child(div().flex_1().min_w_0().h_full().child(self.calendar(&data, cx)))
							.child(
								column("publishing-side")
									.w(px(290.))
									.flex_shrink_0()
									.gap_3()
									.child(side),
							),
					)
			}
		};

		page
	}
}

/// The label of a state, for the list view and the cards.
fn state_badge(state: &str, cx: &App) -> gpui_kit::Div {
	let (tone, label) = state_of(state);

	badge(tone, label, cx)
}

#[cfg(test)]
mod tests;
