//! The two Stuarty themes, Ink (dark) and Paper (light), taken from `design/*/00-design-system-*.png`. The same
//! tokens drive the `gpui-component` widgets and the views of this app, through [`palette`].

use std::borrow::Cow;

use gpui_kit::component::{Theme, ThemeMode, ThemeRegistry};
use gpui_kit::{App, Global, Hsla, rgb};
use serde_json::json;

pub const FONT: &str = "Inter";
pub const MONO: &str = "JetBrains Mono";

const INK_NAME: &str = "Stuarty Ink";
const PAPER_NAME: &str = "Stuarty Paper";

#[derive(Clone, Copy)]
struct Hex {
	sunken: u32,
	background: u32,
	surface: u32,
	raised: u32,
	hover: u32,
	selected: u32,
	border: u32,
	border_strong: u32,
	text: u32,
	muted: u32,
	accent: u32,
	accent_text: u32,
	accent_soft: u32,
	agent: u32,
	agent_soft: u32,
	success: u32,
	success_soft: u32,
	warning: u32,
	warning_soft: u32,
	danger: u32,
	danger_soft: u32,
	track_video: u32,
	track_audio: u32,
	track_caption: u32,
}

const INK: Hex = Hex {
	sunken: 0x0F1015,
	background: 0x15161C,
	surface: 0x1B1C24,
	raised: 0x22242D,
	hover: 0x2A2C37,
	selected: 0x1C1C45,
	border: 0x2D3040,
	border_strong: 0x4C5166,
	text: 0xEEEFF4,
	muted: 0x9497A8,
	accent: 0x5B5DEA,
	accent_text: 0xB4B5FF,
	accent_soft: 0x24244F,
	agent: 0x3DDCC8,
	agent_soft: 0x102B2A,
	success: 0x35A85F,
	success_soft: 0x10271A,
	warning: 0xE3A32B,
	warning_soft: 0x2E2414,
	danger: 0xC9303E,
	danger_soft: 0x2F161B,
	track_video: 0x2563EB,
	track_audio: 0x16A34A,
	track_caption: 0xDB2777,
};

const PAPER: Hex = Hex {
	sunken: 0xF3F1EA,
	background: 0xFAF9F5,
	surface: 0xFFFFFF,
	raised: 0xFFFFFF,
	hover: 0xEAE7DD,
	selected: 0xE9E8FC,
	border: 0xDCD8CB,
	border_strong: 0xA5A08E,
	text: 0x1E1D18,
	muted: 0x6B675A,
	accent: 0x4339CC,
	accent_text: 0x4339CC,
	accent_soft: 0xE9E8FC,
	agent: 0x0F6F67,
	agent_soft: 0xDCF3EF,
	success: 0x166A38,
	success_soft: 0xDFF3E5,
	warning: 0x9A6500,
	warning_soft: 0xFBF0D6,
	danger: 0xB12532,
	danger_soft: 0xFBE3E5,
	track_video: 0x2563EB,
	track_audio: 0x15803D,
	track_caption: 0xBE185D,
};

/// The colour tokens of the current theme.
#[derive(Clone, Copy)]
pub struct Palette {
	/// Sidebar, title bar, status bar and other chrome behind the page.
	pub sunken: Hsla,
	pub background: Hsla,
	/// Cards and panels.
	pub surface: Hsla,
	/// Popovers, secondary buttons and rows inside a card.
	pub raised: Hsla,
	pub hover: Hsla,
	pub selected: Hsla,
	pub border: Hsla,
	pub border_strong: Hsla,
	pub text: Hsla,
	pub muted: Hsla,
	/// Primary actions.
	pub accent: Hsla,
	/// The accent as readable text on a surface.
	pub accent_text: Hsla,
	pub accent_soft: Hsla,
	/// Agent actions and attribution.
	pub agent: Hsla,
	pub agent_soft: Hsla,
	pub success: Hsla,
	pub success_soft: Hsla,
	/// Items waiting for the person.
	pub warning: Hsla,
	pub warning_soft: Hsla,
	pub danger: Hsla,
	pub danger_soft: Hsla,
	pub track_video: Hsla,
	pub track_audio: Hsla,
	pub track_caption: Hsla,
}

impl Global for Palette {}

impl From<Hex> for Palette {
	fn from(hex: Hex) -> Self {
		let color = |value: u32| -> Hsla { rgb(value).into() };

		Self {
			sunken: color(hex.sunken),
			background: color(hex.background),
			surface: color(hex.surface),
			raised: color(hex.raised),
			hover: color(hex.hover),
			selected: color(hex.selected),
			border: color(hex.border),
			border_strong: color(hex.border_strong),
			text: color(hex.text),
			muted: color(hex.muted),
			accent: color(hex.accent),
			accent_text: color(hex.accent_text),
			accent_soft: color(hex.accent_soft),
			agent: color(hex.agent),
			agent_soft: color(hex.agent_soft),
			success: color(hex.success),
			success_soft: color(hex.success_soft),
			warning: color(hex.warning),
			warning_soft: color(hex.warning_soft),
			danger: color(hex.danger),
			danger_soft: color(hex.danger_soft),
			track_video: color(hex.track_video),
			track_audio: color(hex.track_audio),
			track_caption: color(hex.track_caption),
		}
	}
}

