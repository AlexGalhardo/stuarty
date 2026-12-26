//! Create the local account, sign in and recover it. Only a password sign-in makes the session of a person, who
//! may approve, publish and talk to agents (ADR-0052, SDD-007 section 3.9 item 5).

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::checkbox::Checkbox;
use gpui_kit::component::input::{Input, InputState};
use gpui_kit::component::switch::Switch;
use gpui_kit::component::{Disableable, Icon, StyledExt, ThemeMode, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Entity, EventEmitter, PathPromptOptions, SharedString, Subscription, Window, div, px};
use serde::Deserialize;
use serde_json::{Value, json};

use crate::api::ApiError;
use crate::load;
use crate::theme::{self, palette};
use crate::ui::account::{
	code_list, copy_codes, keep_username_clean, password_checklist, redraw_on_change, save_codes,
};
use crate::ui::tokens;
use crate::ui::{field, muted};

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
	#[serde(default)]
	two_factor_required: bool,
}

impl AccountState {
	/// Represents a workspace with no local account created yet.
	#[must_use]
	pub fn none() -> Self {
		Self {
			state: AccountStatus::None,
			username: String::new(),
			two_factor_required: false,
		}
	}

	/// Represents a locked local account waiting for password sign-in.
	#[must_use]
	pub fn locked(username: String) -> Self {
		Self {
			state: AccountStatus::Locked,
			username,
			two_factor_required: false,
		}
	}

	/// Represents a locked local account waiting for its 6-digit TOTP verification code.
	#[must_use]
	pub fn two_factor(username: String) -> Self {
		Self {
			state: AccountStatus::Locked,
			username,
			two_factor_required: true,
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
	/// Six-digit TOTP verification after the password matched (design 23).
	TwoFactor,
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
	totp_code: Entity<InputState>,
	remember_me: bool,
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
			if account.two_factor_required {
				Step::TwoFactor
			} else {
				Step::SignIn
			}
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
			totp_code: input(window, cx, "123456", false),
			remember_me: true,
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
			Step::SignIn => self.login(cx, None),
			Step::TwoFactor => {
				let code = Self::text(&self.totp_code, cx);
				self.login(cx, Some(code));
			}
			Step::Create => self.create(cx),
			Step::Recover => self.recover(cx),
			// Leaving the codes takes a click on "Continue", after the box is ticked.
			Step::Saved(_) => self.busy = false,
		}

		cx.notify();
	}

	fn login(&mut self, cx: &mut Context<Self>, totp_code: Option<String>) {
		let mut body = json!({
			"identity": Self::text(&self.identity, cx),
			"password": Self::text(&self.password, cx),
			"remember_me": self.remember_me,
		});
		if let Some(code) = totp_code
			&& let Some(obj) = body.as_object_mut()
		{
			obj.insert("totp_code".to_owned(), json!(code));
		}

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
			Ok(account) if account.two_factor_required => {
				self.error = None;
				self.step = Step::TwoFactor;
			}
			Ok(account) => cx.emit(AuthEvent::SignedIn {
				username: account.username,
			}),
			Err(error) => self.error = Some(explain(&error)),
		}

