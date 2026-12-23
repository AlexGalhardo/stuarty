//! The right panel: the FX rack of a track or the master (with the 6-band equaliser), loudness and the clip.

use std::collections::HashMap;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::slider::{Slider, SliderEvent, SliderState};
use gpui_kit::component::switch::Switch;
use gpui_kit::component::{Selectable, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Div, Entity, PathBuilder, Window, canvas, div, point, px};
use serde::Deserialize;
use serde_json::{Value, json};

use super::editor::Editor;
use super::model::{Clip, Fx, decibels};
use crate::load;
use crate::screens::video::shared::widgets::panel;
use crate::theme::palette;
use crate::ui::{Tone, badge, muted, overline, section_title};

const WIDTH: f32 = 340.;

/// A parameter a slider offers: name, label, unit, smallest, largest, default (SDD-004 section 7.1).
type Param = (&'static str, &'static str, &'static str, f32, f32, f32);

fn params(kind: &str) -> &'static [Param] {
	match kind {
		"eq" => &[
			("b1_gain_db", "Band 1", "dB", -24., 24., 0.),
			("b2_gain_db", "Band 2", "dB", -24., 24., 0.),
			("b3_gain_db", "Band 3", "dB", -24., 24., 0.),
			("b4_gain_db", "Band 4", "dB", -24., 24., 0.),
			("b5_gain_db", "Band 5", "dB", -24., 24., 0.),
			("b6_gain_db", "Band 6", "dB", -24., 24., 0.),
			("hp_hz", "High pass", "Hz", 0., 1000., 0.),
		],
		"compressor" => &[
			("threshold_db", "Threshold", "dB", -60., 0., -18.),
			("ratio", "Ratio", ":1", 1., 20., 3.),
			("makeup_db", "Makeup", "dB", -12., 24., 0.),
		],
		"limiter" => &[("ceiling_db", "Ceiling", "dBTP", -20., 0., -1.)],
		"gate" => &[("threshold_db", "Threshold", "dB", -80., 0., -50.)],
		"deesser" => &[
			("threshold_db", "Threshold", "dB", -60., 0., -30.),
			("frequency_hz", "Frequency", "Hz", 2000., 12000., 6500.),
		],
		"noise_reduction" => &[("strength", "Noise reduction", "%", 0., 1., 0.5)],
		"reverb" => &[("room", "Room", "%", 0., 1., 0.5), ("mix", "Mix", "%", 0., 1., 0.2)],
		"delay" => &[
			("time_ms", "Time", "ms", 1., 2000., 350.),
			("mix", "Mix", "%", 0., 1., 0.25),
		],
		_ => &[],
	}
}

const KINDS: [(&str, &str); 8] = [
	("eq", "6-Band Parametric EQ"),
	("noise_reduction", "Noise Reduction"),
	("deesser", "De-Esser"),
	("compressor", "Compressor"),
	("gate", "Gate"),
	("limiter", "True Peak Limiter"),
	("reverb", "Reverb"),
	("delay", "Delay"),
];

fn name_of(kind: &str) -> &'static str {
	KINDS
		.into_iter()
		.find(|(k, _)| *k == kind)
		.map_or("Effect", |(_, name)| name)
}

fn shown(unit: &str, value: f32) -> String {
	match unit {
		"%" => format!("{:.0}%", value * 100.),
		":1" => format!("{value:.1}:1"),
		"Hz" if value == 0. => "Off".to_owned(),
		"Hz" | "ms" => format!("{value:.0} {unit}"),
		_ => format!("{value:.1} {unit}"),
	}
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Tab {
	Effects,
	Loudness,
	Clip,
}

/// The response of an equaliser as the server computes it.
#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Curve {
	frequency: Vec<f64>,
	response: Vec<f64>,
}

impl Curve {
	/// The points of the curve in a box of 0 to 1: frequency on a logarithmic axis, ±24 dB top to bottom.
	fn points(&self) -> Vec<(f32, f32)> {
		let (low, high) = (20f64.ln(), 20_000f64.ln());

		self.frequency
			.iter()
			.zip(&self.response)
			.map(|(hz, db)| {
				let x = (hz.max(20.).ln() - low) / (high - low);
				let y = 0.5 - db / 48.;

				(x.clamp(0., 1.) as f32, y.clamp(0., 1.) as f32)
			})
			.collect()
	}
}

