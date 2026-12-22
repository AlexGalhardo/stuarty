//! The multi-track timeline: ruler, playhead, items to select, move, trim and split. The pointer only chooses what
//! to ask for; the server computes every result and the timeline is redrawn from its answer.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::slider::Slider;
use gpui_kit::component::{Disableable, Selectable, Sizable, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Div, MouseButton, MouseDownEvent, MouseMoveEvent, Window, canvas, div, point, px};
use serde_json::json;

use super::editor::Editor;
use super::model::{Document, Edge, Hit, Item, ROW_HEIGHT, RULER_HEIGHT, Track, hit, ruler_step, snap, snap_move};
use super::shared::format::clock;
use super::shared::widgets::divider;
use crate::theme::{Palette, palette};
use crate::ui::{mono, muted};

pub const HEIGHT: f32 = 262.;
const HEADER_WIDTH: f32 = 164.;
/// How close, in pixels, an edge has to come to a snap point.
const SNAP_PIXELS: f32 = 8.;
/// Below this a press and release is a click, not a drag.
const CLICK_PIXELS: f32 = 3.;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Tool {
	Select,
	Blade,
}

#[derive(Debug, Clone, PartialEq)]
pub enum Drag {
	Scrub,
	Move {
		id: String,
		/// Frames between the start of the item and where it was grabbed.
		grab: i64,
		pressed: f32,
		start: i64,
		track: String,
		moved: bool,
	},
	Trim {
		id: String,
		edge: Edge,
		pressed: f32,
		to: i64,
		moved: bool,
	},
}

impl Editor {
	fn pixels_per_frame(&self, cx: &Context<Self>) -> f32 {
		let second = self.zoom.read(cx).value().start();
		let fps = self.document().map_or(30., Document::fps) as f32;

		second / fps
	}

	/// The pointer in the coordinates of the timeline content, which scrolls.
	fn local(&self, position: gpui_kit::Point<gpui_kit::Pixels>) -> (f32, f32) {
		let origin = self.origin.get();

		(f32::from(position.x - origin.x), f32::from(position.y - origin.y))
	}

	/// The frame the person means, pulled to a snap point when snapping is on.
	fn pointed(&self, x: f32, pixels_per_frame: f32) -> i64 {
		let frame = ((x / pixels_per_frame).round() as i64).max(0);
		let points = self.project.as_ref().map_or(&[][..], |project| &project.snaps);

		if self.snapping {
			snap(frame, points, reach(pixels_per_frame)).unwrap_or(frame)
		} else {
			frame
		}
	}

	pub(super) fn follow_playhead(&self) {
		let width = f32::from(self.scroll.bounds().size.width);
		let offset = -f32::from(self.scroll.offset().x);
		let Some(document) = self.document() else { return };
		// The slider is not read here: the content width over the length gives the same scale.
		let content = width + f32::from(self.scroll.max_offset().x);
		let x = self.playhead as f32 / document.length().max(1) as f32 * content;

		if width > 0. && (x < offset || x > offset + width) {
			self.scroll
				.set_offset(point(px(-x.min(content - width).max(0.)), self.scroll.offset().y));
		}
	}

	fn press(&mut self, event: &MouseDownEvent, window: &mut Window, cx: &mut Context<Self>) {
		window.focus(&self.focus, cx);
		let ppf = self.pixels_per_frame(cx);
		let (x, y) = self.local(event.position);
		let Some(document) = self.document() else { return };

		match hit(document, x, y, ppf) {
			Hit::Ruler => {
				self.drag = Some(Drag::Scrub);
				self.seek(self.pointed(x, ppf), window, cx);
			}
			Hit::Lane => {
				self.drag = Some(Drag::Scrub);
				self.select(None, window, cx);
				self.seek(self.pointed(x, ppf), window, cx);
			}
			Hit::Item(id) if self.tool == Tool::Blade => {
				let at = format!("{}f", self.pointed(x, ppf));
				self.op("item.split", json!({"item_id": id, "at": at}), window, cx);
			}
			Hit::Item(id) => {
				let Some(item) = document.items.get(&id) else { return };
				self.drag = Some(Drag::Move {
					grab: (x / ppf).round() as i64 - item.start,
					pressed: x,
					start: item.start,
					track: item.track.clone(),
					moved: false,
					id: id.clone(),
				});
				self.select(Some(id), window, cx);
			}
			Hit::Edge(id, edge) => {
				let Some(item) = document.items.get(&id) else { return };
				self.drag = Some(Drag::Trim {
					to: if edge == Edge::Start { item.start } else { item.end() },
					pressed: x,
					moved: false,
					edge,
					id: id.clone(),
				});
				self.select(Some(id), window, cx);
			}
		}

		cx.notify();
	}

