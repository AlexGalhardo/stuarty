//! What the platform screens share beyond `crate::ui`: form inputs, money, feedback after a write and the
//! confirmation of a destructive action.

#![allow(dead_code, reason = "shared with the screens built after the first one")]

use gpui_kit::component::button::{Button, ButtonVariant, ButtonVariants};
use gpui_kit::component::input::{InputState, TextareaState};
use gpui_kit::component::notification::Notification;
use gpui_kit::component::{Selectable, Sizable, WindowExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, AppContext, ClickEvent, Context, Div, ElementId, Entity, SharedString, Stateful, Window, div, px};

use crate::api::ApiError;
use crate::theme::palette;
use crate::ui::muted;

pub fn input<V: 'static>(
	window: &mut Window,
	cx: &mut Context<V>,
	placeholder: &'static str,
	value: &str,
) -> Entity<InputState> {
	let value = value.to_owned();

	cx.new(|cx| {
		InputState::new(window, cx)
			.placeholder(placeholder)
			.default_value(value)
	})
}

/// For a credential: drawn masked, and cleared by the caller as soon as it is sent.
pub fn secret_input<V: 'static>(
	window: &mut Window,
	cx: &mut Context<V>,
	placeholder: &'static str,
) -> Entity<InputState> {
	cx.new(|cx| InputState::new(window, cx).placeholder(placeholder).masked(true))
}

pub fn textarea<V: 'static>(
	window: &mut Window,
	cx: &mut Context<V>,
	placeholder: &'static str,
	value: &str,
) -> Entity<TextareaState> {
	let value = value.to_owned();

	cx.new(|cx| {
		TextareaState::new(window, cx)
			.placeholder(placeholder)
			.default_value(value)
	})
}

/// The text of an input without surrounding space.
pub fn text(input: &Entity<InputState>, cx: &App) -> String {
	input.read(cx).value().trim().to_owned()
}

/// The text of a multi-line input, as typed.
pub fn body(input: &Entity<TextareaState>, cx: &App) -> String {
	input.read(cx).value().to_string()
}

pub fn set_text<V: 'static>(input: &Entity<InputState>, value: &str, window: &mut Window, cx: &mut Context<V>) {
	input.update(cx, |input, cx| input.set_value(value.to_owned(), window, cx));
}

pub fn set_body<V: 'static>(input: &Entity<TextareaState>, value: &str, window: &mut Window, cx: &mut Context<V>) {
	input.update(cx, |input, cx| input.set_value(value.to_owned(), window, cx));
}

/// The non-empty lines of a text, trimmed: one argument, one value per line.
pub fn lines(text: &str) -> Vec<String> {
	text.lines()
		.map(str::trim)
		.filter(|line| !line.is_empty())
		.map(str::to_owned)
		.collect()
}

/// The parts of a comma separated list.
pub fn csv(text: &str) -> Vec<String> {
	text.split(',')
		.map(str::trim)
		.filter(|part| !part.is_empty())
		.map(str::to_owned)
		.collect()
}

const MICROS: i64 = 1_000_000;

/// A measure in millionths of a currency unit, with at least two decimals and as many as it needs.
pub fn money(micros: i64, currency: &str) -> String {
	let sign = if micros < 0 { "-" } else { "" };
	let value = micros.unsigned_abs();
	let unit = MICROS.unsigned_abs();
	let mut fraction = format!("{:06}", value % unit);

	while fraction.len() > 2 && fraction.ends_with('0') {
		fraction.pop();
	}

	let number = format!("{sign}{}.{fraction}", value / unit);

	match currency {
		"" | "USD" => format!("${number}"),
		_ => format!("{number} {currency}"),
	}
}

/// What a person types as an amount, in millionths. `None` for anything that is not a non-negative amount with at
/// most six decimals.
pub fn parse_micros(text: &str) -> Option<i64> {
	let text = text.trim().trim_start_matches('$').trim();
	let (whole, fraction) = text.split_once('.').unwrap_or((text, ""));
	let digits = |part: &str| part.bytes().all(|byte| byte.is_ascii_digit());

	if (whole.is_empty() && fraction.is_empty()) || fraction.len() > 6 || !digits(whole) || !digits(fraction) {
		return None;
	}

	let whole: i64 = if whole.is_empty() { 0 } else { whole.parse().ok()? };
	let fraction: i64 = format!("{fraction:0<6}").parse().ok()?;

	whole.checked_mul(MICROS)?.checked_add(fraction)
}

