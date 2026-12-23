//! The inspector of the selected item: fields, sliders and switches, each one a command of the server.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{Input, InputEvent, InputState};
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::slider::{Slider, SliderEvent, SliderState};
use gpui_kit::component::switch::Switch;
use gpui_kit::component::{Disableable, Icon, Selectable, Sizable, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, Context, Div, Entity, SharedString, Window, div, px};
use serde_json::{Value, json};

use super::editor::Editor;
use super::model::{Field, Item, field_op};
use super::shared::format::clock;
use super::shared::widgets::{divider, panel, prop};
use crate::theme::palette;
use crate::ui::{Tone, badge, muted, overline, section_title};

const WIDTH: f32 = 292.;

const FIELDS: [(Field, &str); 8] = [
	(Field::Start, "Start"),
	(Field::End, "End"),
	(Field::Duration, "Duration"),
	(Field::InPoint, "In point"),
	(Field::PositionX, "Position X"),
	(Field::PositionY, "Position Y"),
	(Field::Name, "Label"),
	(Field::Text, "Words"),
];

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Knob {
	Scale,
	Opacity,
	Rotation,
	Volume,
	FadeIn,
	FadeOut,
	Denoise,
	Brightness,
	Contrast,
	Saturation,
	Temperature,
	Tint,
	Hue,
	Blur,
}

impl Knob {
	const ALL: [Self; 14] = [
		Self::Scale,
		Self::Opacity,
		Self::Rotation,
		Self::Volume,
		Self::FadeIn,
		Self::FadeOut,
		Self::Denoise,
		Self::Brightness,
		Self::Contrast,
		Self::Saturation,
		Self::Temperature,
		Self::Tint,
		Self::Hue,
		Self::Blur,
	];

	fn label(self) -> &'static str {
		match self {
			Self::Scale => "Scale",
			Self::Opacity => "Opacity",
			Self::Rotation => "Rotation",
			Self::Volume => "Volume",
			Self::FadeIn => "Fade in",
			Self::FadeOut => "Fade out",
			Self::Denoise => "Denoise",
			Self::Brightness => "Brightness",
			Self::Contrast => "Contrast",
			Self::Saturation => "Saturation",
			Self::Temperature => "Temperature",
			Self::Tint => "Tint",
			Self::Hue => "Hue",
			Self::Blur => "Blur",
		}
	}

	/// Smallest, largest and step.
	fn range(self) -> (f32, f32, f32) {
		match self {
			Self::Scale => (0.05, 4., 0.01),
			Self::Opacity | Self::Denoise => (0., 1., 0.01),
			Self::Rotation | Self::Hue => (-180., 180., 1.),
			Self::Volume | Self::Contrast | Self::Saturation => (0., 2., 0.01),
			Self::FadeIn | Self::FadeOut => (0., 5., 0.1),
			Self::Brightness | Self::Temperature | Self::Tint => (-1., 1., 0.01),
			Self::Blur => (0., 100., 1.),
		}
	}

	fn value(self, item: &Item, fps: f64) -> f32 {
		let value = match self {
			Self::Scale => item.scale.unwrap_or(1.),
			Self::Opacity => item.opacity.unwrap_or(1.),
			Self::Rotation => item.rotation,
			Self::Volume => item.volume.unwrap_or(1.),
			Self::FadeIn => item.fade_in as f64 / fps,
			Self::FadeOut => item.fade_out as f64 / fps,
			Self::Denoise => item.denoise,
			Self::Brightness => item.brightness,
			Self::Contrast => item.contrast.unwrap_or(1.),
			Self::Saturation => item.saturation.unwrap_or(1.),
			Self::Temperature => item.temperature,
			Self::Tint => item.tint,
			Self::Hue => item.hue,
			Self::Blur => item.blur,
		};

		value as f32
	}

	fn shown(self, value: f32) -> String {
		match self {
			Self::Rotation | Self::Hue => format!("{value:.0}°"),
			Self::FadeIn | Self::FadeOut => format!("{value:.1} s"),
			Self::Blur => format!("{value:.0} px"),
			_ => format!("{:.0}%", value * 100.),
		}
	}

	/// The command that sets this value on an item.
	fn op(self, id: &str, value: f32) -> (&'static str, Value) {
		let number = (f64::from(value) * 1000.).round() / 1000.;
		let (op, key, value) = match self {
			Self::Scale => ("item.set_transform", "scale", json!(number)),
			Self::Opacity => ("item.set_transform", "opacity", json!(number)),
			Self::Rotation => ("item.set_transform", "rotation", json!(number)),
			Self::Volume => ("item.set_audio", "volume", json!(number)),
			Self::FadeIn => ("item.set_audio", "fade_in", json!(format!("{number}s"))),
			Self::FadeOut => ("item.set_audio", "fade_out", json!(format!("{number}s"))),
			Self::Denoise => ("item.set_audio", "denoise", json!(number)),
			Self::Brightness => ("clip.set_color", "brightness", json!(number)),
			Self::Contrast => ("clip.set_color", "contrast", json!(number)),
			Self::Saturation => ("clip.set_color", "saturation", json!(number)),
			Self::Temperature => ("clip.set_color", "temperature", json!(number)),
			Self::Tint => ("clip.set_color", "tint", json!(number)),
			Self::Hue => ("clip.set_color", "hue", json!(number)),
			Self::Blur => ("clip.set_blur", "radius", json!(number)),
		};
		let mut args = json!({ "item_id": id });
		args[key] = value;

		(op, args)
	}
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Tab {
	Video,
	Audio,
	Speed,
	Color,
	Fx,
}

