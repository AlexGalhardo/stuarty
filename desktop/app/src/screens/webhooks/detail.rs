//! The form of one webhook, its secret when just made, and its deliveries.

use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::checkbox::Checkbox;
use gpui_kit::component::input::Input;
use gpui_kit::component::switch::Switch;
use gpui_kit::component::{Disableable, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{ClipboardItem, Context, Div, SharedString, div, px};

use super::model::{Data, Delivery, verdict};
use super::{Open, WebhooksScreen};
use crate::load::Load;
use crate::screens::approvals::common::{confirm, done};
use crate::theme::{MONO, palette};
use crate::ui::{badge, card, field, loading, muted, row};

impl WebhooksScreen {
	fn secret_card(&self, cx: &mut Context<Self>) -> Option<Div> {
		let (id, secret) = self.secret.clone()?;

		if self.open != Open::Webhook(id) {
			return None;
		}

		let p = palette(cx);

		Some(
			card(cx)
				.border_color(p.warning)
				.bg(p.warning_soft)
				.child(div().font_semibold().child("Signing secret, shown only now"))
				.child(muted(
					"Put it in your receiver. Leaving this webhook hides it for good.",
					cx,
				))
				.child(div().font_family(MONO).text_size(px(12.)).child(secret.clone()))
				.child(
					h_flex()
						.gap_2()
						.child(Button::new("secret-copy").small().outline().label("Copy").on_click(
							move |_, window, cx| {
								cx.write_to_clipboard(ClipboardItem::new_string(secret.to_string()));
								done(window, cx, "Secret copied.");
							},
						))
						.child(
							Button::new("secret-hide")
								.small()
								.ghost()
								.label("I kept it")
								.on_click(cx.listener(|screen, _, _, cx| {
									screen.secret = None;
									cx.notify();
								})),
						),
				),
		)
	}

	fn form(&self, data: &Data, cx: &mut Context<Self>) -> Div {
		let existing = match &self.open {
			Open::Webhook(id) => Some(id.clone()),
			Open::Nothing | Open::New => None,
		};
		let mut events = v_flex().gap_2();

		for event in &data.events {
			let name = event.name.clone();

			events = events.child(
				v_flex()
					.child(
						Checkbox::new(SharedString::from(format!("event-{}", event.name)))
							.label(event.name.clone())
							.checked(self.events.contains(&event.name))
							.on_click(cx.listener(move |screen, _, _, cx| screen.toggle_event(&name, cx))),
					)
					.child(div().pl(px(24.)).child(muted(event.description.clone(), cx))),
			);
		}

		let mut actions = h_flex().gap_2().flex_wrap().justify_end();

		if let Some(id) = existing.clone() {
			let (tested, rotated, removed) = (id.clone(), id.clone(), id);

			actions = actions
				.child(
					Button::new("webhook-remove")
						.small()
						.outline()
						.danger()
						.label("Delete")
						.on_click(cx.listener(move |_, _, window, cx| {
							let id = removed.clone();

							confirm(
								window,
								cx,
								"Delete this webhook?",
								"Its deliveries and its secret go with it.",
								"Delete",
								move |screen, window, cx| screen.remove(&id, window, cx),
							);
						})),
				)
				.child(
					Button::new("webhook-rotate")
						.small()
						.outline()
						.label("Rotate secret")
						.disabled(self.busy)
						.on_click(cx.listener(move |_, _, window, cx| {
							let id = rotated.clone();

							confirm(
								window,
								cx,
								"Make a new secret?",
								"The current one stops verifying at once.",
								"Rotate",
								move |screen, window, cx| screen.rotate(&id, window, cx),
							);
						})),
				)
				.child(
					Button::new("webhook-test")
						.small()
						.outline()
						.label("Send a test")
						.disabled(self.busy)
						.on_click(cx.listener(move |screen, _, window, cx| screen.send_test(&tested, window, cx))),
				);
		}

		card(cx)
			.child(
				div()
					.font_semibold()
					.child(if existing.is_some() { "Webhook" } else { "New webhook" }),
			)
			.child(field("Name", Input::new(&self.name), cx))
			.child(field(
				"Address (https, or http on this computer)",
				Input::new(&self.url),
				cx,
			))
			.child(field("Events", events, cx))
			.child(
				h_flex().justify_between().child(muted("Receives events", cx)).child(
					Switch::new("webhook-enabled")
						.accessibility_label("Webhook enabled")
						.checked(self.enabled)
						.on_click(cx.listener(|screen, checked: &bool, _, cx| {
							screen.enabled = *checked;
							cx.notify();
						})),
				),
			)
			.child(
				actions.child(
					Button::new("webhook-save")
						.small()
						.primary()
						.label(if existing.is_some() {
							"Save changes"
						} else {
							"Create webhook"
						})
						.loading(self.busy)
						.disabled(self.busy)
						.on_click(cx.listener(|screen, _, window, cx| screen.save(window, cx))),
				),
			)
	}

	fn delivery_row(&self, webhook: &str, delivery: &Delivery, cx: &mut Context<Self>) -> Div {
		let (tone, label) = verdict(&delivery.state, delivery.last_status);
		let expanded = self.expanded.as_ref() == Some(&delivery.id);
		let (opened, again, webhook) = (delivery.id.clone(), delivery.id.clone(), webhook.to_owned());
		let mut body = v_flex()
			.flex_1()
			.min_w_0()
			.gap_1()
			.child(div().font_family(MONO).text_size(px(12.)).child(delivery.event.clone()))
			.child(muted(
				format!(
					"{} · {} of {} attempts",
					self.clock.when(&delivery.at),
					delivery.attempts,
					delivery.max_attempts
				),
				cx,
			));

		if expanded {
			if !delivery.last_error.is_empty() {
				body = body.child(muted(delivery.last_error.clone(), cx));
			}

			for attempt in &delivery.attempt_log {
				body = body.child(muted(
					format!(
						"#{}: status {} in {} ms {}",
						attempt.n, attempt.status, attempt.duration_ms, attempt.error
					),
					cx,
				));
			}
		}

		row(cx)
			.items_start()
			.child(body)
			.child(badge(tone, label, cx))
			.child(
				Button::new(SharedString::from(format!("attempts-{}", delivery.id)))
					.xsmall()
					.ghost()
					.label(if expanded { "Less" } else { "Attempts" })
					.on_click(cx.listener(move |screen, _, _, cx| {
						screen.expanded = (!expanded).then(|| opened.clone());
						cx.notify();
					})),
			)
			.child(
				Button::new(SharedString::from(format!("redeliver-{}", delivery.id)))
					.xsmall()
					.outline()
					.label("Redeliver")
					.disabled(self.busy)
					.on_click(cx.listener(move |screen, _, window, cx| {
						screen.redeliver(&webhook, &again, window, cx);
					})),
			)
	}

	fn deliveries_card(&self, webhook: &str, cx: &mut Context<Self>) -> Div {
		let mut list = card(cx).child(div().font_semibold().child("Deliveries"));

		list = match &self.deliveries {
			Load::Loading => list.child(loading(cx)),
			Load::Failed(error) => list.child(muted(error.to_string(), cx)),
			Load::Ready(deliveries) if deliveries.is_empty() => {
				list.child(muted("Nothing was sent yet. Send a test to try the address.", cx))
			}
			Load::Ready(deliveries) => {
				for delivery in deliveries {
					list = list.child(self.delivery_row(webhook, delivery, cx));
				}

				list
			}
		};

		list
	}

	pub(super) fn detail(&self, data: &Data, cx: &mut Context<Self>) -> Vec<Div> {
		if self.open == Open::Nothing {
			return Vec::new();
		}

		let mut cards: Vec<Div> = self.secret_card(cx).into_iter().collect();
		cards.push(self.form(data, cx).flex_shrink_0());

		if let Open::Webhook(id) = &self.open {
			cards.push(self.deliveries_card(id, cx).flex_shrink_0());
		}

		cards
	}
}
