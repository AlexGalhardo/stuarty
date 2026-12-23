//! The panel that adds a connection: a key, a sign-in in the system browser, or a blog destination.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::checkbox::Checkbox;
use gpui_kit::component::input::{Input, InputState};
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::{Disableable, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, App, Context, Entity, SharedString, Window, div, px};
use serde::Deserialize;
use serde_json::{Value, json};

use super::ConnectionsScreen;
use super::model::{Data, kind_name, read_redirect};
use crate::api::ApiError;
use crate::load;
use crate::screens::approvals::common::{done, error_line, input, secret_input, segmented, set_text, text};
use crate::ui::{card, field, muted};

const BLOG_KINDS: [&str; 5] = [
	"blog_files",
	"blog_wordpress",
	"blog_webhook",
	"blog_webhook_local",
	"blog_api",
];

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Way {
	Key,
	SignIn,
	Social,
	Blog,
}

const WAYS: [(Way, &str); 4] = [
	(Way::Key, "AI key"),
	(Way::SignIn, "AI sign-in"),
	(Way::Social, "Social"),
	(Way::Blog, "Blog"),
];

/// A consent screen open in the browser, waiting for the address it lands on.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Consent {
	Provider,
	Social,
}

pub struct AddForm {
	pub way: Way,
	/// The provider, network or kind chosen.
	pub provider: String,
	pub network: String,
	pub blog: &'static str,
	pub label: Entity<InputState>,
	pub endpoint: Entity<InputState>,
	/// The API key, client secret, application password or signing secret.
	pub secret: Entity<InputState>,
	/// The client id, user name or folder.
	pub account: Entity<InputState>,
	pub images: bool,
	pub consent: Option<Consent>,
	pub address: Entity<InputState>,
	pub busy: bool,
	pub problem: Option<ApiError>,
}

fn invalid(message: &str) -> ApiError {
	ApiError::Local(message.to_owned())
}

impl ConnectionsScreen {
	pub(super) fn start_adding(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		self.add = Some(AddForm {
			way: Way::Key,
			provider: "openai".to_owned(),
			network: "youtube".to_owned(),
			blog: "blog_files",
			label: input(window, cx, "A name you will recognise", ""),
			endpoint: input(window, cx, "https://…", ""),
			secret: secret_input(window, cx, "Secret"),
			account: input(window, cx, "", ""),
			images: false,
			consent: None,
			address: input(window, cx, "Paste the whole address here", ""),
			busy: false,
			problem: None,
		});
		self.choose_provider("openai".to_owned(), window, cx);
		cx.notify();
	}

	pub(super) fn choose_provider(&mut self, id: String, window: &mut Window, cx: &mut Context<Self>) {
		let found = self.data.ready().and_then(|data| data.provider(&id)).cloned();
		let Some(form) = &mut self.add else { return };

		// A key typed for one provider must not be sent to another.
		if form.provider != id {
			set_text(&form.secret, "", window, cx);
		}

		if let Some(provider) = found {
			let (endpoint, label) = (provider.default_endpoint, provider.name);
			set_text(&form.endpoint, &endpoint, window, cx);
			set_text(&form.label, &label, window, cx);
		}

		form.provider = id;
		form.images = false;
		cx.notify();
	}

	/// Each network has its own developer app, so what was typed for another is dropped.
	fn choose_network(&mut self, id: String, window: &mut Window, cx: &mut Context<Self>) {
		if let Some(form) = &mut self.add
			&& form.network != id
		{
			set_text(&form.secret, "", window, cx);
			set_text(&form.account, "", window, cx);
			form.network = id;
		}

		cx.notify();
	}

	/// A password of one destination must not become the secret of another.
	pub(super) fn choose_blog(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
		if let Some(form) = &mut self.add
			&& let Some(kind) = BLOG_KINDS.iter().find(|kind| **kind == id)
			&& form.blog != *kind
		{
			set_text(&form.secret, "", window, cx);
			set_text(&form.account, "", window, cx);
			form.blog = kind;
		}

		cx.notify();
	}