impl Tab {
	fn label(self) -> &'static str {
		match self {
			Self::Video => "Video",
			Self::Audio => "Audio",
			Self::Speed => "Speed",
			Self::Color => "Color",
			Self::Fx => "FX",
		}
	}
}

/// The tabs that mean something for an item.
fn tabs_of(item: &Item) -> &'static [Tab] {
	match item.kind.as_str() {
		"clip" => &[Tab::Video, Tab::Audio, Tab::Speed, Tab::Color, Tab::Fx],
		"audio" => &[Tab::Audio, Tab::Speed],
		"composition" => &[Tab::Video, Tab::Audio, Tab::Speed],
		_ => &[Tab::Video, Tab::Fx],
	}
}

struct Text {
	field: Field,
	input: Entity<InputState>,
	/// What the server said, so that leaving a field untouched sends nothing.
	synced: String,
}

pub struct Inspector {
	pub tab: Tab,
	texts: Vec<Text>,
	knobs: Vec<(Knob, Entity<SliderState>)>,
	synced: Option<(String, i64)>,
}

impl Inspector {
	pub fn new(window: &mut Window, cx: &mut Context<Editor>) -> Self {
		let texts = FIELDS
			.iter()
			.map(|(field, _)| {
				let field = *field;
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
				let (min, max, step) = knob.range();
				let slider = cx.new(|_| SliderState::new().min(min).max(max).step(step));
				cx.subscribe_in(
					&slider,
					window,
					move |editor, _, event: &SliderEvent, window, cx| match event {
						SliderEvent::Change(_) => cx.notify(),
						SliderEvent::Release(value) => {
							if let Some(id) = editor.selected.clone() {
								let (op, args) = knob.op(&id, value.start());
								editor.op(op, args, window, cx);
							}
						}
					},
				)
				.detach();

				(knob, slider)
			})
			.collect();

		Self {
			tab: Tab::Video,
			texts,
			knobs,
			synced: None,
		}
	}

	/// Makes the next sync write every value again, after a command was refused.
	pub fn forget(&mut self) {
		self.synced = None;
	}

	fn text(&self, field: Field) -> Option<&Text> {
		self.texts.iter().find(|text| text.field == field)
	}
}

