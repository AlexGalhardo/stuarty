//! The tracks with their headers and waveforms, the markers, the cursor and the monitor under them.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::Input;
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::{Disableable, Selectable, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{
	Bounds, Context, Div, Hsla, MouseButton, MouseDownEvent, MouseMoveEvent, Window, canvas, div, fill, point, px, size,
};
use serde_json::json;

use super::editor::Editor;
use super::model::{Clip, Track, decibels};
use crate::screens::video::shared::format::clock;
use crate::theme::palette;
use crate::ui::{Tone, badge, muted, section_title};

const HEADER_WIDTH: f32 = 204.;
const ROW_HEIGHT: f32 = 100.;
const MARKER_HEIGHT: f32 = 32.;
const PADDING: f32 = 12.;
const EDGE: f32 = 7.;

#[derive(Debug, Clone, PartialEq)]
pub struct Drag {
	id: String,
	/// `None` moves the clip; otherwise the edge being trimmed.
	edge: Option<&'static str>,
	pressed: f32,
	/// The position the clip or its edge is being dragged to, in samples.
	to: i64,
	from: i64,
	moved: bool,
}

fn drop_command(drag: &Drag) -> Option<(&'static str, serde_json::Value)> {
	if !drag.moved || drag.to == drag.from {
		return None;
	}

	Some(match drag.edge {
		None => ("clip.move", json!({"clip_id": drag.id, "start": drag.to})),
		Some(edge) => ("clip.trim", json!({"clip_id": drag.id, "edge": edge, "to": drag.to})),
	})
}

/// Vertical bars centred in the box, one every few pixels.
fn waveform(bars: Vec<f32>, color: Hsla) -> impl IntoElement {
	canvas(
		|_, _, _| {},
		move |bounds, _, window, _| {
			let count = bars.len().max(1) as f32;
			let step = f32::from(bounds.size.width) / count;
			let height = f32::from(bounds.size.height);

			for (index, level) in bars.iter().enumerate() {
				let bar = (level * height * 0.9).max(1.);
				let origin = point(
					bounds.origin.x + px(index as f32 * step),
					bounds.origin.y + px((height - bar) / 2.),
				);
				window.paint_quad(fill(Bounds::new(origin, size(px((step - 2.).max(1.)), px(bar))), color));
			}
		},
	)
	.size_full()
}

impl Editor {
	fn pixels_per_sample(&self) -> f64 {
		let length = self.sound.as_ref().map_or(0, |sound| sound.document.length());
		let rate = self.sound.as_ref().map_or(48_000., |sound| sound.document.rate());
		// At least ten seconds wide, with room at the end to drag into.
		let shown = (length as f64 * 1.05).max(rate * 10.);

		f64::from((self.width.get() - PADDING * 2.).max(100.)) / shown
	}

	fn sample_at(&self, x: f32) -> i64 {
		(f64::from(x - PADDING) / self.pixels_per_sample()).round().max(0.) as i64
	}

	fn local_x(&self, position: gpui_kit::Point<gpui_kit::Pixels>) -> f32 {
		f32::from(position.x - self.origin.get().x)
	}

	fn press(&mut self, event: &MouseDownEvent, window: &mut Window, cx: &mut Context<Self>) {
		window.focus(&self.focus, cx);
		let x = self.local_x(event.position);
		let y = f32::from(event.position.y - self.origin.get().y);
		let at = self.sample_at(x);
		let scale = self.pixels_per_sample();
		let Some(sound) = &self.sound else { return };
		self.cursor = at.min(sound.document.length());

		let row = ((y - MARKER_HEIGHT) / ROW_HEIGHT).floor();
		let track = (row >= 0.).then(|| sound.document.tracks.get(row as usize)).flatten();
		let hit = track.and_then(|track| {
			let locked = track.locked;

			track.clips.iter().rev().find_map(|clip| {
				let left = PADDING + (clip.start as f64 * scale) as f32;
				let right = PADDING + (clip.end() as f64 * scale) as f32;

				(x >= left && x <= right).then(|| {
					let edge = if x - left <= EDGE {
						Some(("start", clip.start))
					} else if right - x <= EDGE {
						Some(("end", clip.end()))
					} else {
						None
					};

					(clip.id.clone(), edge, clip.start, locked)
				})
			})
		});

		if let Some(track) = track {
			self.track = Some(track.id.clone());
		}

		match hit {
			Some((id, edge, start, locked)) => {
				self.selected = Some(id.clone());

				if !locked {
					let from = edge.map_or(start, |(_, position)| position);
					self.drag = Some(Drag {
						id,
						edge: edge.map(|(name, _)| name),
						pressed: x,
						to: from,
						from,
						moved: false,
					});
				}
			}
			None => self.selected = None,
		}

		self.sync_rack(window, cx);
		cx.notify();
	}

	pub(super) fn drag_to(&mut self, event: &MouseMoveEvent, window: &mut Window, cx: &mut Context<Self>) {
		if self.drag.is_none() {
			return;
		}

		if event.pressed_button != Some(MouseButton::Left) {
			self.drop_drag(window, cx);
			return;
		}

		let x = self.local_x(event.position);
		let scale = self.pixels_per_sample();
		let Some(drag) = &mut self.drag else { return };
		let delta = x - drag.pressed;
		drag.moved |= delta.abs() > 3.;
		drag.to = (drag.from + (f64::from(delta) / scale).round() as i64).max(0);
		cx.notify();
	}

	pub(super) fn drop_drag(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(drag) = self.drag.take() else { return };

		if let Some((op, args)) = drop_command(&drag) {
			self.op(op, args, window, cx);
		}

		cx.notify();
	}

	fn track_header(&self, index: usize, track: &Track, cx: &mut Context<Self>) -> impl IntoElement + use<> {
		let p = palette(cx);
		let id = track.id.clone();
		let selected = self.track.as_deref() == Some(id.as_str());
		let toggle = |key: &'static str, on: bool, op: &'static str, field: &'static str, cx: &mut Context<Self>| {
			let id = id.clone();

			Button::new((key, index))
				.xsmall()
				.outline()
				.selected(on)
				.on_click(cx.listener(move |editor, _, window, cx| {
					cx.stop_propagation();
					let mut args = json!({"track_id": id});
					args[field] = (!on).into();
					editor.op(op, args, window, cx);
				}))
		};
		let mute = toggle("mute", track.mute, "track.mute", "mute", cx)
			.label("M")
			.tooltip("Mute");
		let solo = toggle("solo", track.solo, "track.solo", "solo", cx)
			.label("S")
			.tooltip("Solo");
		let lock = toggle("lock", track.locked, "track.update", "locked", cx)
			.icon(if track.locked {
				IconName::Lock
			} else {
				IconName::LockOpen
			})
			.tooltip("Lock");
		let gain = track.gain_db;
		let louder = |key: &'static str, icon, by: f64, cx: &mut Context<Self>| {
			let id = id.clone();

			Button::new((key, index))
				.xsmall()
				.ghost()
				.icon(icon)
				.on_click(cx.listener(move |editor, _, window, cx| {
					let gain = (gain + by).clamp(-60., 24.);
					editor.op("track.update", json!({"track_id": id, "gain_db": gain}), window, cx);
				}))
		};
		let channels = self.sound.as_ref().and_then(|sound| {
			let clip = track.clips.first()?;

			sound.document.assets.get(&clip.asset).map(|asset| asset.channels)
		});
		let layout = match channels {
			Some(1) => "Mono",
			Some(2) => "Stereo",
			_ => "No sound",
		};
		let target = id.clone();
		let remove = id.clone();

		v_flex()
			.id(("track-header", index))
			.h(px(ROW_HEIGHT))
			.px_3()
			.py_1()
			.gap_1()
			.justify_center()
			.border_b_1()
			.border_color(p.border)
			.bg(if selected { p.selected } else { p.surface })
			.cursor_pointer()
			.child(
				h_flex()
					.justify_between()
					.child(div().font_semibold().truncate().child(track.name.clone()))
					.child(
						Button::new(("remove-track", index))
							.xsmall()
							.ghost()
							.icon(IconName::X)
							.tooltip("Remove the track and its clips")
							.on_click(cx.listener(move |editor, _, window, cx| {
								cx.stop_propagation();
								editor.op("track.remove", json!({ "track_id": remove }), window, cx);
							})),
					),
			)
			.child(muted(format!("{layout} · {}", track.kind), cx))
			.child(h_flex().gap_1().child(mute).child(solo).child(lock))
			.child(
				h_flex()
					.gap_1()
					.child(louder("quieter", IconName::Minus, -1., cx))
					.child(muted(format!("{gain:+.0} dB"), cx))
					.child(louder("louder", IconName::Plus, 1., cx)),
			)
			.on_click(cx.listener(move |editor, _, window, cx| {
				editor.track = Some(target.clone());
				editor.selected = None;
				editor.sync_rack(window, cx);
				cx.notify();
			}))
	}

	/// The copy goes after the last clip of the track: the core refuses one that overlaps its source.
	fn duplicate(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let start = self
			.sound
			.as_ref()
			.zip(self.selected.as_ref())
			.and_then(|(sound, id)| sound.document.clip(id))
			.and_then(|(track, _)| track.clips.iter().map(Clip::end).max());

		if let Some(start) = start {
			self.clip_op("clip.duplicate", json!({ "start": start }), window, cx);
		}
	}

	fn add_marker(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let typed = self.marker_name.read(cx).value().trim().to_owned();
		let name = if typed.is_empty() { "Chapter".to_owned() } else { typed };
		let at = self.cursor;

		self.op(
			"marker.add",
			json!({"at": at, "name": name, "chapter": true}),
			window,
			cx,
		);
		self.marker_name.update(cx, |input, cx| input.set_value("", window, cx));
	}

	fn toolbar(&self, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let entity = cx.entity();
		let add_track = Button::new("add-track")
			.small()
			.outline()
			.icon(IconName::Plus)
			.label("Track")
			.dropdown_menu(move |mut menu, _, _| {
				for (kind, name) in [
					("voice", "Voice"),
					("music", "Music"),
					("sfx", "Effects"),
					("bus", "Bus"),
				] {
					let entity = entity.clone();
					menu = menu.item(PopupMenuItem::new(name).on_click(move |_, window, cx| {
						entity.update(cx, |editor, cx| {
							editor.op("track.add", json!({"kind": kind, "name": name}), window, cx);
						});
					}));
				}

				menu
			});
		let clip = self.selected.is_some();
		let action = |id: &'static str, icon, label: &'static str, enabled: bool| {
			Button::new(id)
				.small()
				.ghost()
				.icon(icon)
				.tooltip(label)
				.disabled(!enabled)
		};

		h_flex()
			.w_full()
			.px_3()
			.py_1()
			.gap_2()
			.justify_between()
			.border_b_1()
			.border_color(p.border)
			.child(
				h_flex()
					.gap_1()
					.child(add_track)
					.child(
						Button::new("import")
							.small()
							.outline()
							.icon(IconName::FilePlus)
							.label("Import sound")
							.tooltip("Onto the selected track, or a new one when a clip is selected")
							.on_click(cx.listener(|editor, _, window, cx| editor.import(window, cx))),
					)
					.child(
						action(
							"split",
							IconName::Scissors,
							"Split at the cursor (S)",
							self.split_target().is_some(),
						)
						.on_click(cx.listener(|editor, _, window, cx| editor.split(window, cx))),
					)
					.child(
						action("duplicate", IconName::Copy, "Duplicate the clip", clip).on_click(
							cx.listener(|editor, _, window, cx| {
								editor.clip_op("clip.duplicate", json!({}), window, cx)
							}),
						),
					)
					.child(
						action("delete", IconName::Trash, "Delete the clip (Del)", clip).on_click(
							cx.listener(|editor, _, window, cx| editor.clip_op("clip.delete", json!({}), window, cx)),
						),
					)
					.child(
						action(
							"ripple",
							IconName::ListCollapse,
							"Delete and close the gap (Shift+Del)",
							clip,
						)
						.on_click(cx.listener(|editor, _, window, cx| editor.duplicate(window, cx))),
					)
					.child(
						action("delete", IconName::Trash, "Delete the clip (Del)", clip).on_click(
							cx.listener(|editor, _, window, cx| editor.clip_op("clip.delete", json!({}), window, cx)),
						),
					)
					.child(
						action(
							"ripple",
							IconName::ListCollapse,
							"Delete and close the gap (Shift+Del)",
							clip,
						)
						.on_click(cx.listener(|editor, _, window, cx| {
							editor.clip_op("clip.delete", json!({"ripple": true}), window, cx);
						})),
					),
			)
			.child(
				h_flex()
					.gap_1()
					.child(div().w(px(150.)).child(Input::new(&self.marker_name).small()))
					.child(
						Button::new("marker")
							.small()
							.outline()
							.icon(IconName::Flag)
							.label("Add marker")
							.on_click(cx.listener(|editor, _, window, cx| editor.add_marker(window, cx))),
					),
			)
	}

	pub(super) fn tracks_area(&self, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let Some(sound) = &self.sound else { return div() };
		let document = &sound.document;
		let scale = self.pixels_per_sample();
		let at = |sample: i64| px(PADDING + (sample as f64 * scale) as f32);
		let span = |samples: i64| px((samples as f64 * scale).max(2.) as f32);
		let origin = self.origin.clone();
		let measured = self.width.clone();
		let entity = cx.entity_id();
		let height = MARKER_HEIGHT + document.tracks.len() as f32 * ROW_HEIGHT;

		let clips = document.tracks.iter().enumerate().flat_map(|(row, track)| {
			let color = match track.kind.as_str() {
				"voice" => p.agent,
				"music" => p.accent,
				_ => p.muted,
			};

			track.clips.iter().map(move |clip| (row, clip, color))
		});
		let blocks = clips.map(|(row, clip, color): (usize, &Clip, Hsla)| {
			let (mut start, mut length) = (clip.start, clip.length);

			if let Some(drag) = self.drag.as_ref().filter(|d| d.id == clip.id && d.moved) {
				match drag.edge {
					None => start = drag.to,
					Some("start") => {
						start = drag.to.min(clip.end() - 1);
						length = clip.end() - start;
					}
					Some(_) => length = (drag.to - clip.start).max(1),
				}
			}

			let selected = self.selected.as_deref() == Some(clip.id.as_str());
			let width = f32::from(span(length));
			let bars = self
				.peaks
				.get(&clip.id)
				.map_or_else(Vec::new, |(_, peaks)| peaks.bars((width / 6.).max(1.) as usize));

			div()
				.absolute()
				.left(at(start))
				.top(px(MARKER_HEIGHT + row as f32 * ROW_HEIGHT + 8.))
				.w(span(length))
				.h(px(ROW_HEIGHT - 16.))
				.rounded(px(6.))
				.border_1()
				.border_color(if selected { p.accent } else { p.border })
				.bg(if selected { p.selected } else { p.surface })
				.overflow_hidden()
				.child(waveform(bars, color))
		});
		let markers = document.markers.iter().enumerate().map(|(index, marker)| {
			let sample = marker.at;
			let remove = marker.id.clone();

			h_flex()
				.absolute()
				.left(at(marker.at))
				.top(px(5.))
				.gap_1()
				.child(
					div()
						.id(("marker", index))
						.cursor_pointer()
						.child(badge(
							Tone::Accent,
							format!("{} {}", clock(document.seconds(marker.at)), marker.name),
							cx,
						))
						.on_mouse_down(
							MouseButton::Left,
							cx.listener(move |editor, _, _, cx| {
								cx.stop_propagation();
								editor.cursor = sample;
								cx.notify();
							}),
						),
				)
				.child(
					Button::new(("unmark", index))
						.xsmall()
						.ghost()
						.icon(IconName::X)
						.tooltip("Remove the marker")
						.on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
						.on_click(cx.listener(move |editor, _, window, cx| {
							editor.op("marker.remove", json!({ "marker_id": remove }), window, cx);
						})),
				)
		});
		let lanes = div()
			.relative()
			.flex_1()
			.min_w_0()
			.h(px(height.max(200.)))
			.overflow_hidden()
			.on_mouse_down(MouseButton::Left, cx.listener(Self::press))
			.child(
				canvas(
					move |bounds, _, cx| {
						origin.set(bounds.origin);
						let width = f32::from(bounds.size.width);

						if (measured.get() - width).abs() > 0.5 {
							measured.set(width);
							cx.notify(entity);
						}
					},
					|_, _, _, _| {},
				)
				.absolute()
				.size_full(),
			)
			.children((0..document.tracks.len()).map(|row| {
				div()
					.absolute()
					.left_0()
					.top(px(MARKER_HEIGHT + row as f32 * ROW_HEIGHT))
					.w_full()
					.h(px(ROW_HEIGHT))
					.border_b_1()
					.border_color(p.border)
			}))
			.children(blocks)
			.children(markers)
			.child(
				div()
					.absolute()
					.left(at(self.cursor))
					.top_0()
					.w(px(1.))
					.h_full()
					.bg(p.text),
			);
		let headers = v_flex()
			.w(px(HEADER_WIDTH))
			.flex_shrink_0()
			.border_r_1()
			.border_color(p.border)
			.child(
				div()
					.h(px(MARKER_HEIGHT))
					.px_3()
					.py_1()
					.border_b_1()
					.border_color(p.border)
					.child(muted("Chapters & Markers", cx)),
			)
			.children(
				document
					.tracks
					.iter()
					.enumerate()
					.map(|(index, track)| self.track_header(index, track, cx)),
			);

		v_flex().flex_1().min_h_0().w_full().child(self.toolbar(cx)).child(
			div()
				.id("sound-tracks")
				.flex_1()
				.min_h_0()
				.overflow_y_scroll()
				.child(h_flex().items_start().w_full().child(headers).child(lanes))
				.when(document.tracks.is_empty(), |this| {
					this.child(div().p_4().child(muted("No tracks yet. Import a sound to start.", cx)))
				}),
		)
	}

	/// Loudness of the mix and its spectrum at the cursor, as the server measured them.
	pub(super) fn monitor(&self, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let Some(sound) = &self.sound else { return div() };
		let seconds = sound.document.seconds(self.cursor);
		let shell = v_flex()
			.flex_shrink_0()
			.w_full()
			.p_3()
			.gap_2()
			.border_t_1()
			.border_color(p.border)
			.bg(p.surface);
		let Some((revision, measure)) = &self.measure else {
			return shell
				.child(section_title("Loudness & Spectrum Monitor"))
				.child(muted("Nothing measured yet.", cx));
		};
		let point = measure.at(seconds);
		let loudness = &measure.loudness;
		let spectrum: Vec<f32> = point.map_or_else(Vec::new, |point| {
			point
				.spectrum
				.iter()
				// -100 dB and below is the floor of the drawing.
				.map(|db| ((db + 100.) / 100.).clamp(0., 1.) as f32)
				.collect()
		});
		let stale = *revision != sound.revision;

		shell
			.child(
				h_flex()
					.gap_2()
					.flex_wrap()
					.justify_between()
					.child(section_title("Loudness & Spectrum Monitor").font_semibold())
					.child(
						h_flex()
							.gap_2()
							.child(badge(
								Tone::Success,
								format!("Integrated: {}", decibels(loudness.integrated_lufs, "LUFS")),
								cx,
							))
							.child(badge(
								Tone::Neutral,
								format!(
									"Short-term at cursor: {}",
									decibels(point.and_then(|point| point.short_term), "LUFS")
								),
								cx,
							))
							.child(badge(Tone::Neutral, format!("Range: {:.1} LU", loudness.lra), cx))
							.child(badge(
								Tone::Agent,
								format!("Noise floor: {:.0} dB", loudness.noise_floor_dbfs),
								cx,
							))
							.when(stale, |this| this.child(badge(Tone::Warning, "Measuring…", cx))),
					),
			)
			.child(
				div()
					.h(px(110.))
					.p_2()
					.rounded(px(8.))
					.border_1()
					.border_color(p.border)
					.bg(p.sunken)
					.child(waveform_bottom(spectrum, p.accent)),
			)
	}
}

