//! The chrome around the screens: title bar, sidebar and status bar (design 01), plus the chat dock and palette.

pub mod chat;
pub mod palette;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::Button;
use gpui_kit::component::{Icon, Selectable, Sizable, StyledExt, TitleBar, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, Context, Div, FontWeight, Hsla, SharedString, Window, div, px, relative, rgb};

use crate::app;
use crate::app::{Gate, Studio, navigate};
use crate::route::{NAVIGATION, Route};
use crate::state::{self, UpdatePhase};
use crate::theme::{self, MONO, palette};
use crate::ui::Named as _;
use crate::ui::{Tone, badge, mono, overline};

const SIDEBAR_WIDTH: f32 = 226.;
pub const STATUS_BAR_HEIGHT: f32 = 28.;
const MODIFIER: &str = if cfg!(target_os = "macos") { "Cmd" } else { "Ctrl" };

fn icon_of(route: &Route) -> IconName {
	match route {
		Route::Home => IconName::House,
		Route::Projects | Route::Project(_) => IconName::Folder,
		Route::Writing => IconName::PenLine,
		Route::Record => IconName::CircleDot,
		Route::Video(_) => IconName::Clapperboard,
		Route::Image(_) => IconName::Image,
		Route::Sound(_) => IconName::AudioLines,
		Route::History => IconName::RotateCcwClock,
		Route::Assets => IconName::Film,
		Route::BrandKit => IconName::Palette,
		Route::Skills => IconName::Sparkles,
		Route::Memory => IconName::Brain,
		Route::Approvals => IconName::ShieldCheck,
		Route::Publishing => IconName::Calendar,
		Route::Connections => IconName::Plug,
		Route::Webhooks => IconName::Webhook,
		Route::Settings => IconName::Settings,
		Route::Account => IconName::CircleUserRound,
	}
}

pub fn title_bar(studio: &Studio, _: &mut Window, cx: &mut Context<Studio>) -> impl IntoElement + use<> {
	let p = palette(cx);
	let ready = matches!(studio.gate, Gate::Ready);
	let pending = state::read(cx).pending_approvals;
	let document = state::read(cx).document.clone();
	let route = studio.route.clone();

	let brand = h_flex()
		.gap_2()
		.child(
			div()
				.flex()
				.items_center()
				.justify_center()
				.size(px(20.))
				.rounded(px(5.))
				.bg(p.accent)
				.child(Icon::new(IconName::Clapperboard).size_3().text_color(gpui_kit::white())),
		)
		.child(div().font_bold().child("Stuarty"));

	let place = h_flex()
		.gap_2()
		.min_w_0()
		.occlude()
		.when(ready && route.is_editor(), |this| {
			this.child(
				Button::new("back")
					.outline()
					.small()
					.icon(IconName::ArrowLeft)
					.label("Studio")
					.on_click(|_, window, cx| navigate(Route::Home, window, cx)),
			)
		})
		.when(ready && !route.is_editor(), |this| {
			this.child(div().text_color(p.muted).child("Studio"))
				.child(Icon::new(IconName::ChevronRight).size_3().text_color(p.muted))
				.child(div().font_semibold().child(route.title()))
		})
		.when_some(document.filter(|_| ready), |this, document| {
			this.child(div().font_semibold().truncate().child(document.title))
				.when_some(document.revision, |this, revision| {
					this.child(badge(Tone::Neutral, format!("Rev {revision}"), cx))
				})
		});

	let search = h_flex().flex_1().justify_center().when(ready, |this| {
		this.child(
			h_flex()
				.id("search")
				.named("Search commands")
				.occlude()
				.cursor_pointer()
				.w(px(330.))
				.h(px(26.))
				.px_2()
				.gap_2()
				.justify_between()
				.rounded(px(6.))
				.border_1()
				.border_color(p.border)
				.bg(p.background)
				.text_color(p.muted)
				.text_size(px(12.))
				.child(
					h_flex()
						.gap_2()
						.child(Icon::new(IconName::Search).size_3())
						.child("Search commands, projects…"),
				)
				.child(mono(format!("{MODIFIER} K")))
				.on_click(cx.listener(|studio, _, window, cx| studio.open_palette(window, cx))),
		)
	});

	let actions = h_flex().gap_2().mr_2().occlude().when(ready, |this| {
		this.child(
			Button::new("approvals-bell")
				.small()
				.outline()
				.icon(IconName::Bell)
				.tooltip("Requests waiting for your approval")
				.when(pending > 0, |button| {
					button.label(pending.to_string()).text_color(p.warning)
				})
				.on_click(|_, window, cx| navigate(Route::Approvals, window, cx)),
		)
		.child(
			Button::new("chat-toggle")
				.small()
				.outline()
				.icon(IconName::Bot)
				.label("Chat")
				.selected(studio.chat_open)
				.on_click(cx.listener(|studio, _, window, cx| studio.toggle_chat_dock(window, cx))),
		)
	});

	TitleBar::new().h(px(38.)).bg(p.sunken).child(
		h_flex()
			.w_full()
			.min_w_0()
			.gap_3()
			.child(brand)
			.child(div().w(px(1.)).h(px(18.)).bg(p.border))
			.child(place)
			.child(search)
			.child(
				actions.child(
					div().occlude().child(
						Button::new("theme")
							.small()
							.outline()
							.icon(if theme::is_dark(cx) {
								IconName::Moon
							} else {
								IconName::Sun
							})
							.tooltip("Switch between Ink and Paper")
							.on_click(cx.listener(|studio, _, window, cx| studio.toggle_theme(window, cx))),
					),
				),
			),
	)
}

