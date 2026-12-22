//! Small pieces of the editors, on top of the shared widgets of `crate::ui`.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::{Selectable, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, Div, ElementId, SharedString, div, px};

use crate::theme::palette;

pub const RAIL_WIDTH: f32 = 45.;

/// The 44px column of tools at the left of an editor.
pub fn rail(cx: &App) -> Div {
	let p = palette(cx);

	v_flex()
		.w(px(RAIL_WIDTH))
		.flex_shrink_0()
		.h_full()
		.items_center()
		.py_2()
		.gap(px(6.))
		.bg(p.sunken)
		.border_r_1()
		.border_color(p.border)
}

pub fn rail_button(id: impl Into<ElementId>, icon: IconName, tooltip: &'static str, selected: bool) -> Button {
	Button::new(id).ghost().icon(icon).tooltip(tooltip).selected(selected)
}

/// A side panel of an editor.
pub fn panel(width: f32, cx: &App) -> Div {
	let p = palette(cx);

	v_flex()
		.w(px(width))
		.flex_shrink_0()
		.h_full()
		.min_h_0()
		.bg(p.surface)
		.border_color(p.border)
}

/// A label with its control at the right.
pub fn prop(label: impl Into<SharedString>, control: impl IntoElement, cx: &App) -> Div {
	h_flex()
		.justify_between()
		.gap_2()
		.min_h(px(28.))
		.child(
			div()
				.text_size(px(12.))
				.text_color(palette(cx).muted)
				.child(label.into()),
		)
		.child(div().w(px(150.)).flex_shrink_0().child(control))
}

pub fn divider(cx: &App) -> Div {
	div().h(px(1.)).w_full().flex_shrink_0().bg(palette(cx).border)
}