		cx.notify();
	}

	/// The codes are kept: sign in directly with the newly created account (Booby flow), falling back to SignIn
	/// if credentials are empty.
	fn finish_codes(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let username = Self::text(&self.username, cx);
		let password = Self::text(&self.password, cx);
		self.identity
			.update(cx, |state, cx| state.set_value(username, window, cx));

		if password.is_empty() {
			self.go(Step::SignIn, cx);
			return;
		}

		self.busy = true;
		self.error = None;
		self.login(cx, None);
		cx.notify();
	}

	fn codes_view(&self, codes: &[String], cx: &mut Context<Self>) -> gpui_kit::Div {
		let copied = codes.to_vec();
		let saved = codes.to_vec();

		v_flex()
			.gap(tokens::SPACE_3)
			.child(code_list(codes, cx))
			.child(
				h_flex()
					.justify_center()
					.gap(tokens::SPACE_2)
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
			.children(self.notice.clone().map(|notice| muted(notice, cx).text_center()))
			.child(
				h_flex().justify_center().child(
					Checkbox::new("codes-saved")
						.checked(self.codes_saved)
						.label("I saved these codes somewhere safe")
						.on_click(cx.listener(|view, checked: &bool, _, cx| {
							view.codes_saved = *checked;
							cx.notify();
						})),
				),
			)
	}

	fn go(&mut self, step: Step, cx: &mut Context<Self>) {
		self.step = step;
		self.error = None;
		self.notice = None;
		cx.notify();
	}

	fn restore_from_backup(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		#[derive(Deserialize)]
		struct Restored {
			files: usize,
		}

		let chosen = cx.prompt_for_paths(PathPromptOptions {
			files: true,
			directories: false,
			multiple: false,
			prompt: Some("Choose a Stuarty backup (.zip)".into()),
		});

		cx.spawn_in(window, async move |view, cx| {
			let Ok(Ok(Some(paths))) = chosen.await else { return };
			let Some(path) = paths.into_iter().next() else { return };

			let _ = view.update_in(cx, |view, window, cx| {
				view.busy = true;
				view.error = None;
				view.notice = None;
				cx.notify();

				let body = json!({ "path": path.to_string_lossy().into_owned() });
				load::call_in(
					window,
					cx,
					move |client| client.auth_post::<Restored>("/account/backup/restore", &body),
					|view, result, _, cx| {
						view.busy = false;
						match result {
							Ok(restored) => {
								view.notice = Some(
									format!(
										"Backup verified ({} files). Close and reopen Stuarty to load your workspace.",
										restored.files
									)
									.into(),
								);
							}
							Err(error) => {
								let logged = error.to_string();
								cx.background_spawn(async move {
									crate::diagnostics::record("backup/restore", &logged);
								})
								.detach();
								view.error = Some(explain(&error));
							}
						}
					},
				);
			});
		})
		.detach();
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
		let (title, action) = match self.step {
			Step::Create => ("Create your local account", "Create account"),
			Step::Saved(_) => ("Save your backup codes", "Continue to studio"),
			Step::SignIn => ("Sign in", "Sign in"),
			Step::TwoFactor => ("Enter 6-digit code", "Verify & open"),
			Step::Recover => ("Reset your password", "Set new password"),
		};
		let saved_step = matches!(self.step, Step::Saved(_));
		let form_width = if saved_step {
			px(400.)
		} else {
			tokens::AUTH_CREATE_WIDTH
		};
		let dark = theme::is_dark(cx);

		// Flat inputs matching the page background (no card or raised surface behind auth controls).
		let secret =
			|label, state: &Entity<InputState>| field(label, Input::new(state).mask_toggle().bg(p.background), cx);
		let plain = |label, state: &Entity<InputState>| field(label, Input::new(state).bg(p.background), cx);
		let checklist = || password_checklist(&self.password.read(cx).value(), &self.confirmation.read(cx).value(), cx);

		let fields = match &self.step {
			Step::Create => v_flex()
				.gap(tokens::SPACE_3)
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
				.gap(tokens::SPACE_3)
				.child(plain("Username or email", &self.identity))
				.child(secret("Password", &self.password))
				.child(
					h_flex()
						.justify_between()
						.items_center()
						.pt(tokens::SPACE_1)
						.child(
							div()
								.text_size(tokens::TYPE_CAPTION)
								.text_color(p.muted)
								.child("Stay signed in on this computer"),
						)
						.child(
							Switch::new("remember-me")
								.checked(self.remember_me)
								.on_click(cx.listener(|view, checked: &bool, _, cx| {
									view.remember_me = *checked;
									cx.notify();
								})),
						),
				),
			Step::TwoFactor => v_flex()
				.gap(tokens::SPACE_3)
				.child(plain("Authenticator code", &self.totp_code)),
			Step::Recover => v_flex()
				.gap(tokens::SPACE_3)
				.child(plain("Backup code", &self.backup_code))
				.child(secret("New password", &self.password))
				.child(secret("New password again", &self.confirmation))
				.child(checklist()),
		};

		let primary_link = match self.step {
			Step::Create => Some(("Already have an account? Sign in", Step::SignIn)),
			Step::SignIn => Some(("I forgot my password", Step::Recover)),
			Step::TwoFactor | Step::Recover => Some(("Back to sign in", Step::SignIn)),
			Step::Saved(_) => None,
		};
		let secondary_link = match self.step {
			Step::SignIn => Some(("Create a local account", Step::Create)),
			_ => None,
		};
		let is_create = self.step == Step::Create;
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
		let has_footer_links = primary_link.is_some() || secondary_link.is_some() || is_create;
		let footer_links = has_footer_links.then(|| {
			v_flex()
				.items_center()
				.gap(tokens::SPACE_2)
				.children(primary_link.map(|(label, step)| {
					Button::new("other")
						.link()
						.label(label)
						.on_click(cx.listener(move |view, _, _, cx| view.go(step.clone(), cx)))
				}))
				.children(secondary_link.map(|(label, step)| {
					Button::new("switch-auth")
						.link()
						.label(label)
						.on_click(cx.listener(move |view, _, _, cx| view.go(step.clone(), cx)))
				}))
				.when(is_create, |this| {
					this.child(
						Button::new("auth-restore-backup")
							.link()
							.label("Restore from backup (.zip)")
							.disabled(self.busy)
							.on_click(cx.listener(|view, _, window, cx| view.restore_from_backup(window, cx))),
					)
				})
		});
		let actions = v_flex()
			.items_center()
			.gap(tokens::AUTH_FOOTER_GAP)
			.pt(tokens::SPACE_2)
			.child(submit)
			.children(footer_links);

		v_flex()
			.id("auth")
			.relative()
			.size_full()
			.overflow_y_scroll()
			.bg(p.background)
			.on_key_down(cx.listener(|view, event: &gpui_kit::KeyDownEvent, _, cx| {
				if event.keystroke.key == "enter" {
					view.submit(cx);
				}
			}))
			.child(
				h_flex()
					.w_full()
					.justify_end()
					.px(tokens::SPACE_5)
					.pt(tokens::SPACE_4)
					.child(
						Button::new("auth-toggle-theme")
							.outline()
							.icon(Icon::new(if dark { IconName::Sun } else { IconName::Moon }))
							.label(if dark { "Paper Light" } else { "Ink Dark" })
							.on_click(cx.listener(|_, _, window, cx| {
								let next = if theme::is_dark(cx) {
									ThemeMode::Light
								} else {
									ThemeMode::Dark
								};
								theme::set_mode(next, cx);
								window.refresh();
								cx.notify();
							})),
					),
			)
			.child(
				v_flex()
					.flex_1()
					.w_full()
					.items_center()
					.justify_center()
					.px(tokens::SPACE_5)
					.pb(tokens::SPACE_8)
					.child(
						v_flex()
							.flex_shrink_0()
							.w(form_width)
							.gap(tokens::SPACE_5)
							.child(
								div()
									.w_full()
									.text_size(tokens::TYPE_PAGE)
									.font_bold()
									.text_center()
									.child(title),
							)
							.child(fields)
							.children(self.notice.clone().filter(|_| !saved_step).map(|notice| {
								div()
									.text_size(tokens::TYPE_CAPTION)
									.text_color(p.success)
									.text_center()
									.child(notice)
							}))
							.children(self.error.clone().map(|error| {
								div()
									.text_size(tokens::TYPE_CAPTION)
									.text_color(p.danger)
									.text_center()
									.child(error)
							}))
							.child(actions),
					),
			)
	}
}