pub struct Rack {
	tab: Tab,
	/// Sliders by effect id and parameter.
	sliders: HashMap<(String, &'static str), Entity<SliderState>>,
	/// Gain and fades of the selected clip.
	clip_gain: Entity<SliderState>,
	fade_in: Entity<SliderState>,
	fade_out: Entity<SliderState>,
	curves: HashMap<String, Curve>,
	synced: Option<(i64, Option<String>)>,
}

impl Rack {
	pub fn new(window: &mut Window, cx: &mut Context<Editor>) -> Self {
		let slider = |window: &mut Window,
		              cx: &mut Context<Editor>,
		              (min, max, step): (f32, f32, f32),
		              op: fn(f32, i64) -> (&'static str, Value)| {
			let state = cx.new(|_| SliderState::new().min(min).max(max).step(step));
			cx.subscribe_in(
				&state,
				window,
				move |editor, _, event: &SliderEvent, window, cx| match event {
					SliderEvent::Change(_) => cx.notify(),
					SliderEvent::Release(value) => {
						let rate = editor.sound.as_ref().map_or(48_000, |sound| sound.document.sample_rate);
						let (name, args) = op(value.start(), rate);
						editor.clip_op(name, args, window, cx);
					}
				},
			)
			.detach();

			state
		};

		Self {
			tab: Tab::Effects,
			sliders: HashMap::new(),
			clip_gain: slider(window, cx, (-60., 24., 0.5), |value, _| {
				("clip.set_gain", json!({"gain_db": f64::from(value)}))
			}),
			fade_in: slider(window, cx, (0., 5., 0.1), |value, rate| {
				(
					"clip.set_fade",
					json!({"fade_in": (f64::from(value) * rate as f64).round() as i64}),
				)
			}),
			fade_out: slider(window, cx, (0., 5., 0.1), |value, rate| {
				(
					"clip.set_fade",
					json!({"fade_out": (f64::from(value) * rate as f64).round() as i64}),
				)
			}),
			curves: HashMap::new(),
			synced: None,
		}
	}

	pub fn forget(&mut self) {
		self.synced = None;
	}
}

impl Editor {
	pub(super) fn sync_rack(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(sound) = &self.sound else { return };
		let key = (sound.revision, self.selected.clone());

		let document = &sound.document;
		let chains = document
			.tracks
			.iter()
			.flat_map(|track| &track.fx)
			.chain(&document.master.fx);
		let effects: Vec<Fx> = chains.cloned().collect();
		let rate = document.rate();
		let clip: Option<Clip> = self
			.selected
			.as_ref()
			.and_then(|id| document.clip(id))
			.map(|(_, clip)| clip.clone());
		let changed = self.rack.synced.as_ref() != Some(&key);
		let revision_changed = self.rack.synced.as_ref().is_none_or(|(revision, _)| *revision != key.0);

		if !changed {
			return;
		}

		self.rack.synced = Some(key);

		for fx in &effects {
			for &(param, _, _, min, max, default) in params(&fx.kind) {
				let value = fx.params.get(param).map_or(default, |value| *value as f32);
				let slider = self.rack.sliders.entry((fx.id.clone(), param)).or_insert_with(|| {
					let step = ((max - min) / 200.).max(0.01);
					let state = cx.new(|_| SliderState::new().min(min).max(max).step(step));
					let id = fx.id.clone();
					cx.subscribe_in(
						&state,
						window,
						move |editor, _, event: &SliderEvent, window, cx| match event {
							SliderEvent::Change(_) => cx.notify(),
							SliderEvent::Release(value) => {
								let mut values = json!({});
								values[param] = ((f64::from(value.start()) * 100.).round() / 100.).into();
								editor.op("fx.set", json!({"fx_id": id, "params": values}), window, cx);
							}
						},
					)
					.detach();

					state
				});
				slider.update(cx, |slider, cx| slider.set_value(value, window, cx));
			}

			if fx.kind == "eq" && revision_changed {
				self.fetch_curve(fx.id.clone(), cx);
			}
		}

		if let Some(clip) = clip {
			let values = [
				(&self.rack.clip_gain, clip.gain_db as f32),
				(&self.rack.fade_in, (clip.fade_in as f64 / rate) as f32),
				(&self.rack.fade_out, (clip.fade_out as f64 / rate) as f32),
			];

			for (slider, value) in values {
				slider.update(cx, |slider, cx| slider.set_value(value, window, cx));
			}
		}
	}

