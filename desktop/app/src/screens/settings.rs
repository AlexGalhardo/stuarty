//! Settings (design 16). Only what really does something is here: the theme, the API keys of this workspace, the
//! helper tools, the workspace and its checks, and the trash. The account has its own screen.

mod diagnostics;
mod keys;
mod system;
mod trash;
mod updates;

use gpui_kit::assets::IconName;
use gpui_kit::component::input::InputState;
use gpui_kit::component::{Icon, StyledExt, ThemeMode, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Div, Entity, FontWeight, SharedString, TestSupportExt, Window, div, px};

use self::diagnostics::Diagnostics;
use self::keys::Keys;
use self::system::System;
use self::trash::Trash;
use super::approvals::common::{column, input};
use super::history::clock::Clock;
use crate::state;
use crate::theme::{self, MONO, palette};
use crate::ui::Named as _;
use crate::ui::{Tone, badge, h_divider, muted, row, section_panel, section_title, tokens, two_col};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Section {
	Appearance,
	Keys,
	Tools,
	Workspace,
	Diagnostics,
	Updates,
	Trash,
	Shortcuts,
}

const SECTIONS: [(Section, IconName, &str, &str); 8] = [
	(
		Section::Appearance,
		IconName::Palette,
		"General & Appearance",
		"The theme, the workspace and what the studio needs on this computer.",
	),
	(
		Section::Keys,
		IconName::KeyRound,
		"API keys",
		"Let your own scripts and services reach this workspace.",
	),
	(
		Section::Tools,
		IconName::Sparkles,
		"Tools & transcription",
		"The local helpers that do the media work.",
	),
	(
		Section::Workspace,
		IconName::Folder,
		"Workspace & system",
		"Where your files are, and whether everything they need works.",
	),
	(
		Section::Diagnostics,
		IconName::ShieldCheck,
		"Diagnostics & Reports",
		"Sanitized local error log. Copy or open a GitHub issue for agents to fix.",
	),
	(
		Section::Updates,
		IconName::Download,
		"Updates",
		"Check GitHub Releases for newer desktop builds with 0%..100% SHA-256 verified updates.",
	),
	(
		Section::Trash,
		IconName::Trash,
		"Trash",
		"What you threw away, until you empty it.",
	),
	(
		Section::Shortcuts,
		IconName::Terminal,
		"Keyboard shortcuts",
		"What the studio answers to from any screen.",
	),
];

pub struct SettingsScreen {
	section: Section,
	clock: Clock,
	keys: Keys,
	system: System,
	diagnostics: Diagnostics,
	trash: Trash,
	key_name: Entity<InputState>,
	key_days: Entity<InputState>,
}

impl SettingsScreen {
	pub fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
		Clock::load(window, cx, |screen: &mut Self, clock, _, _| screen.clock = clock);
		state::set_next_step(cx, None);

