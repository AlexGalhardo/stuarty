//! How the colours, the type samples and the logo are drawn.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::{Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, App, Context, Div, Hsla, ObjectFit, SharedString, div, img, px, rgb};

use super::kit::{INK, Kit, PAPER, readability, rgb_of, title};
use super::{BrandScreen, Data, dialogs};
use crate::theme::{FONT, MONO, palette};
use crate::ui::{Tone, badge, card, empty, muted, row};

impl BrandScreen {
	fn swatch(&self, name: &str, hex: &str, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let value = rgb_of(hex);
		let fill: Hsla = value.map_or(p.raised, |v| rgb(v).into());
		let note = value.map(|v| {
			let (ratio, level, light_text) = readability(v);
			let tone = if ratio >= 4.5 { Tone::Success } else { Tone::Warning };
			(tone, format!("{level} {ratio:.1}:1"), light_text)
		});
		let text: Hsla = match &note {
			Some((_, _, true)) => rgb(PAPER).into(),
			_ => rgb(INK).into(),
		};
		let (edit, remove) = (name.to_owned(), name.to_owned());

		v_flex()
			.min_w_0()
			.gap_2()
			.p(px(10.))
			.rounded(px(8.))
			.border_1()
			.border_color(p.border)
			.bg(p.raised)
			.child(
				div()
					.h(px(56.))
					.flex()
					.items_center()
					.justify_center()
					.rounded(px(6.))
					.border_1()
					.border_color(p.border)
					.bg(fill)
					.text_color(text)
					.font_semibold()
					.child("Aa"),
			)
			.child(div().font_semibold().truncate().child(title(name)))
			.child(
				h_flex()
					.justify_between()
					.gap_1()
					.child(crate::ui::mono(hex.to_owned()).text_color(p.muted))
					.children(note.map(|(tone, label, _)| badge(tone, label, cx))),
			)
			.child(
				h_flex()
					.gap_1()
					.child(
						Button::new(SharedString::from(format!("edit-{name}")))
							.ghost()
							.xsmall()
							.label("Edit")
							.on_click(
								cx.listener(move |screen, _, window, cx| screen.colour(Some(edit.clone()), window, cx)),
							),
					)
					.child(
						Button::new(SharedString::from(format!("remove-{name}")))
							.ghost()
							.xsmall()
							.label("Remove")
							.on_click(cx.listener(move |screen, _, window, cx| {
								let name = remove.clone();
								screen.save(
									move |kit| {
										kit.colors.remove(&name);
									},
									window,
									cx,
								);
							})),
					),
			)
	}

	fn colours(&self, kit: &Kit, cx: &mut Context<Self>) -> Div {
		let swatches: Vec<Div> = kit
			.colors
			.iter()
			.map(|(name, hex)| self.swatch(name, hex, cx))
			.collect();

		card(cx)
			.child(
				h_flex()
					.justify_between()
					.child(div().font_semibold().child("Brand Colour Palette"))
					.child(badge(Tone::Success, "Used by templates and agents", cx)),
			)
			.map(|this| {
				if swatches.is_empty() {
					this.child(empty(
						IconName::Palette,
						"No colours yet",
						"Add the colours your videos, thumbnails and posts use.",
						cx,
					))
				} else {
					this.child(div().grid().grid_cols(5).gap(px(12.)).children(swatches))
				}
			})
	}

	/// A sample line in a face this app has loaded; other faces are only named.
	fn sample(
		face: &'static str,
		weight: f32,
		text: &'static str,
		about: String,
		origin: &'static str,
		cx: &App,
	) -> Div {
		let p = palette(cx);

		row(cx)
			.bg(p.background)
			.justify_between()
			.child(
				v_flex()
					.min_w_0()
					.child(
						div()
							.font_family(face)
							.font_weight(gpui_kit::FontWeight(weight))
							.text_size(px(if weight >= 700. { 17. } else { 14. }))
							.child(text),
					)
					.child(muted(about, cx)),
			)
			.child(badge(Tone::Neutral, origin, cx))
	}