impl Editor {
	pub(super) fn sync_inspector(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(project) = &self.project else { return };
		let Some(item) = self.selected.as_ref().and_then(|id| project.document.items.get(id)) else {
			self.inspector.synced = None;
			return;
		};
		let key = (item.id.clone(), project.revision);

		if self.inspector.synced.as_ref() == Some(&key) {
			return;
		}

		let document = &project.document;
		let fps = document.fps();
		let centre = |value: Option<f64>, size: u32| format!("{:.0} px", value.unwrap_or(f64::from(size) / 2.));
		let values: Vec<String> = FIELDS
			.iter()
			.map(|(field, _)| match field {
				Field::Start => clock(document.seconds(item.start)),
				Field::End => clock(document.seconds(item.end())),
				Field::Duration => clock(document.seconds(item.duration)),
				Field::InPoint => clock(document.seconds(item.source_in)),
				Field::PositionX => centre(item.x, document.settings.width),
				Field::PositionY => centre(item.y, document.settings.height),
				Field::Name => item.name.clone(),
				Field::Text => item.words_text(),
			})
			.collect();
		let knobs: Vec<f32> = self
			.inspector
			.knobs
			.iter()
			.map(|(knob, _)| knob.value(item, fps))
			.collect();

		if !tabs_of(item).contains(&self.inspector.tab) {
			self.inspector.tab = tabs_of(item).first().copied().unwrap_or(Tab::Video);
		}

		for (text, value) in self.inspector.texts.iter_mut().zip(values) {
			text.synced.clone_from(&value);
			text.input.update(cx, |input, cx| input.set_value(value, window, cx));
		}

		for ((_, slider), value) in self.inspector.knobs.iter().zip(knobs) {
			slider.update(cx, |slider, cx| slider.set_value(value, window, cx));
		}

		self.inspector.synced = Some(key);
	}

	fn commit_field(&mut self, field: Field, window: &mut Window, cx: &mut Context<Self>) {
		let Some(text) = self.inspector.text(field) else { return };
		let typed = text.input.read(cx).value().to_string();

		if typed == text.synced {
			return;
		}

		let command = self
			.document()
			.zip(self.selected_item())
			.and_then(|(document, item)| field_op(document, item, field, &typed));

		if let Some((op, args)) = command {
			// Sent once: the blur that follows Enter finds nothing new.
			if let Some(text) = self.inspector.texts.iter_mut().find(|text| text.field == field) {
				text.synced = typed;
			}

			self.op(op, args, window, cx);
		}
	}

	fn field_row(&self, field: Field, cx: &mut Context<Self>) -> Div {
		let label = FIELDS.iter().find(|(f, _)| *f == field).map_or("", |(_, label)| *label);

		match self.inspector.text(field) {
			Some(text) => prop(label, Input::new(&text.input).small(), cx),
			None => div(),
		}
	}

	fn knob_row(&self, wanted: Knob, cx: &mut Context<Self>) -> Div {
		let Some((knob, slider)) = self.inspector.knobs.iter().find(|(knob, _)| *knob == wanted) else {
			return div();
		};
		let value = slider.read(cx).value().start();

		h_flex()
			.gap_2()
			.min_h(px(28.))
			.child(div().w(px(78.)).flex_shrink_0().child(muted(knob.label(), cx)))
			.child(div().flex_1().min_w_0().child(Slider::new(slider)))
			.child(
				div()
					.w(px(48.))
					.flex_shrink_0()
					.text_right()
					.text_size(px(11.))
					.child(knob.shown(value)),
			)
	}

