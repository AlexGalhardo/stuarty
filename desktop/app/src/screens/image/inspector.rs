//! The inspector: the selected layer (design, effects) and the history of the document.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{Input, InputEvent, InputState};
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::slider::{Slider, SliderEvent, SliderState};
use gpui_kit::component::{Selectable, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, Context, Div, Entity, SharedString, Window, div, px, rgb};
use serde_json::{Value, json};

use super::editor::Editor;
use super::model::Layer;
use crate::screens::video::shared::session::Change;
use crate::screens::video::shared::widgets::{divider, panel, prop};
use crate::theme::palette;
use crate::ui::Named as _;
use crate::ui::{Tone, badge, muted, overline, section_title};

const WIDTH: f32 = 292.;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Field {
	Name,
	Words,
	X,
	Y,
	Width,
	Height,
	Rotation,
	Size,
	Tracking,
	Color,
	Stroke,
	StrokeWidth,
	Radius,
	CanvasWidth,
	CanvasHeight,
}

impl Field {
	const ALL: [(Self, &'static str); 15] = [
		(Self::Name, "Layer"),
		(Self::Words, "Words"),
		(Self::X, "X"),
		(Self::Y, "Y"),
		(Self::Width, "Width"),
		(Self::Height, "Height"),
		(Self::Rotation, "Rotation"),
		(Self::Size, "Size"),
		(Self::Tracking, "Tracking"),
		(Self::Color, "Color"),
		(Self::Stroke, "Outline"),
		(Self::StrokeWidth, "Outline width"),
		(Self::Radius, "Corner radius"),
		(Self::CanvasWidth, "Width"),
		(Self::CanvasHeight, "Height"),
	];
}

fn number(typed: &str) -> Option<i64> {
	typed
		.trim()
		.trim_end_matches("px")
		.trim_end_matches('°')
		.trim()
		.parse::<f64>()
		.ok()
		.filter(|value| value.is_finite())
		.map(|value| value.round() as i64)
}

/// The command a committed field asks for; the id of the layer is added by the caller. `None` when what was typed
/// is not a value of the field.
fn field_op(layer: &Layer, field: Field, typed: &str) -> Option<(&'static str, Value)> {
	let text = typed.trim();

	Some(match field {
		Field::Name => ("layer.set", json!({ "name": text })),
		Field::Words => ("layer.set_text", json!({ "text": typed })),
		Field::X => ("layer.transform", json!({"x": number(text)?})),
		Field::Y => ("layer.transform", json!({"y": number(text)?})),
		Field::Width => ("layer.transform", json!({"w": number(text)?})),
		Field::Height => ("layer.transform", json!({"h": number(text)?})),
		Field::Rotation => ("layer.transform", json!({"rotation": number(text)?})),
		Field::Size => ("layer.set_text", json!({"style": {"size": number(text)?}})),
		Field::Tracking => ("layer.set_text", json!({"letter_spacing": number(text)?})),
		Field::Color => match layer.kind.as_str() {
			"text" => ("layer.set_text", json!({"style": {"color": text}})),
			_ => ("layer.set_shape", json!({ "fill": text })),
		},
		Field::Stroke => ("layer.set_shape", json!({ "stroke_color": text })),
		Field::StrokeWidth => ("layer.set_shape", json!({"stroke_width": number(text)?})),
		Field::Radius => ("layer.set_shape", json!({"radius": number(text)?})),
		Field::CanvasWidth | Field::CanvasHeight => return None,
	})
}

fn nearest_weight(weights: &[i64], wanted: i64) -> i64 {
	weights
		.iter()
		.copied()
		.min_by_key(|weight| (weight - wanted).abs())
		.unwrap_or(wanted)
}

/// The colour of `#RRGGBB` (or with alpha), for a swatch.
fn swatch(color: &str) -> Option<u32> {
	let hex = color.strip_prefix('#')?;

	u32::from_str_radix(hex.get(..6)?, 16).ok()
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Knob {
	Opacity,
	Exposure,
	Brightness,
	Contrast,
	Saturation,
	Temperature,
}

impl Knob {
	const ALL: [Self; 6] = [
		Self::Opacity,
		Self::Exposure,
		Self::Brightness,
		Self::Contrast,
		Self::Saturation,
		Self::Temperature,
	];

	fn label(self) -> &'static str {
		match self {
			Self::Opacity => "Opacity",
			Self::Exposure => "Exposure",
			Self::Brightness => "Brightness",
			Self::Contrast => "Contrast",
			Self::Saturation => "Saturation",
			Self::Temperature => "Temperature",
		}
	}

	fn range(self) -> (f32, f32) {
		match self {
			Self::Opacity => (0., 100.),
			Self::Exposure => (-300., 300.),
			_ => (-100., 100.),
		}
	}

	fn value(self, layer: &Layer) -> f32 {
		let adjust = layer.adjust.clone().unwrap_or_default();
		let value = match self {
			Self::Opacity => layer.opacity,
			Self::Exposure => adjust.exposure,
			Self::Brightness => adjust.brightness,
			Self::Contrast => adjust.contrast,
			Self::Saturation => adjust.saturation,
			Self::Temperature => adjust.temperature,
		};

		value as f32
	}

	fn op(self, value: f32) -> (&'static str, Value) {
		let value = value.round() as i64;

		match self {
			Self::Opacity => ("layer.set", json!({ "opacity": value })),
			Self::Exposure => ("layer.adjust", json!({ "exposure": value })),
			Self::Brightness => ("layer.adjust", json!({ "brightness": value })),
			Self::Contrast => ("layer.adjust", json!({ "contrast": value })),
			Self::Saturation => ("layer.adjust", json!({ "saturation": value })),
			Self::Temperature => ("layer.adjust", json!({ "temperature": value })),
		}
	}
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Tab {
	Design,
	Effects,
	History,
}

struct Text {
	field: Field,
	input: Entity<InputState>,
	synced: String,
}

pub struct Inspector {
	tab: Tab,
	texts: Vec<Text>,
	knobs: Vec<(Knob, Entity<SliderState>)>,
	synced: Option<(Option<String>, i64)>,
}

impl Inspector {
	pub fn new(window: &mut Window, cx: &mut Context<Editor>) -> Self {
		let texts = Field::ALL
			.into_iter()
			.map(|(field, _)| {
				let input = cx.new(|cx| InputState::new(window, cx));
				cx.subscribe_in(&input, window, move |editor, _, event: &InputEvent, window, cx| {
					if matches!(event, InputEvent::PressEnter { .. } | InputEvent::Blur) {
						editor.commit_field(field, window, cx);
					}
				})
				.detach();

				Text {
					field,
					input,
					synced: String::new(),
				}
			})
			.collect();
		let knobs = Knob::ALL
			.into_iter()
			.map(|knob| {
				let (min, max) = knob.range();
				let slider = cx.new(|_| SliderState::new().min(min).max(max).step(1.));
				cx.subscribe_in(
					&slider,
					window,
					move |editor, _, event: &SliderEvent, window, cx| match event {
						SliderEvent::Change(_) => cx.notify(),
						SliderEvent::Release(value) => {
							let (op, args) = knob.op(value.start());
							editor.layer_op(op, args, window, cx);
						}
					},
				)
				.detach();

				(knob, slider)
			})
			.collect();

		Self {
			tab: Tab::Design,
			texts,
			knobs,
			synced: None,
		}
	}

	pub fn forget(&mut self) {
		self.synced = None;
	}

	fn text(&self, field: Field) -> Option<&Text> {
		self.texts.iter().find(|text| text.field == field)
	}
}

impl Editor {
	pub(super) fn sync_inspector(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(document) = &self.document else { return };
		let key = (self.selected.clone(), document.revision);

		if self.inspector.synced.as_ref() == Some(&key) {
			return;
		}

		let canvas = (document.width, document.height);
		let layer = self.selected_layer().cloned().unwrap_or_default();
		let style = layer.style.clone().unwrap_or_default();
		let values: Vec<String> = Field::ALL
			.into_iter()
			.map(|(field, _)| match field {
				Field::Name => layer.name.clone(),
				Field::Words => layer.text.clone(),
				Field::X => format!("{} px", layer.x),
				Field::Y => format!("{} px", layer.y),
				Field::Width => format!("{} px", layer.w),
				Field::Height => format!("{} px", layer.h),
				Field::Rotation => format!("{}°", layer.rotation),
				Field::Size => style.size.map_or_else(String::new, |size| format!("{size:.0} px")),
				Field::Tracking => format!("{} px", layer.letter_spacing),
				Field::Color if layer.kind == "text" => style.color.clone().unwrap_or_default(),
				Field::Color => layer.fill.clone(),
				Field::Stroke => layer.stroke_color.clone(),
				Field::StrokeWidth => format!("{} px", layer.stroke_width),
				Field::Radius => format!("{} px", layer.radius),
				Field::CanvasWidth => format!("{} px", canvas.0),
				Field::CanvasHeight => format!("{} px", canvas.1),
			})
			.collect();
		let knobs: Vec<f32> = self
			.inspector
			.knobs
			.iter()
			.map(|(knob, _)| knob.value(&layer))
			.collect();

		for (text, value) in self.inspector.texts.iter_mut().zip(values) {
			text.synced.clone_from(&value);
			text.input.update(cx, |input, cx| input.set_value(value, window, cx));
		}

		for ((_, slider), value) in self.inspector.knobs.iter().zip(knobs) {
			slider.update(cx, |slider, cx| slider.set_value(value, window, cx));
		}

		self.inspector.synced = Some(key);
	}

	fn typed(&self, field: Field, cx: &Context<Self>) -> Option<String> {
		let text = self.inspector.text(field)?;

		Some(text.input.read(cx).value().to_string())
	}

	fn commit_field(&mut self, field: Field, window: &mut Window, cx: &mut Context<Self>) {
		let Some(typed) = self.typed(field, cx) else { return };

		if self.inspector.text(field).is_some_and(|text| text.synced == typed) {
			return;
		}

		let Some((op, args)) = self.selected_layer().and_then(|layer| field_op(layer, field, &typed)) else {
			return;
		};

		// Sent once: the blur that follows Enter finds nothing new.
		if let Some(text) = self.inspector.texts.iter_mut().find(|text| text.field == field) {
			text.synced = typed;
		}

		self.layer_op(op, args, window, cx);
	}

	fn resize_canvas(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let size = |field| self.typed(field, cx).as_deref().and_then(number);
		let (Some(width), Some(height)) = (size(Field::CanvasWidth), size(Field::CanvasHeight)) else {
			return;
		};

		self.op("canvas.resize", json!({"width": width, "height": height}), window, cx);
	}

	fn input(&self, field: Field) -> Div {
		let label = Field::ALL
			.into_iter()
			.find(|(f, _)| *f == field)
			.map_or("", |(_, label)| label);

		match self.inspector.text(field) {
			Some(text) => v_flex()
				.flex_1()
				.min_w_0()
				.gap_1()
				.child(div().text_size(px(11.)).child(label))
				.child(Input::new(&text.input).small()),
			None => div(),
		}
	}

	fn pair(&self, left: Field, right: Field) -> Div {
		h_flex().gap_2().child(self.input(left)).child(self.input(right))
	}

	fn knob(&self, wanted: Knob, cx: &mut Context<Self>) -> Div {
		let Some((knob, slider)) = self.inspector.knobs.iter().find(|(knob, _)| *knob == wanted) else {
			return div();
		};
		let value = slider.read(cx).value().start();

		h_flex()
			.gap_2()
			.min_h(px(28.))
			.child(div().w(px(80.)).flex_shrink_0().child(muted(knob.label(), cx)))
			.child(div().flex_1().min_w_0().child(Slider::new(slider)))
			.child(
				div()
					.w(px(36.))
					.text_right()
					.text_size(px(11.))
					.child(format!("{value:.0}")),
			)
	}

	fn choice(
		&self,
		id: (&'static str, usize),
		label: SharedString,
		current: bool,
		op: &'static str,
		args: Value,
		cx: &mut Context<Self>,
	) -> Button {
		let button = Button::new(id)
			.xsmall()
			.label(label)
			.on_click(cx.listener(move |editor, _, window, cx| editor.layer_op(op, args.clone(), window, cx)));

		if current { button.primary() } else { button.outline() }
	}

	/// The colour field with its swatch and the colours of the brand kit.
	fn color(&self, current: &str, field: Field, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let brand = self
			.brand_colors
			.iter()
			.enumerate()
			.filter_map(|(index, (name, color))| {
				let value = color.clone();
				let fill = swatch(color)?;

				Some(
					div()
						.id(("brand", index))
						.named(format!("{name} {color}"))
						.cursor_pointer()
						.size(px(20.))
						.rounded(px(4.))
						.border_1()
						.border_color(p.border_strong)
						.bg(rgb(fill))
						.tooltip({
							let name = SharedString::from(format!("{name} {color}"));
							move |window, cx| gpui_kit::component::tooltip::Tooltip::new(name.clone()).build(window, cx)
						})
						.on_click(cx.listener(move |editor, _, window, cx| {
							if let Some((op, args)) =
								editor.selected_layer().and_then(|layer| field_op(layer, field, &value))
							{
								editor.layer_op(op, args, window, cx);
							}
						})),
				)
			});

		v_flex()
			.gap_1()
			.child(
				h_flex()
					.gap_2()
					.items_end()
					.child(
						div()
							.flex_shrink_0()
							.size(px(24.))
							.mb(px(1.))
							.rounded(px(4.))
							.border_1()
							.border_color(p.border_strong)
							.when_some(swatch(current), |this, color| this.bg(rgb(color))),
					)
					.child(self.input(field)),
			)
			.child(h_flex().flex_wrap().gap_1().children(brand))
	}

	fn font_menu(&self, layer: &Layer, cx: &mut Context<Self>) -> Div {
		let style = layer.style.clone().unwrap_or_default();
		let family = style.font_family.unwrap_or_else(|| "Inter".to_owned());
		let weight = style.font_weight.unwrap_or(400);
		let weights = self
			.fonts
			.iter()
			.find(|font| font.family == family)
			.map_or_else(|| vec![400, 700], |font| font.weights.clone());
		let families: Vec<(String, i64)> = self
			.fonts
			.iter()
			.map(|font| (font.family.clone(), nearest_weight(&font.weights, weight)))
			.collect();
		let entity = cx.entity();
		let family_button =
			Button::new("family")
				.small()
				.outline()
				.label(family)
				.dropdown_menu(move |mut menu, _, _| {
					for (family, weight) in &families {
						// The core refuses a weight the family lacks, so both change together.
						let (entity, name, weight) = (entity.clone(), family.clone(), *weight);
						menu = menu.item(PopupMenuItem::new(family.clone()).on_click(move |_, window, cx| {
							let args = json!({"style": {"font_family": name, "font_weight": weight}});
							entity.update(cx, |editor, cx| editor.layer_op("layer.set_text", args, window, cx));
						}));
					}

					menu
				});
		let entity = cx.entity();
		let weight_button = Button::new("weight")
			.small()
			.outline()
			.label(weight.to_string())
			.dropdown_menu(move |mut menu, _, _| {
				for weight in weights.clone() {
					let entity = entity.clone();
					menu = menu.item(PopupMenuItem::new(weight.to_string()).on_click(move |_, window, cx| {
						let args = json!({"style": {"font_weight": weight}});
						entity.update(cx, |editor, cx| editor.layer_op("layer.set_text", args, window, cx));
					}));
				}

				menu
			});

		h_flex().gap_2().child(family_button).child(weight_button)
	}

	fn design(&self, layer: &Layer, cx: &mut Context<Self>) -> AnyElement {
		let mut body = v_flex()
			.gap_2()
			.child(overline("LAYER", cx))
			.children(
				self.inspector
					.text(Field::Name)
					.map(|text| Input::new(&text.input).small()),
			)
			.child(self.knob(Knob::Opacity, cx))
			.child(divider(cx))
			.child(overline("POSITION & SIZE", cx))
			.child(self.pair(Field::X, Field::Y))
			.child(self.pair(Field::Width, Field::Height))
			.child(self.input(Field::Rotation));
		let aligns = [
			("Left", json!({"horizontal": "left"})),
			("Center", json!({"horizontal": "center"})),
			("Right", json!({"horizontal": "right"})),
			("Top", json!({"vertical": "top"})),
			("Middle", json!({"vertical": "middle"})),
			("Bottom", json!({"vertical": "bottom"})),
		];
		let id = layer.id.clone();

		body = body
			.child(muted("Align on the canvas", cx))
			.child(
				h_flex()
					.flex_wrap()
					.gap_1()
					.children(aligns.into_iter().enumerate().map(|(index, (label, mut args))| {
						args["layer_ids"] = json!([id]);
						args["to"] = "canvas".into();

						Button::new(("align", index))
							.xsmall()
							.outline()
							.label(label)
							.on_click(cx.listener(move |editor, _, window, cx| {
								editor.op("layer.align", args.clone(), window, cx);
							}))
					})),
			);

		match layer.kind.as_str() {
			"text" => {
				let align = layer
					.style
					.as_ref()
					.and_then(|style| style.align.clone())
					.unwrap_or_default();
				let color = layer
					.style
					.as_ref()
					.and_then(|style| style.color.clone())
					.unwrap_or_default();

				body = body
					.child(divider(cx))
					.child(overline("TYPOGRAPHY & FILL", cx))
					.children(
						self.inspector
							.text(Field::Words)
							.map(|text| Input::new(&text.input).small()),
					)
					.child(self.font_menu(layer, cx))
					.child(self.pair(Field::Size, Field::Tracking))
					.child(
						h_flex()
							.gap_1()
							.children(
								["left", "center", "right"]
									.into_iter()
									.enumerate()
									.map(|(index, value)| {
										self.choice(
											("text-align", index),
											value.into(),
											align == value,
											"layer.set_text",
											json!({"style": {"align": value}}),
											cx,
										)
									}),
							),
					)
					.child(self.color(&color, Field::Color, cx));
			}
			"shape" | "fill" => {
				body = body
					.child(divider(cx))
					.child(overline("FILL", cx))
					.child(self.color(&layer.fill, Field::Color, cx))
					.when(layer.kind == "shape", |this| {
						this.child(self.pair(Field::Stroke, Field::StrokeWidth))
							.when(layer.shape == "rounded_rect", |this| {
								this.child(self.input(Field::Radius))
							})
					});
			}
			"image" => {
				let cropped = layer.crop.is_some();
				let flips = [("Mirror", "flip_x", layer.flip_x), ("Flip", "flip_y", layer.flip_y)];

				body = body.child(divider(cx)).child(overline("PICTURE", cx)).child(
					h_flex()
						.flex_wrap()
						.gap_1()
						.children(flips.into_iter().enumerate().map(|(index, (label, key, on))| {
							let mut args = json!({});
							args[key] = (!on).into();
							self.choice(("flip", index), label.into(), on, "layer.set_flip", args, cx)
						}))
						.children(["cover", "contain"].into_iter().enumerate().map(|(index, mode)| {
							let label = if mode == "cover" { "Fill canvas" } else { "Fit canvas" };
							let args = json!({ "mode": mode });
							self.choice(("fit", index), label.into(), false, "layer.fit", args, cx)
						}))
						.child(
							Button::new("replace")
								.xsmall()
								.outline()
								.label("Replace picture…")
								.on_click(cx.listener(|editor, _, window, cx| {
									editor.add_picture(true, window, cx);
								})),
						)
						.when(cropped, |this| {
							let args = json!({"reset": true});
							this.child(self.choice(("crop", 0), "Reset crop".into(), false, "layer.crop", args, cx))
						}),
				);
			}
			_ => {}
		}

		body.child(divider(cx))
			.child(overline("RECENT HISTORY", cx))
			.child(self.history_list(2, cx))
			.into_any_element()
	}

	fn effects(&self, layer: &Layer, cx: &mut Context<Self>) -> AnyElement {
		if layer.kind == "group" {
			return muted("A group has no look of its own; select one of its layers.", cx).into_any_element();
		}

		let filters = [
			"grayscale",
			"sepia",
			"invert",
			"warm",
			"cool",
			"blur",
			"sharpen",
			"vignette",
			"grain",
			"shadow",
			"glow",
			"stroke",
		];
		let blend = if layer.blend.is_empty() {
			"normal"
		} else {
			layer.blend.as_str()
		};
		let entity = cx.entity();
		let blends = Button::new("blend")
			.small()
			.outline()
			.label(blend.replace('_', " "))
			.dropdown_menu(move |mut menu, _, _| {
				for mode in [
					"normal",
					"multiply",
					"screen",
					"overlay",
					"soft_light",
					"hard_light",
					"darken",
					"lighten",
					"difference",
				] {
					let entity = entity.clone();
					menu = menu.item(
						PopupMenuItem::new(mode.replace('_', " ")).on_click(move |_, window, cx| {
							let args = json!({ "mode": mode });
							entity.update(cx, |editor, cx| editor.layer_op("layer.blend", args, window, cx));
						}),
					);
				}

				menu
			});

		v_flex()
			.gap_2()
			.child(overline("ADJUST", cx))
			.child(self.knob(Knob::Exposure, cx))
			.child(self.knob(Knob::Brightness, cx))
			.child(self.knob(Knob::Contrast, cx))
			.child(self.knob(Knob::Saturation, cx))
			.child(self.knob(Knob::Temperature, cx))
			.child(divider(cx))
			.child(overline("FILTERS", cx))
			.child(
				h_flex()
					.flex_wrap()
					.gap_1()
					.children(filters.into_iter().enumerate().map(|(index, kind)| {
						let on = layer.filters.iter().any(|filter| filter.kind == kind);
						let op = if on { "layer.filter_remove" } else { "layer.filter_add" };

						self.choice(("filter", index), kind.into(), on, op, json!({ "kind": kind }), cx)
					})),
			)
			.child(divider(cx))
			.child(prop("Blend mode", blends, cx))
			.into_any_element()
	}

	fn history_list(&self, limit: usize, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);

		v_flex()
			.gap_1()
			.children(self.history.entries.iter().take(limit).map(|entry| {
				let actor = if entry.actor == "local:ui" {
					"You"
				} else {
					entry.actor.as_str()
				};

				v_flex()
					.flex_shrink_0()
					.p_2()
					.gap_1()
					.rounded(px(6.))
					.border_1()
					.border_color(p.border)
					.bg(p.raised)
					.child(
						h_flex()
							.justify_between()
							.child(
								div()
									.font_semibold()
									.text_size(px(12.))
									.child(format!("Revision {}", entry.revision)),
							)
							.child(muted(actor.to_owned(), cx)),
					)
					.child(muted(format!("{}: {}", entry.kind, entry.description), cx))
			}))
	}

	/// The canvas itself, when no layer is selected.
	fn canvas_properties(&self, cx: &mut Context<Self>) -> Div {
		v_flex()
			.gap_2()
			.child(overline("CANVAS SIZE", cx))
			.child(self.pair(Field::CanvasWidth, Field::CanvasHeight))
			.child(
				Button::new("resize-canvas")
					.small()
					.outline()
					.label("Resize canvas")
					.on_click(cx.listener(|editor, _, window, cx| editor.resize_canvas(window, cx))),
			)
			.child(muted("Select a layer on the canvas or in the list to edit it.", cx))
	}

	pub(super) fn inspector_panel(&self, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let layer = self.selected_layer();
		let title = layer.map_or_else(|| "Canvas".to_owned(), Layer::title);
		let tabs = [
			(Tab::Design, "Design"),
			(Tab::Effects, "Effects"),
			(Tab::History, "History"),
		];
		let tab = self.inspector.tab;
		let body = match (tab, layer) {
			(Tab::History, _) => v_flex()
				.gap_2()
				.child(
					h_flex()
						.gap_2()
						.child(
							Button::new("history-undo")
								.small()
								.outline()
								.icon(IconName::Undo2)
								.label("Undo")
								.on_click(cx.listener(|editor, _, window, cx| {
									editor.change(Change::Undo, window, cx);
								})),
						)
						.child(
							Button::new("history-redo")
								.small()
								.outline()
								.icon(IconName::Redo2)
								.label("Redo")
								.on_click(cx.listener(|editor, _, window, cx| {
									editor.change(Change::Redo, window, cx);
								})),
						),
				)
				.child(self.history_list(30, cx))
				.into_any_element(),
			(Tab::Design, Some(layer)) => self.design(layer, cx),
			(Tab::Effects, Some(layer)) => self.effects(layer, cx),
			(_, None) => self.canvas_properties(cx).into_any_element(),
		};

		panel(WIDTH, cx)
			.border_l_1()
			.child(
				h_flex()
					.px_3()
					.pt_3()
					.gap_2()
					.justify_between()
					.child(section_title(title).truncate())
					.children(layer.map(|layer| badge(Tone::Accent, layer.kind.clone(), cx))),
			)
			.child(
				div().px_3().py_2().child(
					h_flex()
						.gap_1()
						.p_1()
						.rounded(px(8.))
						.border_1()
						.border_color(p.border)
						.children(tabs.into_iter().map(|(value, label)| {
							Button::new(label)
								.small()
								.ghost()
								.label(label)
								.selected(tab == value)
								.on_click(cx.listener(move |editor, _, _, cx| {
									editor.inspector.tab = value;
									cx.notify();
								}))
						})),
				),
			)
			.child(
				div()
					.id("inspector-body")
					.flex_1()
					.min_h_0()
					.overflow_y_scroll()
					.px_3()
					.pb_3()
					.child(body),
			)
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn turns_a_field_into_a_command() {
		let text = Layer {
			kind: "text".to_owned(),
			..Layer::default()
		};

		assert_eq!(
			field_op(&text, Field::Color, "#FF0000"),
			Some(("layer.set_text", json!({"style": {"color": "#FF0000"}})))
		);
		assert_eq!(
			field_op(&text, Field::Width, "1101 px"),
			Some(("layer.transform", json!({"w": 1101})))
		);
		assert_eq!(field_op(&text, Field::X, "wide"), None);
		assert_eq!(
			field_op(&Layer::default(), Field::Color, "#000000").map(|(op, _)| op),
			Some("layer.set_shape")
		);
	}

	#[test]
	fn picks_a_weight_the_family_has() {
		assert_eq!(nearest_weight(&[400], 700), 400);
		assert_eq!(nearest_weight(&[400, 600, 800], 700), 600);
		assert_eq!(nearest_weight(&[], 500), 500);
	}

	#[test]
	fn reads_a_swatch_and_a_slider() {
		assert_eq!(swatch("#1F1418E6"), Some(0x1F1418));
		assert_eq!(swatch("$accent"), None);
		assert_eq!(Knob::Opacity.op(49.6), ("layer.set", json!({"opacity": 50})));
	}
}
