//! Writes the mix to an audio file at its loudness target and says what was measured in it.

use std::path::PathBuf;

use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::{Disableable, Sizable, WindowExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, SharedString, Window, div, px};
use serde::Deserialize;
use serde_json::json;

use super::editor::Editor;
use super::model::{Loudness, decibels};
use crate::load;
use crate::screens::video::shared::files::save_copy;
use crate::theme::{MONO, palette};
use crate::ui::{muted, overline};

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
struct Written {
	path: String,
	bytes: u64,
	duration_ms: u64,
	#[serde(rename = "final")]
	measured: Option<Loudness>,
}

struct ExportDialog {
	base: String,
	format: &'static str,
	library: bool,
	written: Option<Written>,
	problem: Option<SharedString>,
	busy: bool,
}

impl ExportDialog {
	fn start(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("{}/export", self.base);
		let body = json!({"format": self.format, "to_library": self.library});
		self.busy = true;
		self.problem = None;
		cx.notify();

		load::call_in(
			window,
			cx,
			move |client| client.post::<Written>(&path, &body),
			|dialog, result, _, _| {
				dialog.busy = false;
				match result {
					Ok(written) => dialog.written = Some(written),
					Err(error) => dialog.problem = Some(error.to_string().into()),
				}
			},
		);
	}
}

impl Render for ExportDialog {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let p = palette(cx);
		let formats = [
			("wav", "WAV"),
			("mp3", "MP3"),
			("flac", "FLAC"),
			("aac", "AAC"),
			("opus", "Opus"),
		];

		v_flex()
			.gap_3()
			.text_size(px(13.))
			.child(overline("FORMAT", cx))
			.child(h_flex().gap_1().children(formats.into_iter().map(|(format, label)| {
				let button = Button::new(label)
					.small()
					.label(label)
					.on_click(cx.listener(move |dialog, _, _, cx| {
						dialog.format = format;
						dialog.written = None;
						cx.notify();
					}));

				if self.format == format {
					button.primary()
				} else {
					button.outline()
				}
			})))
			.child(
				gpui_kit::component::switch::Switch::new("library")
					.label("Keep it in the media library")
					.checked(self.library)
					.on_click(cx.listener(|dialog, on: &bool, _, cx| {
						dialog.library = *on;
						cx.notify();
					})),
			)
			.when_some(self.written.clone(), |this, written| {
				let measured = written.measured.clone().unwrap_or_default();

				this.child(
					div()
						.p_2()
						.rounded(px(6.))
						.border_1()
						.border_color(p.success)
						.font_family(MONO)
						.text_size(px(11.))
						.child(written.path.clone()),
				)
				.child(muted(
					format!(
						"{:.1} s · {:.0} kB · {} · true peak {}",
						written.duration_ms as f64 / 1000.,
						written.bytes as f64 / 1000.,
						decibels(measured.integrated_lufs, "LUFS"),
						decibels(measured.true_peak_dbtp, "dBTP"),
					),
					cx,
				))
			})
			.children(
				self.problem
					.clone()
					.map(|problem| div().text_color(p.danger).child(problem)),
			)
			.child(
				h_flex()
					.justify_end()
					.gap_2()
					.child(
						Button::new("close")
							.outline()
							.label("Close")
							.on_click(cx.listener(|_, _, window, cx| window.close_dialog(cx))),
					)
					.when_some(self.written.clone(), |this, written| {
						let path = PathBuf::from(written.path);
						let shown = path.clone();

						this.child(
							Button::new("reveal")
								.outline()
								.label("Show in folder")
								.on_click(move |_, _, cx| cx.reveal_path(&shown)),
						)
						.child(
							Button::new("save")
								.outline()
								.label("Save a copy…")
								.on_click(cx.listener(move |_, _, window, cx| save_copy(window, cx, path.clone()))),
						)
					})
					.child(
						Button::new("start")
							.primary()
							.label("Export")
							.loading(self.busy)
							.disabled(self.busy)
							.on_click(cx.listener(|dialog, _, window, cx| dialog.start(window, cx))),
					),
			)
	}
}

impl Editor {
	pub(super) fn open_export(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(name) = self.sound.as_ref().map(|sound| sound.document.name.clone()) else {
			return;
		};
		let base = self.base();
		let title = SharedString::from(format!("Export sound · {name}"));
		let view = cx.new(|_| ExportDialog {
			base,
			format: "wav",
			library: false,
			written: None,
			problem: None,
			busy: false,
		});

		window.open_dialog(cx, move |dialog, _, _| {
			dialog.w(px(500.)).title(title.clone()).child(view.clone())
		});
	}
}