#[cfg(test)]
mod tests {
	use gpui_kit::TestAppContext;
	use gpui_kit::component::Root;

	use super::*;
	use crate::api::Problem;
	use crate::state::AppState;

	fn setup_cx(cx: &mut TestAppContext) {
		cx.update(|cx| {
			gpui_kit::init(cx);
			theme::init(ThemeMode::Dark, cx);
			cx.set_global(AppState::default());
		});
	}

	#[test]
	fn explain_appends_formatted_field_reasons() {
		let error = ApiError::Problem(Box::new(Problem {
			status: 422,
			code: "E_VALIDATION".to_owned(),
			message: "Invalid account".to_owned(),
			details: json!({
				"fields": [
					{"field": "username", "reason": "too_short"},
					{"field": "password", "reason": "missing_upper_case"},
					{"field": "ignored_without_reason"}
				]
			}),
			..Problem::default()
		}));

		assert_eq!(
			explain(&error).as_ref(),
			"Invalid account\nusername: too short\npassword: missing upper case"
		);
	}

	#[test]
	fn explain_falls_back_to_error_message_without_field_details() {
		let local = ApiError::Local("Password is required.".to_owned());
		assert_eq!(explain(&local).as_ref(), "Password is required.");

		let problem = ApiError::Problem(Box::new(Problem {
			status: 401,
			code: "E_UNAUTHORIZED".to_owned(),
			message: "Wrong password".to_owned(),
			details: json!({"fields": "not-an-array"}),
			..Problem::default()
		}));
		assert_eq!(explain(&problem).as_ref(), "Wrong password");
	}

	#[test]
	fn account_state_deserializes_statuses_and_defaults() {
		let none: AccountState = match serde_json::from_str(r#"{"state":"none"}"#) {
			Ok(value) => value,
			Err(err) => panic!("deserialize none: {err}"),
		};
		assert_eq!(none.state, AccountStatus::None);
		assert!(none.username.is_empty());
		assert!(!none.two_factor_required);

		let locked: AccountState =
			match serde_json::from_str(r#"{"state":"locked","username":"alice","two_factor_required":true}"#) {
				Ok(value) => value,
				Err(err) => panic!("deserialize locked: {err}"),
			};
		assert_eq!(locked.state, AccountStatus::Locked);
		assert_eq!(locked.username, "alice");
		assert!(locked.two_factor_required);

		let unlocked: AccountState = match serde_json::from_str(r#"{"state":"unlocked","username":"alice"}"#) {
			Ok(value) => value,
			Err(err) => panic!("deserialize unlocked: {err}"),
		};
		assert_eq!(unlocked.state, AccountStatus::Unlocked);
	}

