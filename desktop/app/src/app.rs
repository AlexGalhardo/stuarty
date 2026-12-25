//! The window: the gate (connect, then sign in), the navigation between screens and what is polled for the chrome.

use std::sync::Arc;
use std::sync::mpsc::{self, TryRecvError};
use std::time::{Duration, Instant};

use gpui_kit::component::WindowExt;
use gpui_kit::component::notification::Notification;
use gpui_kit::component::{ThemeMode, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{
	AnyView, App, Context, Entity, FocusHandle, Global, KeyBinding, SharedString, WeakEntity, Window, actions, div,
};

use crate::api::{ApiError, Client};
use crate::route::Route;
use crate::screens::auth::{AccountState, AuthEvent, AuthView};
use crate::shell::{self, chat::ChatDock, palette::CommandPalette};
use crate::state::{self, AppState, UpdatePhase};
use crate::theme::{self, palette};
use crate::{diagnostics, load, screens, ui, updater};

actions!(stuarty, [ToggleChat, OpenPalette, ToggleTheme]);

/// How often the chrome asks what waits for the person.
const POLL_EVERY: Duration = Duration::from_secs(5);
/// Nothing is polled once the person has been away this long: every request the server answers restarts its idle
/// lock (SDD-007 section 3.9), so a polling window would otherwise keep the studio open for ever.
const IDLE_AFTER: Duration = Duration::from_secs(60);
const KEY_CONTEXT: &str = "Studio";

struct Navigator(WeakEntity<Studio>);

impl Global for Navigator {}

/// Opens a screen. Safe to call from any view, also in the middle of its own update.
pub fn navigate(route: Route, window: &mut Window, cx: &mut App) {
	let studio = cx.global::<Navigator>().0.clone();

	window.defer(cx, move |window, cx| {
		// A window that is closing has no studio left to navigate.
		let _ = studio.update(cx, |studio, cx| studio.open(route, window, cx));
	});
}

/// Goes back to the password, after the person signed out. Safe to call from any view.
pub fn lock_studio(window: &mut Window, cx: &mut App) {
	let studio = cx.global::<Navigator>().0.clone();

	window.defer(cx, move |window, cx| {
		// A window that is closing has nothing left to lock.
		let _ = studio.update(cx, |studio, cx| studio.lock(window, cx));
	});
}

/// Toggles the agent chat dock, from a screen that offers it.
pub fn toggle_chat(window: &mut Window, cx: &mut App) {
	window.dispatch_action(Box::new(ToggleChat), cx);
}

/// Checks GitHub's public latest release for a newer Stuarty Desktop version. Only a person asks for it: the app opens
/// no outbound connection by itself (ADR-0032).
pub fn check_for_updates(window: &mut Window, cx: &mut App) {
	let studio = cx.global::<Navigator>().0.clone();

	window.defer(cx, move |window, cx| {
		let _ = studio.update(cx, |studio, cx| studio.check_updates(window, cx));
	});
}

/// Starts downloading (`0%..100%`) and installing the available GitHub release.
pub fn start_update(window: &mut Window, cx: &mut App) {
	let studio = cx.global::<Navigator>().0.clone();

	window.defer(cx, move |window, cx| {
		let _ = studio.update(cx, |studio, cx| studio.download_and_install_update(window, cx));
	});
}

pub fn bind_keys(cx: &mut App) {
	let (chat, palette) = if cfg!(target_os = "macos") {
		("cmd-j", "cmd-k")
	} else {
		("ctrl-j", "ctrl-k")
	};

	cx.bind_keys([
		KeyBinding::new(chat, ToggleChat, Some(KEY_CONTEXT)),
		KeyBinding::new(palette, OpenPalette, Some(KEY_CONTEXT)),
	]);
}

#[derive(Debug, Clone, Default)]
pub struct Options {
	pub route: Option<Route>,
	pub light: bool,
}

/// Reaches the local server and reads the account. Tests replace it, so that no window of a test finds or starts the
/// server of the real workspace.
type Connector = fn() -> Result<(Client, AccountState), ApiError>;

fn connect_to_workspace() -> Result<(Client, AccountState), ApiError> {
	let client = Client::connect()?;
	let account = client.auth_get("/account")?;

	Ok((client, account))
}

pub enum Gate {
	Connecting,
	Failed(ApiError),
	SignIn(Entity<AuthView>),
	Ready,
}

pub struct Studio {
	focus: FocusHandle,
	pub gate: Gate,
	pub route: Route,
	screen: Option<AnyView>,
	chat: Option<Entity<ChatDock>>,
	pub chat_open: bool,
	start: Route,
	last_input: Instant,
	connector: Connector,
}

impl Studio {
	pub fn new(options: Options, window: &mut Window, cx: &mut Context<Self>) -> Self {
		Self::with_connector(options, connect_to_workspace, window, cx)
	}

	fn with_connector(options: Options, connector: Connector, window: &mut Window, cx: &mut Context<Self>) -> Self {
		cx.set_global(AppState::default());
		cx.set_global(Navigator(cx.weak_entity()));
		theme::set_mode(
			if options.light {
				ThemeMode::Light
			} else {
				ThemeMode::Dark
			},
			cx,
		);

		let focus = cx.focus_handle();
		window.focus(&focus, cx);

		let start = options.route.unwrap_or(Route::Home);
		let mut studio = Self {
			focus,
			gate: Gate::Connecting,
			route: start.clone(),
			screen: None,
			chat: None,
			chat_open: false,
			start,
			last_input: Instant::now(),
			connector,
		};
		studio.connect(window, cx);
		studio.poll(window, cx);
		studio
	}

	pub fn check_updates(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		if matches!(
			state::read(cx).update.phase,
			UpdatePhase::Checking | UpdatePhase::Downloading { .. } | UpdatePhase::Installing { .. }
		) {
			return;
		}
		state::update(cx, |s| s.update.phase = UpdatePhase::Checking);
		cx.spawn_in(window, async move |_, cx| {
			let result = cx.background_spawn(async { updater::check_latest_release() }).await;
			let _ = cx.update(|_, cx| {
				state::update(cx, |s| match result {
					Ok(Some(plan)) => s.update.phase = UpdatePhase::Available(plan),
					Ok(None) => s.update.phase = UpdatePhase::UpToDate,
					Err(err) => s.update.phase = UpdatePhase::Failed(err),
				});
			});
		})
		.detach();
	}

	pub fn download_and_install_update(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let plan = match &state::read(cx).update.phase {
			UpdatePhase::Available(plan) => plan.clone(),
			_ => return,
		};

		if !updater::IN_APP_UPDATE_SUPPORTED || plan.url.is_empty() {
			let url = if plan.url.is_empty() { plan.html_url } else { plan.url };
			cx.open_url(&url);
			return;
		}

		let progress = Arc::new(updater::Progress::default());
		let version = plan.version.clone();
		state::update(cx, |s| {
			s.update.phase = UpdatePhase::Downloading {
				version: version.clone(),
				progress: Arc::clone(&progress),
			};
		});

		let (tx, rx) = mpsc::channel();
		let dl_progress = Arc::clone(&progress);
		std::thread::spawn(move || {
			let _ = tx.send(updater::download_update(&plan, &dl_progress));
		});

		cx.spawn_in(window, async move |_, cx| {
			loop {
				cx.background_executor().timer(Duration::from_millis(100)).await;
				match rx.try_recv() {
					Ok(Ok(staged)) => {
						let install_version = staged.version.clone();
						let _ = cx.update(|_, cx| {
							state::update(cx, |s| {
								s.update.phase = UpdatePhase::Installing {
									version: install_version,
								};
							});
						});
						let args: Vec<_> = std::env::args_os().skip(1).collect();
						let installed = cx
							.background_spawn(async move { updater::install(staged, &args) })
							.await;
						let _ = cx.update(|window, cx| match installed {
							Ok(()) => cx.quit(),
							Err(err) => {
								let logged = err.clone();
								cx.background_spawn(async move {
									diagnostics::record("updater/install", &logged);
								})
								.detach();
								state::update(cx, |s| s.update.phase = UpdatePhase::Failed(err.clone()));
								window.push_notification(
									Notification::error(format!("Update failed: {err}")).title("Update failed"),
									cx,
								);
							}
						});
						break;
					}
					Ok(Err(err)) => {
						let logged = err.clone();
						cx.background_spawn(async move {
							diagnostics::record("updater/download", &logged);
						})
						.detach();
						let _ = cx.update(|window, cx| {
							state::update(cx, |s| s.update.phase = UpdatePhase::Failed(err.clone()));
							window.push_notification(
								Notification::error(format!("Update download failed: {err}")).title("Update failed"),
								cx,
							);
						});
						break;
					}
					Err(TryRecvError::Empty) => {
						if cx.update(|_, cx| cx.refresh_windows()).is_err() {
							updater::cancel();
							break;
						}
					}
					Err(TryRecvError::Disconnected) => {
						let _ = cx.update(|_, cx| {
							state::update(cx, |s| {
								s.update.phase =
									UpdatePhase::Failed("Update download stopped unexpectedly.".to_owned());
							});
						});
						break;
					}
				}
			}
		})
		.detach();
	}

	fn release_screen(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		if let Some(screen) = self.screen.take() {
			screens::release(&screen, window, cx);
		}
	}

	pub fn connect(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		self.gate = Gate::Connecting;
		self.release_screen(window, cx);
		self.chat = None;
		cx.notify();

		let connector = self.connector;

		cx.spawn_in(window, async move |studio, cx| {
			let connected = cx.background_spawn(async move { connector() }).await;

			let _ = studio.update_in(cx, |studio, window, cx| match connected {
				Ok((client, account)) => {
					state::set_client(cx, Some(client));
					studio.sign_in(account, window, cx);
				}
				Err(error) => {
					studio.gate = Gate::Failed(error);
					cx.notify();
				}
			});
		})
		.detach();
	}

	fn sign_in(&mut self, account: AccountState, window: &mut Window, cx: &mut Context<Self>) {
		let view = cx.new(|cx| AuthView::new(account, window, cx));

		cx.subscribe_in(&view, window, |studio, _, event: &AuthEvent, window, cx| {
			let AuthEvent::SignedIn { username } = event;
			let username: SharedString = username.clone().into();
			state::update(cx, |state| state.username = username);
			studio.gate = Gate::Ready;
			studio.last_input = Instant::now();

			let route = studio.start.clone();
			studio.open(route, window, cx);

			// For screenshots of debug builds: the dock and the palette open without a click.
			#[cfg(debug_assertions)]
			match std::env::var("STUARTY_DESKTOP_OPEN").as_deref() {
				Ok("chat") => studio.toggle_chat_dock(window, cx),
				Ok("palette") => studio.open_palette(window, cx),
				_ => {}
			}
		})
		.detach();

		self.gate = Gate::SignIn(view);
		cx.notify();
	}

	/// The studio was locked (by the idle lock or from elsewhere): back to the password.
	pub fn lock(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		self.start = self.route.clone();
		self.release_screen(window, cx);
		self.chat = None;
		self.chat_open = false;
		window.close_all_dialogs(cx);
		self.sign_in(AccountState::locked(state::read(cx).username.to_string()), window, cx);
	}

	pub fn open(&mut self, route: Route, window: &mut Window, cx: &mut Context<Self>) {
		if !matches!(self.gate, Gate::Ready) {
			return;
		}

		window.close_all_dialogs(cx);
		state::set_document(cx, None);
		state::set_next_step(cx, None);

		self.release_screen(window, cx);
		self.screen = Some(screens::build(&route, window, cx));
		self.route = route;
		window.focus(&self.focus, cx);
		cx.notify();
	}

	pub fn toggle_chat_dock(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		if !matches!(self.gate, Gate::Ready) {
			return;
		}

		self.chat_open = !self.chat_open;

		let project = match &self.route {
			Route::Project(id) | Route::Video(Some(id)) => Some(id.clone()),
			_ => None,
		};
		// The dock is kept while hidden so that a running turn and the typed text survive.
		let chat = self
			.chat
			.get_or_insert_with(|| cx.new(|cx| ChatDock::new(window, cx)))
			.clone();
		chat.update(cx, |chat, cx| chat.set_open(self.chat_open, project, window, cx));
		cx.notify();
	}

	pub fn toggle_theme(&mut self, _: &mut Window, cx: &mut Context<Self>) {
		let mode = if theme::is_dark(cx) {
			ThemeMode::Light
		} else {
			ThemeMode::Dark
		};
		theme::set_mode(mode, cx);
		cx.notify();
	}

	pub fn open_palette(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		if matches!(self.gate, Gate::Ready) {
			CommandPalette::open(window, cx);
		}
	}

	/// Keeps the approvals badge current, tells the person when a new request arrives and notices a lock.
	fn poll(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		cx.spawn_in(window, async move |studio, cx| {
			loop {
				cx.background_executor().timer(POLL_EVERY).await;

				let alive = studio.update_in(cx, |studio, window, cx| {
					if matches!(studio.gate, Gate::Ready) && studio.last_input.elapsed() < IDLE_AFTER {
						studio.refresh_approvals(window, cx);
					}
				});

				if alive.is_err() {
					break;
				}
			}
		})
		.detach();
	}

	pub fn refresh_approvals(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		#[derive(serde::Deserialize)]
		struct Pending {
			total: usize,
		}

		load::call_in(
			window,
			cx,
			|client| client.get::<Pending>("/approvals?state=pending&limit=1"),
			|studio, result, window, cx| match result {
				Ok(pending) => {
					let before = state::read(cx).pending_approvals;
					state::update(cx, |state| state.pending_approvals = pending.total);

					if pending.total > before {
						window.push_notification(
							Notification::warning(format!("{} request(s) waiting for your approval.", pending.total))
								.title("Approval needed"),
							cx,
						);
					}
				}
				Err(error) if matches!(error.code(), "E_LOCKED" | "E_UNAUTHORIZED") => studio.lock(window, cx),
				// A server that went away shows in the screens, which offer to try again.
				Err(_) => {}
			},
		);
	}

	fn body(&self, cx: &mut Context<Self>) -> gpui_kit::AnyElement {
		match &self.gate {
			Gate::Connecting => div().flex_1().child(ui::loading(cx)).into_any_element(),
			Gate::Failed(error) => div()
				.flex_1()
				.p_8()
				.child(ui::failure(
					error,
					cx.listener(|studio, _, window, cx| studio.connect(window, cx)),
					cx,
				))
				.into_any_element(),
			Gate::SignIn(view) => div().flex_1().min_h_0().child(view.clone()).into_any_element(),
			Gate::Ready => h_flex()
				.flex_1()
				.min_h_0()
				.w_full()
				.items_stretch()
				.when(!self.route.is_editor(), |this| {
					this.child(shell::sidebar(&self.route, cx))
				})
				.child(div().flex_1().min_w_0().h_full().children(self.screen.clone()))
				.when_some(self.chat.clone().filter(|_| self.chat_open), |this, chat| {
					this.child(chat)
				})
				.into_any_element(),
		}
	}
}

impl Render for Studio {
	fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let p = palette(cx);
		let title_bar = shell::title_bar(self, window, cx);
		let body = self.body(cx);

		v_flex()
			.id("studio")
			.key_context(KEY_CONTEXT)
			.track_focus(&self.focus)
			.size_full()
			.bg(p.background)
			.text_color(p.text)
			.font_family(theme::FONT)
			.on_action(cx.listener(|studio, _: &ToggleChat, window, cx| studio.toggle_chat_dock(window, cx)))
			.on_action(cx.listener(|studio, _: &OpenPalette, window, cx| studio.open_palette(window, cx)))
			.on_action(cx.listener(|studio, _: &ToggleTheme, window, cx| studio.toggle_theme(window, cx)))
			.capture_any_mouse_down(cx.listener(|studio, _, _, _| studio.last_input = Instant::now()))
			.capture_key_down(cx.listener(|studio, _, _, _| studio.last_input = Instant::now()))
			.on_mouse_move(cx.listener(|studio, _, _, _| studio.last_input = Instant::now()))
			.child(title_bar)
			.child(body)
			.when(matches!(self.gate, Gate::Ready), |this| {
				this.child(shell::status_bar(cx))
			})
	}
}