	fn choose_way(&mut self, way: Way, window: &mut Window, cx: &mut Context<Self>) {
		let Some(form) = &mut self.add else { return };
		form.way = way;
		form.consent = None;
		form.problem = None;
		let (secret, account) = (form.secret.clone(), form.account.clone());
		set_text(&secret, "", window, cx);
		set_text(&account, "", window, cx);

		match way {
			Way::Key => {
				let provider = self.add.as_ref().map(|f| f.provider.clone()).unwrap_or_default();
				self.choose_provider(provider, window, cx);
			}
			Way::SignIn => {
				if let Some(form) = &mut self.add
					&& !matches!(form.provider.as_str(), "openai" | "openrouter")
				{
					form.provider = "openai".to_owned();
				}
			}
			Way::Social | Way::Blog => {
				if let Some(form) = &self.add {
					let (label, endpoint) = (form.label.clone(), form.endpoint.clone());
					set_text(&label, "", window, cx);
					set_text(&endpoint, "", window, cx);
				}
			}
		}

		cx.notify();
	}

	/// The request of a connection with a secret of its own, or what is missing.
	fn connection_request(&self, origin: &str, cx: &App) -> Result<Value, ApiError> {
		let form = self.add.as_ref().ok_or_else(|| invalid("no form is open"))?;
		let label = text(&form.label, cx);
		let secret = form.secret.read(cx).value().to_string();
		let account = text(&form.account, cx);
		let mut endpoint = text(&form.endpoint, cx);

		if label.is_empty() {
			return Err(invalid("Give the connection a name."));
		}

		if form.way == Way::Key {
			if secret.is_empty() {
				return Err(invalid("Paste the API key."));
			}

			let accepts = if form.images {
				vec!["text", "image"]
			} else {
				vec!["text"]
			};

			return Ok(json!({
				"kind": form.provider, "label": label, "endpoint": endpoint, "accepts": accepts, "secret": secret,
			}));
		}

		let settings = match form.blog {
			"blog_files" => {
				if account.is_empty() {
					return Err(invalid("Choose the folder of the blog."));
				}
				json!({"folder": account})
			}
			"blog_wordpress" => json!({"user": account, "application_password": secret}),
			"blog_webhook" | "blog_webhook_local" => json!({"signing_secret": secret}),
			_ => json!({}),
		};

		// A destination with no address of its own still needs one the server accepts.
		if matches!(form.blog, "blog_files" | "blog_api") {
			endpoint = origin.to_owned();
		}

		Ok(json!({
			"kind": form.blog, "label": label, "endpoint": endpoint, "accepts": ["text", "image"],
			"secret": settings.to_string(),
		}))
	}

