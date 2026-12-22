//! Dialogs whose content is a view of its own, with Enter confirming instead of closing.

use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::{Disableable, WindowExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, ClickEvent, Context, Div, Entity, SharedString, Window, div, px};

pub trait Submit: Render + Sized {
	fn submit(&mut self, window: &mut Window, cx: &mut Context<Self>);
}

/// Opens `view` in a dialog. A click outside does not close it, so typed text is not lost by accident.
pub fn open<V: Submit>(window: &mut Window, cx: &mut App, title: impl Into<SharedString>, width: f32, view: Entity<V>) {
	let title = title.into();

	window.open_dialog(cx, move |dialog, _, _| {
		let confirm = view.clone();

		dialog
			.title(title.clone())
			.w(px(width))
			.overlay_closable(false)
			// Without this, Enter in a one-line field closes the dialog and drops what was typed.
			.on_ok(move |_, window, cx| {
				confirm.update(cx, |view, cx| view.submit(window, cx));
				false
			})
			.child(view.clone())
	});
}

/// The scrolling fields above the buttons of a dialog.
pub fn body(window: &Window) -> gpui_kit::Stateful<Div> {
	// What the title, the buttons and the margins of the dialog take from the window.
	let max = (window.viewport_size().height - px(260.)).max(px(240.));

	v_flex().id("dialog-body").max_h(max).overflow_y_scroll().px_4().gap_3()
}

/// The buttons of a dialog. `None` as the action leaves only the way out.
pub fn footer(action: Option<(Button, bool)>, extra: Option<gpui_kit::AnyElement>) -> Div {
	h_flex()
		.px_4()
		.pt_2()
		.gap_2()
		.justify_between()
		.child(div().min_w_0().children(extra))
		.child(
			h_flex()
				.gap_2()
				.child(
					Button::new("dialog-cancel")
						.outline()
						.label(if action.is_some() { "Cancel" } else { "Close" })
						.on_click(|_, window, cx| window.close_dialog(cx)),
				)
				.children(action.map(|(button, busy)| button.primary().loading(busy).disabled(busy))),
		)
}

/// The submit button of [`footer`], wired to the view.
pub fn submit_button<V: Submit>(label: impl Into<SharedString>, cx: &mut Context<V>) -> Button {
	Button::new("dialog-submit")
		.label(label.into())
		.on_click(cx.listener(|view, _: &ClickEvent, window, cx| view.submit(window, cx)))
}