	pub(super) fn drag_to(&mut self, event: &MouseMoveEvent, window: &mut Window, cx: &mut Context<Self>) {
		if self.drag.is_none() {
			return;
		}

		// The button was released where no event reached us.
		if event.pressed_button != Some(MouseButton::Left) {
			self.drop_drag(window, cx);
			return;
		}

		let ppf = self.pixels_per_frame(cx);
		let (x, y) = self.local(event.position);
		let free = ((x / ppf).round() as i64).max(0);
		let pointed = self.pointed(x, ppf);
		let snapping = self.snapping;
		let Some(project) = &self.project else { return };
		let document = &project.document;

		match &mut self.drag {
			Some(Drag::Scrub) => {
				self.seek(pointed, window, cx);
				return;
			}
			Some(Drag::Move {
				id,
				grab,
				pressed,
				start,
				track,
				moved,
			}) => {
				let Some(item) = document.items.get(id) else { return };
				*moved |= (x - *pressed).abs() > CLICK_PIXELS;
				let wanted = (free - *grab).max(0);
				*start = if snapping {
					// Its own edges are not targets.
					let others: Vec<i64> = project
						.snaps
						.iter()
						.copied()
						.filter(|point| *point != item.start && *point != item.end())
						.collect();
					snap_move(wanted, item.duration, &others, reach(ppf))
				} else {
					wanted
				};

				if let Some(under) = track_at(document, y)
					&& under.is_visual() == item.is_visual()
					&& !under.locked
				{
					if *track != under.id {
						*moved = true;
					}

					*track = under.id.clone();
				}
			}
			Some(Drag::Trim { pressed, to, moved, .. }) => {
				*moved |= (x - *pressed).abs() > CLICK_PIXELS;
				*to = pointed;
			}
			None => return,
		}

		cx.notify();
	}

	pub(super) fn drop_drag(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(drag) = self.drag.take() else { return };

		if let Some((op, args)) = self.document().and_then(|document| drop_command(document, &drag)) {
			self.op(op, args, window, cx);
		}

		cx.notify();
	}

	pub(super) fn timeline_panel(&self, cx: &mut Context<Self>) -> impl IntoElement + use<> {
		let p = palette(cx);

		v_flex()
			.h(px(HEIGHT))
			.flex_shrink_0()
			.w_full()
			.bg(p.sunken)
			.border_t_1()
			.border_color(p.border)
			.child(self.timeline_toolbar(cx))
			.child(divider(cx))
			.child(
				div().id("tracks").flex_1().min_h_0().overflow_y_scroll().child(
					h_flex()
						.w_full()
						.items_start()
						.child(self.headers(cx))
						.child(self.lanes(cx)),
				),
			)
	}

