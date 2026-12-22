//! The canvas: the picture the server renders, the selection with its handles, smart guides and zoom.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::{Selectable, Sizable, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Div, MouseButton, MouseDownEvent, MouseMoveEvent, Window, canvas, div, px};
use serde_json::json;

use super::editor::Editor;
use super::model::{Corner, Frame, guide};
use crate::screens::video::shared::images::fitted;
use crate::screens::video::shared::session::Change;
use crate::theme::palette;
use crate::ui::{Tone, badge, mono};

const HANDLE: f32 = 9.;
/// Space kept around a fitted canvas.
const MARGIN: f32 = 48.;
/// How close, in screen pixels, a guide catches.
const REACH: f64 = 6.;

#[derive(Debug, Clone, PartialEq)]
pub struct Drag {
	id: String,
	corner: Option<Corner>,
	pressed: (f64, f64),
	from: Frame,
	/// Where the box is now; `None` until the pointer moved enough to mean it.
	pub now: Option<Frame>,
	guides: (Option<f64>, Option<f64>),
}

/// The command a finished drag asks for.
fn drop_command(drag: &Drag) -> Option<serde_json::Value> {
	let now = drag.now.filter(|now| *now != drag.from)?;
	let round = |value: f64| value.round() as i64;
	let mut args = json!({"layer_id": drag.id, "x": round(now.x), "y": round(now.y)});

	if drag.corner.is_some() {
		args["w"] = round(now.w).max(1).into();
		args["h"] = round(now.h).max(1).into();
	}

	Some(args)
}

impl Editor {
	/// Screen pixels for one pixel of the canvas.
	fn scale(&self) -> f32 {
		let Some(document) = &self.document else { return 1. };

		match self.zoom {
			Some(percent) => percent as f32 / 100.,
			None => {
				let (width, height) = self.space.get();
				let size = (document.width as f32, document.height as f32);
				let (fit, _) = fitted(((width - MARGIN).max(0.), (height - MARGIN * 2.).max(0.)), size);

				fit / size.0.max(1.)
			}
		}
	}

	/// The pointer in the pixels of the canvas.
	fn local(&self, position: gpui_kit::Point<gpui_kit::Pixels>) -> (f64, f64) {
		let origin = self.origin.get();
		let scale = f64::from(self.scale().max(0.001));

		(
			f64::from(f32::from(position.x - origin.x)) / scale,
			f64::from(f32::from(position.y - origin.y)) / scale,
		)
	}

	fn press(&mut self, event: &MouseDownEvent, window: &mut Window, cx: &mut Context<Self>) {
		window.focus(&self.focus, cx);
		let (x, y) = self.local(event.position);
		let reach = f64::from(HANDLE) / f64::from(self.scale().max(0.001));
		let frame_of = |layer: &super::model::Layer| Frame {
			x: layer.x as f64,
			y: layer.y as f64,
			w: layer.w as f64,
			h: layer.h as f64,
		};

		let held = self.selected_layer().filter(|layer| !layer.locked).and_then(|layer| {
			let frame = frame_of(layer);
			let corner = Corner::ALL.into_iter().find(|corner| {
				let (cx, cy) = corner.of(frame);
				(cx - x).abs() <= reach && (cy - y).abs() <= reach
			})?;

			Some((layer.id.clone(), Some(corner), frame))
		});
		let held = held.or_else(|| {
			let layer = self.document.as_ref()?.layer_at(x, y)?;

			Some((layer.id.clone(), None, frame_of(layer)))
		});

		match held {
			Some((id, corner, from)) => {
				self.drag = Some(Drag {
					id: id.clone(),
					corner,
					pressed: (x, y),
					from,
					now: None,
					guides: (None, None),
				});
				self.select(Some(id), window, cx);
			}
			None => self.select(None, window, cx),
		}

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

		let (x, y) = self.local(event.position);
		let scale = f64::from(self.scale().max(0.001));
		let guides = self.guides;
		let Some(size) = self.document.as_ref().map(|d| (d.width as f64, d.height as f64)) else {
			return;
		};
		let Some(drag) = &mut self.drag else { return };
		let (dx, dy) = (x - drag.pressed.0, y - drag.pressed.1);

		if drag.now.is_none() && dx.abs() * scale < 3. && dy.abs() * scale < 3. {
			return;
		}

		drag.guides = (None, None);
		drag.now = Some(match drag.corner {
			Some(corner) => corner.resize(drag.from, dx, dy),
			None => {
				let moved = Frame {
					x: drag.from.x + dx,
					y: drag.from.y + dy,
					..drag.from
				};

				if guides {
					let (snapped, gx, gy) = guide(moved, size, REACH / scale);
					drag.guides = (gx, gy);
					snapped
				} else {
					moved
				}
			}
		});
		cx.notify();
	}