		let mut screen = Self {
			section: Section::Appearance,
			clock: Clock::default(),
			keys: Keys::default(),
			system: System::default(),
			diagnostics: Diagnostics::default(),
			trash: Trash::default(),
			key_name: input(window, cx, "CI on my server", ""),
			key_days: input(window, cx, "90", "90"),
		};
		screen.reload_report(cx);
		screen
	}

	fn open(&mut self, section: Section, cx: &mut Context<Self>) {
		self.section = section;

		match section {
			Section::Keys => self.reload_keys(cx),
			Section::Tools => self.reload_tools(cx),
			Section::Workspace => self.reload_report(cx),
			Section::Diagnostics => self.reload_diagnostics(cx),
			Section::Trash => self.reload_trash(cx),
			Section::Appearance | Section::Updates | Section::Shortcuts => {}
		}

		cx.notify();
	}

	fn nav(&self, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);

		v_flex()
			.w(tokens::SETTINGS_NAV_WIDTH)
			.flex_shrink_0()
			.h_full()
			.p(tokens::SPACE_3)
			.gap(tokens::SPACE_1)
			.bg(p.sunken)
			.border_r_1()
			.border_color(p.border)
			.child(
				div()
					.px_1()
					.pb_2()
					.text_size(tokens::TYPE_SECTION)
					.font_semibold()
					.child("Settings"),
			)
			.children(SECTIONS.map(|(section, icon, title, _)| {
				let selected = section == self.section;

				h_flex()
					.id(SharedString::from(format!("section-{title}")))
					.named(title)
					.cursor_pointer()
					.h(px(34.))
					.px_3()
					.gap_2()
					.rounded(px(6.))
					.border_1()
					.border_color(if selected {
						p.accent.opacity(0.6)
					} else {
						p.sunken.opacity(0.)
					})
					.when(selected, |this| this.bg(p.selected).font_weight(FontWeight::SEMIBOLD))
					.when(!selected, |this| this.hover(|style| style.bg(p.hover)))
					.child(Icon::new(icon).size_4())
					.child(title)
					.on_click(cx.listener(move |screen, _, _, cx| screen.open(section, cx)))
					.test_support()
			}))
	}

	fn appearance(cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let dark = theme::is_dark(cx);
		let choice =
			|id: &'static str, mode: ThemeMode, title: &'static str, note: &'static str, cx: &mut Context<Self>| {
				let active = mode.is_dark() == dark;

				v_flex()
					.id(id)
					.named(title)
					.cursor_pointer()
					.w_full()
					.p(tokens::SPACE_4)
					.gap(tokens::SPACE_1)
					.rounded(tokens::CONTROL_RADIUS)
					.border_1()
					.border_color(if active { p.accent } else { p.border_strong })
					.bg(if active { p.selected } else { p.background })
					.child(
						h_flex()
							.justify_between()
							.child(div().font_semibold().child(title))
							.when(active, |this| this.child(badge(Tone::Accent, "Active", cx))),
					)
					.child(muted(note, cx))
					.on_click(cx.listener(move |_, _, window, cx| {
						theme::set_mode(mode, cx);
						window.refresh();
						cx.notify();
					}))
					.test_support()
			};

		section_panel()
			.child(section_title("Interface theme"))
			.child(muted("Choose between Ink Dark and Paper Light surfaces.", cx))
			.child(
				v_flex()
					.gap(tokens::SPACE_3)
					.child(choice(
						"theme-ink",
						ThemeMode::Dark,
						"Dark (Ink)",
						"Calm cool ink surfaces",
						cx,
					))
					.child(choice(
						"theme-paper",
						ThemeMode::Light,
						"Light (Paper)",
						"Warm paper surfaces for daylight",
						cx,
					)),
			)
			.child(muted("The choice lasts until you close Stuarty.", cx))
	}

	fn shortcuts(cx: &mut Context<Self>) -> Div {
		let modifier = if cfg!(target_os = "macos") { "Cmd" } else { "Ctrl" };
		let mut items = Vec::new();

		for (keys, what) in [
			(format!("{modifier} K"), "Open the command palette"),
			(format!("{modifier} J"), "Open or close the agent chat"),
		] {
			items.push(
				row(cx)
					.justify_between()
					.child(what)
					.child(div().font_family(MONO).text_size(tokens::TYPE_CAPTION).child(keys)),
			);
		}

		section_panel()
			.child(section_title("Global shortcuts"))
			.child(div().grid().grid_cols(2).gap(tokens::SPACE_3).children(items))
	}
}

impl Render for SettingsScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let (title, note) = SECTIONS
			.iter()
			.find(|(section, ..)| *section == self.section)
			.map_or(("Settings", ""), |(_, _, title, note)| (title, note));
		let body = match self.section {
			Section::Appearance => two_col(Self::appearance(cx), self.summary_section(cx), cx),
			Section::Keys => self.keys_section(cx),
			Section::Tools => self.tools_section(cx),
			Section::Workspace => self.workspace_section(cx),
			Section::Diagnostics => self.diagnostics_section(cx),
			Section::Updates => self.updates_section(cx),
			Section::Trash => self.trash_section(cx),
			Section::Shortcuts => Self::shortcuts(cx),
		};

		h_flex().size_full().items_stretch().child(self.nav(cx)).child(
			column("settings-content")
				.flex_1()
				.min_w_0()
				.p(tokens::SPACE_7)
				.gap(tokens::SPACE_5)
				.child(
					v_flex()
						.gap(tokens::SPACE_1)
						.flex_shrink_0()
						.child(div().text_size(tokens::TYPE_PAGE).font_bold().child(title))
						.child(muted(note, cx)),
				)
				.child(h_divider(cx).flex_shrink_0())
				.child(body.flex_shrink_0()),
		)
	}
}

#[cfg(test)]
mod tests;
