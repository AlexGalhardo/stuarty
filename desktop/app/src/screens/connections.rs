//! Connections (design 14): every place Stuarty may talk to. Secrets are typed into masked fields, sent once and
//! cleared; nothing is asked of a provider or a network until the person asks.

mod add;
mod cards;
mod model;

use std::collections::HashMap;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{InputEvent, InputState};
use gpui_kit::component::{Icon, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Entity, SharedString, Window, div, px};
use serde::Deserialize;
use serde_json::{Value, json};

use self::add::AddForm;
use self::model::{Data, PostPrice};
use super::approvals::common::{column, confirm, done, failed, input, parse_micros, text};
use super::history::clock::Clock;
use crate::api::{ApiError, encode};
use crate::app::navigate;
use crate::load::{self, Load};
use crate::route::Route;
use crate::state;
use crate::theme::palette;
use crate::ui::{Tone, badge, failure, loading, muted, page};

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct ModelInfo {
	pub id: String,
	pub capability: String,
}

#[derive(Debug, Deserialize)]
struct Models {
	#[serde(default)]
	models: Vec<ModelInfo>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Section {
	Social,
	Others,
}

/// The price being written, of a model or of a post on a network.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Pricing {
	Model { provider: String, model: String },
	Post { connection: String },
}

pub struct ConnectionsScreen {
	data: Load<Data>,
	clock: Clock,
	section: Section,
	/// The connection whose models are shown, and what its provider answered.
	models: Option<(String, Load<Vec<ModelInfo>>)>,
	/// The answer of the last test of each connection.
	tests: HashMap<String, (bool, SharedString)>,
	pricing: Option<Pricing>,
	/// Input or post price, and output or link price.
	first_price: Entity<InputState>,
	second_price: Entity<InputState>,
	currency: Entity<InputState>,
	filter: Entity<InputState>,
	add: Option<AddForm>,
	busy: bool,
}

impl ConnectionsScreen {
	pub fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
		let screen = Self {
			data: Load::Loading,
			clock: Clock::default(),
			section: Section::Social,
			models: None,
			tests: HashMap::new(),
			pricing: None,
			first_price: input(window, cx, "0.00", ""),
			second_price: input(window, cx, "0.00", ""),
			currency: input(window, cx, "USD", "USD"),
			filter: input(window, cx, "Find a model…", ""),
			add: None,
			busy: false,
		};

