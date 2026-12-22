//! Create the local account, sign in and recover it. Only a password sign-in makes the session of a person, who
//! may approve, publish and talk to agents (ADR-0052, SDD-007 section 3.9 item 5).

use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{Input, InputState};
use gpui_kit::component::{Disableable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Entity, EventEmitter, SharedString, Window, div, px};
use serde::Deserialize;
use serde_json::{Value, json};

use crate::api::ApiError;
use crate::load;
use crate::theme::{MONO, palette};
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
	/// The recovery key of a new account, shown once.
	Saved(SharedString),
	SignIn,
	Recover,
}

pub struct AuthView {
	step: Step,
	username: Entity<InputState>,
	email: Entity<InputState>,
	password: Entity<InputState>,
	confirmation: Entity<InputState>,
	recovery_key: Entity<InputState>,
	busy: bool,
	error: Option<SharedString>,
}

impl EventEmitter<AuthEvent> for AuthView {}

impl AuthView {
	pub fn new(account: AccountState, window: &mut Window, cx: &mut Context<Self>) -> Self {
		let input = |window: &mut Window, cx: &mut Context<Self>, hint: &'static str, secret: bool| {
			cx.new(|cx| InputState::new(window, cx).placeholder(hint).masked(secret))
		};
		let username = input(window, cx, "Username", false);
		let step = if account.state == AccountStatus::None {
			Step::Create
		} else {
			username.update(cx, |state, cx| state.set_value(account.username.clone(), window, cx));
			Step::SignIn
		};

		let view = Self {
			step,
			username,
			email: input(window, cx, "Email", false),
			password: input(window, cx, "Password", true),
			confirmation: input(window, cx, "Password again", true),
			recovery_key: input(window, cx, "Recovery key", false),
			busy: false,
			error: None,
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
			Step::Saved(_) => {
				self.step = Step::SignIn;
				self.login(cx);
			}
		}

		cx.notify();
	}

	fn login(&mut self, cx: &mut Context<Self>) {
		let body = json!({"identity": Self::text(&self.username, cx), "password": Self::text(&self.password, cx)});

		load::call(
			cx,
			move |client| client.auth_post::<AccountState>("/account/login", &body),
			|view, result, cx| view.signed_in(result, cx),
		);
	}

	fn create(&mut self, cx: &mut Context<Self>) {
		#[derive(Deserialize)]
		struct Created {
			recovery_key: String,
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
					Ok(created) => view.step = Step::Saved(created.recovery_key.into()),
					Err(error) => view.error = Some(explain(&error)),
				}
			},
		);
	}

	fn recover(&mut self, cx: &mut Context<Self>) {
		let body = json!({
			"recovery_key": Self::text(&self.recovery_key, cx),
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
				"Keep your recovery key",
				"It is shown only now. It is the only way back in if you forget the password.",
				"I saved it, sign in",
			),
			Step::SignIn => ("Sign in", "Your password opens the studio on this computer.", "Sign in"),
			Step::Recover => (
				"Recover your account",
				"Use the recovery key to choose a new password.",
				"Set new password",
			),
		};

		let secret = |label, state: &Entity<InputState>| field(label, Input::new(state).mask_toggle(), cx);
		let plain = |label, state: &Entity<InputState>| field(label, Input::new(state), cx);

		let fields = match &self.step {
			Step::Create => v_flex()
				.gap_3()
				.child(plain("Username", &self.username))
				.child(plain("Email", &self.email))
				.child(secret("Password", &self.password))
				.child(secret("Password again", &self.confirmation)),
			Step::Saved(key) => v_flex().child(
				div()
					.p_3()
					.rounded(px(6.))
					.border_1()
					.border_color(p.warning)
					.bg(p.warning_soft)
					.font_family(MONO)
					.child(key.clone()),
			),
			Step::SignIn => v_flex()
				.gap_3()
				.child(plain("Username or email", &self.username))
				.child(secret("Password", &self.password)),
			Step::Recover => v_flex()
				.gap_3()
				.child(plain("Recovery key", &self.recovery_key))
				.child(secret("New password", &self.password))
				.child(secret("New password again", &self.confirmation)),
		};

		let other = match self.step {
			Step::SignIn => Some(("I forgot my password", Step::Recover)),
			Step::Recover => Some(("Back to sign in", Step::SignIn)),
			Step::Create | Step::Saved(_) => None,
		};

		v_flex()
			.id("auth")
			.size_full()
			.items_center()
			.justify_center()
			.on_key_down(cx.listener(|view, event: &gpui_kit::KeyDownEvent, _, cx| {
				if event.keystroke.key == "enter" {
					view.submit(cx);
				}
			}))
			.child(
				card(cx)
					.w(px(400.))
					.p(px(24.))
					.gap(px(14.))
					.child(div().text_size(px(20.)).font_bold().child(title))
					.child(muted(note, cx))
					.child(fields)
					.children(
						self.error
							.clone()
							.map(|error| div().text_size(px(12.)).text_color(p.danger).child(error)),
					)
					.child(
						h_flex()
							.justify_between()
							.child(h_flex().children(other.map(|(label, step)| {
								Button::new("other")
									.link()
									.label(label)
									.on_click(cx.listener(move |view, _, _, cx| view.go(step.clone(), cx)))
							})))
							.child(
								Button::new("submit")
									.primary()
									.label(action)
									.loading(self.busy)
									.disabled(self.busy)
									.on_click(cx.listener(|view, _, _, cx| view.submit(cx))),
							),
					),
			)
	}
}
