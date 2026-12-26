//! The building blocks every screen shares, drawn as in `design/*/00-design-system-*.png`. Screens use these
//! instead of styling their own cards, badges and headers, so the two themes stay consistent.

pub mod account;
pub mod media;
pub mod qr;
pub mod tokens;
mod trail;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::Button;
use gpui_kit::component::spinner::Spinner;
use gpui_kit::component::{Icon, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, App, ClickEvent, Div, ElementId, Hsla, Role, SharedString, Stateful, Window, div, px};

use crate::api::ApiError;
use crate::theme::{MONO, Palette, palette};

pub use trail::{Step, StepState, trail};

/// Names a clickable element that is not a component, so that assistive technology (and the QA robot of `rpa/`) finds
/// it by what it says. The element needs an `id` first.
pub trait Named: StatefulInteractiveElement + Sized {
	fn named(self, name: impl Into<SharedString>) -> Self {
		self.role(Role::Button).aria_label(name.into())
	}
}

impl<T: StatefulInteractiveElement> Named for T {}

/// The meaning of a colour, never decoration: amber waits for the person, teal is the agent.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Tone {
	Neutral,
	Accent,
	Agent,
	Success,
	Warning,
	Danger,
}

impl Tone {
	/// Foreground and soft background of the tone.
	pub fn colors(self, p: &Palette) -> (Hsla, Hsla) {
		match self {
			Self::Neutral => (p.muted, p.raised),
			Self::Accent => (p.accent_text, p.accent_soft),
			Self::Agent => (p.agent, p.agent_soft),
			Self::Success => (p.success, p.success_soft),
			Self::Warning => (p.warning, p.warning_soft),
			Self::Danger => (p.danger, p.danger_soft),
		}
	}
}

/// The scrolling body of a screen.
pub fn page(id: impl Into<ElementId>) -> Stateful<Div> {
	v_flex()
		.id(id)
		.size_full()
		.overflow_y_scroll()
		.p(tokens::PAGE_PADDING)
		.gap(tokens::PAGE_GAP)
}

pub fn page_header(
	title: impl Into<SharedString>,
	subtitle: impl Into<SharedString>,
	actions: impl IntoElement,
	cx: &App,
) -> Div {
	let p = palette(cx);

	h_flex()
		.justify_between()
		.items_start()
		.gap(tokens::SPACE_4)
		.child(
			v_flex()
				.gap(tokens::SPACE_1)
				.min_w_0()
				.child(div().text_size(tokens::TYPE_PAGE).font_bold().child(title.into()))
				.child(
					div()
						.text_size(tokens::TYPE_BODY)
						.text_color(p.muted)
						.child(subtitle.into()),
				),
		)
		.child(h_flex().gap(tokens::SPACE_2).flex_shrink_0().child(actions))
}

pub fn card(cx: &App) -> Div {
	let p = palette(cx);

	v_flex()
		.bg(p.surface)
		.border_1()
		.border_color(p.border)
		.rounded(tokens::CARD_RADIUS)
		.p(tokens::CARD_PADDING)
		.gap(tokens::CARD_INNER_GAP)
}

/// A flat structural section (no card background or box border) used in sidebar + multi-column layouts.
pub fn section_panel() -> Div {
	v_flex().gap(tokens::SPACE_3)
}

/// Thin horizontal hairline separating sections inside a structured panel.
pub fn h_divider(cx: &App) -> Div {
	div().w_full().h(px(1.)).bg(palette(cx).border)
}

/// Balanced two-column flat layout with a crisp vertical hairline divider between columns.
pub fn two_col(left: impl IntoElement, right: impl IntoElement, cx: &App) -> Div {
	let p = palette(cx);

	h_flex()
		.w_full()
		.items_start()
		.gap(tokens::SPACE_6)
		.child(
			v_flex()
				.flex_1()
				.min_w_0()
				.pr(tokens::SPACE_6)
				.border_r_1()
				.border_color(p.border)
				.gap(tokens::SPACE_4)
				.child(left),
		)
		.child(v_flex().flex_1().min_w_0().gap(tokens::SPACE_4).child(right))
}

/// Balanced three-column flat layout with crisp vertical hairline dividers between columns.
pub fn three_col(c1: impl IntoElement, c2: impl IntoElement, c3: impl IntoElement, cx: &App) -> Div {
	let p = palette(cx);

	h_flex()
		.w_full()
		.items_start()
		.gap(tokens::SPACE_5)
		.child(
			v_flex()
				.flex_1()
				.min_w_0()
				.pr(tokens::SPACE_5)
				.border_r_1()
				.border_color(p.border)
				.gap(tokens::SPACE_3)
				.child(c1),
		)
		.child(
			v_flex()
				.flex_1()
				.min_w_0()
				.pr(tokens::SPACE_5)
				.border_r_1()
				.border_color(p.border)
				.gap(tokens::SPACE_3)
				.child(c2),
		)
		.child(v_flex().flex_1().min_w_0().gap(tokens::SPACE_3).child(c3))
}

