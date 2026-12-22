//! The production trail: the steps of a project from the briefing to the publication (design 01 and 03).

use gpui_kit::assets::IconName;
use gpui_kit::component::{Icon, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, Div, SharedString, div, px};

use crate::theme::palette;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum StepState {
	Done,
	Current,
	Upcoming,
	Skipped,
}

#[derive(Debug, Clone)]
pub struct Step {
	pub title: SharedString,
	pub note: SharedString,
	pub state: StepState,
}

/// The horizontal trail: a mark per step joined by a line that is green up to the current one.
pub fn trail(steps: &[Step], cx: &App) -> Div {
	let p = palette(cx);
	let last = steps.len().saturating_sub(1);

	h_flex()
		.items_start()
		.w_full()
		.children(steps.iter().enumerate().map(|(index, step)| {
			let done = matches!(step.state, StepState::Done | StepState::Skipped);
			let (border, background, icon) = match step.state {
				StepState::Done => (p.success, p.success_soft, Some(IconName::Check)),
				StepState::Current => (p.accent_text, p.accent, Some(IconName::Sparkle)),
				StepState::Skipped => (p.border_strong, p.raised, Some(IconName::Minus)),
				StepState::Upcoming => (p.border_strong, p.background, None),
			};
			let mark = div()
				.flex()
				.items_center()
				.justify_center()
				.flex_shrink_0()
				.size(px(26.))
				.rounded_full()
				.border_2()
				.border_color(border)
				.bg(background)
				.when_some(icon, |this, icon| this.child(Icon::new(icon).size_3()));

			v_flex()
				.gap_1()
				.when(index < last, |this| this.flex_1())
				.child(h_flex().w_full().gap_2().child(mark).when(index < last, |this| {
					this.child(
						div()
							.flex_1()
							.h(px(2.))
							.mr_2()
							.bg(if done { p.success } else { p.border }),
					)
				}))
				.child(
					div()
						.text_size(px(12.))
						.when(step.state == StepState::Current, |this| {
							this.font_semibold().text_color(p.accent_text)
						})
						.child(step.title.clone()),
				)
				.child(div().text_size(px(11.)).text_color(p.muted).child(step.note.clone()))
		}))
}
