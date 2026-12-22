//! The account of the person signed in (design 18): username, password, backup codes and the idle lock. Every
//! change asks for the current password and is decided by the server.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{Input, InputState};
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::{Disableable, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Div, Entity, SharedString, Subscription, Window, div, px};
use serde::Deserialize;
use serde_json::{Value, json};

use crate::api::ApiError;
use crate::app;
use crate::load::{self, Load};
use crate::state;
use crate::theme::palette;
use crate::ui::account::{
	code_list, copy_codes, keep_username_clean, password_checklist, redraw_on_change, save_codes,
};
use crate::ui::{Tone, badge, card, failure, field, loading, muted, page, page_header, section_title};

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
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Section {
	Username,
	Password,
	Codes,
	Session,
}

pub struct AccountScreen {
	account: Load<Account>,
	username: Entity<InputState>,
	username_password: Entity<InputState>,
	current: Entity<InputState>,
	password: Entity<InputState>,
	confirmation: Entity<InputState>,
	codes_password: Entity<InputState>,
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
			account: Load::Loading,
			username,
			username_password: input(window, cx, "Current password", true),
			current: input(window, cx, "Current password", true),
			password,
			confirmation,
			codes_password: input(window, cx, "Current password", true),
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
		let button = Button::new("change-username").primary().label("Change username");

		card(cx)
			.child(section_title("Username"))
			.child(muted(
				"4 to 16 lowercase letters, a to z. No numbers, spaces or symbols. What you type is lowercased.",
				cx,
			))
			.child(field("Username", Input::new(&self.username), cx))
			.child(field(
				"Current password",
				Input::new(&self.username_password).mask_toggle(),
				cx,
			))
			.children(self.notice_of(Section::Username, cx))
			.child(self.submit(Section::Username, button, Self::change_username, cx))
	}

	fn password_card(&self, cx: &mut Context<Self>) -> Div {
		let button = Button::new("change-password").primary().label("Change password");
		let checklist = password_checklist(&self.password.read(cx).value(), &self.confirmation.read(cx).value(), cx);

		card(cx)
			.child(section_title("Password"))
			.child(field("Current password", Input::new(&self.current).mask_toggle(), cx))
			.child(field("New password", Input::new(&self.password).mask_toggle(), cx))
			.child(field(
				"New password again",
				Input::new(&self.confirmation).mask_toggle(),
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

		card(cx)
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
				Input::new(&self.codes_password).mask_toggle(),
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

		card(cx)
			.child(section_title("Session"))
			.child(muted("The studio locks by itself after a while with no activity.", cx))
			.child(field("Lock after inactivity", choices, cx))
			.children(self.notice_of(Section::Session, cx))
			.child(self.submit(Section::Session, out, Self::sign_out, cx))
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
		let account = match &self.account {
			Load::Ready(account) => account.clone(),
			Load::Loading => return page("account").child(loading(cx)),
			Load::Failed(error) => {
				let retry = cx.listener(|screen, _, window, cx| screen.reload(window, cx));

				return page("account").child(failure(error, retry, cx));
			}
		};
		let subtitle = format!("{} · {} · kept only on this computer", account.username, account.email);
		let left = v_flex()
			.flex_1()
			.min_w_0()
			.max_w(px(560.))
			.gap_4()
			.child(self.username_card(cx))
			.child(self.password_card(cx));
		let right = v_flex()
			.flex_1()
			.min_w_0()
			.max_w(px(560.))
			.gap_4()
			.child(self.codes_card(&account, cx))
			.child(self.session_card(&account, cx));

		page("account")
			.child(page_header("Your account", subtitle, div(), cx))
			.child(h_flex().flex_shrink_0().items_start().gap_4().child(left).child(right))
	}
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