/// Bars that stand on the floor of the box.
fn waveform_bottom(bars: Vec<f32>, color: Hsla) -> impl IntoElement {
	canvas(
		|_, _, _| {},
		move |bounds, _, window, _| {
			let count = bars.len().max(1) as f32;
			let step = f32::from(bounds.size.width) / count;
			let height = f32::from(bounds.size.height);

			for (index, level) in bars.iter().enumerate() {
				let bar = (level * height).max(1.);
				let origin = point(
					bounds.origin.x + px(index as f32 * step),
					bounds.origin.y + px(height - bar),
				);
				window.paint_quad(fill(Bounds::new(origin, size(px((step - 3.).max(1.)), px(bar))), color));
			}
		},
	)
	.size_full()
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn asks_for_a_move_or_a_trim_only_when_dragged() {
		let drag = |edge, moved, to| Drag {
			id: "c".to_owned(),
			edge,
			pressed: 0.,
			to,
			from: 100,
			moved,
		};

		assert_eq!(drop_command(&drag(None, false, 200)), None);
		assert_eq!(drop_command(&drag(None, true, 100)), None);
		assert_eq!(
			drop_command(&drag(None, true, 200)),
			Some(("clip.move", json!({"clip_id": "c", "start": 200})))
		);
		assert_eq!(
			drop_command(&drag(Some("end"), true, 50)),
			Some(("clip.trim", json!({"clip_id": "c", "edge": "end", "to": 50})))
		);
	}
}