	fn timeline_toolbar(&self, cx: &mut Context<Self>) -> Div {
		let time = self.document().map_or(0., |document| document.seconds(self.playhead));
		let split = self.split_target();
		let magnet = self.magnet_track();
		let tool =
			|id: &'static str, label: &'static str, icon, tool: Tool, cx: &mut Context<Self>| {
				let button = Button::new(id).small().icon(icon).label(label).on_click(cx.listener(
					move |editor, _, window, cx| {
						editor.tool = tool;
						window.focus(&editor.focus, cx);
						cx.notify();
					},
				));

				if self.tool == tool {
					button.primary()
				} else {
					button.outline()
				}
			};

		h_flex()
			.h(px(36.))
			.px_3()
			.gap_2()
			.justify_between()
			.child(
				h_flex()
					.gap_2()
					.child(tool("select", "Select", IconName::MousePointer2, Tool::Select, cx))
					.child(tool("blade", "Blade", IconName::Scissors, Tool::Blade, cx))
					.child(
						Button::new("split")
							.small()
							.ghost()
							.label("Split")
							.tooltip("Cut at the playhead (S)")
							.disabled(split.is_none())
							.on_click(cx.listener(|editor, _, window, cx| editor.split(window, cx))),
					)
					.child(
						Button::new("delete")
							.small()
							.ghost()
							.icon(IconName::Trash)
							.tooltip("Delete (Del; Shift+Del closes the gap)")
							.disabled(self.selected.is_none())
							.on_click(cx.listener(|editor, _, window, cx| editor.delete_selected(false, window, cx))),
					)
					.child(
						Button::new("add-caption")
							.small()
							.outline()
							.icon(IconName::Captions)
							.label("Add caption")
							.on_click(cx.listener(|editor, _, window, cx| editor.add_caption(window, cx))),
					)
					.child(mono(clock(time))),
			)
			.child(
				h_flex()
					.gap_2()
					.child(
						Button::new("snap")
							.small()
							.outline()
							.icon(IconName::Magnet)
							.label("Snap")
							.selected(self.snapping)
							.on_click(cx.listener(|editor, _, _, cx| {
								editor.snapping = !editor.snapping;
								cx.notify();
							})),
					)
					.children(magnet.map(|(id, on)| {
						Button::new("magnet")
							.small()
							.outline()
							.label("Magnet")
							.tooltip("Keep the items of the track packed, with no gaps")
							.selected(on)
							.on_click(cx.listener(move |editor, _, window, cx| {
								editor.op("track.update", json!({"track_id": id, "magnet": !on}), window, cx);
							}))
					}))
					.child(div().w(px(130.)).child(Slider::new(&self.zoom)))
					.child(
						Button::new("fit")
							.small()
							.outline()
							.label("Fit")
							.on_click(cx.listener(|editor, _, window, cx| editor.fit(window, cx))),
					),
			)
	}

	/// The track the magnet button speaks of: the one of the selection, else the lowest visual track with items.
	fn magnet_track(&self) -> Option<(String, bool)> {
		let document = self.document()?;
		let id = self.selected_item().map(|item| item.track.clone()).or_else(|| {
			document
				.ordered_tracks()
				.into_iter()
				.rev()
				.find(|track| track.is_visual() && document.items_of(&track.id).next().is_some())
				.map(|track| track.id.clone())
		})?;

		document.tracks.get(&id).map(|track| (id.clone(), track.magnet))
	}

	fn fit(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let width = f32::from(self.scroll.bounds().size.width);
		let Some(seconds) = self.document().map(|document| document.seconds(document.length())) else {
			return;
		};

		if seconds > 0. && width > 0. {
			let value = (width * 0.96 / seconds as f32).clamp(4., 200.);
			self.zoom.update(cx, |zoom, cx| zoom.set_value(value, window, cx));
			self.scroll.set_offset(point(px(0.), px(0.)));
			cx.notify();
		}
	}

