//! The account of the person signed in (design 18): username, password, backup codes and the idle lock. Every
//! change asks for the current password and is decided by the server.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{Input, InputState};
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::{Disableable, Icon, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{
	ClipboardItem, Context, Div, Entity, FontWeight, SharedString, Subscription, TestSupportExt, Window, div, px,
};
use serde::Deserialize;
use serde_json::{Value, json};

use super::approvals::common::column;
use crate::api::ApiError;
use crate::app;
use crate::load::{self, Load};
use crate::state;
use crate::theme::{MONO, palette};
use crate::ui::Named as _;
use crate::ui::account::{
	code_list, copy_codes, keep_username_clean, password_checklist, redraw_on_change, save_codes,
};
use crate::ui::qr::{QrMatrix, qr_canvas};
use crate::ui::{Tone, badge, failure, field, h_divider, loading, muted, section_panel, section_title, tokens};

/// The idle lock a person can choose, in minutes (0 turns it off).
const LOCK_CHOICES: [u32; 5] = [0, 5, 15, 30, 60];

fn lock_label(minutes: u32) -> String {
	match minutes {
		0 => "Never".to_owned(),
		60 => "1 hour".to_owned(),
		// A workspace may hold another value, set through the API.
		other => format!("{other} minutes"),
	}
}

#[derive(Debug, Clone, Deserialize)]
struct Account {
	username: String,
	#[serde(default)]
	email: String,
	#[serde(default)]
	backup_codes_left: usize,
	#[serde(default)]
	idle_lock_minutes: u32,
	#[serde(default)]
	totp_enabled: bool,
}

#[derive(Debug, Clone, Deserialize)]
struct TotpSetup {
	secret: String,
	uri: String,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Section {
	Username,
	Password,
	Totp,
	Codes,
	Session,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum AccountTab {
	Profile,
	Totp,
	Codes,
	Session,
}

const ACCOUNT_TABS: [(AccountTab, IconName, &str, &str); 4] = [
	(
		AccountTab::Profile,
		IconName::User,
		"Profile & Password",
		"Change your local username and studio password.",
	),
	(
		AccountTab::Totp,
		IconName::ShieldCheck,
		"Two-Factor (2FA)",
		"Protect your local studio with a 6-digit authenticator app code.",
	),
	(
		AccountTab::Codes,
		IconName::KeyRound,
		"Backup codes",
		"One-time recovery codes kept outside this computer.",
	),
	(
		AccountTab::Session,
		IconName::Lock,
		"Session & Lock",
		"Idle lock timeout and manual studio sign-out.",
	),
];

pub struct AccountScreen {
	tab: AccountTab,
	account: Load<Account>,
	username: Entity<InputState>,
	username_password: Entity<InputState>,
	current: Entity<InputState>,
	password: Entity<InputState>,
	confirmation: Entity<InputState>,
	codes_password: Entity<InputState>,
	totp_code: Entity<InputState>,
	totp_disable_password: Entity<InputState>,
	pending_totp: Option<TotpSetup>,
	/// New codes, shown until the person leaves the screen.
	codes: Vec<String>,
	busy: Option<Section>,
	/// What became of the last change, under the card that asked for it.
	notice: Option<(Section, Result<SharedString, SharedString>)>,
	_subscriptions: Vec<Subscription>,
}

impl AccountScreen {
	pub fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
		let input = |window: &mut Window, cx: &mut Context<Self>, hint: &'static str, secret: bool| {
			cx.new(|cx| InputState::new(window, cx).placeholder(hint).masked(secret))
		};
		let username = input(window, cx, "Username", false);
		let password = input(window, cx, "New password", true);
		let confirmation = input(window, cx, "New password again", true);
		let subscriptions = vec![
			keep_username_clean(&username, window, cx),
			redraw_on_change(&password, window, cx),
			redraw_on_change(&confirmation, window, cx),
		];
		let mut screen = Self {
			tab: AccountTab::Profile,
			account: Load::Loading,
			username,
			username_password: input(window, cx, "Current password", true),
			current: input(window, cx, "Current password", true),
			password,
			confirmation,
			codes_password: input(window, cx, "Current password", true),
			totp_code: input(window, cx, "123456", false),
			totp_disable_password: input(window, cx, "Password to disable 2FA", true),
			pending_totp: None,
			codes: Vec::new(),
			busy: None,
			notice: None,
			_subscriptions: subscriptions,
		};
		screen.reload(window, cx);
		screen
	}

	fn reload(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		load::call_in(
			window,
			cx,
			|client| client.auth_get::<Account>("/account/settings"),
			|screen, result, window, cx| {
				if let Ok(account) = &result {
					let name = account.username.clone();
					screen
						.username
						.update(cx, |state, cx| state.set_value(name.clone(), window, cx));
					state::update(cx, |state| state.username = name.into());
				}

				screen.account = result.into();
			},
		);
	}

	/// Runs a change of the account and reports under its card. `then` gets the answer of a change that worked.
	fn change<T: Send + 'static>(
		&mut self,
		section: Section,
		window: &mut Window,
		cx: &mut Context<Self>,
		job: impl FnOnce(&crate::api::Client) -> Result<T, ApiError> + Send + 'static,
		then: impl FnOnce(&mut Self, T, &mut Window, &mut Context<Self>) + 'static,
	) {
		if self.busy.is_some() {
			return;
		}

		self.busy = Some(section);
		self.notice = None;

		load::call_in(window, cx, job, move |screen, result, window, cx| {
			screen.busy = None;

			match result {
				Ok(answer) => then(screen, answer, window, cx),
				Err(error) => screen.notice = Some((section, Err(explain(&error)))),
			}
		});
		cx.notify();
	}

	fn done(&mut self, section: Section, text: &'static str) {
		self.notice = Some((section, Ok(text.into())));
	}

	fn clear(inputs: &[&Entity<InputState>], window: &mut Window, cx: &mut Context<Self>) {
		for input in inputs {
			input.update(cx, |state, cx| state.set_value("", window, cx));
		}
	}

	fn change_username(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let body = json!({
			"username": self.username.read(cx).value().to_string(),
			"password": self.username_password.read(cx).value().to_string(),
		});

		self.change(
			Section::Username,
			window,
			cx,
			move |client| client.auth_post::<Value>("/account/username", &body),
			|screen, _, window, cx| {
				Self::clear(&[&screen.username_password], window, cx);
				screen.done(Section::Username, "Username changed.");
				screen.reload(window, cx);
			},
		);
	}

	fn change_password(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let body = json!({
			"current": self.current.read(cx).value().to_string(),
			"password": self.password.read(cx).value().to_string(),
			"confirmation": self.confirmation.read(cx).value().to_string(),
		});

		self.change(
			Section::Password,
			window,
			cx,
			move |client| client.auth_post::<Value>("/account/password", &body),
			|screen, _, window, cx| {
				Self::clear(&[&screen.current, &screen.password, &screen.confirmation], window, cx);
				screen.done(Section::Password, "Password changed.");
			},
		);
	}

	fn generate_codes(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		#[derive(Deserialize)]
		struct Codes {
			backup_codes: Vec<String>,
		}

		let body = json!({"password": self.codes_password.read(cx).value().to_string()});

		self.change(
			Section::Codes,
			window,
			cx,
			move |client| client.auth_post::<Codes>("/account/backup-codes", &body),
			|screen, answer, window, cx| {
				Self::clear(&[&screen.codes_password], window, cx);
				screen.codes = answer.backup_codes;
				screen.done(
					Section::Codes,
					"New codes made. Keep them now: they are not shown again.",
				);
				screen.reload(window, cx);
			},
		);
	}

	fn set_lock(&mut self, minutes: u32, window: &mut Window, cx: &mut Context<Self>) {
		self.change(
			Section::Session,
			window,
			cx,
			move |client| client.auth_put::<Value>("/account/settings", &json!({"idle_lock_minutes": minutes})),
			|screen, _, window, cx| {
				screen.done(Section::Session, "Saved.");
				screen.reload(window, cx);
			},
		);
	}

	fn sign_out(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		self.change(
			Section::Session,
			window,
			cx,
			|client| client.auth_post::<Value>("/account/logout", &json!({})),
			|_, _, window, cx| app::lock_studio(window, cx),
		);
	}

	fn start_totp_setup(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		self.change(
			Section::Totp,
			window,
			cx,
			|client| client.auth_post::<TotpSetup>("/account/totp/setup", &json!({})),
			|screen, setup, window, cx| {
				Self::clear(&[&screen.totp_code], window, cx);
				screen.pending_totp = Some(setup);
				screen.done(Section::Totp, "Scan the QR code and enter the 6-digit code to enable.");
			},
		);
	}

	fn enable_totp(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let body = json!({"code": self.totp_code.read(cx).value().to_string()});
		self.change(
			Section::Totp,
			window,
			cx,
			move |client| client.auth_post::<Value>("/account/totp/enable", &body),
			|screen, _, window, cx| {
				Self::clear(&[&screen.totp_code], window, cx);
				screen.pending_totp = None;
				screen.done(Section::Totp, "Two-factor authentication enabled.");
				screen.reload(window, cx);
			},
		);
	}

	fn disable_totp(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let body = json!({"password": self.totp_disable_password.read(cx).value().to_string()});
		self.change(
			Section::Totp,
			window,
			cx,
			move |client| client.auth_post::<Value>("/account/totp/disable", &body),
			|screen, _, window, cx| {
				Self::clear(&[&screen.totp_disable_password], window, cx);
				screen.pending_totp = None;
				screen.done(Section::Totp, "Two-factor authentication disabled.");
				screen.reload(window, cx);
			},
		);
	}

	fn totp_card(&self, account: &Account, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let status = if account.totp_enabled {
			badge(Tone::Success, "Enabled", cx)
		} else if self.pending_totp.is_some() {
			badge(Tone::Warning, "Setup in progress", cx)
		} else {
			badge(Tone::Neutral, "Off", cx)
		};

		let mut c = section_panel()
			.child(
				h_flex()
					.gap(px(10.))
					.items_center()
					.child(section_title("Two-Factor Authentication (TOTP)"))
					.child(status),
			)
			.child(muted(
				"Protect your local studio with a 6-digit authenticator app code (Bitwarden, 1Password, Ente, Google Auth).",
				cx,
			));

		if account.totp_enabled {
			let disable = Button::new("disable-totp").danger().label("Disable two-factor");
			c = c
				.child(field(
					"Current password",
					Input::new(&self.totp_disable_password).mask_toggle().bg(p.background),
					cx,
				))
				.children(self.notice_of(Section::Totp, cx))
				.child(self.submit(Section::Totp, disable, Self::disable_totp, cx));
		} else if let Some(setup) = &self.pending_totp {
			let secret_for_copy = setup.secret.clone();
			let grouped = format_secret_groups(&setup.secret);
			let qr = QrMatrix::encode(&setup.uri).map(|matrix| qr_canvas(matrix, 124.));

			c = c
				.child(
					h_flex().items_start().gap_4().children(qr).child(
						v_flex()
							.flex_1()
							.min_w_0()
							.gap_3()
							.child(
								v_flex().gap_1().child(muted("Manual Base32 key", cx)).child(
									h_flex()
										.gap_2()
										.items_center()
										.child(
											div()
												.flex_1()
												.min_w_0()
												.px_3()
												.py_2()
												.rounded(px(6.))
												.border_1()
												.border_color(p.border_strong)
												.bg(p.background)
												.font_family(MONO)
												.text_size(px(11.5))
												.child(grouped),
										)
										.child(Button::new("copy-totp-secret").outline().label("Copy key").on_click(
											cx.listener(move |screen, _, _, cx| {
												cx.write_to_clipboard(ClipboardItem::new_string(
													secret_for_copy.clone(),
												));
												screen.done(Section::Totp, "Base32 key copied.");
												cx.notify();
											}),
										)),
								),
							)
							.child(field(
								"6-digit code to enable",
								Input::new(&self.totp_code).bg(p.background),
								cx,
							)),
					),
				)
				.children(self.notice_of(Section::Totp, cx))
				.child(
					h_flex()
						.justify_end()
						.gap_2()
						.child(
							Button::new("cancel-totp")
								.ghost()
								.label("Cancel")
								.disabled(self.busy.is_some())
								.on_click(cx.listener(|screen, _, _, cx| {
									screen.pending_totp = None;
									screen.notice = None;
									cx.notify();
								})),
						)
						.child(
							Button::new("confirm-totp")
								.primary()
								.label("Confirm & enable")
								.loading(self.busy == Some(Section::Totp))
								.disabled(self.busy.is_some())
								.on_click(cx.listener(|screen, _, window, cx| screen.enable_totp(window, cx))),
						),
				);
		} else {
			let start = Button::new("enable-totp").primary().label("Enable two-factor");
			c = c.children(self.notice_of(Section::Totp, cx)).child(self.submit(
				Section::Totp,
				start,
				Self::start_totp_setup,
				cx,
			));
		}

		c
	}

	fn submit(
		&self,
		section: Section,
		button: Button,
		run: fn(&mut Self, &mut Window, &mut Context<Self>),
		cx: &mut Context<Self>,
	) -> Div {
		h_flex().justify_end().child(
			button
				.loading(self.busy == Some(section))
				.disabled(self.busy.is_some())
				.on_click(cx.listener(move |screen, _, window, cx| run(screen, window, cx))),
		)
	}

	fn notice_of(&self, section: Section, cx: &Context<Self>) -> Option<Div> {
		let p = palette(cx);

		self.notice
			.as_ref()
			.filter(|(of, _)| *of == section)
			.map(|(_, result)| {
				let (color, text) = match result {
					Ok(text) => (p.success, text),
					Err(text) => (p.danger, text),
				};

				div().text_size(px(12.)).text_color(color).child(text.clone())
			})
	}

	fn username_card(&self, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let button = Button::new("change-username").primary().label("Change username");

		section_panel()
			.child(section_title("Username"))
			.child(muted(
				"4 to 16 lowercase letters, a to z. No numbers, spaces or symbols. What you type is lowercased.",
				cx,
			))
			.child(field("Username", Input::new(&self.username).bg(p.background), cx))
			.child(field(
				"Current password",
				Input::new(&self.username_password)
					.mask_toggle()
					.bg(p.background)
					.aria_label("Current password for username"),
				cx,
			))
			.children(self.notice_of(Section::Username, cx))
			.child(self.submit(Section::Username, button, Self::change_username, cx))
	}

	fn password_card(&self, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let button = Button::new("change-password").primary().label("Change password");
		let checklist = password_checklist(&self.password.read(cx).value(), &self.confirmation.read(cx).value(), cx);

		section_panel()
			.child(section_title("Password"))
			.child(field(
				"Current password",
				Input::new(&self.current)
					.mask_toggle()
					.bg(p.background)
					.aria_label("Current password for new password"),
				cx,
			))
			.child(field(
				"New password",
				Input::new(&self.password).mask_toggle().bg(p.background),
				cx,
			))
			.child(field(
				"New password again",
				Input::new(&self.confirmation).mask_toggle().bg(p.background),
				cx,
			))
			.child(checklist)
			.children(self.notice_of(Section::Password, cx))
			.child(self.submit(Section::Password, button, Self::change_password, cx))
	}

	fn codes_card(&self, account: &Account, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let button = Button::new("generate-codes").outline().label("Generate 5 new codes");
		let left = account.backup_codes_left;
		let tone = match left {
			0 => Tone::Danger,
			1..=3 => Tone::Warning,
			_ => Tone::Success,
		};

		section_panel()
			.child(h_flex().gap(px(10.)).child(section_title("Backup codes")).child(badge(
				tone,
				format!("{left} of 5 left"),
				cx,
			)))
			.child(muted(
				"Each code resets your password once. Keep them somewhere outside this computer.",
				cx,
			))
			.child(
				div()
					.px(px(12.))
					.py(px(9.))
					.rounded(px(6.))
					.bg(p.warning_soft)
					.text_color(p.warning)
					.text_size(px(11.5))
					.child("Generating 5 new codes makes the ones you have now stop working."),
			)
			.when(!self.codes.is_empty(), |this| {
				let copied = self.codes.clone();
				let saved = self.codes.clone();

				this.child(code_list(&self.codes, cx)).child(
					h_flex()
						.gap_2()
						.child(
							Button::new("copy-codes")
								.outline()
								.label("Copy all")
								.on_click(move |_, _, cx| copy_codes(&copied, cx)),
						)
						.child(
							Button::new("save-codes")
								.outline()
								.label("Save as file")
								.on_click(cx.listener(move |_, _, _, cx| {
									save_codes(&saved, cx, |screen: &mut Self, result, _| match result {
										Ok(Some(path)) => {
											let text = format!("Saved to {}", path.display());
											screen.notice = Some((Section::Codes, Ok(text.into())));
										}
										Ok(None) => {}
										Err(error) => screen.notice = Some((Section::Codes, Err(error.into()))),
									});
								})),
						),
				)
			})
			.child(field(
				"Current password",
				Input::new(&self.codes_password)
					.mask_toggle()
					.bg(p.background)
					.aria_label("Current password for backup codes"),
				cx,
			))
			.children(self.notice_of(Section::Codes, cx))
			.child(self.submit(Section::Codes, button, Self::generate_codes, cx))
	}

	fn session_card(&self, account: &Account, cx: &mut Context<Self>) -> Div {
		let screen = cx.entity().downgrade();
		let current = account.idle_lock_minutes;
		let choices = Button::new("idle-lock")
			.outline()
			.w_full()
			.label(lock_label(current))
			.icon(IconName::ChevronDown)
			.disabled(self.busy.is_some())
			.dropdown_menu(move |mut menu, _, _| {
				for minutes in LOCK_CHOICES {
					let screen = screen.clone();

					menu = menu.item(
						PopupMenuItem::new(lock_label(minutes))
							.checked(minutes == current)
							.on_click(move |_, window, cx| {
								// The menu can outlive the screen.
								let _ = screen.update(cx, |screen, cx| screen.set_lock(minutes, window, cx));
							}),
					);
				}

				menu
			});
		let out = Button::new("sign-out").danger().label("Sign out and lock");

		section_panel()
			.child(section_title("Session & Idle Lock"))
			.child(muted("The studio locks by itself after a while with no activity.", cx))
			.child(field("Lock after inactivity", choices, cx))
			.children(self.notice_of(Section::Session, cx))
			.child(self.submit(Section::Session, out, Self::sign_out, cx))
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
					.child("Account"),
			)
			.children(ACCOUNT_TABS.map(|(tab, icon, title, _)| {
				let selected = tab == self.tab;

				h_flex()
					.id(SharedString::from(format!("account-tab-{title}")))
					.named(title)
					.cursor_pointer()
					.h(px(36.))
					.px_3()
					.gap_2()
					.rounded(tokens::CONTROL_RADIUS)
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
					.on_click(cx.listener(move |screen, _, _, cx| {
						screen.tab = tab;
						cx.notify();
					}))
					.test_support()
			}))
	}
}

