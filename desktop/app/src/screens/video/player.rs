//! The preview: frames the server renders, asked for in the background. Playing asks for the frame of the current
//! time as fast as the server answers, so the screen never waits; it shows fewer frames than the video has, and
//! there is no sound, which the toolkit cannot play.

use std::time::{Duration, Instant};

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::{Sizable, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Task, Window, canvas, div, px};
use serde_json::json;

use super::editor::Editor;
use super::shared::format::clock;
use super::shared::images::{self, FrameView};
use crate::api::{ApiError, encode};
use crate::load;
use crate::theme::palette;
use crate::ui::{Tone, badge, mono};

const TICK: Duration = Duration::from_millis(40);
/// The server renders at most this many frames at once for one person.
const IN_FLIGHT: u8 = 2;

#[derive(Default)]
pub struct Player {
	pub view: FrameView,
	/// When playing started, and from which frame.
	clock: Option<(Instant, i64)>,
	play_gen: u64,
	play_task: Option<Task<()>>,
	in_flight: u8,
	sent: u64,
	shown: u64,
	asked: Option<i64>,
	frames: u32,
	rate: Option<f32>,
	problem: Option<ApiError>,
}

impl Player {
	pub fn is_playing(&self) -> bool {
		self.clock.is_some()
	}

	pub(super) fn start_play(&mut self, from: i64) -> (u64, Instant) {
		self.play_gen = self.play_gen.wrapping_add(1);
		let started = Instant::now();
		self.clock = Some((started, from));
		self.frames = 0;
		self.rate = None;
		(self.play_gen, started)
	}

	pub(super) fn stop_play(&mut self) {
		self.play_gen = self.play_gen.wrapping_add(1);
		self.clock = None;
		self.play_task = None;
	}

	fn finish_play(&mut self) {
		self.play_gen = self.play_gen.wrapping_add(1);
		self.clock = None;
	}

	pub(super) fn is_current_generation(&self, generation: u64) -> bool {
		self.clock.is_some() && self.play_gen == generation
	}

	/// The document changed: the frame on screen is stale.
	pub fn invalidate(&mut self) {
		self.asked = None;
		self.problem = None;
	}
}

/// The frame playing has reached, and whether it ran off the end.
fn played(start: i64, elapsed: Duration, fps: f64, length: i64) -> (i64, bool) {
	let frame = start + (elapsed.as_secs_f64() * fps) as i64;
	let last = (length - 1).max(0);

	(frame.min(last), frame >= last)
}

/// The width to render at: enough for the preview, small enough to arrive quickly. The server wants it even.
fn frame_width(width: u32, height: u32) -> u32 {
	if width == 0 || height == 0 {
		return 360;
	}

	let scaled = (720. * f64::from(width) / f64::from(height.max(width))).round() as u32;

	(scaled.min(width) / 2 * 2).max(16)
}

impl Editor {
	pub(super) fn seek(&mut self, frame: i64, window: &mut Window, cx: &mut Context<Self>) {
		let Some(length) = self.document().map(|document| document.length()) else {
			return;
		};
		self.playhead = frame.clamp(0, (length - 1).max(0));

		if self.player.is_playing() {
			self.player.clock = Some((Instant::now(), self.playhead));
		}

		self.pump(window, cx);
		cx.notify();
	}

	pub(super) fn toggle_play(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		if self.player.is_playing() {
			self.player.stop_play();
			cx.notify();
			return;
		}

		let Some(length) = self
			.document()
			.map(|document| document.length())
			.filter(|length| *length > 0)
		else {
			return;
		};

		if self.playhead >= length - 1 {
			self.playhead = 0;
		}

		let (generation, started) = self.player.start_play(self.playhead);
		cx.notify();

		self.player.play_task = Some(cx.spawn_in(window, async move |editor, cx| {
			loop {
				cx.background_executor().timer(TICK).await;

				let playing = editor.update_in(cx, |editor, window, cx| editor.tick(generation, started, window, cx));

				if !matches!(playing, Ok(true)) {
					break;
				}
			}
		}));
	}