#[cfg(test)]
mod tests {
	use gpui_kit::TestAppContext;
	use gpui_kit::base::Root;

	use super::*;

	/// ADR-0032, SDD-007 T-35: a start opens no outbound connection, so an update check waits for the person.
	#[gpui_kit::test]
	fn starting_the_studio_checks_for_no_update(cx: &mut TestAppContext) {
		cx.update(|cx| {
			gpui_kit::init(cx);
			theme::init(ThemeMode::Dark, cx);
		});

		let (_, cx) = cx.add_window_view(|window, cx| {
			let studio = cx.new(|cx| {
				let offline: Connector = || Err(ApiError::Offline("no server in this test".to_owned()));
				Studio::with_connector(Options::default(), offline, window, cx)
			});
			// Asserted before any task runs: a check that started must not reach the network from a test.
			assert!(matches!(state::read(cx).update.phase, UpdatePhase::Idle));

			Root::new(studio, window, cx)
		});
		cx.run_until_parked();

		cx.update(|_, cx| assert!(matches!(state::read(cx).update.phase, UpdatePhase::Idle)));
	}

	#[gpui_kit::test]
	fn releasing_screens_on_switch_never_panics(cx: &mut TestAppContext) {
		cx.update(|cx| {
			gpui_kit::init(cx);
			theme::init(ThemeMode::Dark, cx);
			cx.set_global(AppState::default());
		});

		let routes = [
			Route::Projects,
			Route::Assets,
			Route::BrandKit,
			Route::Video(Some("p1".to_owned())),
			Route::Image(Some("i1".to_owned())),
			Route::Home,
		];

		cx.add_window_view(|window, cx| {
			for route in &routes {
				let view = screens::build(route, window, cx);
				screens::release(&view, window, cx);
			}
			let studio = cx.new(|cx| {
				let offline: Connector = || Err(ApiError::Offline("no server in this test".to_owned()));
				Studio::with_connector(Options::default(), offline, window, cx)
			});
			Root::new(studio, window, cx)
		});
		cx.run_until_parked();
	}
}