/// The message of a failed write, with what the server says to do about it.
pub fn error_line(error: &ApiError, cx: &App) -> Div {
	v_flex()
		.gap_1()
		.child(
			div()
				.text_size(px(12.))
				.text_color(palette(cx).danger)
				.child(error.to_string()),
		)
		.children(error.hint().map(|hint| muted(hint.to_owned(), cx)))
}

pub fn done(window: &mut Window, cx: &mut App, message: impl Into<SharedString>) {
	window.push_notification(Notification::success(message.into()), cx);
}

pub fn failed(window: &mut Window, cx: &mut App, error: &ApiError) {
	let message = match error.hint() {
		Some(hint) => format!("{error} {hint}"),
		None => error.to_string(),
	};

	window.push_notification(
		Notification::error(message).title("It did not work").autohide(false),
		cx,
	);
}

/// Asks once more before something that cannot be taken back.
pub fn confirm<V: 'static>(
	window: &mut Window,
	cx: &mut Context<V>,
	title: impl Into<SharedString>,
	description: impl Into<SharedString>,
	ok: &'static str,
	action: impl Fn(&mut V, &mut Window, &mut Context<V>) + 'static,
) {
	let view = cx.entity().downgrade();
	let title = title.into();
	let description = description.into();
	let action = std::rc::Rc::new(action);

	window.open_alert_dialog(cx, move |alert, _, _| {
		let view = view.clone();
		let action = action.clone();

		alert
			.title(title.clone())
			.description(description.clone())
			.confirm()
			.ok_text(ok)
			.ok_variant(ButtonVariant::Danger)
			.on_ok(move |_, window, cx| {
				// A screen left meanwhile has nothing to do.
				let _ = view.update(cx, |view, cx| action(view, window, cx));
				true
			})
	});
}

/// One choice among a few, drawn as a segmented control. The id of each segment is `{id}-{index}`.
pub fn segmented<S: Into<SharedString>>(
	id: &'static str,
	labels: impl IntoIterator<Item = S>,
	selected: usize,
	choose: impl Fn(usize, &mut Window, &mut App) + Clone + 'static,
	cx: &App,
) -> Div {
	let p = palette(cx);

	h_flex()
		.flex_shrink_0()
		.p(px(3.))
		.gap(px(2.))
		.rounded(px(8.))
		.border_1()
		.border_color(p.border)
		.bg(p.sunken)
		.children(labels.into_iter().enumerate().map(|(index, label)| {
			let choose = choose.clone();

			Button::new(SharedString::from(format!("{id}-{index}")))
				.small()
				.ghost()
				.label(label.into())
				.selected(index == selected)
				.on_click(move |_: &ClickEvent, window, cx| choose(index, window, cx))
		}))
}

/// A column of a studio screen that scrolls on its own.
pub fn column(id: impl Into<ElementId>) -> Stateful<Div> {
	v_flex().id(id).h_full().min_h_0().overflow_y_scroll()
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn money_keeps_the_decimals_that_matter() {
		assert_eq!(money(0, "USD"), "$0.00");
		assert_eq!(money(5_000_000, "USD"), "$5.00");
		assert_eq!(money(1_420_000, ""), "$1.42");
		assert_eq!(money(4_740, "USD"), "$0.00474");
		assert_eq!(money(-200_000, "EUR"), "-0.20 EUR");
	}

	#[test]
	fn amounts_are_read_in_millionths() {
		assert_eq!(parse_micros("5"), Some(5_000_000));
		assert_eq!(parse_micros(" $0.00474 "), Some(4_740));
		assert_eq!(parse_micros(".5"), Some(500_000));
		assert_eq!(parse_micros("2."), Some(2_000_000));

		for bad in ["", ".", "-1", "1.1234567", "1,5", "abc", "9999999999999999"] {
			assert_eq!(parse_micros(bad), None, "input {bad:?}");
		}
	}

	#[test]
	fn splits_lines_and_commas() {
		assert_eq!(lines(" a \n\n b"), ["a", "b"]);
		assert_eq!(csv("a, b,,c "), ["a", "b", "c"]);
	}
}
