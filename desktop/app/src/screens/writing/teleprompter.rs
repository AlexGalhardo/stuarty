//! The script in large type, scrolling while it is read.

use std::time::Duration;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::{WindowExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, Context, ScrollHandle, SharedString, Task, Window, div, point, px};

use super::text::spoken;
use crate::screens::projects::dialog::{self, Submit};
use crate::ui::muted;

const TICK: Duration = Duration::from_millis(50);
/// Pixels per tick of each speed.
const SPEEDS: [f32; 5] = [0.8, 1.4, 2.0, 2.8, 3.8];

struct Teleprompter {
	text: SharedString,
	scroll: ScrollHandle,
	speed: usize,
	playing: bool,
	prompter_gen: u64,
	prompter_task: Option<Task<()>>,
}

pub fn open(body: &str, window: &mut Window, cx: &mut App) {
	let text: SharedString = spoken(body).into();
	let view = cx.new(|_| Teleprompter {
		text,
		scroll: ScrollHandle::new(),
		speed: 1,
		playing: false,
		prompter_gen: 0,
		prompter_task: None,
	});

	dialog::open(window, cx, "Teleprompter", 900., view);
}

impl Teleprompter {
	fn toggle(&mut self, cx: &mut Context<Self>) {
		self.playing = !self.playing;
		self.prompter_gen = self.prompter_gen.wrapping_add(1);
		cx.notify();

		if !self.playing {
			self.prompter_task = None;
			return;
		}

		let generation = self.prompter_gen;
		self.prompter_task = Some(cx.spawn(async move |view, cx| {
			loop {
				cx.background_executor().timer(TICK).await;

				// The loop ends with the dialog, or when the person pauses.
				let going = view.update(cx, |view, cx| {
					if !view.playing || view.prompter_gen != generation {
						return false;
					}

					let offset = view.scroll.offset();
					let step = SPEEDS.get(view.speed).copied().unwrap_or(1.);
					let end = -view.scroll.max_offset().y;
					let next = (offset.y - px(step)).max(end);
					view.scroll.set_offset(point(offset.x, next));
					view.playing = next > end;
					cx.notify();
					view.playing
				});

				if !matches!(going, Ok(true)) {
					break;
				}
			}
		}));
	}
}

impl Submit for Teleprompter {
	fn submit(&mut self, _: &mut Window, cx: &mut Context<Self>) {
		self.toggle(cx);
	}
}

impl Render for Teleprompter {
	fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let height = (window.viewport_size().height - px(300.)).max(px(240.));
		let speed = |id: &'static str, icon: IconName, change: isize| {
			Button::new(id)
				.outline()
				.icon(icon)
				.tooltip(if change < 0 { "Slower" } else { "Faster" })
				.on_click(cx.listener(move |view, _, _, cx| {
					view.speed = view.speed.saturating_add_signed(change).min(SPEEDS.len() - 1);
					cx.notify();
				}))
		};

		v_flex()
			.gap_3()
			.px_4()
			.child(
				v_flex()
					.id("teleprompter-text")
					.h(height)
					.overflow_y_scroll()
					.track_scroll(&self.scroll)
					.child(
						div()
							// Room to scroll the last line up to the eyes of the reader.
							.pb(height)
							.text_size(px(34.))
							.line_height(px(52.))
							.child(self.text.clone()),
					),
			)
			.child(
				h_flex()
					.justify_between()
					.child(
						h_flex()
							.gap_2()
							.child(speed("slower", IconName::Minus, -1))
							.child(speed("faster", IconName::Plus, 1))
							.child(muted(format!("Speed {} of {}", self.speed + 1, SPEEDS.len()), cx)),
					)
					.child(
						h_flex()
							.gap_2()
							.child(
								Button::new("close-prompter")
									.outline()
									.label("Close")
									.on_click(|_, window, cx| window.close_dialog(cx)),
							)
							.child(
								Button::new("play")
									.primary()
									.icon(if self.playing { IconName::Pause } else { IconName::Play })
									.label(if self.playing { "Pause" } else { "Start" })
									.on_click(cx.listener(|view, _, _, cx| view.toggle(cx))),
							),
					),
			)
	}
}