	fn headers(&self, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let Some(document) = self.document() else { return div() };
		let tracks = document.ordered_tracks();

		v_flex()
			.w(px(HEADER_WIDTH))
			.flex_shrink_0()
			.border_r_1()
			.border_color(p.border)
			.child(div().h(px(RULER_HEIGHT)).px_2().child(muted(
				format!("{} fps · {} tracks", document.fps().round(), tracks.len()),
				cx,
			)))
			.children(tracks.into_iter().enumerate().map(|(index, track)| {
				let id = track.id.clone();
				let has_captions = document.items_of(&track.id).any(|item| item.kind == "caption");
				let icon = match (track.is_visual(), has_captions) {
					(true, true) => IconName::Captions,
					(true, false) => IconName::Film,
					(false, _) => IconName::Music,
				};
				let name = if track.name.is_empty() {
					if track.is_visual() { "Visual" } else { "Audio" }.to_owned()
				} else {
					track.name.clone()
				};
				let toggle =
					|key: &'static str, icon, tooltip, field: &'static str, on: bool, cx: &mut Context<Self>| {
						let id = id.clone();

						Button::new((key, index))
							.ghost()
							.xsmall()
							.icon(icon)
							.tooltip(tooltip)
							.on_click(cx.listener(move |editor, _, window, cx| {
								let mut args = json!({"track_id": id});
								args[field] = (!on).into();
								editor.op("track.update", args, window, cx);
							}))
					};
				let eye = track.is_visual().then(|| {
					let icon = if track.hidden { IconName::EyeOff } else { IconName::Eye };
					toggle("eye", icon, "Show or hide the picture", "hidden", track.hidden, cx)
				});
				let speaker = if track.muted {
					IconName::VolumeX
				} else {
					IconName::Volume2
				};
				let speaker = toggle("mute", speaker, "Mute or unmute", "muted", track.muted, cx);

				h_flex()
					.h(px(ROW_HEIGHT))
					.px_2()
					.gap_1()
					.justify_between()
					.border_t_1()
					.border_color(p.border)
					.bg(p.surface)
					.child(
						h_flex()
							.gap_2()
							.min_w_0()
							.child(gpui_kit::component::Icon::new(icon).size_3p5())
							.child(div().truncate().child(name)),
					)
					.child(h_flex().children(eye).child(speaker))
			}))
	}

	fn lanes(&self, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let Some(document) = self.document() else { return div() };
		let ppf = self.pixels_per_frame(cx);
		let second = ppf * document.fps() as f32;
		let tracks = document.ordered_tracks();
		let visible = f32::from(self.scroll.bounds().size.width).max(900.);
		let width = (document.length() as f32 * ppf + 120.).max(visible);
		let height = RULER_HEIGHT + tracks.len() as f32 * ROW_HEIGHT;
		let step = ruler_step(second);
		let labels = (width / (second * step as f32)).ceil() as u32;
		let origin = self.origin.clone();
		let row_of = |track: &str| tracks.iter().position(|t| t.id == track);
		let block = |item: &Item, start: i64, duration: i64, track: &str, ghost: bool| {
			let row = row_of(track)?;
			let selected = self.selected.as_deref() == Some(item.id.as_str());
			let name = tracks.get(row).map_or("", |track| track.name.as_str());
			let color = item_color(item, name, &p);

			Some(
				h_flex()
					.absolute()
					.left(px(start as f32 * ppf))
					.top(px(RULER_HEIGHT + row as f32 * ROW_HEIGHT + 4.))
					.w(px((duration as f32 * ppf - 2.).max(3.)))
					.h(px(ROW_HEIGHT - 8.))
					.px_2()
					.overflow_hidden()
					.rounded(px(5.))
					.border_2()
					.border_color(if selected { p.text } else { color })
					.bg(if ghost { color.opacity(0.55) } else { color })
					.text_color(gpui_kit::white())
					.text_size(px(12.))
					.whitespace_nowrap()
					.child(describe(document, item)),
			)
		};
		let dragged = match &self.drag {
			Some(Drag::Move {
				id,
				start,
				track,
				moved: true,
				..
			}) => document
				.items
				.get(id)
				.and_then(|item| block(item, *start, item.duration, track, true)),
			Some(Drag::Trim {
				id,
				edge,
				to,
				moved: true,
				..
			}) => document.items.get(id).and_then(|item| {
				let (start, end) = match edge {
					Edge::Start => (*to, item.end()),
					Edge::End => (item.start, *to),
				};

				block(item, start, (end - start).max(1), &item.track, true)
			}),
			_ => None,
		};

		let content = div()
			.relative()
			.w(px(width))
			.h(px(height))
			.on_mouse_down(MouseButton::Left, cx.listener(Self::press))
			.child(
				canvas(move |bounds, _, _| origin.set(bounds.origin), |_, _, _, _| {})
					.absolute()
					.size_full(),
			)
			.children((0..tracks.len()).map(|row| {
				div()
					.absolute()
					.left_0()
					.top(px(RULER_HEIGHT + row as f32 * ROW_HEIGHT))
					.w(px(width))
					.h(px(ROW_HEIGHT))
					.border_t_1()
					.border_color(p.border)
			}))
			.children((0..labels).map(|index| {
				let seconds = index * step;

				div()
					.absolute()
					.left(px(seconds as f32 * second + 3.))
					.top(px(4.))
					.text_size(px(10.))
					.text_color(p.muted)
					.font_family(crate::theme::MONO)
					.child(format!("{}:{:02}", seconds / 60, seconds % 60))
			}))
			.children(
				document
					.items
					.values()
					.filter_map(|item| block(item, item.start, item.duration, &item.track, false)),
			)
			.children(dragged)
			.child(
				div()
					.absolute()
					.left(px(self.playhead as f32 * ppf))
					.top_0()
					.w(px(2.))
					.h(px(height))
					.bg(p.text),
			);

		div().flex_1().min_w_0().child(
			div()
				.id("lanes")
				.w_full()
				.overflow_x_scroll()
				.track_scroll(&self.scroll)
				.child(content),
		)
	}
}