	fn typography(&self, data: &Data, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let loaded = |family: &str| data.bundled.iter().any(|f| f.family == family);
		let mut samples = Vec::new();

		if loaded(FONT) {
			for (weight, text, role) in [
				(700., "Five Filming Mistakes", "Thumbnail display"),
				(700., "LIGHT FROM THE FRONT", "Vertical captions"),
				(400., "Clear, readable editorial prose.", "Body and subtitles"),
			] {
				let about = format!("{role} \u{b7} {FONT} {weight:.0}");
				samples.push(Self::sample(FONT, weight, text, about, "Bundled", cx));
			}
		}

		if loaded(MONO) {
			let about = format!("Timecodes and specs \u{b7} {MONO} 500");
			samples.push(Self::sample(
				MONO,
				500.,
				"1080x1920 \u{b7} 30fps \u{b7} -14 LUFS",
				about,
				"Bundled",
				cx,
			));
		}

		let others = data
			.bundled
			.iter()
			.filter(|f| f.family != FONT && f.family != MONO)
			.map(|f| f.family.clone())
			.collect::<Vec<_>>()
			.join(", ");

		let brand: Vec<Div> = data
			.kit
			.fonts
			.iter()
			.map(|(family, font)| {
				let weights = font
					.files
					.iter()
					.map(|f| f.weight.to_string())
					.collect::<Vec<_>>()
					.join(", ");
				let removed = family.clone();

				row(cx)
					.bg(p.background)
					.justify_between()
					.child(
						v_flex()
							.min_w_0()
							.child(div().font_semibold().child(family.clone()))
							.child(muted(format!("Brand font \u{b7} weights {weights}"), cx)),
					)
					.child(
						Button::new(SharedString::from(format!("remove-font-{family}")))
							.ghost()
							.small()
							.label("Remove")
							.on_click(cx.listener(move |screen, _, window, cx| {
								let family = removed.clone();
								screen.save(
									move |kit| {
										kit.fonts.remove(&family);
									},
									window,
									cx,
								);
							})),
					)
			})
			.collect();

		card(cx)
			.child(
				h_flex()
					.justify_between()
					.child(div().font_semibold().child("Typography Pairing"))
					.child(
						Button::new("add-font")
							.outline()
							.small()
							.icon(IconName::Plus)
							.label("Add font")
							.on_click(cx.listener(|_, _, window, cx| {
								let refresh = Self::refresher(cx);
								dialogs::open_font(window, cx, refresh);
							})),
					),
			)
			.children(brand)
			.children(samples)
			.children((!others.is_empty()).then(|| muted(format!("Also bundled: {others}."), cx)))
	}

	fn logos(&self, kit: &Kit, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let picture = self.thumbs.get(&kit.logo);
		let tile = |background: u32, label: &'static str, ink: u32| {
			let text: Hsla = rgb(ink).into();

			v_flex()
				.flex_1()
				.h(px(110.))
				.items_center()
				.justify_center()
				.gap_2()
				.rounded(px(6.))
				.border_1()
				.border_color(p.border)
				.bg(rgb(background))
				.children(
					picture
						.clone()
						.map(|image| img(image).h(px(60.)).w(px(140.)).object_fit(ObjectFit::Contain)),
				)
				.child(div().text_size(px(12.)).text_color(text.opacity(0.7)).child(label))
		};
		let has_logo = !kit.logo.is_empty();

		card(cx)
			.child(
				h_flex()
					.justify_between()
					.child(div().font_semibold().child("Logo and watermark"))
					.child(
						h_flex()
							.gap_2()
							.when(has_logo, |this| {
								this.child(Button::new("remove-logo").ghost().small().label("Remove").on_click(
									cx.listener(|screen, _, window, cx| {
										screen.save(|kit| kit.logo.clear(), window, cx);
									}),
								))
							})
							.child(
								Button::new("upload-logo")
									.outline()
									.small()
									.icon(IconName::Upload)
									.label("Upload logo")
									.on_click(cx.listener(|screen, _, window, cx| screen.choose_logo(window, cx))),
							),
					),
			)
			.map(|this| {
				if has_logo {
					this.child(
						h_flex()
							.gap_3()
							.child(tile(INK, "On dark", PAPER))
							.child(tile(0xFAF9F5, "On light", INK)),
					)
				} else {
					this.child(empty(
						IconName::Image,
						"No logo yet",
						"A PNG with a transparent background works on both canvases.",
						cx,
					))
				}
			})
	}

	pub(super) fn content(&self, data: &Data, cx: &mut Context<Self>) -> AnyElement {
		v_flex()
			.gap_4()
			.child(self.colours(&data.kit, cx))
			.child(
				h_flex()
					.items_start()
					.gap_4()
					.child(self.typography(data, cx).flex_1().min_w_0())
					.child(self.logos(&data.kit, cx).w(px(440.)).flex_shrink_0()),
			)
			.into_any_element()
	}
}