	fn fetch_curve(&mut self, fx_id: String, cx: &mut Context<Self>) {
		let path = format!("{}/loudness?fx_id={fx_id}", self.base());

		load::call(
			cx,
			move |client| client.get::<Curve>(&path),
			move |editor, result, _| {
				// Without the curve the band sliders still say what is set.
				if let Ok(curve) = result {
					editor.rack.curves.insert(fx_id, curve);
				}
			},
		);
	}

	fn slider_row(label: &str, slider: &Entity<SliderState>, unit: &str, cx: &mut Context<Self>) -> Div {
		let value = slider.read(cx).value().start();

		h_flex()
			.gap_2()
			.min_h(px(26.))
			.child(div().w(px(92.)).flex_shrink_0().child(muted(label.to_owned(), cx)))
			.child(div().flex_1().min_w_0().child(Slider::new(slider)))
			.child(
				div()
					.w(px(64.))
					.flex_shrink_0()
					.text_right()
					.text_size(px(11.))
					.child(shown(unit, value)),
			)
	}

	fn curve(&self, fx: &Fx, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let points = self.rack.curves.get(&fx.id).map(Curve::points).unwrap_or_default();
		let (line, grid) = (p.agent, p.border);

		div()
			.h(px(104.))
			.rounded(px(6.))
			.border_1()
			.border_color(p.border)
			.bg(p.sunken)
			.child(
				canvas(
					|_, _, _| {},
					move |bounds, _, window, _| {
						let at = |x: f32, y: f32| {
							point(
								bounds.origin.x + bounds.size.width * x,
								bounds.origin.y + bounds.size.height * y,
							)
						};
						let mut zero = PathBuilder::stroke(px(1.));
						zero.move_to(at(0., 0.5));
						zero.line_to(at(1., 0.5));

						if let Ok(path) = zero.build() {
							window.paint_path(path, grid);
						}

						let mut curve = PathBuilder::stroke(px(2.));

						for (index, (x, y)) in points.iter().enumerate() {
							if index == 0 {
								curve.move_to(at(*x, *y));
							} else {
								curve.line_to(at(*x, *y));
							}
						}

						// A curve not loaded yet has no path to build.
						if let Ok(path) = curve.build() {
							window.paint_path(path, line);
						}
					},
				)
				.size_full(),
			)
	}

	fn effect_card(&self, index: usize, fx: &Fx, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let toggle = fx.id.clone();
		let remove = fx.id.clone();
		let mut card = v_flex()
			.flex_shrink_0()
			.p_2()
			.gap_1()
			.rounded(px(8.))
			.border_1()
			.border_color(p.border)
			.bg(p.raised)
			.child(
				h_flex()
					.justify_between()
					.child(div().font_semibold().child(name_of(&fx.kind)))
					.child(
						h_flex()
							.gap_1()
							.child(
								Switch::new(("fx", index))
									.accessibility_label("Effect enabled")
									.checked(fx.enabled)
									.on_click(cx.listener(move |editor, on: &bool, window, cx| {
										editor.op("fx.set", json!({"fx_id": toggle, "enabled": on}), window, cx);
									})),
							)
							.child(
								Button::new(("fx-remove", index))
									.xsmall()
									.ghost()
									.icon(IconName::X)
									.tooltip("Remove the effect")
									.on_click(cx.listener(move |editor, _, window, cx| {
										editor.op("fx.remove", json!({ "fx_id": remove }), window, cx);
									})),
							),
					),
			);

		if fx.kind == "eq" {
			card = card.child(self.curve(fx, cx));
		}

		for &(param, label, unit, ..) in params(&fx.kind) {
			if let Some(slider) = self.rack.sliders.get(&(fx.id.clone(), param)) {
				card = card.child(Self::slider_row(label, slider, unit, cx));
			}
		}

		card
	}

