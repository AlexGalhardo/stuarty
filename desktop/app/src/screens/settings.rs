//! Settings (design 16). Only what really does something is here: the theme, the API keys of this workspace, the
//! helper tools, the workspace and its checks, and the trash. The account has its own screen.

mod keys;
mod system;
mod trash;

use gpui_kit::assets::IconName;
use gpui_kit::component::input::InputState;
use gpui_kit::component::{Icon, StyledExt, ThemeMode, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Div, Entity, FontWeight, SharedString, TestSupportExt, Window, div, px};

use self::keys::Keys;
use self::system::System;
use self::trash::Trash;
use super::approvals::common::{column, input};
use super::history::clock::Clock;
use crate::state;
use crate::theme::{self, MONO, palette};
use crate::ui::Named as _;
use crate::ui::{Tone, badge, card, muted, row};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Section {
	Appearance,
	Keys,
	Tools,
	Workspace,
	Trash,
	Shortcuts,
}

const SECTIONS: [(Section, IconName, &str, &str); 6] = [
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
			Section::Trash => self.reload_trash(cx),
			Section::Appearance | Section::Shortcuts => {}
		}

		cx.notify();
	}

	fn nav(&self, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);

		v_flex()
			.w(px(253.))
			.flex_shrink_0()
			.h_full()
			.p(px(14.))
			.gap(px(4.))
			.bg(p.sunken)
			.border_r_1()
			.border_color(p.border)
			.child(div().px_1().pb_2().text_size(px(16.)).font_semibold().child("Settings"))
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
					.flex_1()
					.p_3()
					.gap_1()
					.rounded(px(8.))
					.border_2()
					.border_color(if active { p.accent } else { p.border })
					.bg(if active { p.selected } else { p.raised })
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

		card(cx)
			.child(div().font_semibold().child("Interface theme"))
			.child(
				h_flex()
					.gap_3()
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
		let mut list = card(cx);

		for (keys, what) in [
			(format!("{modifier} K"), "Open the command palette"),
			(format!("{modifier} J"), "Open or close the agent chat"),
		] {
			list = list.child(
				row(cx)
					.justify_between()
					.child(what)
					.child(div().font_family(MONO).text_size(px(12.)).child(keys)),
			);
		}

		list
	}
}

impl Render for SettingsScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let (title, note) = SECTIONS
			.iter()
			.find(|(section, ..)| *section == self.section)
			.map_or(("Settings", ""), |(_, _, title, note)| (title, note));
		let content = match self.section {
			Section::Appearance => vec![Self::appearance(cx), self.summary_card(cx)],
			Section::Keys => self.keys_cards(cx),
			Section::Tools => self.tools_cards(cx),
			Section::Workspace => self.workspace_cards(cx),
			Section::Trash => self.trash_cards(cx),
			Section::Shortcuts => vec![Self::shortcuts(cx)],
		};

		h_flex().size_full().items_stretch().child(self.nav(cx)).child(
			column("settings-content")
				.flex_1()
				.min_w_0()
				.p(px(32.))
				.gap_4()
				.child(
					v_flex()
						.gap_1()
						.flex_shrink_0()
						.child(div().text_size(px(22.)).font_bold().child(title))
						.child(muted(note, cx)),
				)
				.children(content.into_iter().map(|card| card.flex_shrink_0())),
		)
	}
}

#[cfg(test)]
mod tests;
