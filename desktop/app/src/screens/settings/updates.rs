//! Settings -> Updates (design 25): DoClip-style 0%..100% GitHub Releases auto-updater UI.

use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::{Disableable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Div, Hsla, div, px, relative, rgb};

use super::SettingsScreen;
use crate::app;
use crate::state::{self, UpdatePhase};
use crate::theme::{MONO, palette};
use crate::ui::{Tone, badge, h_divider, muted, section_panel, section_title, two_col};
use crate::updater::{CURRENT_VERSION, GITHUB_LATEST_RELEASE_PAGE, GITHUB_REPO, IN_APP_UPDATE_SUPPORTED};

const ORANGE: u32 = 0x00f9_7316;

impl SettingsScreen {
	pub(super) fn updates_section(&self, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let update = state::read(cx).update.clone();
		let orange = Hsla::from(rgb(ORANGE));

		let status_badge = match &update.phase {
			UpdatePhase::Checking => badge(Tone::Accent, "Checking GitHub…", cx),
			UpdatePhase::Available(plan) => badge(Tone::Warning, format!("v{} available", plan.version), cx),
			UpdatePhase::Downloading { progress, .. } => badge(Tone::Warning, format!("{}%", progress.percent()), cx),
			UpdatePhase::Installing { version } => badge(Tone::Warning, format!("Installing v{version}…"), cx),
			UpdatePhase::UpToDate => badge(Tone::Success, "Up to date", cx),
			UpdatePhase::Failed(_) => badge(Tone::Danger, "Update error", cx),
			UpdatePhase::Idle => badge(Tone::Neutral, "Ready", cx),
		};

		let mut left_col = section_panel()
			.child(
				h_flex()
					.gap_2()
					.items_center()
					.child(section_title(format!("Stuarty Desktop v{CURRENT_VERSION}")))
					.child(status_badge),
			)
			.child(muted(
				format!("Public open-source releases from github.com/{GITHUB_REPO}/releases/latest."),
				cx,
			));

		match &update.phase {
			UpdatePhase::Available(plan) => {
				if !plan.asset_name.is_empty() {
					left_col = left_col.child(div().font_family(MONO).text_size(px(12.)).text_color(p.muted).child(
						format!(
							"Asset: {} · {:.1} MB · SHA-256 verified before install",
							plan.asset_name,
							plan.size as f64 / (1024.0 * 1024.0)
						),
					));
				}
			}
			UpdatePhase::Downloading { version, progress } => {
				let frac = progress.fraction();
				let label = progress.label(false);
				left_col = left_col.child(
					v_flex()
						.gap_2()
						.child(
							h_flex()
								.justify_between()
								.child(div().text_size(px(12.5)).child(format!("Downloading v{version}…")))
								.child(
									div()
										.font_family(MONO)
										.text_size(px(12.))
										.font_bold()
										.text_color(orange)
										.child(label),
								),
						)
						.child(
							div()
								.relative()
								.w_full()
								.h(px(22.))
								.rounded(px(6.))
								.overflow_hidden()
								.border_2()
								.border_color(orange)
								.bg(p.sunken)
								.child(div().absolute().top_0().left_0().h_full().w(relative(frac)).bg(orange)),
						)
						.child(
							h_flex()
								.justify_between()
								.font_family(MONO)
								.text_size(px(11.))
								.text_color(p.muted)
								.child("0%")
								.child("50%")
								.child("100%"),
						),
				);
			}
			UpdatePhase::Installing { version } => {
				left_col = left_col.child(
					div()
						.font_semibold()
						.text_color(orange)
						.child(format!("Installing Stuarty v{version} and restarting…")),
				);
			}
			UpdatePhase::UpToDate => {
				left_col = left_col.child(
					div()
						.text_size(px(12.5))
						.text_color(p.success)
						.child("You are already running the latest published release."),
				);
			}
			UpdatePhase::Failed(err) => {
				left_col = left_col.child(div().text_size(px(12.)).text_color(p.danger).child(err.clone()));
			}
			UpdatePhase::Idle | UpdatePhase::Checking => {}
		}

		let busy = matches!(
			update.phase,
			UpdatePhase::Checking | UpdatePhase::Downloading { .. } | UpdatePhase::Installing { .. }
		);

		let mut buttons = h_flex().gap_2().flex_wrap().items_center().child(
			Button::new("updates-check")
				.outline()
				.label("Check for updates")
				.loading(matches!(update.phase, UpdatePhase::Checking))
				.disabled(busy)
				.on_click(|_, window, cx| app::check_for_updates(window, cx)),
		);

		if let UpdatePhase::Available(plan) = &update.phase {
			let label = if IN_APP_UPDATE_SUPPORTED && !plan.url.is_empty() {
				format!("Update to v{}", plan.version)
			} else {
				format!("Download v{}", plan.version)
			};
			buttons = buttons.child(
				Button::new("updates-install")
					.primary()
					.label(label)
					.on_click(|_, window, cx| app::start_update(window, cx)),
			);
		}

		if matches!(update.phase, UpdatePhase::Downloading { .. }) {
			buttons = buttons.child(
				Button::new("updates-cancel")
					.ghost()
					.label("Cancel download")
					.on_click(|_, _, _| crate::updater::cancel()),
			);
		}

		buttons = buttons.child(
			Button::new("updates-releases")
				.outline()
				.label("Open GitHub Releases")
				.on_click(|_, _, cx| cx.open_url(GITHUB_LATEST_RELEASE_PAGE)),
		);

		left_col = left_col.child(buttons);

		let right_col = section_panel()
			.child(section_title("How in-app updates stay safe"))
			.child(
				v_flex()
					.gap_1()
					.child(div().font_medium().child("1. Official GitHub HTTPS origin only"))
					.child(muted(
						"Only accepts HTTPS downloads from https://github.com/AlexGalhardo/stuarty/releases/download/<tag>/",
						cx,
					)),
			)
			.child(h_divider(cx))
			.child(
				v_flex()
					.gap_1()
					.child(div().font_medium().child("2. Exact byte length & SHA-256 verification"))
					.child(muted(
						"Verifies exact byte length and SHA-256 digest before touching the running binary.",
						cx,
					)),
			)
			.child(h_divider(cx))
			.child(
				v_flex()
					.gap_1()
					.child(div().font_medium().child("3. Atomic swap & silent upgrade"))
					.child(muted(
						"Portable builds swap atomically with .old rollback; Inno Setup installs upgrade silently and relaunch.",
						cx,
					)),
			);

		two_col(left_col, right_col, cx)
	}
}
