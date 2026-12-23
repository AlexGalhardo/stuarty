//! The grid of the calendar and its list.

use gpui_kit::component::{StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, App, Context, Div, Hsla, SharedString, div, px};

use super::model::{Data, Publication, Target, short_name, state_of};
use super::{PublishingScreen, View, state_badge};
use crate::screens::history::clock::{Day, Wall};
use crate::theme::{MONO, Palette, palette};
use crate::ui::Named as _;
use crate::ui::{Tone, badge, card, muted};

const WEEKDAYS: [&str; 7] = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];
const CHIPS_IN_A_MONTH_CELL: usize = 2;

/// One target of one publication, placed in time.
pub struct Placed<'a> {
	pub publication: &'a Publication,
	pub target: &'a Target,
	pub wall: Option<Wall>,
}

/// The colour a day theme stands for.
pub fn theme_color(theme: &str, p: &Palette) -> Option<Hsla> {
	Some(match theme {
		"blue" => p.track_video,
		"green" => p.success,
		"amber" => p.warning,
		"red" => p.danger,
		"teal" => p.agent,
		"gray" => p.border_strong,
		_ => return None,
	})
}

impl PublishingScreen {
	/// Every target the network filter lets through, earliest first.
	pub(super) fn placed<'a>(&self, data: &'a Data) -> Vec<Placed<'a>> {
		let mut placed: Vec<Placed<'a>> = data
			.publications
			.iter()
			.flat_map(|publication| publication.targets.iter().map(move |target| (publication, target)))
			.filter(|(_, target)| {
				self.network
					.as_ref()
					.is_none_or(|name| &short_name(&target.network) == name)
			})
			.map(|(publication, target)| Placed {
				publication,
				target,
				wall: target.at().map(|at| self.clock.wall(at)),
			})
			.collect();

		placed.sort_by_key(|p| p.wall.map(|wall| (wall.day, wall.minute_of_day)));
		placed
	}

	fn chip(placed: &Placed<'_>, cx: &App) -> Div {
		let p = palette(cx);
		let (tone, _) = state_of(&placed.target.state);
		let (foreground, background) = tone.colors(&p);
		let time = placed.wall.map(Wall::time).unwrap_or_default();

		v_flex()
			.flex_shrink_0()
			.px(px(6.))
			.py(px(3.))
			.rounded(px(6.))
			.border_1()
			.border_color(foreground.opacity(0.5))
			.bg(background)
			.child(
				div()
					.font_family(MONO)
					.text_size(px(10.))
					.font_bold()
					.truncate()
					.text_color(foreground)
					.child(format!("{time} · {}", short_name(&placed.target.network))),
			)
			.child(
				div()
					.text_size(px(12.))
					.truncate()
					.child(placed.publication.title.clone()),
			)
	}

	fn cell(
		&self,
		data: &Data,
		placed: &[Placed<'_>],
		day: Day,
		limit: usize,
		cx: &mut Context<Self>,
	) -> impl IntoElement {
		let p = palette(cx);
		let mark = data.day(day);
		let today = self.clock.today();
		let selected = day == self.selected;
		let outside = self.view == View::Month && day.parts().1 != self.selected.parts().1;
		let posts: Vec<&Placed<'_>> = placed
			.iter()
			.filter(|p| p.target.state != "cancelled" && p.wall.is_some_and(|wall| wall.day == day))
			.collect();
		let date = day.iso();
		let slots: Vec<String> = data
			.slots
			.iter()
			.filter(|slot| slot.date == date && slot.filled.is_none())
			.filter(|slot| {
				self.network
					.as_ref()
					.is_none_or(|name| &short_name(&slot.network) == name)
			})
			.map(|slot| format!("{} · {} slot", slot.time, short_name(&slot.network)))
			.collect();
		let more = posts.len().saturating_sub(limit);

		v_flex()
			.id(SharedString::from(format!("day-{date}")))
			.named(format!("Day {date}"))
			.cursor_pointer()
			.flex_1()
			.min_w_0()
			.h_full()
			.overflow_hidden()
			.gap(px(3.))
			.p(px(6.))
			.border_1()
			.border_color(if selected { p.accent } else { p.border })
			.bg(if selected { p.selected } else { p.surface })
			.when(mark.is_some_and(|m| m.quiet), |this| this.bg(p.sunken))
			.child(
				h_flex()
					.justify_between()
					.text_size(px(12.))
					.child(
						h_flex()
							.gap_1()
							.when(outside, |this| this.text_color(p.muted))
							.child(day.parts().2.to_string())
							.children(
								mark.and_then(|m| theme_color(&m.theme, &p))
									.map(|color| div().size(px(8.)).rounded_full().bg(color)),
							),
					)
					.when(day == today, |this| this.child(badge(Tone::Accent, "Today", cx))),
			)
			.when(mark.is_some_and(|m| m.quiet), |this| this.child(muted("Quiet day", cx)))
			.children(posts.iter().take(limit).map(|placed| Self::chip(placed, cx)))
			.when(more > 0, |this| this.child(muted(format!("+{more} more"), cx)))
			.children(
				slots
					.into_iter()
					.take(limit.saturating_sub(posts.len()))
					.map(|slot| muted(slot, cx).font_family(MONO).text_size(px(10.)).truncate()),
			)
			.on_click(cx.listener(move |screen, _, window, cx| screen.go(day, window, cx)))
	}

	fn grid(&self, data: &Data, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let placed = self.placed(data);
		let (from, until) = self.range();
		let mut weeks = Vec::new();
		let mut monday = from;

		while monday < until {
			weeks.push(monday);
			monday = monday.add(7);
		}

		let limit = if self.view == View::Week {
			usize::MAX
		} else {
			CHIPS_IN_A_MONTH_CELL
		};
		let mut grid = v_flex()
			.size_full()
			.rounded(px(8.))
			.border_1()
			.border_color(p.border)
			.overflow_hidden()
			.child(h_flex().flex_shrink_0().children(WEEKDAYS.map(|name| {
				div()
					.flex_1()
					.min_w_0()
					.px(px(8.))
					.py(px(5.))
					.text_size(px(11.))
					.font_semibold()
					.text_color(p.muted)
					.child(name)
			})));

		for monday in weeks {
			let cells: Vec<_> = (0..7)
				.map(|offset| {
					self.cell(data, &placed, monday.add(offset), limit, cx)
						.into_any_element()
				})
				.collect();

			grid = grid.child(h_flex().flex_1().min_h_0().items_stretch().children(cells));
		}

		grid
	}

	fn row(placed: &Placed<'_>, data: &Data, cx: &mut Context<Self>) -> AnyElement {
		let day = placed.wall.map(|wall| wall.day);
		let when = placed.wall.map_or_else(
			|| "No time yet".to_owned(),
			|wall| format!("{}, {}", wall.day.label(), wall.time()),
		);

		h_flex()
			.id(SharedString::from(format!("row-{}", placed.target.id)))
			.named(placed.publication.title.clone())
			.cursor_pointer()
			.gap_3()
			.p(px(10.))
			.rounded(px(6.))
			.border_1()
			.border_color(palette(cx).border)
			.bg(palette(cx).surface)
			.child(div().w(px(130.)).font_family(MONO).text_size(px(12.)).child(when))
			.child(
				v_flex()
					.flex_1()
					.min_w_0()
					.child(div().truncate().child(placed.publication.title.clone()))
					.child(muted(
						format!(
							"{} · {}",
							data.network_name(&placed.target.network),
							data.destination_label(&placed.target.connection_id)
						),
						cx,
					)),
			)
			.child(state_badge(&placed.target.state, cx))
			.on_click(cx.listener(move |screen, _, window, cx| {
				if let Some(day) = day {
					screen.go(day, window, cx);
				}
			}))
			.into_any_element()
	}

	/// The posts of the month shown, then those with no time yet.
	fn list(&self, data: &Data, cx: &mut Context<Self>) -> Div {
		let (year, month, _) = self.selected.parts();
		let placed: Vec<Placed<'_>> = self
			.placed(data)
			.into_iter()
			.filter(|p| {
				p.wall.is_none_or(|wall| {
					let (y, m, _) = wall.day.parts();

					(y, m) == (year, month)
				})
			})
			.collect();

		if placed.is_empty() {
			return v_flex().child(card(cx).child(muted("No post in this month.", cx)));
		}

		v_flex().gap_2().children(
			placed
				.iter()
				.map(|placed| Self::row(placed, data, cx))
				.collect::<Vec<_>>(),
		)
	}

	pub(super) fn calendar(&self, data: &Data, cx: &mut Context<Self>) -> AnyElement {
		match self.view {
			View::Month | View::Week => self.grid(data, cx).into_any_element(),
			// The day view is the list of one day beside its panel.
			View::Day => {
				let day = self.selected;
				let rows: Vec<AnyElement> = self
					.placed(data)
					.iter()
					.filter(|p| p.wall.is_some_and(|wall| wall.day == day))
					.map(|placed| Self::row(placed, data, cx))
					.collect();
				let nothing = rows.is_empty();

				v_flex()
					.id("calendar-day")
					.size_full()
					.overflow_y_scroll()
					.gap_2()
					.children(rows)
					.when(nothing, |this| {
						this.child(card(cx).child(muted("Nothing goes out on this day.", cx)))
					})
					.into_any_element()
			}
			View::List => div()
				.id("calendar-list")
				.size_full()
				.overflow_y_scroll()
				.child(self.list(data, cx))
				.into_any_element(),
		}
	}
}