	/// A row of choices; the current one is filled.
	fn chips(
		&self,
		key: &'static str,
		choices: Vec<(SharedString, bool, &'static str, Value)>,
		cx: &mut Context<Self>,
	) -> Div {
		h_flex()
			.flex_wrap()
			.gap_1()
			.children(
				choices
					.into_iter()
					.enumerate()
					.map(|(index, (label, current, op, args))| {
						let button = Button::new((key, index)).xsmall().label(label).on_click(
							cx.listener(move |editor, _, window, cx| editor.op(op, args.clone(), window, cx)),
						);

						if current { button.primary() } else { button.outline() }
					}),
			)
	}

	pub(super) fn inspector_panel(&self, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let shell = panel(WIDTH, cx).border_l_1();
		let Some(item) = self.selected_item() else {
			return shell.p_3().gap_2().child(section_title("Inspector")).child(muted(
				"Select an item on the timeline to change its timing, position, sound, speed, color and effects.",
				cx,
			));
		};
		let Some(document) = self.document() else { return shell };
		let title = document.label(item);
		let tabs = h_flex()
			.gap_1()
			.p_1()
			.rounded(px(8.))
			.border_1()
			.border_color(p.border)
			.children(tabs_of(item).iter().map(|tab| {
				let tab = *tab;

				Button::new(tab.label())
					.small()
					.ghost()
					.label(tab.label())
					.selected(self.inspector.tab == tab)
					.on_click(cx.listener(move |editor, _, _, cx| {
						editor.inspector.tab = tab;
						cx.notify();
					}))
			}));
		let track = document
			.tracks
			.get(&item.track)
			.map_or_else(String::new, |track| track.name.clone());
		let body = match self.inspector.tab {
			Tab::Video => self.video_tab(item, cx),
			Tab::Audio => self.audio_tab(item, cx),
			Tab::Speed => self.speed_tab(item, cx),
			Tab::Color => self.color_tab(item, cx),
			Tab::Fx => self.fx_tab(item, cx),
		};

		shell
			.child(
				h_flex()
					.px_3()
					.pt_3()
					.gap_2()
					.justify_between()
					.child(
						h_flex()
							.gap_2()
							.min_w_0()
							.child(Icon::new(IconName::Clapperboard).size_4())
							.child(section_title(title).truncate()),
					)
					.when(!track.is_empty(), |this| this.child(badge(Tone::Neutral, track, cx))),
			)
			.child(div().px_3().py_2().child(tabs))
			.child(
				v_flex()
					.id("inspector-body")
					.flex_1()
					.min_h_0()
					.overflow_y_scroll()
					.px_3()
					.pb_3()
					.gap_1()
					.child(body),
			)
	}

	fn video_tab(&self, item: &Item, cx: &mut Context<Self>) -> AnyElement {
		let id = item.id.clone();
		let written = matches!(item.kind.as_str(), "caption" | "text");
		let mut tab = v_flex().gap_1();

		if written {
			tab = tab
				.child(overline("WORDS", cx))
				.children(
					self.inspector
						.text(Field::Text)
						.map(|text| Input::new(&text.input).small()),
				)
				.child(divider(cx));
		}

		tab = tab
			.child(overline("TIMING", cx))
			.child(self.field_row(Field::Start, cx))
			.child(self.field_row(Field::End, cx))
			.child(self.field_row(Field::Duration, cx))
			.when(item.kind == "clip", |this| {
				this.child(self.field_row(Field::InPoint, cx))
			})
			.child(divider(cx))
			.child(overline("TRANSFORM", cx))
			.child(self.field_row(Field::PositionX, cx))
			.child(self.field_row(Field::PositionY, cx))
			.child(self.knob_row(Knob::Scale, cx))
			.child(self.knob_row(Knob::Rotation, cx))
			.child(self.knob_row(Knob::Opacity, cx));

		let flip = item.flip_x;
		let flip_id = id.clone();
		tab = tab.child(prop(
			"Flip horizontal",
			Switch::new("flip")
				.accessibility_label("Flip horizontal")
				.checked(flip)
				.on_click(cx.listener(move |editor, on: &bool, window, cx| {
					editor.op(
						"clip.set_flip",
						json!({"item_id": flip_id, "horizontal": on}),
						window,
						cx,
					);
				})),
			cx,
		));

		if item.kind == "clip" {
			let on = item.stabilization.is_some();
			let asset = item.asset.clone().unwrap_or_default();
			let busy = self.job.is_some();
			let label = match &self.job {
				Some(job) => format!("Analysing {:.0}%", job.progress * 100.),
				None => "Auto-stabilize".to_owned(),
			};
			tab = tab.child(prop(
				label,
				Switch::new("stabilize")
					.accessibility_label("Auto-stabilize")
					.checked(on)
					.disabled(busy)
					.on_click(cx.listener(move |editor, on: &bool, window, cx| {
						editor.stabilize(id.clone(), asset.clone(), *on, window, cx);
					})),
				cx,
			));
		}

		tab.child(divider(cx))
			.child(self.field_row(Field::Name, cx))
			.into_any_element()
	}

	fn audio_tab(&self, item: &Item, cx: &mut Context<Self>) -> AnyElement {
		let id = item.id.clone();
		let voices = ["none", "clear", "warm", "deep", "bright", "radio"]
			.into_iter()
			.map(|voice| {
				let current = item.voice == voice || (voice == "none" && item.voice.is_empty());
				(
					voice.into(),
					current,
					"item.set_audio",
					json!({"item_id": id, "voice": voice}),
				)
			})
			.collect();
		let polish = [
			("studio", "Studio voice"),
			("broadcast", "Broadcast"),
			("room_rescue", "Room rescue"),
		]
		.into_iter()
		.map(|(preset, label)| {
			(
				label.into(),
				false,
				"audio.apply_voice_preset",
				json!({"item_id": id, "preset": preset}),
			)
		})
		.collect();
		let muted_id = id.clone();
		let is_clip = item.kind == "clip";

		v_flex()
			.gap_1()
			.when(item.kind == "audio", |this| {
				this.child(overline("TIMING", cx))
					.child(self.field_row(Field::Start, cx))
					.child(self.field_row(Field::Duration, cx))
					.child(self.field_row(Field::InPoint, cx))
					.child(divider(cx))
			})
			.child(overline("LEVEL", cx))
			.child(self.knob_row(Knob::Volume, cx))
			.child(self.knob_row(Knob::FadeIn, cx))
			.child(self.knob_row(Knob::FadeOut, cx))
			.child(self.knob_row(Knob::Denoise, cx))
			// The core mutes clips only; a sound item is silenced by its volume or its track.
			.when(is_clip, |this| {
				this.child(prop(
					"Mute this clip",
					Switch::new("mute-item")
						.accessibility_label("Mute the clip")
						.checked(item.audio_muted)
						.on_click(cx.listener(move |editor, on: &bool, window, cx| {
							editor.op(
								"item.set_audio",
								json!({"item_id": muted_id, "audio_muted": on}),
								window,
								cx,
							);
						})),
					cx,
				))
			})
			.child(overline("VOICE", cx))
			.child(self.chips("voice", voices, cx))
			.child(overline("POLISH", cx))
			.child(self.chips("polish", polish, cx))
			.into_any_element()
	}

	fn speed_tab(&self, item: &Item, cx: &mut Context<Self>) -> AnyElement {
		let speed = item.speed.map_or(1., |speed| speed.value());
		let id = item.id.clone();
		let choices = [0.5, 0.75, 1., 1.25, 1.5, 2., 4.]
			.into_iter()
			.map(|value: f64| {
				(
					format!("{value}x").into(),
					(speed - value).abs() < 1e-6,
					"clip.set_speed",
					json!({"item_id": id, "speed": format!("{value}x"), "ripple": "track"}),
				)
			})
			.collect();

		v_flex()
			.gap_2()
			.child(overline("SPEED", cx))
			.child(self.chips("speed", choices, cx))
			.child(prop(
				"Play backwards",
				Switch::new("reverse")
					.accessibility_label("Reverse")
					.checked(item.reverse)
					.on_click(cx.listener(move |editor, on: &bool, window, cx| {
						editor.op("clip.set_speed", json!({"item_id": id, "reverse": on}), window, cx);
					})),
				cx,
			))
			.into_any_element()
	}

	fn color_tab(&self, item: &Item, cx: &mut Context<Self>) -> AnyElement {
		let id = item.id.clone();
		let filters = ["none", "grayscale", "sepia", "invert", "warm", "cool"]
			.into_iter()
			.map(|filter| {
				let current = item.filter == filter || (filter == "none" && item.filter.is_empty());
				(
					filter.into(),
					current,
					"clip.set_filter",
					json!({"item_id": id, "filter": filter}),
				)
			})
			.collect();

		v_flex()
			.gap_1()
			.child(overline("GRADE", cx))
			.child(self.knob_row(Knob::Brightness, cx))
			.child(self.knob_row(Knob::Contrast, cx))
			.child(self.knob_row(Knob::Saturation, cx))
			.child(self.knob_row(Knob::Temperature, cx))
			.child(self.knob_row(Knob::Tint, cx))
			.child(self.knob_row(Knob::Hue, cx))
			.child(overline("FILTER", cx))
			.child(self.chips("filter", filters, cx))
			.into_any_element()
	}

	fn transition_menu(&self, item: &Item, edge: &'static str, cx: &mut Context<Self>) -> Div {
		let current = if edge == "in" {
			&item.transition_in
		} else {
			&item.transition_out
		};
		let label = current
			.as_ref()
			.map_or_else(|| "None".to_owned(), |transition| transition.kind.replace('_', " "));
		let id = item.id.clone();
		let entity = cx.entity();
		let button = Button::new(edge)
			.small()
			.outline()
			.label(label)
			.dropdown_menu(move |mut menu, _, _| {
				for kind in [
					"none",
					"fade",
					"slide_left",
					"slide_right",
					"slide_up",
					"zoom",
					"wipe",
					"dip",
					"glitch",
				] {
					let (entity, id) = (entity.clone(), id.clone());
					menu = menu.item(
						PopupMenuItem::new(kind.replace('_', " ")).on_click(move |_, window, cx| {
							let value = if kind == "none" { Value::Null } else { kind.into() };
							let args = json!({"item_id": id, "edge": edge, "kind": value});
							entity.update(cx, |editor, cx| editor.op("item.set_transition", args, window, cx));
						}),
					);
				}

				menu
			});

		prop(format!("Transition {edge}"), button, cx)
	}

	fn fx_tab(&self, item: &Item, cx: &mut Context<Self>) -> AnyElement {
		let id = item.id.clone();
		let animations = [
			("fade_up", "Fade up"),
			("pop", "Pop"),
			("zoom_in", "Zoom in"),
			("slide_left", "Slide left"),
		]
		.into_iter()
		.map(|(preset, label)| {
			(
				label.into(),
				false,
				"text.apply_preset",
				json!({"item_id": id, "preset": preset, "edge": "in"}),
			)
		})
		.collect();
		let mut tab = v_flex()
			.gap_1()
			.child(overline("TRANSITIONS", cx))
			.child(self.transition_menu(item, "in", cx))
			.child(self.transition_menu(item, "out", cx))
			.child(overline("ENTRANCE ANIMATION", cx))
			.child(self.chips("animation", animations, cx));

		if item.kind == "clip" {
			// The command takes the whole list: the other effects go along as they are.
			let kinds: Vec<String> = item.effects.iter().map(|effect| effect.kind.clone()).collect();
			let effects = ["motion_blur", "glow", "vignette", "grain", "rgb_split", "shake"]
				.into_iter()
				.map(|effect| {
					let on = kinds.iter().any(|kind| kind == effect);
					let mut next: Vec<&str> = kinds
						.iter()
						.map(String::as_str)
						.filter(|kind| *kind != effect)
						.collect();

					if !on {
						next.push(effect);
					}

					let next: Vec<Value> = next.into_iter().map(|kind| json!({ "kind": kind })).collect();

					(
						effect.replace('_', " ").into(),
						on,
						"clip.set_effects",
						json!({"item_id": id, "effects": next}),
					)
				})
				.collect();

			tab = tab
				.child(overline("EFFECTS", cx))
				.child(self.chips("effect", effects, cx));
		}

		tab.child(self.knob_row(Knob::Blur, cx)).into_any_element()
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn builds_the_command_of_a_slider() {
		assert_eq!(
			Knob::Scale.op("a", 1.5),
			("item.set_transform", json!({"item_id": "a", "scale": 1.5}))
		);
		assert_eq!(
			Knob::FadeIn.op("a", 0.5),
			("item.set_audio", json!({"item_id": "a", "fade_in": "0.5s"}))
		);
		assert_eq!(
			Knob::Blur.op("a", 4.),
			("clip.set_blur", json!({"item_id": "a", "radius": 4.0}))
		);
	}

	#[test]
	fn reads_slider_values_with_their_defaults() {
		let item = Item {
			fade_in: 15,
			..Item::default()
		};

		assert_eq!(Knob::Scale.value(&item, 30.), 1.);
		assert_eq!(Knob::FadeIn.value(&item, 30.), 0.5);
		assert_eq!(Knob::Opacity.shown(0.5), "50%");
	}

	#[test]
	fn offers_only_the_tabs_of_the_item() {
		let audio = Item {
			kind: "audio".to_owned(),
			..Item::default()
		};

		assert_eq!(tabs_of(&audio), [Tab::Audio, Tab::Speed]);
	}
}