fn reach(pixels_per_frame: f32) -> i64 {
	(SNAP_PIXELS / pixels_per_frame).round() as i64
}

fn track_at(document: &Document, y: f32) -> Option<&Track> {
	let row = (y - RULER_HEIGHT) / ROW_HEIGHT;

	(row >= 0.)
		.then(|| document.ordered_tracks().get(row as usize).copied())
		.flatten()
}

/// The command a finished drag asks for; nothing for a click or a drag back to where it began.
fn drop_command(document: &Document, drag: &Drag) -> Option<(&'static str, serde_json::Value)> {
	match drag {
		Drag::Scrub => None,
		Drag::Move {
			id,
			start,
			track,
			moved,
			..
		} => {
			let item = document.items.get(id)?;

			if !moved || (*start == item.start && *track == item.track) {
				return None;
			}

			let mut args = json!({"item_id": id, "start": format!("{start}f")});

			if *track != item.track {
				args["track_id"] = track.as_str().into();
			}

			Some(("item.move", args))
		}
		Drag::Trim {
			id, edge, to, moved, ..
		} => {
			let item = document.items.get(id)?;
			let from = if *edge == Edge::Start { item.start } else { item.end() };

			(*moved && *to != from).then(|| {
				(
					"item.trim",
					json!({"item_id": id, "edge": edge.name(), "to": format!("{to}f")}),
				)
			})
		}
	}
}

fn item_color(item: &Item, track: &str, p: &Palette) -> gpui_kit::Hsla {
	match item.kind.as_str() {
		"caption" => p.track_caption,
		"audio" if track.to_lowercase().contains("music") => p.warning,
		"audio" => p.track_audio,
		"clip" | "composition" => p.track_video,
		_ => p.accent,
	}
}

fn describe(document: &Document, item: &Item) -> String {
	let label = document.label(item);

	match item.volume {
		Some(volume) if item.kind == "audio" && (volume - 1.).abs() > f64::EPSILON => {
			format!("{label} · vol {:.0}%", volume * 100.)
		}
		_ => label,
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	fn document() -> Document {
		serde_json::from_value(json!({
			"items": {"a": {"id": "a", "type": "clip", "track": "t", "start": 30, "duration": 60}},
		}))
		.unwrap_or_default()
	}

	#[test]
	fn a_click_asks_for_nothing() {
		let drag = Drag::Move {
			id: "a".to_owned(),
			grab: 0,
			pressed: 0.,
			start: 30,
			track: "t".to_owned(),
			moved: false,
		};

		assert_eq!(drop_command(&document(), &drag), None);
	}

	#[test]
	fn a_drag_asks_for_a_move_or_a_trim() {
		let moved = Drag::Move {
			id: "a".to_owned(),
			grab: 0,
			pressed: 0.,
			start: 90,
			track: "other".to_owned(),
			moved: true,
		};
		let trimmed = Drag::Trim {
			id: "a".to_owned(),
			edge: Edge::End,
			pressed: 0.,
			to: 60,
			moved: true,
		};

		assert_eq!(
			drop_command(&document(), &moved),
			Some((
				"item.move",
				json!({"item_id": "a", "start": "90f", "track_id": "other"})
			))
		);
		assert_eq!(
			drop_command(&document(), &trimmed),
			Some(("item.trim", json!({"item_id": "a", "edge": "end", "to": "60f"})))
		);
	}
}