	pub(super) fn drop_drag(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(drag) = self.drag.take() else { return };

		if let Some(args) = drop_command(&drag) {
			self.op("layer.transform", args, window, cx);
		}

		cx.notify();
	}

	fn zoom_by(&mut self, factor: f32, cx: &mut Context<Self>) {
		let percent = (self.scale() * 100. * factor).round().clamp(10., 400.);
		self.zoom = Some(percent as u32);
		cx.notify();
	}

	fn stage(&self, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let Some(document) = &self.document else { return div() };
		let scale = self.scale();
		let (width, height) = (document.width as f32 * scale, document.height as f32 * scale);
		let origin = self.origin.clone();
		let selected = self.selected_layer().map(|layer| {
			let dragged = self.drag.as_ref().filter(|d| d.id == layer.id).and_then(|d| d.now);

			(
				dragged.unwrap_or(Frame {
					x: layer.x as f64,
					y: layer.y as f64,
					w: layer.w as f64,
					h: layer.h as f64,
				}),
				layer.locked,
			)
		});
		let (guide_x, guide_y) = self.drag.as_ref().map_or((None, None), |drag| drag.guides);
		let at = |value: f64| px(value as f32 * scale);

		div()
			.relative()
			.flex_shrink_0()
			.w(px(width))
			.h(px(height))
			.border_1()
			.border_color(p.border_strong)
			.on_mouse_down(MouseButton::Left, cx.listener(Self::press))
			.child(
				canvas(move |bounds, _, _| origin.set(bounds.origin), |_, _, _, _| {})
					.absolute()
					.size_full(),
			)
			.child(div().absolute().size_full().child(self.view.element()))
			.children(guide_x.map(|x| div().absolute().left(at(x)).top_0().w(px(1.)).h_full().bg(p.agent)))
			.children(guide_y.map(|y| div().absolute().top(at(y)).left_0().h(px(1.)).w_full().bg(p.agent)))
			.when_some(selected, |this, (frame, locked)| {
				this.child(
					div()
						.absolute()
						.left(at(frame.x))
						.top(at(frame.y))
						.w(at(frame.w))
						.h(at(frame.h))
						.border_1()
						.border_color(if locked { p.warning } else { p.accent }),
				)
				.children(Corner::ALL.into_iter().filter(|_| !locked).map(|corner| {
					let (x, y) = corner.of(frame);

					div()
						.absolute()
						.left(px(x as f32 * scale - HANDLE / 2.))
						.top(px(y as f32 * scale - HANDLE / 2.))
						.size(px(HANDLE))
						.bg(gpui_kit::white())
						.border_1()
						.border_color(p.accent)
				}))
				.child(
					div()
						.absolute()
						.left(at(frame.x))
						.top(px((frame.y + frame.h) as f32 * scale + 6.))
						.px_1()
						.rounded(px(3.))
						.bg(p.accent)
						.text_color(gpui_kit::white())
						.text_size(px(10.))
						.child(format!("{:.0} × {:.0} px", frame.w, frame.h)),
				)
			})
	}