	/// Moves the playhead with the clock. False once this playback ended or another replaced it.
	fn tick(&mut self, generation: u64, loop_started: Instant, window: &mut Window, cx: &mut Context<Self>) -> bool {
		if !self.player.is_current_generation(generation) {
			return false;
		}

		let (Some((since, from)), Some(document)) = (self.player.clock, self.document()) else {
			return false;
		};
		let (frame, ended) = played(from, since.elapsed(), document.fps(), document.length());
		self.playhead = frame;
		let seconds = loop_started.elapsed().as_secs_f32();

		if seconds >= 1. {
			self.player.rate = Some(self.player.frames as f32 / seconds);
		}

		if ended {
			self.player.finish_play();
		}

		self.follow_playhead();
		self.pump(window, cx);
		cx.notify();

		!ended && self.player.is_current_generation(generation)
	}

	/// Asks for the frame at the playhead, unless it is already asked for or enough are on the way.
	pub(super) fn pump(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(document) = self.document().filter(|document| document.length() > 0) else {
			return;
		};
		let limit = if self.player.is_playing() { IN_FLIGHT } else { 1 };
		let frame = self.playhead;

		if self.player.in_flight >= limit || self.player.asked == Some(frame) {
			return;
		}

		let width = frame_width(document.settings.width, document.settings.height);
		let timeline = self.timeline_id().unwrap_or_default();
		let path = format!(
			"{}/frame?at={frame}f&width={width}&timeline_id={}",
			self.base(),
			encode(&timeline)
		);
		self.player.asked = Some(frame);
		self.player.in_flight += 1;
		self.player.sent += 1;
		let order = self.player.sent;

		load::call_in(
			window,
			cx,
			move |client| client.get_bytes(&path),
			move |editor, result, window, cx| {
				editor.player.in_flight = editor.player.in_flight.saturating_sub(1);

				match result {
					// Answers may arrive out of order: an older frame never replaces a newer one.
					Ok(bytes) if order > editor.player.shown => {
						if let Some(image) = images::decode(bytes) {
							editor.player.view.show(image, window, cx);
							editor.player.shown = order;
							editor.player.frames += 1;
							editor.player.problem = None;
						} else {
							editor.player.problem = Some(ApiError::Decode("the frame is not a picture".to_owned()));
						}
					}
					Ok(_) => {}
					Err(error) => editor.player.problem = Some(error),
				}

				// While playing, the tick asks for the next one; a failure is not retried in a loop.
				if editor.player.problem.is_none() && !editor.player.is_playing() {
					editor.pump(window, cx);
				}
			},
		);
	}