/// The message of the server, followed by what is wrong with each field.
fn explain(error: &ApiError) -> SharedString {
	let fields: String = error
		.details()
		.get("fields")
		.and_then(Value::as_array)
		.into_iter()
		.flatten()
		.filter_map(|field| {
			Some(format!(
				"\n{}: {}",
				field.get("field")?.as_str()?,
				field.get("reason")?.as_str()?.replace('_', " ")
			))
		})
		.collect();

	format!("{error}{fields}").into()
}

impl Render for AccountScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let (title, fallback_note) = ACCOUNT_TABS
			.iter()
			.find(|(tab, ..)| *tab == self.tab)
			.map_or(("Account", ""), |(_, _, title, note)| (title, note));

		let content = match &self.account {
			Load::Loading => v_flex().child(loading(cx)),
			Load::Failed(error) => {
				let retry = cx.listener(|screen, _, window, cx| screen.reload(window, cx));
				v_flex().child(failure(error, retry, cx))
			}
			Load::Ready(account) => {
				let account = account.clone();
				let subtitle = if self.tab == AccountTab::Profile {
					format!("{} · {} · kept only on this computer", account.username, account.email)
				} else {
					fallback_note.to_owned()
				};
				let body = match self.tab {
					AccountTab::Profile => v_flex()
						.gap(tokens::SPACE_6)
						.child(self.username_card(cx))
						.child(h_divider(cx))
						.child(self.password_card(cx)),
					AccountTab::Totp => self.totp_card(&account, cx),
					AccountTab::Codes => self.codes_card(&account, cx),
					AccountTab::Session => self.session_card(&account, cx),
				};

				v_flex()
					.w_full()
					.max_w(px(640.))
					.gap(tokens::SPACE_5)
					.child(
						v_flex()
							.gap(tokens::SPACE_1)
							.child(div().text_size(tokens::TYPE_PAGE).font_bold().child(title))
							.child(muted(subtitle, cx)),
					)
					.child(h_divider(cx))
					.child(body)
			}
		};

		h_flex().size_full().items_stretch().child(self.nav(cx)).child(
			column("account-content")
				.flex_1()
				.min_w_0()
				.p(tokens::SPACE_7)
				.child(content.flex_shrink_0()),
		)
	}
}

fn format_secret_groups(secret: &str) -> String {
	secret
		.as_bytes()
		.chunks(4)
		.filter_map(|chunk| std::str::from_utf8(chunk).ok())
		.collect::<Vec<_>>()
		.join(" ")
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn names_every_idle_lock() {
		assert_eq!(
			LOCK_CHOICES.map(lock_label),
			["Never", "5 minutes", "15 minutes", "30 minutes", "1 hour"]
		);
		assert_eq!(lock_label(45), "45 minutes");
	}
}