	pub(super) fn canvas_panel(&self, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let Some(document) = &self.document else { return div() };
		let measured = self.space.clone();
		let entity = cx.entity_id();
		let percent = (self.scale() * 100.).round();
		let status = if self.queue.is_busy() {
			badge(Tone::Warning, "Saving…", cx)
		} else {
			badge(Tone::Success, "Saved", cx)
		};
		let top = h_flex()
			.justify_between()
			.p_3()
			.gap_2()
			.child(
				h_flex()
					.gap_2()
					.min_w_0()
					.overflow_hidden()
					.child(badge(
						Tone::Neutral,
						format!("{} × {} px", document.width, document.height),
						cx,
					))
					.child(status),
			)
			.child(
				h_flex()
					.gap_2()
					.child(
						Button::new("guides")
							.small()
							.outline()
							.label("Smart Guides")
							.selected(self.guides)
							.on_click(cx.listener(|editor, _, _, cx| {
								editor.guides = !editor.guides;
								cx.notify();
							})),
					)
					.child(
						Button::new("undo")
							.small()
							.outline()
							.icon(IconName::Undo2)
							.tooltip("Undo (Ctrl+Z)")
							.on_click(cx.listener(|editor, _, window, cx| editor.change(Change::Undo, window, cx))),
					)
					.child(
						Button::new("redo")
							.small()
							.outline()
							.icon(IconName::Redo2)
							.tooltip("Redo (Ctrl+Shift+Z)")
							.on_click(cx.listener(|editor, _, window, cx| editor.change(Change::Redo, window, cx))),
					)
					.child(
						Button::new("export")
							.small()
							.primary()
							.icon(IconName::Download)
							.label("Export")
							.on_click(cx.listener(|editor, _, window, cx| editor.open_export(window, cx))),
					),
			);
		let zoom = h_flex()
			.gap_1()
			.p_1()
			.rounded(px(8.))
			.border_1()
			.border_color(p.border)
			.bg(p.surface)
			.child(
				Button::new("zoom-out")
					.ghost()
					.small()
					.icon(IconName::Minus)
					.tooltip("Zoom out")
					.on_click(cx.listener(|editor, _, _, cx| editor.zoom_by(0.8, cx))),
			)
			.child(mono(format!("{percent}%")))
			.child(
				Button::new("zoom-in")
					.ghost()
					.small()
					.icon(IconName::Plus)
					.tooltip("Zoom in")
					.on_click(cx.listener(|editor, _, _, cx| editor.zoom_by(1.25, cx))),
			)
			.child(
				Button::new("fit")
					.ghost()
					.small()
					.label("Fit")
					.selected(self.zoom.is_none())
					.on_click(cx.listener(|editor, _, _, cx| {
						editor.zoom = None;
						cx.notify();
					})),
			)
			.child(
				Button::new("actual")
					.ghost()
					.small()
					.label("100%")
					.on_click(cx.listener(|editor, _, _, cx| {
						editor.zoom = Some(100);
						cx.notify();
					})),
			);

		v_flex().size_full().child(top).child(
			div()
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
						.id("stage")
						.size_full()
						.overflow_scroll()
						.flex()
						.child(div().m_auto().child(self.stage(cx))),
				)
				.child(div().absolute().bottom_3().w_full().flex().justify_center().child(zoom)),
		)
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	fn drag(corner: Option<Corner>, now: Option<Frame>) -> Drag {
		Drag {
			id: "l".to_owned(),
			corner,
			pressed: (0., 0.),
			from: Frame {
				x: 1.,
				y: 2.,
				w: 3.,
				h: 4.,
			},
			now,
			guides: (None, None),
		}
	}

	#[test]
	fn a_click_asks_for_nothing() {
		assert_eq!(drop_command(&drag(None, None)), None);
		assert_eq!(
			drop_command(&drag(
				None,
				Some(Frame {
					x: 1.,
					y: 2.,
					w: 3.,
					h: 4.
				})
			)),
			None
		);
	}

	#[test]
	fn a_move_sends_the_position_and_a_resize_the_size_too() {
		let now = Some(Frame {
			x: 10.4,
			y: 2.,
			w: 30.,
			h: 40.,
		});

		assert_eq!(
			drop_command(&drag(None, now)),
			Some(json!({"layer_id": "l", "x": 10, "y": 2}))
		);
		assert_eq!(
			drop_command(&drag(Some(Corner::TopLeft), now)),
			Some(json!({"layer_id": "l", "x": 10, "y": 2, "w": 30, "h": 40}))
		);
	}
}
