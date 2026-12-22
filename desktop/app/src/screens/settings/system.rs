//! The doctor report of the server and the helper tools it can install.

use std::time::Duration;

use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::{Disableable, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Div, SharedString, Window, div, px};
use serde::Deserialize;
use serde_json::{Value, json};

use super::SettingsScreen;
use crate::load::{self, Load};
use crate::screens::approvals::common::{confirm, done, failed};
use crate::theme::{MONO, palette};
use crate::ui::{Tone, badge, card, failure, loading, muted, row};

const DETAIL_SHOWN: usize = 160;

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Check {
	pub name: String,
	pub ok: bool,
	pub optional: bool,
	pub status: String,
	pub detail: String,
	pub hint: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Report {
	pub version: String,
	pub workspace: String,
	pub checks: Vec<Check>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Offer {
	pub name: String,
	pub download_bytes: u64,
	pub installed: bool,
	pub published: bool,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Installed {
	pub name: String,
	pub kind: String,
	pub model: String,
	pub version: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Problem {
	pub message: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Tools {
	pub state: String,
	pub done_bytes: u64,
	pub total_bytes: u64,
	pub error: Option<Problem>,
	pub installed: Vec<Installed>,
	pub offers: Vec<Offer>,
}

#[derive(Debug, Default)]
pub struct System {
	pub report: Load<Report>,
	pub tools: Load<Tools>,
	/// An install is being followed.
	pub following: bool,
	/// The last answer said that an install runs.
	pub installing: bool,
}

/// `8.1 MB`.
pub fn size(bytes: u64) -> String {
	const MB: u64 = 1_000_000;

	if bytes < MB {
		format!("{} KB", bytes.div_ceil(1000))
	} else {
		format!("{}.{} MB", bytes / MB, (bytes % MB) / (MB / 10))
	}
}

fn short(text: &str) -> String {
	match text.char_indices().nth(DETAIL_SHOWN) {
		Some((end, _)) => format!("{}…", text.get(..end).unwrap_or_default()),
		None => text.to_owned(),
	}
}

fn check_tone(check: &Check) -> (Tone, &'static str) {
	match (check.ok, check.status.as_str()) {
		(true, "warn") => (Tone::Warning, "Warning"),
		(true, _) => (Tone::Success, "OK"),
		(false, _) if check.optional => (Tone::Neutral, "Not installed"),
		(false, _) => (Tone::Danger, "Failed"),
	}
}

impl SettingsScreen {
	pub(super) fn reload_report(&mut self, cx: &mut Context<Self>) {
		self.system.report = Load::Loading;
		cx.notify();
		load::call(
			cx,
			|client| client.get::<Report>("/system?full=true"),
			|screen, result, _| screen.system.report = Load::from(result),
		);
	}

	pub(super) fn reload_tools(&mut self, cx: &mut Context<Self>) {
		load::call(
			cx,
			|client| client.get::<Tools>("/system/tools"),
			|screen, result, cx| {
				let running = result
					.as_ref()
					.is_ok_and(|tools| !matches!(tools.state.as_str(), "" | "idle" | "failed" | "done"));
				let ended = !running && std::mem::take(&mut screen.system.installing);
				screen.system.tools = Load::from(result);
				screen.system.installing |= running;

				// What was missing may be there now.
				if ended {
					screen.reload_report(cx);
				}

				if running && !screen.system.following {
					screen.follow_install(cx);
				}
			},
		);

		// The state of FFmpeg and Whisper is in the doctor report. One being read is not asked for again: this runs
		// each second during an install, and the checks are slow.
		if matches!(self.system.report, Load::Failed(_)) && !self.system.installing {
			self.reload_report(cx);
		}
	}

	/// Reads the progress of an install each second until it ends or the person leaves.
	fn follow_install(&mut self, cx: &mut Context<Self>) {
		self.system.following = true;

		cx.spawn(async move |screen, cx| {
			cx.background_executor().timer(Duration::from_secs(1)).await;

			// A screen that was left needs no progress.
			let _ = screen.update(cx, |screen, cx| {
				screen.system.following = false;
				screen.reload_tools(cx);
			});
		})
		.detach();
	}

	pub(super) fn install(&mut self, name: String, window: &mut Window, cx: &mut Context<Self>) {
		let body = json!({"name": name});

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>("/system/tools/install", &body),
			|screen, result, window, cx| {
				match result {
					Ok(_) => done(window, cx, "The download started."),
					Err(error) => failed(window, cx, &error),
				}

				screen.reload_tools(cx);
			},
		);
	}

	fn ask_to_install(&mut self, name: String, about: String, window: &mut Window, cx: &mut Context<Self>) {
		confirm(
			window,
			cx,
			format!("Download and install {name}?"),
			format!("{about} The files come from their publishers and are checked before use."),
			"Download",
			move |screen, window, cx| screen.install(name.clone(), window, cx),
		);
	}

	fn check_row(check: &Check, cx: &mut Context<Self>) -> Div {
		let (tone, label) = check_tone(check);

		row(cx)
			.items_start()
			.child(
				v_flex()
					.flex_1()
					.min_w_0()
					.child(div().font_family(MONO).text_size(px(12.)).child(check.name.clone()))
					.child(muted(short(&check.detail), cx))
					.when(!check.hint.is_empty(), |this| {
						this.child(muted(format!("Hint: {}", short(&check.hint)), cx))
					}),
			)
			.child(badge(tone, label, cx))
	}

	fn workspace_path(workspace: &str, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let path = std::path::PathBuf::from(workspace);

		h_flex()
			.gap_2()
			.child(
				div()
					.flex_1()
					.min_w_0()
					.p(px(8.))
					.rounded(px(6.))
					.border_1()
					.border_color(p.border_strong)
					.bg(p.sunken)
					.font_family(MONO)
					.text_size(px(12.))
					.truncate()
					.child(workspace.to_owned()),
			)
			.child(
				Button::new("reveal-workspace")
					.small()
					.outline()
					.label("Reveal folder")
					.on_click(move |_, _, cx| cx.reveal_path(&path)),
			)
	}

	/// The workspace and the state of what it needs, on the first page.
	pub(super) fn summary_card(&self, cx: &mut Context<Self>) -> Div {
		let card = card(cx).child(div().font_semibold().child("Local workspace & native dependencies"));
		let report = match &self.system.report {
			Load::Loading => return card.child(loading(cx)),
			Load::Failed(error) => {
				return card.child(failure(
					error,
					cx.listener(|screen, _, _, cx| screen.reload_report(cx)),
					cx,
				));
			}
			Load::Ready(report) => report,
		};
		let failed_checks = report.checks.iter().filter(|c| !c.ok && !c.optional).count();
		let chips = [
			("ffmpeg.binary", "FFmpeg"),
			("transcribe.helper", "Whisper"),
			("workspace.store", "Database"),
			("vault", "Vault"),
		]
		.into_iter()
		.filter_map(|(name, label)| report.checks.iter().find(|c| c.name == name).map(|c| (label, c)))
		.map(|(label, check)| {
			let (tone, state) = check_tone(check);

			badge(tone, format!("{label}: {state}"), cx)
		})
		.collect::<Vec<_>>();

		card.child(Self::workspace_path(&report.workspace, cx))
			.child(h_flex().gap_2().flex_wrap().children(chips))
			.child(h_flex().child(if failed_checks == 0 {
				badge(Tone::Success, "All required checks passed", cx)
			} else {
				badge(Tone::Danger, format!("{failed_checks} failed"), cx)
			}))
	}

	pub(super) fn workspace_cards(&self, cx: &mut Context<Self>) -> Vec<Div> {
		let report = match &self.system.report {
			Load::Loading => return vec![card(cx).child(loading(cx))],
			Load::Failed(error) => {
				return vec![v_flex().child(failure(
					error,
					cx.listener(|screen, _, _, cx| screen.reload_report(cx)),
					cx,
				))];
			}
			Load::Ready(report) => report,
		};
		let failed_checks = report.checks.iter().filter(|c| !c.ok && !c.optional).count();
		let workspace = card(cx)
			.child(div().font_semibold().child("Local workspace"))
			.child(Self::workspace_path(&report.workspace, cx))
			.child(muted(format!("Server version {}", report.version), cx));
		let mut doctor = card(cx).child(
			h_flex()
				.justify_between()
				.child(div().font_semibold().child("System checks"))
				.child(
					h_flex()
						.gap_2()
						.child(if failed_checks == 0 {
							badge(Tone::Success, "All required checks passed", cx)
						} else {
							badge(Tone::Danger, format!("{failed_checks} failed"), cx)
						})
						.child(
							Button::new("run-checks")
								.small()
								.outline()
								.label("Run again")
								.on_click(cx.listener(|screen, _, _, cx| screen.reload_report(cx))),
						),
				),
		);

		for check in &report.checks {
			doctor = doctor.child(Self::check_row(check, cx));
		}

		vec![workspace, doctor]
	}

	pub(super) fn tools_cards(&self, cx: &mut Context<Self>) -> Vec<Div> {
		let tools = match &self.system.tools {
			Load::Loading => return vec![card(cx).child(loading(cx))],
			Load::Failed(error) => {
				return vec![v_flex().child(failure(
					error,
					cx.listener(|screen, _, _, cx| screen.reload_tools(cx)),
					cx,
				))];
			}
			Load::Ready(tools) => tools,
		};
		let running = !matches!(tools.state.as_str(), "" | "idle" | "failed" | "done");
		let mut cards = Vec::new();

		if running {
			cards.push(card(cx).child(div().font_semibold().child("Installing")).child(muted(
				format!(
					"{}: {} of {}",
					tools.state,
					size(tools.done_bytes),
					size(tools.total_bytes)
				),
				cx,
			)));
		}

		if let Some(error) = &tools.error {
			cards.push(card(cx).child(muted(format!("The last install failed: {}", error.message), cx)));
		}

		let checks: Vec<Check> = self
			.system
			.report
			.ready()
			.map(|report| report.checks.clone())
			.unwrap_or_default();
		let prefixed = |prefix: &str| -> Vec<&Check> { checks.iter().filter(|c| c.name.starts_with(prefix)).collect() };
		let transcription = prefixed("transcribe.");
		let missing: Vec<String> = transcription
			.iter()
			.filter(|c| !c.ok)
			.map(|c| format!("{}: {}.", c.name, c.detail))
			.collect();
		let mut whisper = card(cx).child(div().font_semibold().child("Transcription (Whisper)"));

		if self.system.report.ready().is_none() {
			whisper = whisper.child(loading(cx));
		}

		for check in &transcription {
			whisper = whisper.child(Self::check_row(check, cx));
		}

		if !missing.is_empty() {
			let about = missing.join(" ");

			whisper = whisper.child(
				h_flex().justify_end().child(
					Button::new("install-whisper")
						.small()
						.primary()
						.label("Install Whisper")
						.disabled(running)
						.on_click(cx.listener(move |screen, _, window, cx| {
							screen.ask_to_install("whisper".to_owned(), about.clone(), window, cx);
						})),
				),
			);
		}

		cards.push(whisper);

		let mut ffmpeg = card(cx).child(div().font_semibold().child("FFmpeg"));

		for check in prefixed("ffmpeg.") {
			ffmpeg = ffmpeg.child(Self::check_row(check, cx));
		}

		cards.push(ffmpeg);

		let mut helpers = card(cx).child(div().font_semibold().child("Other helpers"));

		for tool in &tools.installed {
			helpers = helpers.child(
				row(cx)
					.justify_between()
					.child(format!("{} {} {}", tool.name, tool.model, tool.version))
					.child(badge(Tone::Success, "Installed", cx)),
			);
		}

		for offer in tools.offers.iter().filter(|offer| !offer.installed) {
			let (name, about) = (offer.name.clone(), format!("{}.", size(offer.download_bytes)));
			let line = row(cx).justify_between().child(
				v_flex()
					.child(div().child(offer.name.clone()))
					.child(muted(format!("{} to download", size(offer.download_bytes)), cx)),
			);

			helpers = helpers.child(if offer.published {
				line.child(
					Button::new(SharedString::from(format!("install-{name}")))
						.small()
						.outline()
						.label("Install")
						.disabled(running)
						.on_click(cx.listener(move |screen, _, window, cx| {
							screen.ask_to_install(name.clone(), about.clone(), window, cx);
						})),
				)
			} else {
				line.child(badge(Tone::Neutral, "Not published yet", cx))
			});
		}

		if tools.installed.is_empty() && tools.offers.is_empty() {
			helpers = helpers.child(muted("Nothing else to install.", cx));
		}

		cards.push(helpers);
		cards
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn sizes_read_in_kilobytes_and_megabytes() {
		assert_eq!(size(1), "1 KB");
		assert_eq!(size(8_194_445), "8.1 MB");
		assert_eq!(size(487_601_967), "487.6 MB");
	}

	#[test]
	fn an_optional_check_that_fails_is_not_a_failure() {
		let check = |ok, optional, status: &str| Check {
			ok,
			optional,
			status: status.to_owned(),
			..Check::default()
		};

		assert_eq!(check_tone(&check(false, true, "missing")).1, "Not installed");
		assert_eq!(check_tone(&check(false, false, "")).1, "Failed");
		assert_eq!(check_tone(&check(true, false, "warn")).1, "Warning");
	}
}
