//! Create the local account, sign in and recover it. Only a password sign-in makes the session of a person, who
//! may approve, publish and talk to agents (ADR-0052, SDD-007 section 3.9 item 5).

use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::checkbox::Checkbox;
use gpui_kit::component::input::{Input, InputState};
use gpui_kit::component::{Disableable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Entity, EventEmitter, SharedString, Subscription, Window, div, px};
use serde::Deserialize;
use serde_json::{Value, json};

use crate::api::ApiError;
use crate::load;
use crate::theme::palette;
use crate::ui::account::{
	code_list, copy_codes, keep_username_clean, password_checklist, redraw_on_change, save_codes,
};
use crate::ui::{card, field, muted};

#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum AccountStatus {
	None,
	Locked,
	Unlocked,
}

#[derive(Debug, Clone, Deserialize)]
pub struct AccountState {
	state: AccountStatus,
	#[serde(default)]
	username: String,
}

impl AccountState {
	pub fn locked(username: String) -> Self {
		Self {
			state: AccountStatus::Locked,
			username,
		}
	}
}

pub enum AuthEvent {
	SignedIn { username: String },
}

#[derive(Debug, Clone, PartialEq)]
enum Step {
	Create,
	/// The backup codes of a new account, shown once.
	Saved(Vec<String>),
	SignIn,
	Recover,
}

pub struct AuthView {
	step: Step,
	/// The username of a new account.
	username: Entity<InputState>,
	/// The username or e-mail of a sign-in.
	identity: Entity<InputState>,
	email: Entity<InputState>,
	password: Entity<InputState>,
	confirmation: Entity<InputState>,
	backup_code: Entity<InputState>,
	/// The person says the new codes are kept somewhere safe.
	codes_saved: bool,
	/// What became of "Save as file".
	notice: Option<SharedString>,
	busy: bool,
	error: Option<SharedString>,
	_subscriptions: Vec<Subscription>,
}

impl EventEmitter<AuthEvent> for AuthView {}

impl AuthView {
	pub fn new(account: AccountState, window: &mut Window, cx: &mut Context<Self>) -> Self {
		let input = |window: &mut Window, cx: &mut Context<Self>, hint: &'static str, secret: bool| {
			cx.new(|cx| InputState::new(window, cx).placeholder(hint).masked(secret))
		};
		let username = input(window, cx, "Username", false);
		let identity = input(window, cx, "Username or email", false);
		let password = input(window, cx, "Password", true);
		let confirmation = input(window, cx, "Password again", true);
		let step = if account.state == AccountStatus::None {
			Step::Create
		} else {
			identity.update(cx, |state, cx| state.set_value(account.username.clone(), window, cx));
			Step::SignIn
		};
		let subscriptions = vec![
			keep_username_clean(&username, window, cx),
			redraw_on_change(&password, window, cx),
			redraw_on_change(&confirmation, window, cx),
		];

		let view = Self {
			step,
			username,
			identity,
			email: input(window, cx, "Email", false),
			password,
			confirmation,
			backup_code: input(window, cx, "XXXXX-XXXXX-XXXXX-XXXXX", false),
			codes_saved: false,
			notice: None,
			busy: false,
			error: None,
			_subscriptions: subscriptions,
		};

		#[cfg(debug_assertions)]
		let view = view.with_development_login(window, cx);