	fn effects_tab(&self, cx: &mut Context<Self>) -> Div {
		let Some(sound) = &self.sound else { return div() };
		let target = self.track.clone();
		let chain = sound.document.chain(target.as_deref());
		let name = target.clone().unwrap_or_else(|| "master".to_owned());
		let entity = cx.entity();
		let for_add = name.clone();
		let add = Button::new("fx-add")
			.small()
			.outline()
			.icon(IconName::Plus)
			.label("Add effect")
			.dropdown_menu(move |mut menu, _, _| {
				for (kind, label) in KINDS {
					let (entity, target) = (entity.clone(), for_add.clone());
					menu = menu.item(PopupMenuItem::new(label).on_click(move |_, window, cx| {
						let args = json!({"target": target, "kind": kind});
						entity.update(cx, |editor, cx| editor.op("fx.add", args, window, cx));
					}));
				}

				menu
			});
		let entity = cx.entity();
		let preset = Button::new("fx-preset")
			.small()
			.outline()
			.label("Preset")
			.dropdown_menu(move |mut menu, _, _| {
				for preset in [
					"voice",
					"voice_with_music",
					"podcast",
					"clean_noisy_room",
					"studio",
					"broadcast",
					"room_rescue",
					"warm_room",
					"smooth_deesser",
				] {
					let (entity, target) = (entity.clone(), name.clone());
					menu = menu.item(
						PopupMenuItem::new(preset.replace('_', " ")).on_click(move |_, window, cx| {
							let args = json!({"target": target, "preset": preset});
							entity.update(cx, |editor, cx| editor.op("fx.apply_preset", args, window, cx));
						}),
					);
				}

				menu
			});
		let master = self.track.is_none();

		v_flex()
			.gap_2()
			.child(
				h_flex().gap_2().child(add).child(preset).child(
					Button::new("master")
						.small()
						.ghost()
						.label("Master")
						.selected(master)
						.tooltip("Effects of the whole mix; choose a track to leave")
						.on_click(cx.listener(|editor, _, window, cx| {
							editor.track = None;
							editor.sync_rack(window, cx);
							cx.notify();
						})),
				),
			)
			.when(chain.is_empty(), |this| {
				this.child(muted("No effects on this chain.", cx))
			})
			.children(
				chain
					.iter()
					.enumerate()
					.map(|(index, fx)| self.effect_card(index, fx, cx)),
			)
	}

	fn loudness_tab(&self, cx: &mut Context<Self>) -> Div {
		let Some(sound) = &self.sound else { return div() };
		let loudness = self
			.measure
			.as_ref()
			.map(|(_, measure)| measure.loudness.clone())
			.unwrap_or_default();
		let target = sound.document.master.target_lufs;
		let presets = [
			("youtube", "YouTube"),
			("podcast_stereo", "Podcast stereo"),
			("podcast_mono", "Podcast mono"),
			("broadcast", "Broadcast"),
		];

		v_flex()
			.gap_2()
			.child(overline("TARGET OF THE EXPORT", cx))
			.child(muted(
				target.map_or_else(
					|| "No target: the mix is exported as it is.".to_owned(),
					|target| {
						format!(
							"{target} LUFS, true peak at most {} dBTP.",
							sound.document.master.ceiling_dbtp
						)
					},
				),
				cx,
			))
			.child(
				h_flex()
					.flex_wrap()
					.gap_1()
					.children(presets.into_iter().enumerate().map(|(index, (preset, label))| {
						Button::new(("target", index))
							.xsmall()
							.outline()
							.label(label)
							.on_click(cx.listener(move |editor, _, window, cx| {
								editor.op("loudness.normalize", json!({ "preset": preset }), window, cx);
							}))
					})),
			)
			.child(overline("MEASURED, BEFORE THE TARGET", cx))
			.child(muted(
				format!("Integrated: {}", decibels(loudness.integrated_lufs, "LUFS")),
				cx,
			))
			.child(muted(
				format!("True peak: {}", decibels(loudness.true_peak_dbtp, "dBTP")),
				cx,
			))
			.child(muted(format!("Loudness range: {:.1} LU", loudness.lra), cx))
			.child(muted(format!("Noise floor: {:.1} dBFS", loudness.noise_floor_dbfs), cx))
	}

