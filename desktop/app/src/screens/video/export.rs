//! The export dialog (design 17): preset, check against the platform, job progress and where the file went.

use std::path::PathBuf;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::progress::Progress;
use gpui_kit::component::{Disableable, Icon, Sizable, StyledExt, WindowExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, SharedString, Window, div, px};
use serde::Deserialize;
use serde_json::{Value, json};

use super::editor::Editor;
use super::shared::files::save_copy;
use super::shared::format::clock;
use super::shared::jobs::{self, Job};
use crate::api::{ApiError, encode};
use crate::load::{self, Load};
use crate::theme::{MONO, palette};
use crate::ui::{failure, loading, muted, overline};

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Targets {
	width: u32,
	height: u32,
	audio_kbps: u32,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Preset {
	id: String,
	label: String,
	codecs: Vec<String>,
	targets: Targets,
}

#[derive(Deserialize)]
struct Presets {
	presets: Vec<Preset>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
struct Finding {
	message: String,
	severity: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
struct Check {
	ok: bool,
	estimated_bytes: u64,
	duration_ms: u64,
	findings: Vec<Finding>,
}

pub struct ExportDialog {
	base: String,
	timeline: String,
	presets: Load<Vec<Preset>>,
	preset: String,
	check: Load<Check>,
	job: Option<Job>,
	problem: Option<SharedString>,
	starting: bool,
}

/// The preset that suits the shape of the frame.
fn default_preset(width: u32, height: u32) -> &'static str {
	if height > width { "instagram-reels" } else { "x-video" }
}

fn megabytes(bytes: u64) -> String {
	format!("{:.1} MB", bytes as f64 / 1_000_000.)
}

/// The file of a finished export batch.
fn exported_path(job: &Job) -> Option<PathBuf> {
	job.result
		.as_ref()?
		.pointer("/batch/items/0/result/path")
		.and_then(Value::as_str)
		.map(PathBuf::from)
}

impl ExportDialog {
	fn new(base: String, timeline: String, size: (u32, u32), cx: &mut Context<Self>) -> Self {
		let mut dialog = Self {
			base,
			timeline,
			presets: Load::Loading,
			preset: default_preset(size.0, size.1).to_owned(),
			check: Load::Loading,
			job: None,
			problem: None,
			starting: false,
		};
		dialog.load(cx);
		dialog
	}

	fn load(&mut self, cx: &mut Context<Self>) {
		self.presets = Load::Loading;
		load::call(
			cx,
			|client| client.get::<Presets>("/export-presets").map(|presets| presets.presets),
			|dialog, result, cx| {
				dialog.presets = result.into();
				dialog.check_preset(cx);
			},
		);
	}

	fn check_preset(&mut self, cx: &mut Context<Self>) {
		let path = format!(
			"{}/export-check?preset={}&timeline_id={}",
			self.base,
			encode(&self.preset),
			encode(&self.timeline)
		);
		self.check = Load::Loading;
		load::call(
			cx,
			move |client| client.get::<Check>(&path),
			|dialog, result, _| dialog.check = result.into(),
		);
	}

	fn start(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("{}/export-batches", self.base);
		let body = json!({"items": [{"preset": self.preset}], "timeline_id": self.timeline});
		self.starting = true;
		self.problem = None;
		cx.notify();

		load::call_in(
			window,
			cx,
			move |client| client.post::<Job>(&path, &body),
			|dialog, result, window, cx| {
				dialog.starting = false;
				match result {
					Ok(job) => {
						let id = job.job_id.clone();
						dialog.job = Some(job);
						jobs::watch(window, cx, id, |dialog: &mut Self, result, _, _| match result {
							Ok(job) => {
								dialog.problem = job.problem().map(Into::into);
								dialog.job = Some(job);
							}
							Err(error) => dialog.problem = Some(error.to_string().into()),
						});
					}
					Err(error) => dialog.problem = Some(explain(&error)),
				}
			},
		);
	}

	fn cancel_job(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(job) = &self.job else { return };
		let path = format!("/jobs/{}/cancel", encode(&job.job_id));

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>(&path, &json!({})),
			|dialog, result, _, _| {
				if let Err(error) = result {
					dialog.problem = Some(explain(&error));
				}
			},
		);
	}
}

fn explain(error: &ApiError) -> SharedString {
	match error.hint() {
		Some(hint) => format!("{error} {hint}").into(),
		None => error.to_string().into(),
	}
}

impl Render for ExportDialog {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let p = palette(cx);
		let presets = match &self.presets {
			Load::Loading => return loading(cx).into_any_element(),
			Load::Failed(error) => return failure(error, cx.listener(|dialog, _, _, cx| dialog.load(cx)), cx),
			Load::Ready(presets) => presets,
		};
		let chosen = presets.iter().find(|preset| preset.id == self.preset);
		let running = self.starting || self.job.as_ref().is_some_and(Job::is_running);
		let done = self.job.as_ref().filter(|job| job.succeeded());
		let path = done.and_then(exported_path);
		let value = |label: &'static str, text: String, cx: &mut Context<Self>| {
			v_flex().flex_1().gap_1().child(muted(label, cx)).child(
				div()
					.px_2()
					.py_1()
					.rounded(px(6.))
					.border_1()
					.border_color(p.border_strong)
					.font_family(MONO)
					.text_size(px(12.))
					.child(text),
			)
		};
		let check = match &self.check {
			Load::Loading => loading(cx).into_any_element(),
			Load::Failed(error) => failure(error, cx.listener(|dialog, _, _, cx| dialog.check_preset(cx)), cx),
			Load::Ready(check) => {
				let color = if check.ok { p.success } else { p.danger };
				let soft = if check.ok { p.success_soft } else { p.danger_soft };

				v_flex()
					.p_3()
					.gap_1()
					.rounded(px(8.))
					.border_1()
					.border_color(color.opacity(0.4))
					.bg(soft)
					.child(
						h_flex()
							.gap_2()
							.text_color(color)
							.font_semibold()
							.child(Icon::new(if check.ok { IconName::Check } else { IconName::X }))
							.child(if check.ok {
								"Pre-export check passed"
							} else {
								"The export does not fit this preset"
							}),
					)
					.children(
						check
							.findings
							.iter()
							.map(|finding| muted(format!("{}: {}", finding.severity, finding.message), cx)),
					)
					.child(muted(
						format!(
							"{} · about {}",
							clock(check.duration_ms as f64 / 1000.),
							megabytes(check.estimated_bytes)
						),
						cx,
					))
					.into_any_element()
			}
		};
		let can_start = !running && self.check.ready().is_some_and(|check| check.ok);

		v_flex()
			.gap_3()
			.text_size(px(13.))
			.child(overline("PRESET", cx))
			.child(
				h_flex()
					.flex_wrap()
					.gap_1()
					.children(presets.iter().enumerate().map(|(index, preset)| {
						let id = preset.id.clone();
						let button = Button::new(("preset", index))
							.small()
							.label(preset.label.clone())
							.disabled(running)
							.on_click(cx.listener(move |dialog, _, _, cx| {
								dialog.preset.clone_from(&id);
								dialog.job = None;
								dialog.problem = None;
								dialog.check_preset(cx);
							}));

						if preset.id == self.preset {
							button.primary()
						} else {
							button.outline()
						}
					})),
			)
			.when_some(chosen, |this, preset| {
				this.child(
					h_flex()
						.gap_2()
						.child(value(
							"Resolution",
							format!("{} × {}", preset.targets.width, preset.targets.height),
							cx,
						))
						.child(value("Codec", preset.codecs.join(" / ").to_uppercase(), cx))
						.child(value("Audio", format!("AAC {} kbit/s", preset.targets.audio_kbps), cx)),
				)
			})
			.child(check)
			.when_some(self.job.as_ref().filter(|job| job.is_running()), |this, job| {
				this.child(Progress::new("export-progress").value(job.progress * 100.))
					.child(muted(
						job.message.clone().unwrap_or_else(|| "Waiting to start…".to_owned()),
						cx,
					))
			})
			.when_some(path.clone(), |this, path| {
				this.child(overline("OUTPUT FILE", cx)).child(
					div()
						.p_2()
						.rounded(px(6.))
						.border_1()
						.border_color(p.success)
						.font_family(MONO)
						.text_size(px(11.))
						.child(path.display().to_string()),
				)
			})
			.children(
				self.problem
					.clone()
					.map(|problem| div().text_color(p.danger).text_size(px(12.)).child(problem)),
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
					.when(running && self.job.is_some(), |this| {
						this.child(
							Button::new("cancel-job")
								.outline()
								.label("Stop the export")
								.on_click(cx.listener(|dialog, _, window, cx| dialog.cancel_job(window, cx))),
						)
					})
					.when_some(path, |this, path| {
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
							.icon(IconName::Download)
							.label("Start export")
							.loading(running)
							.disabled(!can_start)
							.on_click(cx.listener(|dialog, _, window, cx| dialog.start(window, cx))),
					),
			)
			.into_any_element()
	}
}

impl Editor {
	pub(super) fn open_export(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let (Some(project), Some(timeline)) = (&self.project, self.timeline_id()) else {
			return;
		};
		let settings = &project.document.settings;
		let (base, size) = (self.base(), (settings.width, settings.height));
		let title = SharedString::from(format!("Export video · {}", project.name));
		let view = cx.new(|cx| ExportDialog::new(base, timeline, size, cx));

		window.open_dialog(cx, move |dialog, _, _| {
			dialog.w(px(560.)).title(title.clone()).child(view.clone())
		});
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn suggests_the_preset_of_the_shape() {
		assert_eq!(default_preset(1080, 1920), "instagram-reels");
		assert_eq!(default_preset(1920, 1080), "x-video");
	}

	#[test]
	fn finds_the_exported_file() {
		let job = Job {
			result: Some(json!({"batch": {"items": [{"result": {"path": "C:/out.mp4"}}]}})),
			..Job::default()
		};

		assert_eq!(exported_path(&job), Some(PathBuf::from("C:/out.mp4")));
		assert_eq!(exported_path(&Job::default()), None);
		assert_eq!(megabytes(18_400_000), "18.4 MB");
	}
}