		view
	}

	/// For screenshots and QA runs of debug builds only: `STUARTY_DESKTOP_LOGIN=user:password` against a
	/// throwaway workspace. Release builds do not contain it.
	#[cfg(debug_assertions)]
	fn with_development_login(mut self, window: &mut Window, cx: &mut Context<Self>) -> Self {
		let Some((user, password)) = std::env::var("STUARTY_DESKTOP_LOGIN")
			.ok()
			.and_then(|value| value.split_once(':').map(|(a, b)| (a.to_owned(), b.to_owned())))
		else {
			return self;
		};

		let creating = self.step == Step::Create;
		self.busy = true;

		load::call_in(
			window,
			cx,
			move |client| {
				if creating {
					client.auth_post::<Value>(
						"/account/create",
						&json!({"username": user, "email": "qa@example.com", "password": password, "confirmation": password}),
					)?;
				}

				client.auth_post::<AccountState>("/account/login", &json!({"identity": user, "password": password}))
			},
			|view, result, _, cx| view.signed_in(result, cx),
		);

		self
	}

	fn text(input: &Entity<InputState>, cx: &Context<Self>) -> String {
		input.read(cx).value().to_string()
	}

	fn submit(&mut self, cx: &mut Context<Self>) {
		if self.busy {
			return;
		}

		self.busy = true;
		self.error = None;

		match self.step {
			Step::SignIn => self.login(cx),
			Step::Create => self.create(cx),
			Step::Recover => self.recover(cx),
			// Leaving the codes takes a click on "Continue", after the box is ticked.
			Step::Saved(_) => self.busy = false,
		}

		cx.notify();
	}

	fn login(&mut self, cx: &mut Context<Self>) {
		let body = json!({"identity": Self::text(&self.identity, cx), "password": Self::text(&self.password, cx)});

		load::call(
			cx,
			move |client| client.auth_post::<AccountState>("/account/login", &body),
			|view, result, cx| view.signed_in(result, cx),
		);
	}

	fn create(&mut self, cx: &mut Context<Self>) {
		#[derive(Deserialize)]
		struct Created {
			backup_codes: Vec<String>,
		}

		let body = json!({
			"username": Self::text(&self.username, cx),
			"email": Self::text(&self.email, cx),
			"password": Self::text(&self.password, cx),
			"confirmation": Self::text(&self.confirmation, cx),
		});

		load::call(
			cx,
			move |client| client.auth_post::<Created>("/account/create", &body),
			|view, result, _| {
				view.busy = false;
				match result {
					Ok(created) => view.step = Step::Saved(created.backup_codes),
					Err(error) => view.error = Some(explain(&error)),
				}
			},
		);
	}

	fn recover(&mut self, cx: &mut Context<Self>) {
		let body = json!({
			"backup_code": Self::text(&self.backup_code, cx),
			"password": Self::text(&self.password, cx),
			"confirmation": Self::text(&self.confirmation, cx),
		});

		load::call(
			cx,
			move |client| client.auth_post::<AccountState>("/account/recover", &body),
			|view, result, cx| view.signed_in(result, cx),
		);
	}

	fn signed_in(&mut self, result: Result<AccountState, ApiError>, cx: &mut Context<Self>) {
		self.busy = false;

		match result {
			Ok(account) => cx.emit(AuthEvent::SignedIn {
				username: account.username,
			}),
			Err(error) => self.error = Some(explain(&error)),
		}

		cx.notify();
	}

	/// The codes are kept: on to the sign-in, with the name of the new account filled in.
	fn finish_codes(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let username = Self::text(&self.username, cx);
		self.identity
			.update(cx, |state, cx| state.set_value(username, window, cx));

		for secret in [&self.password, &self.confirmation] {
			secret.update(cx, |state, cx| state.set_value("", window, cx));
		}

		self.go(Step::SignIn, cx);
	}

	fn codes_view(&self, codes: &[String], cx: &mut Context<Self>) -> gpui_kit::Div {
		let copied = codes.to_vec();
		let saved = codes.to_vec();

		v_flex()
			.gap_3()
			.child(code_list(codes, cx))
			.child(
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
								save_codes(&saved, cx, |view, result, _| match result {
									Ok(Some(path)) => view.notice = Some(format!("Saved to {}", path.display()).into()),
									Ok(None) => {}
									Err(error) => view.error = Some(error.into()),
								});
							})),
					),
			)
			.children(self.notice.clone().map(|notice| muted(notice, cx)))
			.child(
				Checkbox::new("codes-saved")
					.checked(self.codes_saved)
					.label("I saved these codes somewhere safe")
					.on_click(cx.listener(|view, checked: &bool, _, cx| {
						view.codes_saved = *checked;
						cx.notify();
					})),
			)
	}

	fn go(&mut self, step: Step, cx: &mut Context<Self>) {
		self.step = step;
		self.error = None;
		cx.notify();
	}
}