/// A row inside a card: a list item, a setting, an approval.
pub fn row(cx: &App) -> Div {
	let p = palette(cx);

	h_flex()
		.bg(p.raised)
		.border_1()
		.border_color(p.border)
		.rounded(tokens::CONTROL_RADIUS)
		.px(tokens::SPACE_3)
		.py(tokens::SPACE_2)
		.gap(tokens::SPACE_3)
}

pub fn section_title(title: impl Into<SharedString>) -> Div {
	div()
		.text_size(tokens::TYPE_SECTION)
		.font_semibold()
		.child(title.into())
}

/// The small capitals heading of a group of fields.
pub fn overline(text: impl Into<SharedString>, cx: &App) -> Div {
	div()
		.text_size(tokens::TYPE_OVERLINE)
		.font_semibold()
		.text_color(palette(cx).muted)
		.child(text.into())
}

pub fn muted(text: impl Into<SharedString>, cx: &App) -> Div {
	div()
		.text_size(tokens::TYPE_CAPTION)
		.text_color(palette(cx).muted)
		.child(text.into())
}

/// Identifiers, times and measures.
pub fn mono(text: impl Into<SharedString>) -> Div {
	div()
		.font_family(MONO)
		.text_size(tokens::TYPE_CAPTION)
		.child(text.into())
}

pub fn badge(tone: Tone, label: impl Into<SharedString>, cx: &App) -> Div {
	let p = palette(cx);
	let (foreground, background) = tone.colors(&p);

	h_flex()
		.flex_shrink_0()
		.h(tokens::BADGE_HEIGHT)
		.px(tokens::SPACE_2)
		.gap(tokens::SPACE_1)
		.rounded_full()
		.border_1()
		.border_color(foreground.opacity(0.4))
		.bg(background)
		.text_color(foreground)
		.text_size(tokens::TYPE_CAPTION)
		.child(label.into())
}

pub fn icon_tile(icon: IconName, tone: Tone, cx: &App) -> Div {
	let p = palette(cx);
	let (foreground, background) = tone.colors(&p);

	div()
		.flex()
		.items_center()
		.justify_center()
		.flex_shrink_0()
		.size(px(38.))
		.rounded(px(8.))
		.border_1()
		.border_color(foreground.opacity(0.4))
		.bg(background)
		.child(Icon::new(icon).text_color(foreground))
}

/// A labelled form control.
pub fn field(label: impl Into<SharedString>, control: impl IntoElement, cx: &App) -> Div {
	v_flex()
		.gap(tokens::SPACE_1)
		.child(
			div()
				.text_size(tokens::TYPE_CAPTION)
				.text_color(palette(cx).muted)
				.child(label.into()),
		)
		.child(control)
}

pub fn loading(cx: &App) -> Div {
	h_flex()
		.p_4()
		.gap_2()
		.text_color(palette(cx).muted)
		.child(Spinner::new())
		.child("Loading…")
}

/// Nothing to show yet, with what to do about it.
pub fn empty(icon: IconName, title: impl Into<SharedString>, hint: impl Into<SharedString>, cx: &App) -> Div {
	let p = palette(cx);

	v_flex()
		.items_center()
		.justify_center()
		.p(px(32.))
		.gap_2()
		.child(Icon::new(icon).text_color(p.muted))
		.child(div().font_semibold().child(title.into()))
		.child(
			div()
				.text_size(tokens::TYPE_CAPTION)
				.text_color(p.muted)
				.text_center()
				.child(hint.into()),
		)
}

/// A failed call: the message of the server, its hint and a way to try again.
pub fn failure(error: &ApiError, retry: impl Fn(&ClickEvent, &mut Window, &mut App) + 'static, cx: &App) -> AnyElement {
	let p = palette(cx);

	v_flex()
		.items_start()
		.gap_2()
		.p(px(16.))
		.rounded(px(8.))
		.border_1()
		.border_color(p.danger.opacity(0.4))
		.bg(p.danger_soft)
		.child(div().font_semibold().child(error.to_string()))
		.children(error.hint().map(|hint| muted(hint.to_owned(), cx)))
		.child(Button::new("retry").outline().label("Try again").on_click(retry))
		.into_any_element()
}
