//! Settings -> Diagnostics & Error Reports (design 24): view local sanitized error logs, copy the Markdown
//! report, open a prefilled GitHub issue, explicitly file via `gh` CLI, or clear the log.

use std::path::PathBuf;

use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::{Disableable, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{ClipboardItem, Context, Div, SharedString, div, px};

use super::SettingsScreen;
use crate::diagnostics::{self, Entry};
use crate::theme::{MONO, palette};
use crate::ui::{Tone, badge, h_divider, muted, section_panel, section_title, tokens, two_col};

#[derive(Default)]
pub(super) struct Diagnostics {
	pub entries: Vec<Entry>,
	pub report_preview: SharedString,
	pub loading: bool,
	pub clearing: bool,
	pub notice: Option<Result<SharedString, SharedString>>,
	pub confirm_clear: bool,
	pub filing: bool,
}

impl SettingsScreen {
	pub(super) fn reload_diagnostics(&mut self, cx: &mut Context<Self>) {
		self.diagnostics.confirm_clear = false;
		self.diagnostics.loading = true;
		cx.notify();

		cx.spawn(async move |view, cx| {
			let (entries, preview) = cx
				.background_spawn(async {
					let entries = diagnostics::entries();
					let preview = diagnostics::report(&entries);
					(entries, preview)
				})
				.await;

			let _ = view.update(cx, |screen, cx| {
				screen.diagnostics.entries = entries;
				screen.diagnostics.report_preview = preview.into();
				screen.diagnostics.loading = false;
				cx.notify();
			});
		})
		.detach();
	}

	pub(super) fn diagnostics_section(&self, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let entries = &self.diagnostics.entries;
		let count = entries.len();
		let count_badge = if count == 0 {
			badge(Tone::Success, "0 entries", cx)
		} else {
			badge(Tone::Warning, format!("{count} recorded"), cx)
		};

		let actions = h_flex()
			.gap_2()
			.flex_wrap()
			.items_center()
			.child(
				Button::new("diagnostics-copy")
					.outline()
					.label("Copy report")
					.disabled(self.diagnostics.loading)
					.on_click(cx.listener(|screen, _, _, cx| {
						let text = if screen.diagnostics.report_preview.is_empty() {
							diagnostics::report(&screen.diagnostics.entries)
						} else {
							screen.diagnostics.report_preview.to_string()
						};
						cx.write_to_clipboard(ClipboardItem::new_string(text));
						screen.diagnostics.notice = Some(Ok("Sanitized report copied to clipboard.".into()));
						cx.notify();
					})),
			)
			.child(
				Button::new("diagnostics-save")
					.outline()
					.label("Save log file")
					.disabled(self.diagnostics.loading)
					.on_click(cx.listener(|screen, _, _, cx| {
						let text = if screen.diagnostics.report_preview.is_empty() {
							diagnostics::report(&screen.diagnostics.entries)
						} else {
							screen.diagnostics.report_preview.to_string()
						};
						let home = std::env::var_os(if cfg!(windows) { "USERPROFILE" } else { "HOME" })
							.map(PathBuf::from)
							.unwrap_or_default();
						let chosen = cx.prompt_for_new_path(&home, Some("stuarty-diagnostics.md"));
						cx.spawn(async move |view, cx| {
							let Ok(Ok(Some(path))) = chosen.await else { return };
							let target = path.clone();
							let written = cx
								.background_spawn(async move { std::fs::write(&target, text.as_bytes()) })
								.await;
							let _ = view.update(cx, |screen, cx| {
								screen.diagnostics.notice = Some(match written {
									Ok(()) => Ok(format!("Diagnostics saved to {}", path.display()).into()),
									Err(err) => Err(format!("Could not save diagnostics: {err}").into()),
								});
								cx.notify();
							});
						})
						.detach();
					})),
			)
			.child(
				Button::new("diagnostics-issue")
					.primary()
					.label("Open GitHub issue")
					.disabled(self.diagnostics.loading)
					.on_click(cx.listener(|screen, _, _, cx| {
						let url = diagnostics::issue_url(&screen.diagnostics.entries);
						cx.open_url(&url);
						screen.diagnostics.notice =
							Some(Ok("Opened GitHub in your browser. Review before submitting.".into()));
						cx.notify();
					})),
			)
			.child(
				Button::new("diagnostics-gh")
					.outline()
					.label("File via gh CLI")
					.loading(self.diagnostics.filing)
					.disabled(self.diagnostics.loading || self.diagnostics.filing || entries.is_empty())
					.on_click(cx.listener(|screen, _, _, cx| {
						screen.diagnostics.filing = true;
						screen.diagnostics.notice = None;
						cx.notify();
						let batch = screen.diagnostics.entries.clone();
						cx.spawn(async move |view, cx| {
							let outcome = cx
								.background_spawn(async move { diagnostics::file_via_gh(&batch) })
								.await;
							let _ = view.update(cx, |screen, cx| {
								screen.diagnostics.filing = false;
								screen.diagnostics.notice = Some(match outcome {
									Ok(msg) => Ok(msg.into()),
									Err(err) => Err(err.into()),
								});
								cx.notify();
							});
						})
						.detach();
					})),
			)
			.child(
				Button::new("diagnostics-clear")
					.when(self.diagnostics.confirm_clear, ButtonVariants::danger)
					.when(!self.diagnostics.confirm_clear, ButtonVariants::ghost)
					.label(if self.diagnostics.confirm_clear {
						"Confirm: clear all"
					} else {
						"Clear log"
					})
					.loading(self.diagnostics.clearing)
					.disabled(self.diagnostics.loading || self.diagnostics.clearing || entries.is_empty())
					.on_click(cx.listener(|screen, _, _, cx| {
						if !screen.diagnostics.confirm_clear {
							screen.diagnostics.confirm_clear = true;
							cx.notify();
							return;
						}
						screen.diagnostics.confirm_clear = false;
						screen.diagnostics.clearing = true;
						cx.notify();

						cx.spawn(async move |view, cx| {
							let (cleared, entries, preview) = cx
								.background_spawn(async {
									let cleared = diagnostics::clear();
									let entries = diagnostics::entries();
									let preview = diagnostics::report(&entries);
									(cleared, entries, preview)
								})
								.await;

							let _ = view.update(cx, |screen, cx| {
								screen.diagnostics.clearing = false;
								screen.diagnostics.notice = Some(match cleared {
									Ok(()) => Ok("Diagnostics log cleared.".into()),
									Err(err) => Err(format!("Could not clear log: {err}").into()),
								});
								screen.diagnostics.entries = entries;
								screen.diagnostics.report_preview = preview.into();
								cx.notify();
							});
						})
						.detach();
					})),
			);

		let mut left_col = section_panel()
			.child(
				h_flex()
					.gap_2()
					.items_center()
					.child(section_title("Error report actions"))
					.child(count_badge),
			)
			.child(muted(
				"Nothing is sent automatically. Paths, emails, file names and tokens are stripped before anything is saved or shared.",
				cx,
			))
			.child(actions);

		if let Some(notice) = &self.diagnostics.notice {
			let (color, text) = match notice {
				Ok(text) => (p.success, text.clone()),
				Err(text) => (p.danger, text.clone()),
			};
			left_col = left_col.child(div().text_size(px(12.)).text_color(color).child(text));
		}

		left_col = left_col
			.child(h_divider(cx))
			.child(section_title("Recent problems on this machine"));

		if entries.is_empty() {
			left_col = left_col.child(muted("No problems recorded on this machine.", cx));
		} else {
			for entry in entries.iter().rev() {
				left_col = left_col.child(
					v_flex()
						.p(tokens::SPACE_3)
						.gap(tokens::SPACE_1)
						.rounded(tokens::CONTROL_RADIUS)
						.border_1()
						.border_color(p.border)
						.bg(p.background)
						.child(
							div()
								.font_family(MONO)
								.text_size(px(11.5))
								.text_color(p.muted)
								.child(format!("{} · {} · fp:{}", entry.at, entry.operation, entry.fingerprint)),
						)
						.child(div().text_size(px(12.5)).child(entry.message.clone())),
				);
			}
		}

		let right_col = section_panel()
			.child(section_title("Sanitized Markdown preview"))
			.child(muted("Exact body ready for GitHub issues and coding agents.", cx))
			.child(
				div()
					.w_full()
					.p(tokens::SPACE_4)
					.rounded(tokens::CONTROL_RADIUS)
					.border_1()
					.border_color(p.border)
					.bg(p.sunken)
					.font_family(MONO)
					.text_size(px(11.5))
					.text_color(p.muted)
					.child(self.diagnostics.report_preview.clone()),
			);

		two_col(left_col, right_col, cx)
	}
}