		Clock::load(window, cx, |screen, clock, _, _| screen.clock = clock);
		cx.subscribe(&screen.filter, |_, _, _: &InputEvent, cx| cx.notify())
			.detach();
		state::set_next_step(cx, Some("Connect only what you use".into()));
		screen.reload(cx);
		screen
	}

	fn reload(&self, cx: &mut Context<Self>) {
		load::call(cx, model::fetch, |screen, result, _| screen.data = Load::from(result));
	}

	/// One request through the connection, when the person asks for it.
	fn test(&mut self, id: String, window: &mut Window, cx: &mut Context<Self>) {
		#[derive(Deserialize)]
		struct Tested {
			#[serde(default)]
			ok: bool,
			#[serde(default)]
			message: String,
		}

		let path = format!("/connections/{}/test", encode(&id));
		self.busy = true;
		self.tests.remove(&id);
		cx.notify();

		load::call_in(
			window,
			cx,
			move |client| client.post::<Tested>(&path, &json!({})),
			move |screen, result, _, _| {
				screen.busy = false;
				let answer = match result {
					Ok(tested) => (tested.ok, tested.message.into()),
					Err(error) => (false, error.to_string().into()),
				};
				screen.tests.insert(id, answer);
			},
		);
	}

	fn show_models(&mut self, id: String, cx: &mut Context<Self>) {
		if self.models.as_ref().is_some_and(|(open, _)| *open == id) {
			self.models = None;
			cx.notify();
			return;
		}

		let path = format!("/connections/{}/models", encode(&id));
		self.models = Some((id.clone(), Load::Loading));
		cx.notify();

		load::call(
			cx,
			move |client| client.get::<Models>(&path),
			move |screen, result, _| {
				// Another card may have been opened meanwhile.
				if screen.models.as_ref().is_some_and(|(open, _)| *open == id) {
					screen.models = Some((id, Load::from(result.map(|found| found.models))));
				}
			},
		);
	}

	fn remove(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/connections/{}", encode(id));

		load::call_in(
			window,
			cx,
			move |client| client.delete::<Value>(&path),
			|screen, result, window, cx| {
				match result {
					Ok(_) => done(window, cx, "Connection removed, and its credential with it."),
					Err(error) => failed(window, cx, &error),
				}

				screen.models = None;
				screen.reload(cx);
			},
		);
	}

	fn ask_to_remove(&mut self, id: String, label: String, window: &mut Window, cx: &mut Context<Self>) {
		confirm(
			window,
			cx,
			format!("Remove {label}?"),
			"Its credential leaves the vault. Posts planned for it will not be sent.",
			"Remove",
			move |screen, window, cx| screen.remove(&id, window, cx),
		);
	}

	fn select_account(&mut self, connection: String, account: String, window: &mut Window, cx: &mut Context<Self>) {
		let body = json!({"connection_id": connection, "account_id": account});

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>("/social/select", &body),
			|screen, result, window, cx| {
				match result {
					Ok(_) => done(window, cx, "Account chosen."),
					Err(error) => failed(window, cx, &error),
				}

				screen.reload(cx);
			},
		);
	}

	fn price_model(&mut self, provider: String, model: String, window: &mut Window, cx: &mut Context<Self>) {
		let known = self
			.data
			.ready()
			.and_then(|data| data.prices.iter().find(|p| p.provider == provider && p.model == model))
			.cloned()
			.unwrap_or_default();
		let show = |micros: i64| {
			if micros == 0 {
				String::new()
			} else {
				super::approvals::common::money(micros, "")
					.trim_start_matches('$')
					.to_owned()
			}
		};
		let (first, second) = if known.unit.is_empty() {
			(show(known.input_micros_per_mtok), show(known.output_micros_per_mtok))
		} else {
			(show(known.unit_micros), String::new())
		};

		self.first_price
			.update(cx, |input, cx| input.set_value(first, window, cx));
		self.second_price
			.update(cx, |input, cx| input.set_value(second, window, cx));
		self.pricing = Some(Pricing::Model { provider, model });
		cx.notify();
	}

	fn price_post(&mut self, connection: String, price: &PostPrice, window: &mut Window, cx: &mut Context<Self>) {
		let show = |micros: i64| {
			super::approvals::common::money(micros, "")
				.trim_start_matches('$')
				.to_owned()
		};
		let (first, second) = (show(price.post_micros), show(price.link_micros));

		self.first_price
			.update(cx, |input, cx| input.set_value(first, window, cx));
		self.second_price
			.update(cx, |input, cx| input.set_value(second, window, cx));
		self.pricing = Some(Pricing::Post { connection });
		cx.notify();
	}

	/// The unit a model is priced in, which follows what it makes.
	fn unit_of(&self, model: &str) -> &'static str {
		let capability = self
			.models
			.as_ref()
			.and_then(|(_, models)| models.ready())
			.and_then(|models| models.iter().find(|m| m.id == model))
			.map(|m| m.capability.as_str());

		match capability {
			Some("image" | "image_edit") => "image",
			Some("voice") => "mchar",
			Some("video") => "second",
			_ => "",
		}
	}

	/// Writes the price being edited; `clear` removes the price of a model.
	fn save_price(&mut self, clear: bool, window: &mut Window, cx: &mut Context<Self>) {
		let Some(pricing) = self.pricing.clone() else { return };
		let first = parse_micros(&text(&self.first_price, cx));
		let second = parse_micros(&text(&self.second_price, cx));
		let (path, body, put) = match &pricing {
			Pricing::Post { connection } => {
				let (Some(post), Some(link)) = (first, second) else {
					failed(window, cx, &ApiError::Local("Write both prices as amounts.".to_owned()));
					return;
				};

				(
					"/social/price",
					json!({"connection_id": connection, "post_micros": post, "link_micros": link}),
					false,
				)
			}
			Pricing::Model { provider, model } => {
				let currency = text(&self.currency, cx).to_uppercase();
				let unit = self.unit_of(model);
				let mut body = json!({"provider": provider, "model": model});

				if !clear {
					body["currency"] = currency.into();

					if unit.is_empty() {
						let (Some(input), Some(output)) = (first, second) else {
							failed(window, cx, &ApiError::Local("Write both prices as amounts.".to_owned()));
							return;
						};
						body["input_micros_per_mtok"] = input.into();
						body["output_micros_per_mtok"] = output.into();
					} else {
						let Some(price) = first else {
							failed(window, cx, &ApiError::Local("Write the price as an amount.".to_owned()));
							return;
						};
						body["unit"] = unit.into();
						body["unit_micros"] = price.into();
					}
				}

				("/providers/prices", body, true)
			}
		};

		load::call_in(
			window,
			cx,
			move |client| {
				if put {
					client.put::<Value>(path, &body)
				} else {
					client.post::<Value>(path, &body)
				}
			},
			|screen, result, window, cx| {
				match result {
					Ok(_) => {
						screen.pricing = None;
						done(window, cx, "Price saved.");
					}
					Err(error) => failed(window, cx, &error),
				}

				screen.reload(cx);
			},
		);
	}

	fn header(&self, cx: &mut Context<Self>) -> impl IntoElement + use<> {
		h_flex()
			.justify_between()
			.items_start()
			.gap_4()
			.child(
				v_flex()
					.gap_1()
					.min_w_0()
					.child(div().text_size(px(24.)).font_bold().child("Connections & Webhooks"))
					.child(muted(
						"Every place Stuarty is allowed to talk to. Until you connect something, nothing leaves your \
						 computer.",
						cx,
					)),
			)
			.child(
				h_flex()
					.gap_2()
					.flex_shrink_0()
					.child(
						Button::new("to-approvals")
							.small()
							.outline()
							.icon(IconName::ShieldCheck)
							.label("Approvals & ceilings")
							.on_click(|_, window, cx| navigate(Route::Approvals, window, cx)),
					)
					.child(
						Button::new("add-connection")
							.small()
							.primary()
							.icon(IconName::Plus)
							.label("Add connection")
							.on_click(cx.listener(|screen, _, window, cx| screen.start_adding(window, cx))),
					),
			)
	}

	fn vault_banner(cx: &mut Context<Self>) -> impl IntoElement + use<> {
		let p = palette(cx);

		h_flex()
			.flex_shrink_0()
			.gap_3()
			.p(px(14.))
			.rounded(px(8.))
			.border_1()
			.border_color(p.success.opacity(0.4))
			.bg(p.success_soft)
			.child(Icon::new(IconName::Lock).text_color(p.success))
			.child(
				v_flex()
					.flex_1()
					.min_w_0()
					.child(
						div()
							.font_semibold()
							.text_color(p.success)
							.child("Encrypted local vault"),
					)
					.child(muted(
						"Keys are stored encrypted on disk, used only for what you allow, and never shown again to \
						 agents or screens.",
						cx,
					)),
			)
			.child(badge(Tone::Success, "No telemetry", cx))
	}
}

impl Render for ConnectionsScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let mut main = page("connections").child(self.header(cx)).child(Self::vault_banner(cx));

		main = match &self.data {
			Load::Loading => main.child(loading(cx)),
			Load::Failed(error) => main.child(failure(error, cx.listener(|screen, _, _, cx| screen.reload(cx)), cx)),
			Load::Ready(data) => {
				// The cards borrow the data while they register listeners on the screen.
				let data = data.clone();

				main.child(self.provider_cards(&data, cx))
					.child(self.accounts_card(&data, cx))
			}
		};

		let panel = self.add.is_some().then(|| {
			column("add-panel")
				.w(px(340.))
				.flex_shrink_0()
				.p(px(16.))
				.border_l_1()
				.border_color(palette(cx).border)
				.child(self.add_panel(cx))
		});

		h_flex()
			.size_full()
			.items_stretch()
			.child(div().flex_1().min_w_0().h_full().child(main))
			.children(panel)
	}
}

#[cfg(test)]
mod tests;
