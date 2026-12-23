//! Outbound webhooks (design 14): where events are sent, how each delivery went, and the signing secret, which the
//! server shows once (SDD-022).

mod detail;
mod model;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::InputState;
use gpui_kit::component::{Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Entity, SharedString, Window, div, px};
use serde_json::{Value, json};

use self::model::{Data, Delivery, Webhook};
use super::approvals::common::{column, done, failed, input, set_text, text};
use super::history::clock::Clock;
use crate::api::{ApiError, Client, encode};
use crate::app::navigate;
use crate::load::{self, Load};
use crate::route::Route;
use crate::theme::{MONO, palette};
use crate::ui::Named as _;
use crate::ui::{Tone, badge, card, empty, failure, loading, muted};

/// What the right side holds.
#[derive(Debug, Clone, PartialEq, Eq)]
enum Open {
	Nothing,
	New,
	Webhook(String),
}

pub struct WebhooksScreen {
	data: Load<Data>,
	clock: Clock,
	open: Open,
	deliveries: Load<Vec<Delivery>>,
	/// The delivery whose attempts are shown.
	expanded: Option<String>,
	name: Entity<InputState>,
	url: Entity<InputState>,
	events: Vec<String>,
	enabled: bool,
	/// A signing secret just made, with the webhook it belongs to; gone when the person leaves it.
	secret: Option<(String, SharedString)>,
	busy: bool,
}

impl WebhooksScreen {
	pub fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
		let screen = Self {
			data: Load::Loading,
			clock: Clock::default(),
			open: Open::Nothing,
			deliveries: Load::Loading,
			expanded: None,
			name: input(window, cx, "Discord publications", ""),
			url: input(window, cx, "https://example.com/hooks/stuarty", ""),
			events: Vec::new(),
			enabled: true,
			secret: None,
			busy: false,
		};

		Clock::load(window, cx, |screen, clock, _, _| screen.clock = clock);
		screen.reload(window, cx);
		screen
	}

	fn reload(&self, window: &mut Window, cx: &mut Context<Self>) {
		load::call_in(window, cx, model::fetch, |screen, result, window, cx| {
			screen.data = Load::from(result);

			if screen.open == Open::Nothing
				&& let Some(first) = screen.data.ready().and_then(|data| data.webhooks.first()).cloned()
			{
				screen.show(&first, window, cx);
			}
		});
	}

	fn show(&mut self, webhook: &Webhook, window: &mut Window, cx: &mut Context<Self>) {
		set_text(&self.name, &webhook.name, window, cx);
		set_text(&self.url, &webhook.url, window, cx);
		self.events = webhook.events.clone();
		self.enabled = webhook.enabled;

		if self.open != Open::Webhook(webhook.id.clone()) {
			self.open = Open::Webhook(webhook.id.clone());
			self.deliveries = Load::Loading;
			self.expanded = None;
		}

		if self.secret.as_ref().is_some_and(|(id, _)| *id != webhook.id) {
			self.secret = None;
		}

		self.read_deliveries(webhook.id.clone(), cx);
		cx.notify();
	}

	fn read_deliveries(&self, id: String, cx: &mut Context<Self>) {
		let path = format!("/webhooks/{}/deliveries?limit=30", encode(&id));

		load::call(
			cx,
			move |client| model::deliveries(client, &path),
			move |screen, result, _| {
				// Another webhook may have been opened meanwhile.
				if screen.open == Open::Webhook(id) {
					screen.deliveries = Load::from(result);
				}
			},
		);
	}

	fn start_new(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		set_text(&self.name, "", window, cx);
		set_text(&self.url, "", window, cx);
		self.events.clear();
		self.enabled = true;
		self.secret = None;
		self.open = Open::New;
		cx.notify();
	}

	fn toggle_event(&mut self, event: &str, cx: &mut Context<Self>) {
		match self.events.iter().position(|chosen| chosen == event) {
			Some(index) => {
				self.events.remove(index);
			}
			None => self.events.push(event.to_owned()),
		}

		cx.notify();
	}

	/// Runs a write on a webhook and reads the list again; `apply` sees what the server answered.
	fn write(
		&mut self,
		window: &mut Window,
		cx: &mut Context<Self>,
		job: impl FnOnce(&Client) -> Result<Value, ApiError> + Send + 'static,
		apply: impl FnOnce(&mut Self, Value, &mut Window, &mut Context<Self>) + 'static,
	) {
		self.busy = true;
		cx.notify();

		load::call_in(window, cx, job, |screen, result, window, cx| {
			screen.busy = false;

			match result {
				Ok(answer) => apply(screen, answer, window, cx),
				Err(error) => failed(window, cx, &error),
			}

			screen.reload(window, cx);
		});
	}

	fn keep_secret(&mut self, answer: &Value) {
		if let (Some(id), Some(secret)) = (answer["id"].as_str(), answer["secret"].as_str()) {
			self.secret = Some((id.to_owned(), secret.to_owned().into()));
		}
	}

	fn save(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let body = json!({
			"name": text(&self.name, cx),
			"url": text(&self.url, cx),
			"events": self.events,
			"enabled": self.enabled,
		});
		let id = match &self.open {
			Open::Webhook(id) => Some(id.clone()),
			Open::Nothing | Open::New => None,
		};
		let creating = id.is_none();

		self.write(
			window,
			cx,
			move |client| match id {
				Some(id) => client.patch(&format!("/webhooks/{}", encode(&id)), &body),
				None => client.post("/webhooks", &body),
			},
			move |screen, answer, window, cx| {
				if creating {
					screen.keep_secret(&answer);

					if let Ok(webhook) = serde_json::from_value::<Webhook>(answer) {
						screen.show(&webhook, window, cx);
					}
				}

				done(window, cx, "Webhook saved.");
			},
		);
	}

	fn send_test(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/webhooks/{}/test", encode(id));
		let id = id.to_owned();

		self.write(
			window,
			cx,
			move |client| client.post(&path, &json!({})),
			move |screen, answer, window, cx| {
				let status = answer["last_status"].as_i64().unwrap_or_default();

				match answer["state"].as_str() {
					Some("delivered" | "succeeded" | "ok") => done(window, cx, format!("Test delivered ({status}).")),
					_ => failed(
						window,
						cx,
						&ApiError::Local(format!(
							"The test was not delivered: {}",
							answer["last_error"]
								.as_str()
								.unwrap_or("the receiver did not accept it")
						)),
					),
				}

				screen.read_deliveries(id, cx);
			},
		);
	}

	fn rotate(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/webhooks/{}/rotate-secret", encode(id));

		self.write(
			window,
			cx,
			move |client| client.post(&path, &json!({})),
			|screen, answer, window, cx| {
				screen.keep_secret(&answer);
				done(window, cx, "New secret made. The old one no longer verifies.");
			},
		);
	}

	fn redeliver(&mut self, id: &str, delivery: &str, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/webhooks/{}/deliveries/{}/redeliver", encode(id), encode(delivery));
		let id = id.to_owned();

		self.write(
			window,
			cx,
			move |client| client.post(&path, &json!({})),
			move |screen, _, window, cx| {
				done(window, cx, "Sent again.");
				screen.read_deliveries(id, cx);
			},
		);
	}

	fn remove(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/webhooks/{}", encode(id));

		self.write(
			window,
			cx,
			move |client| client.delete(&path),
			|screen, _, window, cx| {
				screen.open = Open::Nothing;
				screen.secret = None;
				done(window, cx, "Webhook removed.");
			},
		);
	}

	fn list_card(&self, webhook: &Webhook, cx: &mut Context<Self>) -> impl IntoElement + use<> {
		let p = palette(cx);
		let selected = self.open == Open::Webhook(webhook.id.clone());
		let chosen = webhook.clone();
		let (tone, label) = if !webhook.enabled {
			(Tone::Neutral, "Off".to_owned())
		} else {
			match &webhook.last_delivery {
				Some(last) => model::verdict(&last.state, last.status),
				None => (Tone::Neutral, "No delivery".to_owned()),
			}
		};

		h_flex()
			.id(SharedString::from(format!("webhook-{}", webhook.id)))
			.named(webhook.name.clone())
			.cursor_pointer()
			.flex_shrink_0()
			.gap_2()
			.p(px(11.))
			.rounded(px(6.))
			.border_1()
			.border_color(if selected { p.accent.opacity(0.6) } else { p.border })
			.bg(if selected { p.selected } else { p.raised })
			.child(
				v_flex()
					.flex_1()
					.min_w_0()
					.child(div().font_semibold().truncate().child(webhook.name.clone()))
					.child(
						div()
							.font_family(MONO)
							.text_size(px(11.))
							.text_color(p.muted)
							.truncate()
							.child(webhook.url.clone()),
					),
			)
			.child(badge(tone, label, cx))
			.on_click(cx.listener(move |screen, _, window, cx| screen.show(&chosen, window, cx)))
	}
}