pub fn sidebar(current: &Route, cx: &App) -> impl IntoElement + use<> {
	let p = palette(cx);
	let pending = state::read(cx).pending_approvals;
	let item = |route: &Route| {
		let selected = route.title() == current.title();
		let target = route.clone();

		h_flex()
			.id(SharedString::from(format!("nav-{}", route.title())))
			.named(route.title())
			.cursor_pointer()
			.h(px(30.))
			.px_2()
			.gap_2()
			.justify_between()
			.rounded(px(6.))
			.border_1()
			.border_color(if selected {
				p.accent.opacity(0.6)
			} else {
				p.sunken.opacity(0.)
			})
			.when(selected, |this| this.bg(p.selected).font_weight(FontWeight::SEMIBOLD))
			.when(!selected, |this| this.hover(|style| style.bg(p.hover)))
			.child(
				h_flex()
					.gap_2()
					.child(Icon::new(icon_of(route)).size_4().text_color(p.muted))
					.child(route.title()),
			)
			.when(*route == Route::Approvals && pending > 0, |this| {
				this.child(badge(Tone::Warning, pending.to_string(), cx))
			})
			.on_click(move |_, window, cx| navigate(target.clone(), window, cx))
	};

	v_flex()
		.w(px(SIDEBAR_WIDTH))
		.flex_shrink_0()
		.h_full()
		.bg(p.sunken)
		.border_r_1()
		.border_color(p.border)
		.text_size(px(13.))
		.child(
			v_flex()
				.id("sidebar-groups")
				.flex_1()
				.min_h_0()
				.overflow_y_scroll()
				.p_2()
				.gap(px(2.))
				.children(NAVIGATION.iter().map(|(group, routes)| {
					v_flex()
						.gap(px(1.))
						.when_some(*group, |this, group| {
							this.child(overline(group, cx).px_2().pt_2().pb_1())
						})
						.children(routes.iter().map(item))
				})),
		)
		.child(
			v_flex()
				.border_t_1()
				.border_color(p.border)
				.p_2()
				.gap_2()
				.children(sidebar_update_control(cx))
				.child(user_entry(current, cx))
				.child(item(&Route::Settings))
				.child(
					h_flex()
						.px_2()
						.justify_between()
						.text_color(p.muted)
						.child(mono(concat!("v", env!("CARGO_PKG_VERSION"), " · Desktop")))
						.child(badge(Tone::Accent, "GPUI", cx)),
				),
		)
}