	fn clip_tab(&self, cx: &mut Context<Self>) -> Div {
		let clip = self.sound.as_ref().zip(self.selected.as_ref()).and_then(|(sound, id)| {
			sound
				.document
				.clip(id)
				.map(|(_, clip)| (clip.clone(), sound.document.clone()))
		});
		let Some((clip, document)) = clip else {
			return div().child(muted("Select a clip on a track to edit it.", cx));
		};
		let name = document
			.assets
			.get(&clip.asset)
			.map_or_else(String::new, |asset| asset.name.clone());
		let speeds = [500, 750, 1000, 1250, 1500, 2000];
		let button = |id: &'static str, label: &'static str, op: &'static str, args: Value, cx: &mut Context<Self>| {
			Button::new(id)
				.xsmall()
				.outline()
				.label(label)
				.on_click(cx.listener(move |editor, _, window, cx| editor.clip_op(op, args.clone(), window, cx)))
		};
		let half_second = document.sample_rate / 2;

		v_flex()
			.gap_2()
			.child(div().font_semibold().truncate().child(name))
			.child(muted(
				format!(
					"Starts {:.2} s · lasts {:.2} s",
					document.seconds(clip.start),
					document.seconds(clip.length)
				),
				cx,
			))
			.child(Self::slider_row("Gain", &self.rack.clip_gain, "dB", cx))
			.child(Self::slider_row("Fade in", &self.rack.fade_in, "s", cx))
			.child(Self::slider_row("Fade out", &self.rack.fade_out, "s", cx))
			.child(overline("SPEED", cx))
			.child(
				h_flex()
					.flex_wrap()
					.gap_1()
					.children(speeds.into_iter().enumerate().map(|(index, speed)| {
						let button = Button::new(("speed", index))
							.xsmall()
							.label(format!("{}x", f64::from(speed) / 1000.))
							.on_click(cx.listener(move |editor, _, window, cx| {
								editor.clip_op("clip.set_speed", json!({ "speed": speed }), window, cx);
							}));

						if clip.speed == i64::from(speed) {
							button.primary()
						} else {
							button.outline()
						}
					})),
			)
			.child(overline("EDIT", cx))
			.child(
				h_flex()
					.flex_wrap()
					.gap_1()
					.child(button("reverse", "Reverse", "clip.reverse", json!({}), cx).selected(clip.reverse))
					.child(button(
						"silences",
						"Remove silences",
						"clip.remove_silences",
						json!({}),
						cx,
					))
					.child(button(
						"crossfade",
						"Crossfade with the next",
						"clip.crossfade",
						json!({ "length": half_second }),
						cx,
					)),
			)
	}

	pub(super) fn rack_panel(&self, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let Some(sound) = &self.sound else { return div() };
		let title = self
			.track
			.as_deref()
			.and_then(|id| sound.document.track(id))
			.map_or_else(|| "Master".to_owned(), |track| track.name.clone());
		let active = sound
			.document
			.chain(self.track.as_deref())
			.iter()
			.filter(|fx| fx.enabled)
			.count();
		let tab = self.rack.tab;
		let body = match tab {
			Tab::Effects => self.effects_tab(cx),
			Tab::Loudness => self.loudness_tab(cx),
			Tab::Clip => self.clip_tab(cx),
		};
		let tabs = [
			(Tab::Effects, "FX Rack"),
			(Tab::Loudness, "Loudness"),
			(Tab::Clip, "Clip"),
		];

		panel(WIDTH, cx)
			.border_l_1()
			.child(
				h_flex()
					.px_3()
					.pt_3()
					.gap_2()
					.justify_between()
					.child(section_title(format!("FX Rack · {title}")).truncate())
					.child(badge(Tone::Agent, format!("{active} active"), cx)),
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
									editor.rack.tab = value;
									cx.notify();
								}))
						})),
				),
			)
			.child(
				div()
					.id("rack-body")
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
	fn places_the_curve_on_logarithmic_axes() {
		let curve = Curve {
			frequency: vec![20., 20_000., 20_000.],
			response: vec![0., 24., -48.],
		};

		assert_eq!(curve.points(), [(0., 0.5), (1., 0.), (1., 1.)]);
	}

	#[test]
	fn writes_the_values_with_their_units() {
		assert_eq!(shown("%", 0.65), "65%");
		assert_eq!(shown("Hz", 0.), "Off");
		assert_eq!(shown("dB", -2.), "-2.0 dB");
		assert_eq!(shown(":1", 3.5), "3.5:1");
		assert_eq!(name_of("eq"), "6-Band Parametric EQ");
	}
}