impl Render for WebhooksScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let header = h_flex()
			.justify_between()
			.items_start()
			.gap_4()
			.child(
				v_flex()
					.gap_1()
					.min_w_0()
					.child(div().text_size(px(24.)).font_bold().child("Outbound Webhooks"))
					.child(muted(
						"Stuarty tells your own services when something happens. Each delivery is signed.",
						cx,
					)),
			)
			.child(
				h_flex()
					.gap_2()
					.flex_shrink_0()
					.child(
						Button::new("to-connections")
							.small()
							.outline()
							.icon(IconName::Plug)
							.label("Connections")
							.on_click(|_, window, cx| navigate(Route::Connections, window, cx)),
					)
					.child(
						Button::new("new-webhook")
							.small()
							.primary()
							.icon(IconName::Plus)
							.label("New webhook")
							.on_click(cx.listener(|screen, _, window, cx| screen.start_new(window, cx))),
					),
			);
		let mut screen = v_flex().size_full().min_h_0().p(px(24.)).gap(px(16.)).child(header);

		screen = match &self.data {
			Load::Loading => screen.child(loading(cx)),
			Load::Failed(error) => screen.child(failure(
				error,
				cx.listener(|screen, _, window, cx| screen.reload(window, cx)),
				cx,
			)),
			Load::Ready(data) => {
				// The cards borrow the data while they register listeners on the screen.
				let data = data.clone();

				if data.webhooks.is_empty() && self.open == Open::Nothing {
					screen.child(card(cx).child(empty(
						IconName::Webhook,
						"No webhook yet",
						"Press New webhook to be told when a post goes out, an export is ready or an approval waits.",
						cx,
					)))
				} else {
					let list = column("webhook-list")
						.w(px(320.))
						.flex_shrink_0()
						.gap_2()
						.children(data.webhooks.iter().map(|webhook| self.list_card(webhook, cx)));

					screen.child(
						h_flex()
							.flex_1()
							.min_h_0()
							.gap(px(16.))
							.items_stretch()
							.child(list)
							.child(
								column("webhook-detail")
									.flex_1()
									.min_w_0()
									.gap_3()
									.children(self.detail(&data, cx)),
							),
					)
				}
			}
		};

		screen
	}
}

#[cfg(test)]
mod tests;