/// DoClip-style update banner in the sidebar footer: orange CTA ("Update to vX.Y.Z") morphing into a live
/// `0%..100%` progress fill bar while downloading.
fn sidebar_update_control(cx: &App) -> Option<impl IntoElement + use<>> {
	const ORANGE: u32 = 0x00f9_7316;
	let orange = Hsla::from(rgb(ORANGE));
	let p = palette(cx);

	match &state::read(cx).update.phase {
		UpdatePhase::Available(plan) => {
			let label = format!("Update to v{}", plan.version);
			Some(
				h_flex()
					.id("sidebar-update-cta")
					.named(label.clone())
					.cursor_pointer()
					.h(px(32.))
					.px_2()
					.gap_2()
					.justify_center()
					.items_center()
					.rounded(px(6.))
					.bg(orange)
					.text_color(gpui_kit::white())
					.text_size(px(12.))
					.font_bold()
					.child(Icon::new(IconName::Download).size_3())
					.child(label)
					.on_click(|_, window, cx| app::start_update(window, cx))
					.into_any_element(),
			)
		}
		UpdatePhase::Downloading { progress, .. } => {
			let frac = progress.fraction();
			let text = progress.label(false);
			Some(
				h_flex()
					.id("sidebar-update-progress")
					.relative()
					.h(px(32.))
					.px_2()
					.justify_center()
					.items_center()
					.overflow_hidden()
					.rounded(px(6.))
					.border_2()
					.border_color(orange)
					.bg(p.raised)
					.text_color(p.text)
					.font_family(MONO)
					.text_size(px(11.5))
					.font_bold()
					.child(
						div()
							.absolute()
							.top_0()
							.left_0()
							.h_full()
							.w(relative(frac))
							.bg(orange.opacity(0.45)),
					)
					.child(div().relative().child(text))
					.into_any_element(),
			)
		}
		UpdatePhase::Installing { version } => Some(
			h_flex()
				.id("sidebar-update-installing")
				.h(px(32.))
				.px_2()
				.justify_center()
				.items_center()
				.rounded(px(6.))
				.border_2()
				.border_color(orange)
				.bg(orange.opacity(0.35))
				.text_color(p.text)
				.text_size(px(12.))
				.font_semibold()
				.child(format!("Installing v{version}…"))
				.into_any_element(),
		),
		_ => None,
	}
}

/// Who is signed in, at the foot of the sidebar; it opens the account (design 18).
fn user_entry(current: &Route, cx: &App) -> impl IntoElement + use<> {
	let p = palette(cx);
	let username = state::read(cx).username.clone();
	let initial: String = username.chars().take(1).flat_map(char::to_uppercase).collect();
	let selected = *current == Route::Account;

	h_flex()
		.id("nav-account")
		.named("Account")
		.cursor_pointer()
		.gap(px(9.))
		.p_2()
		.rounded(px(6.))
		.border_1()
		.border_color(if selected { p.accent } else { p.border })
		.when(selected, |this| this.bg(p.selected))
		.when(!selected, |this| this.hover(|style| style.bg(p.hover)))
		.child(
			div()
				.flex()
				.items_center()
				.justify_center()
				.flex_shrink_0()
				.size(px(28.))
				.rounded_full()
				.bg(p.accent_soft)
				.text_color(p.accent_text)
				.font_bold()
				.child(initial),
		)
		.child(
			v_flex()
				.flex_1()
				.min_w_0()
				.child(div().truncate().font_semibold().child(username))
				.child(
					div()
						.text_size(px(10.5))
						.text_color(p.muted)
						.child("Account & security"),
				),
		)
		.child(Icon::new(IconName::ChevronRight).size_3().text_color(p.muted))
		.on_click(|_, window, cx| navigate(Route::Account, window, cx))
}

pub fn status_bar(cx: &mut Context<Studio>) -> Div {
	let p = palette(cx);
	let state = state::read(cx);
	let agent = state.agent.clone();
	let next = state.next_step.clone();
	let username = state.username.clone();
	let separator = || div().w(px(1.)).h(px(12.)).bg(p.border);

	h_flex()
		.h(px(STATUS_BAR_HEIGHT))
		.flex_shrink_0()
		.px_3()
		.gap_3()
		.justify_between()
		.bg(p.sunken)
		.border_t_1()
		.border_color(p.border)
		.font_family(MONO)
		.text_size(px(11.))
		.text_color(p.muted)
		.child(
			h_flex()
				.gap_3()
				.min_w_0()
				.child(
					h_flex()
						.gap_2()
						.text_color(p.agent)
						.child(div().size(px(6.)).rounded_full().bg(p.agent))
						.child(format!("Agent: {} · {}", agent.state, agent.agent)),
				)
				.child(separator())
				.child(format!("Skill: {}", agent.skill.as_deref().unwrap_or("none loaded")))
				.child(separator())
				.child(format!("Tool: {}", agent.tool.as_deref().unwrap_or("none in use"))),
		)
		.child(div().truncate().child(format!("Local · Signed in as {username}")))
		.child(
			h_flex()
				.gap_3()
				.children(next.map(|next| div().truncate().child(format!("Next: {next}"))))
				.child(separator())
				.child(
					div()
						.id("status-chat")
						.named("Open chat")
						.cursor_pointer()
						.text_color(p.accent_text)
						.child(format!("Open Chat {MODIFIER}+J"))
						.on_click(|_, window, cx| app::toggle_chat(window, cx)),
				),
		)
}