/// The message of the server, followed by what is wrong with each field.
fn explain(error: &ApiError) -> SharedString {
	let fields = error
		.details()
		.get("fields")
		.and_then(Value::as_array)
		.map(|fields| {
			fields
				.iter()
				.filter_map(|field| {
					Some(format!(
						"\n{}: {}",
						field.get("field")?.as_str()?,
						field.get("reason")?.as_str()?.replace('_', " ")
					))
				})
				.collect::<String>()
		})
		.unwrap_or_default();

	format!("{error}{fields}").into()
}

/// The create form is a quarter narrower than the others (design 19).
const CREATE_WIDTH: f32 = 330.;
const CARD_WIDTH: f32 = 440.;

impl Render for AuthView {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let p = palette(cx);
		let (title, note, action) = match self.step {
			Step::Create => (
				"Create your local account",
				"It stays on this computer and locks your studio. No cloud, no email is sent.",
				"Create account",
			),
			Step::Saved(_) => (
				"Save your backup codes",
				"These codes are shown only now. Each one lets you set a new password once, if you forget yours.",
				"Continue to sign in",
			),
			Step::SignIn => ("Sign in", "Your password opens the studio on this computer.", "Sign in"),
			Step::Recover => (
				"Reset your password",
				"Type one of your backup codes and choose a new password. That code stops working.",
				"Set new password",
			),
		};
		let creating = self.step == Step::Create;

		let secret = |label, state: &Entity<InputState>| field(label, Input::new(state).mask_toggle(), cx);
		let plain = |label, state: &Entity<InputState>| field(label, Input::new(state), cx);
		let checklist = || password_checklist(&self.password.read(cx).value(), &self.confirmation.read(cx).value(), cx);

		let fields = match &self.step {
			Step::Create => v_flex()
				.gap_3()
				.child(plain("Username (4 to 16 lowercase letters)", &self.username))
				.child(plain("Email", &self.email))
				.child(secret("Password", &self.password))
				.child(secret("Password again", &self.confirmation))
				.child(checklist()),
			Step::Saved(codes) => {
				let codes = codes.clone();
				self.codes_view(&codes, cx)
			}
			Step::SignIn => v_flex()
				.gap_3()
				.child(plain("Username or email", &self.identity))
				.child(secret("Password", &self.password)),
			Step::Recover => v_flex()
				.gap_3()
				.child(plain("Backup code", &self.backup_code))
				.child(secret("New password", &self.password))
				.child(secret("New password again", &self.confirmation))
				.child(checklist()),
		};

		let other = match self.step {
			Step::SignIn => Some(("I forgot my password", Step::Recover)),
			Step::Recover => Some(("Back to sign in", Step::SignIn)),
			Step::Create | Step::Saved(_) => None,
		};
		let saved_step = matches!(self.step, Step::Saved(_));
		let submit = Button::new("submit")
			.primary()
			.label(action)
			.loading(self.busy)
			.disabled(self.busy || (saved_step && !self.codes_saved))
			.on_click(cx.listener(move |view, _, window, cx| {
				if saved_step {
					view.finish_codes(window, cx);
				} else {
					view.submit(cx);
				}
			}));
		let footer = h_flex()
			.when(creating, |this| this.justify_center())
			.when(!creating, |this| this.justify_between())
			.when(!creating, |this| {
				this.child(h_flex().children(other.map(|(label, step)| {
					Button::new("other")
						.link()
						.label(label)
						.on_click(cx.listener(move |view, _, _, cx| view.go(step.clone(), cx)))
				})))
			})
			.child(submit);

		v_flex()
			.id("auth")
			.size_full()
			.overflow_y_scroll()
			.items_center()
			.justify_center()
			.on_key_down(cx.listener(|view, event: &gpui_kit::KeyDownEvent, _, cx| {
				if event.keystroke.key == "enter" {
					view.submit(cx);
				}
			}))
			.child(
				card(cx)
					.flex_shrink_0()
					.w(px(if creating { CREATE_WIDTH } else { CARD_WIDTH }))
					.p(px(20.))
					.gap(px(14.))
					.child(
						div()
							.text_size(px(20.))
							.font_bold()
							.when(creating, |this| this.text_center())
							.child(title),
					)
					.child(muted(note, cx).when(creating, |this| this.text_center()))
					.child(fields)
					.children(
						self.error
							.clone()
							.map(|error| div().text_size(px(12.)).text_color(p.danger).child(error)),
					)
					.child(footer),
			)
	}
}