	pub(super) fn preview(&self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement + use<> {
		let p = palette(cx);
		let Some(document) = self.document() else {
			return v_flex();
		};
		let settings = &document.settings;
		let fps = document.fps();
		let length = document.length();
		let (space_width, space_height) = self.preview_space.get();
		let (width, height) = images::fitted(
			(space_width, space_height),
			(settings.width as f32, settings.height as f32),
		);
		let status = if let Some(error) = &self.player.problem {
			badge(Tone::Danger, error.to_string(), cx)
		} else if self.queue.is_busy() {
			badge(Tone::Warning, "Saving…", cx)
		} else if let Some(rate) = self.player.rate.filter(|_| self.player.is_playing()) {
			badge(Tone::Agent, format!("Silent preview · {rate:.0} frames/s"), cx)
		} else {
			badge(Tone::Success, "Saved · frames by the server renderer", cx)
		};
		let measured = self.preview_space.clone();
		let entity = cx.entity_id();
		let screen = div()
			.flex_1()
			.min_h_0()
			.w_full()
			.relative()
			.child(
				canvas(
					move |bounds, _, cx| {
						let size = (f32::from(bounds.size.width), f32::from(bounds.size.height));

						if measured.get() != size {
							measured.set(size);
							cx.notify(entity);
						}
					},
					|_, _, _, _| {},
				)
				.absolute()
				.size_full(),
			)
			.child(
				div()
					.size_full()
					.flex()
					.items_center()
					.justify_center()
					.child(if length == 0 {
						div()
							.text_color(p.muted)
							.child("Add media to the timeline to see it here.")
					} else {
						div()
							.w(px(width))
							.h(px(height))
							.border_1()
							.border_color(p.accent)
							.bg(gpui_kit::black())
							.child(self.player.view.element())
					}),
			);
		let step = |id: &'static str, icon, tooltip, by: i64, cx: &mut Context<Self>| {
			Button::new(id)
				.ghost()
				.small()
				.icon(icon)
				.tooltip(tooltip)
				.on_click(cx.listener(move |editor, _, window, cx| editor.seek(editor.playhead + by, window, cx)))
		};
		let aspect = aspect_label(settings.width, settings.height);
		let entity = cx.entity();
		let transport = h_flex()
			.justify_between()
			.px_3()
			.py_2()
			.rounded(px(8.))
			.border_1()
			.border_color(p.border)
			.bg(p.surface)
			.child(
				h_flex()
					.gap_2()
					.child(mono(clock(document.seconds(self.playhead))))
					.child(div().text_color(p.muted).child("/"))
					.child(mono(clock(document.seconds(length)))),
			)
			.child(
				h_flex()
					.gap_2()
					.child(step(
						"back",
						IconName::Undo,
						"Back one second",
						-(fps.round() as i64),
						cx,
					))
					.child(step("previous", IconName::ChevronLeft, "Previous frame", -1, cx))
					.child(
						Button::new("play")
							.primary()
							.rounded(px(999.))
							.icon(if self.player.is_playing() {
								IconName::Pause
							} else {
								IconName::Play
							})
							.tooltip("Play or pause (Space)")
							.on_click(cx.listener(|editor, _, window, cx| editor.toggle_play(window, cx))),
					)
					.child(step("next", IconName::ChevronRight, "Next frame", 1, cx))
					.child(step(
						"forward",
						IconName::Redo,
						"Forward one second",
						fps.round() as i64,
						cx,
					)),
			)
			.child(
				Button::new("aspect")
					.small()
					.outline()
					.label(aspect)
					.tooltip("Change the frame size")
					.dropdown_menu(move |mut menu, _, _| {
						for aspect in ["9:16", "16:9", "1:1", "4:5"] {
							let entity = entity.clone();
							menu = menu.item(PopupMenuItem::new(format!("Reframe to {aspect}")).on_click(
								move |_, window, cx| {
									entity.update(cx, |editor, cx| {
										editor.op("settings.reframe", json!({"aspect": aspect}), window, cx);
									});
								},
							));
						}

						menu
					}),
			);

		v_flex()
			.size_full()
			.p_3()
			.gap_2()
			.child(
				h_flex()
					.justify_between()
					.gap_2()
					.child(
						h_flex()
							.gap_2()
							.min_w_0()
							.overflow_hidden()
							.child(badge(
								Tone::Neutral,
								format!("{}×{} · {} fps", settings.width, settings.height, fps.round()),
								cx,
							))
							.child(status),
					)
					.child(self.actions(cx)),
			)
			.child(screen)
			.child(transport)
	}
}

pub fn aspect_label(width: u32, height: u32) -> String {
	fn divisor(a: u32, b: u32) -> u32 {
		if b == 0 { a } else { divisor(b, a % b) }
	}

	match divisor(width, height) {
		0 => "Size".to_owned(),
		common => format!("{}:{}", width / common, height / common),
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn follows_the_clock_to_the_last_frame() {
		assert_eq!(played(10, Duration::from_secs(1), 30., 100), (40, false));
		assert_eq!(played(10, Duration::from_secs(9), 30., 100), (99, true));
		assert_eq!(played(0, Duration::ZERO, 30., 0), (0, true));
	}

	#[test]
	fn renders_an_even_width_that_fits() {
		assert_eq!(frame_width(1080, 1920), 404);
		assert_eq!(frame_width(1920, 1080), 720);
		assert_eq!(frame_width(320, 240), 320);
		assert_eq!(frame_width(0, 0), 360);
	}

	#[test]
	fn names_the_aspect() {
		assert_eq!(aspect_label(1080, 1920), "9:16");
		assert_eq!(aspect_label(1080, 1350), "4:5");
		assert_eq!(aspect_label(0, 0), "Size");
	}

	#[test]
	fn rapid_pause_and_resume_invalidates_prior_playback_generation() {
		let mut player = Player::default();
		let (gen_one, _) = player.start_play(0);
		assert!(player.is_current_generation(gen_one));

		player.stop_play();
		assert!(!player.is_playing());
		assert!(!player.is_current_generation(gen_one));

		let (gen_two, _) = player.start_play(10);
		assert!(gen_two > gen_one);
		assert!(!player.is_current_generation(gen_one));
		assert!(player.is_current_generation(gen_two));

		player.finish_play();
		assert!(!player.is_playing());
		assert!(!player.is_current_generation(gen_two));
	}
}