	/// Sends a key or the settings of a destination, then forgets what was typed.
	pub(super) fn connect(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let request = crate::state::client(cx)
			.map(|client| client.origin())
			.and_then(|origin| self.connection_request(&origin, cx));
		let Some(form) = &mut self.add else { return };
		let request = match request {
			Ok(request) => request,
			Err(problem) => {
				form.problem = Some(problem);
				cx.notify();
				return;
			}
		};

		form.busy = true;
		form.problem = None;
		// The secret is on its way; the field must not keep it.
		let secret = form.secret.clone();
		set_text(&secret, "", window, cx);
		cx.notify();

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>("/connections", &request),
			|screen, result, window, cx| match result {
				Ok(_) => {
					screen.add = None;
					done(window, cx, "Connected. The key is in the vault.");
					screen.reload(cx);
				}
				Err(error) => {
					if let Some(form) = &mut screen.add {
						form.busy = false;
						form.problem = Some(error);
					}
				}
			},
		);
	}

	/// Starts a sign-in and opens its consent screen in the system browser.
	fn open_consent(
		&mut self,
		consent: Consent,
		path: &'static str,
		mut request: Value,
		redirect: String,
		window: &mut Window,
		cx: &mut Context<Self>,
	) {
		#[derive(Deserialize)]
		struct Begun {
			authorize_url: String,
		}

		if let Some(form) = &mut self.add {
			form.busy = true;
			form.problem = None;
			let secret = form.secret.clone();
			set_text(&secret, "", window, cx);
		}

		cx.notify();

		load::call_in(
			window,
			cx,
			move |client| {
				request["redirect_uri"] = format!("{}{redirect}", client.origin()).into();
				client.post::<Begun>(path, &request)
			},
			move |screen, result, _, cx| {
				let Some(form) = &mut screen.add else { return };
				form.busy = false;

				match result {
					Ok(begun) => {
						cx.open_url(&begun.authorize_url);
						form.consent = Some(consent);
					}
					Err(error) => form.problem = Some(error),
				}
			},
		);
	}

	pub(super) fn begin_sign_in(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(form) = &self.add else { return };
		let request = if form.way == Way::SignIn {
			let mut request = json!({"provider": form.provider});
			let label = text(&form.label, cx);

			if !label.is_empty() {
				request["label"] = label.into();
			}

			(
				Consent::Provider,
				"/providers/signin",
				request,
				"/auth/callback".to_owned(),
			)
		} else {
			let client_id = text(&form.account, cx);
			let client_secret = form.secret.read(cx).value().to_string();
			let mut request = json!({
				"network": form.network, "client_id": client_id, "client_secret": client_secret,
			});
			let label = text(&form.label, cx);

			if !label.is_empty() {
				request["label"] = label.into();
			}

			(Consent::Social, "/social/connect", request, self.redirect_path())
		};

		self.open_consent(request.0, request.1, request.2, request.3, window, cx);
	}

	fn redirect_path(&self) -> String {
		self.data
			.ready()
			.map(|data| data.redirect_path.clone())
			.filter(|path| !path.is_empty())
			.unwrap_or_else(|| "/social/callback".to_owned())
	}

	/// Signs an existing connection of a provider in again.
	pub(super) fn sign_in_again(
		&mut self,
		provider: &str,
		connection: &str,
		window: &mut Window,
		cx: &mut Context<Self>,
	) {
		self.start_adding(window, cx);
		self.choose_way(Way::SignIn, window, cx);
		let request = json!({"provider": provider, "connection_id": connection});

		if let Some(form) = &mut self.add {
			form.provider = provider.to_owned();
		}

		self.open_consent(
			Consent::Provider,
			"/providers/signin",
			request,
			"/auth/callback".to_owned(),
			window,
			cx,
		);
	}

	/// Signs an existing social account in again, with the developer app it already has.
	pub(super) fn connect_again(
		&mut self,
		network: &str,
		connection: &str,
		window: &mut Window,
		cx: &mut Context<Self>,
	) {
		self.start_adding(window, cx);
		self.choose_way(Way::Social, window, cx);
		let request = json!({"network": network, "connection_id": connection});

		if let Some(form) = &mut self.add {
			form.network = network.to_owned();
		}

		let redirect = self.redirect_path();
		self.open_consent(Consent::Social, "/social/connect", request, redirect, window, cx);
	}

	/// Finishes a sign-in with the address the browser landed on.
	pub(super) fn finish_sign_in(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(form) = &mut self.add else { return };
		let Some(consent) = form.consent.clone() else { return };
		let Some(redirect) = read_redirect(&text(&form.address, cx)) else {
			form.problem = Some(invalid("That address carries no answer of a sign-in."));
			cx.notify();
			return;
		};
		let mut request = json!({"state": redirect.state});

		for (name, value) in [("code", &redirect.code), ("error", &redirect.error)] {
			if !value.is_empty() {
				request[name] = value.clone().into();
			}
		}

		let path = match consent {
			Consent::Provider => {
				if !redirect.client_id.is_empty() {
					request["client_id"] = redirect.client_id.into();
				}
				"/providers/signin/complete"
			}
			Consent::Social => "/social/complete",
		};

		form.busy = true;
		form.problem = None;
		// The code is single use, and not something to leave on the screen.
		let address = form.address.clone();
		set_text(&address, "", window, cx);
		cx.notify();

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>(path, &request),
			|screen, result, window, cx| match result {
				Ok(_) => {
					screen.add = None;
					done(window, cx, "Signed in.");
					screen.reload(cx);
				}
				Err(error) => {
					if let Some(form) = &mut screen.add {
						form.busy = false;
						form.problem = Some(error);
					}
				}
			},
		);
	}

	fn menu(
		id: &'static str,
		label: String,
		choices: Vec<(String, String)>,
		choose: impl Fn(&mut Self, String, &mut Window, &mut Context<Self>) + 'static,
		cx: &mut Context<Self>,
	) -> AnyElement {
		let view = cx.entity().downgrade();
		let choose = std::rc::Rc::new(choose);

		Button::new(id)
			.small()
			.outline()
			.label(label)
			.dropdown_menu(move |mut menu, _, _| {
				for (value, name) in choices.clone() {
					let (view, choose) = (view.clone(), choose.clone());

					menu = menu.item(PopupMenuItem::new(name).on_click(move |_, window, cx| {
						// The screen may be left with its menu open.
						let _ = view.update(cx, |screen, cx| choose(screen, value.clone(), window, cx));
					}));
				}

				menu
			})
			.into_any_element()
	}

	fn way_fields(&self, form: &AddForm, data: &Data, cx: &mut Context<Self>) -> AnyElement {
		let providers = |kind: &str| -> Vec<(String, String)> {
			data.providers
				.iter()
				.filter(|p| p.credential_kinds.iter().any(|k| k == kind))
				.map(|p| (p.id.clone(), p.name.clone()))
				.collect()
		};
		let provider_name = data
			.provider(&form.provider)
			.map_or_else(|| form.provider.clone(), |p| p.name.clone());
		let mut fields = v_flex().gap_2();

		match form.way {
			Way::Key => {
				let edits_pictures = data
					.provider(&form.provider)
					.is_some_and(|p| p.capabilities.iter().any(|c| c == "image_edit"));

				fields = fields
					.child(field(
						"Provider",
						Self::menu(
							"add-provider",
							provider_name,
							providers("api_key"),
							|screen, id, window, cx| screen.choose_provider(id, window, cx),
							cx,
						),
						cx,
					))
					.child(field("Name", Input::new(&form.label), cx))
					.child(field("Address of the API", Input::new(&form.endpoint), cx))
					.child(field("API key", Input::new(&form.secret).mask_toggle(), cx))
					.when(edits_pictures, |this| {
						this.child(
							Checkbox::new("add-images")
								.label("May receive pictures (retouch and background)")
								.checked(form.images)
								.on_click(cx.listener(|screen, checked: &bool, _, cx| {
									if let Some(form) = &mut screen.add {
										form.images = *checked;
									}
									cx.notify();
								})),
						)
					});
			}
			Way::SignIn => {
				fields = fields
					.child(field(
						"Provider",
						Self::menu(
							"add-provider",
							provider_name,
							providers("oauth"),
							|screen, id, _, cx| {
								if let Some(form) = &mut screen.add {
									form.provider = id;
								}
								cx.notify();
							},
							cx,
						),
						cx,
					))
					.child(field("Name (optional)", Input::new(&form.label), cx))
					.child(muted("A sign-in grants text only.", cx));
			}
			Way::Social => {
				let networks: Vec<(String, String)> = data
					.networks
					.iter()
					.map(|n| (n.network.clone(), n.name.clone()))
					.collect();
				let guide = data
					.networks
					.iter()
					.find(|n| n.network == form.network)
					.map(|n| n.guide.clone())
					.unwrap_or_default();

				fields = fields
					.child(field(
						"Network",
						Self::menu(
							"add-network",
							data.network_name(&form.network).to_owned(),
							networks,
							|screen, id, window, cx| screen.choose_network(id, window, cx),
							cx,
						),
						cx,
					))
					.child(muted(
						"You use your own developer app. Authorise this redirect address in it:",
						cx,
					))
					.children(crate::state::client(cx).ok().map(|client| {
						div().font_family(crate::theme::MONO).text_size(px(11.)).child(format!(
							"{}{}",
							client.origin(),
							self.redirect_path()
						))
					}))
					.when(!guide.is_empty(), |this| {
						this.child(
							h_flex().child(
								Button::new("add-guide")
									.xsmall()
									.link()
									.label("How the network wants it ↗")
									.on_click(move |_, _, cx| cx.open_url(&guide)),
							),
						)
					})
					.child(field("Client id", Input::new(&form.account), cx))
					.child(field("Client secret", Input::new(&form.secret).mask_toggle(), cx))
					.child(field("Name (optional)", Input::new(&form.label), cx));
			}
			Way::Blog => {
				let kinds = BLOG_KINDS
					.map(|kind| (kind.to_owned(), kind_name(kind).to_owned()))
					.to_vec();

				fields = fields
					.child(field(
						"Destination",
						Self::menu(
							"add-blog",
							kind_name(form.blog).to_owned(),
							kinds,
							|screen, id, window, cx| screen.choose_blog(&id, window, cx),
							cx,
						),
						cx,
					))
					.child(field("Name", Input::new(&form.label), cx));
				fields = match form.blog {
					"blog_files" => {
						fields.child(field("Folder of the blog (full path)", Input::new(&form.account), cx))
					}
					"blog_wordpress" => fields
						.child(field("Address of the site", Input::new(&form.endpoint), cx))
						.child(field("User name", Input::new(&form.account), cx))
						.child(field(
							"Application password",
							Input::new(&form.secret).mask_toggle(),
							cx,
						)),
					"blog_webhook" | "blog_webhook_local" => fields
						.child(field("Address that receives the post", Input::new(&form.endpoint), cx))
						.child(field(
							"Signing secret (16 characters or more)",
							Input::new(&form.secret).mask_toggle(),
							cx,
						)),
					_ => fields.child(muted("Approved posts are published to this server's read API.", cx)),
				};
			}
		}

		fields.into_any_element()
	}

	pub(super) fn add_panel(&self, cx: &mut Context<Self>) -> AnyElement {
		let (Some(form), Some(data)) = (&self.add, self.data.ready()) else {
			return muted("Reading what can be connected…", cx).into_any_element();
		};
		let data = data.clone();
		let view = cx.entity().downgrade();
		let selected = WAYS.iter().position(|(way, _)| *way == form.way).unwrap_or_default();
		let choose = move |index: usize, window: &mut Window, cx: &mut App| {
			if let Some((way, _)) = WAYS.get(index) {
				// The screen may be gone by the time the click lands.
				let _ = view.update(cx, |screen, cx| screen.choose_way(*way, window, cx));
			}
		};
		let signs_in = matches!(form.way, Way::SignIn | Way::Social);
		let primary: (SharedString, &'static str) = match (&form.consent, signs_in) {
			(Some(_), _) => ("add-finish".into(), "Finish sign-in"),
			(None, true) => ("add-begin".into(), "Open the consent screen"),
			(None, false) => ("add-save".into(), "Connect"),
		};
		let fields = self.way_fields(form, &data, cx);

		let mut panel = card(cx)
			.child(
				h_flex()
					.justify_between()
					.child(div().font_semibold().child("Add connection"))
					.child(
						Button::new("add-close")
							.tooltip("Close")
							.xsmall()
							.ghost()
							.icon(IconName::Close)
							.on_click(cx.listener(|screen, _, _, cx| {
								screen.add = None;
								cx.notify();
							})),
					),
			)
			.child(segmented("way", WAYS.map(|(_, name)| name), selected, choose, cx))
			.child(fields);

		if form.consent.is_some() {
			panel = panel
				.child(muted(
					"Allow it in the browser. The browser then lands on a page of this computer that shows an error: \
					 that is expected. Copy the whole address of that page and paste it here.",
					cx,
				))
				.child(field("Address after consent", Input::new(&form.address), cx));
		}

		let consent = form.consent.is_some();
		let way = form.way;

		panel
			.children(form.problem.as_ref().map(|problem| error_line(problem, cx)))
			.child(
				h_flex().justify_end().child(
					Button::new(primary.0)
						.small()
						.primary()
						.label(primary.1)
						.loading(form.busy)
						.disabled(form.busy)
						.on_click(cx.listener(move |screen, _, window, cx| {
							if consent {
								screen.finish_sign_in(window, cx);
							} else if matches!(way, Way::SignIn | Way::Social) {
								screen.begin_sign_in(window, cx);
							} else {
								screen.connect(window, cx);
							}
						})),
				),
			)
			.into_any_element()
	}
}