	#[gpui_kit::test]
	fn auth_view_initial_step_and_transitions(cx: &mut TestAppContext) {
		setup_cx(cx);

		// AccountStatus::None starts on Create.
		let mut created = None;
		let (_, visual) = cx.add_window_view(|window, cx| {
			let view = cx.new(|cx| AuthView::new(AccountState::none(), window, cx));
			created = Some(view.clone());
			Root::new(view, window, cx)
		});
		let Some(view) = created else {
			panic!("missing AuthView");
		};
		assert_eq!(view.read_with(visual, |v, _| v.step.clone()), Step::Create);

		// go() transitions step and clears error & notice.
		view.update(visual, |v, cx| {
			v.error = Some("stale error".into());
			v.notice = Some("stale notice".into());
			v.go(Step::Recover, cx);
		});
		assert_eq!(view.read_with(visual, |v, _| v.step.clone()), Step::Recover);
		assert!(view.read_with(visual, |v, _| v.error.is_none() && v.notice.is_none()));

		// signed_in with two_factor_required enters TwoFactor and clears busy/error.
		view.update(visual, |v, cx| {
			v.busy = true;
			v.error = Some("old".into());
			v.signed_in(Ok(AccountState::two_factor("alice".to_owned())), cx);
		});
		assert_eq!(view.read_with(visual, |v, _| v.step.clone()), Step::TwoFactor);
		assert!(view.read_with(visual, |v, _| !v.busy && v.error.is_none()));

		// signed_in error records explained message and clears busy.
		view.update(visual, |v, cx| {
			v.busy = true;
			v.signed_in(
				Err(ApiError::Problem(Box::new(Problem {
					status: 401,
					message: "Invalid code".to_owned(),
					details: json!({"fields": [{"field": "totp_code", "reason": "wrong_code"}]}),
					..Problem::default()
				}))),
				cx,
			);
		});
		assert_eq!(
			view.read_with(visual, |v, _| v.error.as_ref().map(|s| s.to_string())),
			Some("Invalid code\ntotp_code: wrong code".to_owned())
		);
		assert!(view.read_with(visual, |v, _| !v.busy));

		// Saved step with empty password falls back to SignIn via finish_codes.
		view.update_in(visual, |v, window, cx| {
			v.username.update(cx, |input, cx| input.set_value("alice", window, cx));
			v.step = Step::Saved(vec!["AAAA-BBBB-CCCC-DDDD".to_owned()]);
			v.finish_codes(window, cx);
		});
		assert_eq!(view.read_with(visual, |v, _| v.step.clone()), Step::SignIn);
		assert_eq!(
			view.read_with(visual, |v, cx| v.identity.read(cx).value().to_string()),
			"alice"
		);
	}

	#[gpui_kit::test]
	fn auth_view_emits_signed_in_event_and_prefills_locked_username(cx: &mut TestAppContext) {
		setup_cx(cx);

		let emitted = std::rc::Rc::new(std::cell::RefCell::new(None::<String>));
		let mut created = None;
		let (_, visual) = cx.add_window_view(|window, cx| {
			let view = cx.new(|cx| AuthView::new(AccountState::locked("bob".to_owned()), window, cx));
			let captured = std::rc::Rc::clone(&emitted);
			cx.subscribe(&view, move |_, _, event: &AuthEvent, _| match event {
				AuthEvent::SignedIn { username } => *captured.borrow_mut() = Some(username.clone()),
			})
			.detach();
			created = Some(view.clone());
			Root::new(view, window, cx)
		});
		let Some(view) = created else {
			panic!("missing AuthView");
		};

		assert_eq!(view.read_with(visual, |v, _| v.step.clone()), Step::SignIn);
		assert_eq!(
			view.read_with(visual, |v, cx| v.identity.read(cx).value().to_string()),
			"bob"
		);

		view.update(visual, |v, cx| {
			v.signed_in(
				Ok(AccountState {
					state: AccountStatus::Unlocked,
					username: "bob".to_owned(),
					two_factor_required: false,
				}),
				cx,
			);
		});
		visual.run_until_parked();
		assert_eq!(emitted.borrow().as_deref(), Some("bob"));
	}
}