/// The tokens of the current theme. A copy, so that a view can keep it while it borrows the context mutably.
pub fn palette(cx: &App) -> Palette {
	*cx.global::<Palette>()
}

pub fn is_dark(cx: &App) -> bool {
	Theme::global(cx).mode.is_dark()
}

/// Loads the fonts and both themes and applies `mode`. Call once, after `gpui_kit::init`.
pub fn init(mode: ThemeMode, cx: &mut App) {
	// The same files the renderer embeds (renderer/fonts/FONTS.md, SIL OFL 1.1).
	let fonts: Vec<Cow<'static, [u8]>> = vec![
		Cow::Borrowed(include_bytes!("../../../renderer/fonts/Inter-Variable.ttf")),
		Cow::Borrowed(include_bytes!("../../../renderer/fonts/JetBrainsMono-Variable.ttf")),
	];

	if let Err(error) = cx.text_system().add_fonts(fonts) {
		eprintln!("stuarty-desktop: the bundled fonts did not load, using system fonts: {error}");
	}

	let themes = json!({
		"name": "Stuarty",
		"themes": [theme_config(INK_NAME, "dark", INK), theme_config(PAPER_NAME, "light", PAPER)],
	});

	if let Err(error) = ThemeRegistry::global_mut(cx).load_themes_from_str(&themes.to_string()) {
		eprintln!("stuarty-desktop: the Stuarty themes did not load: {error}");
	}

	let registry = ThemeRegistry::global(cx);
	let dark = registry.themes().get(INK_NAME).cloned();
	let light = registry.themes().get(PAPER_NAME).cloned();
	let theme = Theme::global_mut(cx);

	if let Some(dark) = dark {
		theme.dark_theme = dark;
	}

	if let Some(light) = light {
		theme.light_theme = light;
	}

	set_mode(mode, cx);
}

pub fn set_mode(mode: ThemeMode, cx: &mut App) {
	cx.set_global(Palette::from(if mode.is_dark() { INK } else { PAPER }));
	Theme::change(mode, None, cx);
}

fn theme_config(name: &str, mode: &str, hex: Hex) -> serde_json::Value {
	let color = |value: u32| format!("#{value:06X}");

	json!({
		"name": name,
		"mode": mode,
		"font.family": FONT,
		"font.size": 17,
		"mono_font.family": MONO,
		"mono_font.size": 14.5,
		"radius": 6,
		"radius.lg": 8,
		"colors": {
			"background": color(hex.background),
			"foreground": color(hex.text),
			"border": color(hex.border),
			"input.border": color(hex.border_strong),
			"ring": color(hex.accent),
			"caret": color(hex.text),
			"accent.background": color(hex.hover),
			"accent.foreground": color(hex.text),
			"muted.background": color(hex.raised),
			"muted.foreground": color(hex.muted),
			"popover.background": color(hex.raised),
			"popover.foreground": color(hex.text),
			"primary.background": color(hex.accent),
			"primary.hover.background": color(hex.accent),
			"primary.active.background": color(hex.accent),
			"primary.foreground": "#FFFFFF",
			"secondary.background": color(hex.raised),
			"secondary.hover.background": color(hex.hover),
			"secondary.active.background": color(hex.hover),
			"secondary.foreground": color(hex.text),
			"danger.background": color(hex.danger),
			"danger.foreground": "#FFFFFF",
			"success.background": color(hex.success),
			"success.foreground": "#FFFFFF",
			"warning.background": color(hex.warning),
			"warning.foreground": "#1E1D18",
			"link": color(hex.accent_text),
			"selection.background": color(hex.accent_soft),
			"list.background": color(hex.surface),
			"list.hover.background": color(hex.hover),
			"list.active.background": color(hex.selected),
			"list.active.border": color(hex.accent),
			"slider.background": color(hex.accent),
			"slider.thumb.background": "#FFFFFF",
			"switch.background": color(hex.border_strong),
			"switch.thumb.background": "#FFFFFF",
			"sidebar.background": color(hex.sunken),
			"sidebar.foreground": color(hex.text),
			"sidebar.border": color(hex.border),
			"title_bar.background": color(hex.sunken),
			"title_bar.border": color(hex.border),
			"tab_bar.background": color(hex.sunken),
			"tab_bar.segmented.background": color(hex.sunken),
			"tab.active.background": color(hex.raised),
			"tab.active.foreground": color(hex.text),
			"tab.foreground": color(hex.muted),
			"scrollbar.background": "#00000000",
			"scrollbar.thumb.background": color(hex.border_strong),
		},
	})
}
