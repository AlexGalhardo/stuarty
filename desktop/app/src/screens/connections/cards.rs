//! The cards of what is connected.

use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::Input;
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::{Disableable, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, Context, Div, SharedString, div, px};

use super::model::{Account, Connection, Data, Price, Provider, kind_name};
use super::{ConnectionsScreen, Pricing, Section};
use crate::app::navigate;
use crate::load::Load;
use crate::route::Route;
use crate::screens::approvals::common::{money, segmented, text};
use crate::theme::{MONO, palette};
use crate::ui::{Tone, badge, card, empty, muted};

/// Longer lists are narrowed with the filter.
const MODELS_SHOWN: usize = 12;

fn price_line(price: &Price) -> String {
	let amount = |micros| money(micros, &price.currency);

	match price.unit.as_str() {
		"" => format!(
			"{} in · {} out, per million tokens",
			amount(price.input_micros_per_mtok),
			amount(price.output_micros_per_mtok)
		),
		"image" => format!("{} an image", amount(price.unit_micros)),
		"mchar" => format!("{} per million characters", amount(price.unit_micros)),
		unit => format!("{} per {unit}", amount(price.unit_micros)),
	}
}

fn account_state(state: &str) -> (Tone, &str) {
	match state {
		"ready" => (Tone::Success, "Connected"),
		"needs_account" => (Tone::Warning, "Choose an account"),
		"needs_sign_in" => (Tone::Danger, "Sign in again"),
		other => (Tone::Neutral, other),
	}
}

impl ConnectionsScreen {
	fn test_line(&self, id: &str, cx: &mut Context<Self>) -> Option<Div> {
		let p = palette(cx);

		self.tests.get(id).map(|(ok, message)| {
			div()
				.text_size(px(12.))
				.text_color(if *ok { p.success } else { p.danger })
				.child(message.clone())
		})
	}

	fn connection_actions(&self, connection: &Connection, cx: &mut Context<Self>) -> Div {
		let (id, removed, label) = (connection.id.clone(), connection.id.clone(), connection.label.clone());

		h_flex()
			.gap_2()
			.child(
				Button::new(SharedString::from(format!("test-{}", connection.id)))
					.small()
					.outline()
					.label("Test")
					.disabled(self.busy)
					.on_click(cx.listener(move |screen, _, window, cx| screen.test(id.clone(), window, cx))),
			)
			.child(
				Button::new(SharedString::from(format!("remove-{}", connection.id)))
					.small()
					.ghost()
					.label("Remove")
					.on_click(cx.listener(move |screen, _, window, cx| {
						screen.ask_to_remove(removed.clone(), label.clone(), window, cx);
					})),
			)
	}

	fn price_form(&self, unit: &str, cx: &mut Context<Self>) -> Div {
		let (first, second) = match unit {
			"post" => ("A post", Some("A post with a link")),
			"" => ("Per million input tokens", Some("Per million output tokens")),
			"image" => ("Per image", None),
			"mchar" => ("Per million characters", None),
			_ => ("Per second", None),
		};
		let field = |label: &'static str, input, cx: &mut Context<Self>| {
			v_flex()
				.flex_1()
				.child(muted(label, cx))
				.child(Input::new(input).small())
		};
		let mut form = v_flex().gap_2().child(
			h_flex()
				.gap_2()
				.child(field(first, &self.first_price, cx))
				.children(second.map(|label| field(label, &self.second_price, cx))),
		);
		let mut actions = h_flex().gap_2().justify_end();

		if unit != "post" {
			form = form.child(field("Currency", &self.currency, cx));
			actions = actions.child(
				Button::new("price-clear")
					.xsmall()
					.ghost()
					.label("Remove the price")
					.on_click(cx.listener(|screen, _, window, cx| screen.save_price(true, window, cx))),
			);
		}

		form.child(
			actions
				.child(
					Button::new("price-cancel")
						.xsmall()
						.outline()
						.label("Cancel")
						.on_click(cx.listener(|screen, _, _, cx| {
							screen.pricing = None;
							cx.notify();
						})),
				)
				.child(
					Button::new("price-save")
						.xsmall()
						.primary()
						.label("Save price")
						.on_click(cx.listener(|screen, _, window, cx| screen.save_price(false, window, cx))),
				),
		)
	}

	fn model_list(&self, data: &Data, provider: &Provider, cx: &mut Context<Self>) -> Option<AnyElement> {
		let (_, models) = self.models.as_ref()?;
		let models = match models {
			Load::Loading => return Some(muted("Asking the provider…", cx).into_any_element()),
			Load::Failed(error) => {
				return Some(
					div()
						.text_size(px(12.))
						.text_color(palette(cx).danger)
						.child(error.to_string())
						.into_any_element(),
				);
			}
			Load::Ready(models) => models,
		};
		let query = text(&self.filter, cx).to_lowercase();
		let matching: Vec<_> = models.iter().filter(|m| m.id.to_lowercase().contains(&query)).collect();
		let mut list = v_flex().gap_2().child(Input::new(&self.filter).small());

		for model in matching.iter().take(MODELS_SHOWN) {
			let price = data
				.prices
				.iter()
				.find(|p| p.provider == provider.id && p.model == model.id);
			let editing = self.pricing
				== Some(Pricing::Model {
					provider: provider.id.clone(),
					model: model.id.clone(),
				});
			let (provider_id, model_id) = (provider.id.clone(), model.id.clone());

			list = list.child(
				v_flex()
					.gap_1()
					.child(
						h_flex()
							.justify_between()
							.gap_2()
							.child(
								v_flex()
									.min_w_0()
									.child(div().font_family(MONO).text_size(px(12.)).child(model.id.clone()))
									.child(muted(
										format!(
											"{} · {}",
											model.capability,
											price.map_or_else(|| "no price set".to_owned(), price_line)
										),
										cx,
									)),
							)
							.child(
								Button::new(SharedString::from(format!("price-{}", model.id)))
									.xsmall()
									.ghost()
									.label("Set price")
									.on_click(cx.listener(move |screen, _, window, cx| {
										screen.price_model(provider_id.clone(), model_id.clone(), window, cx);
									})),
							),
					)
					.when(editing, |this| this.child(self.price_form(self.unit_of(&model.id), cx))),
			);
		}

		if matching.len() > MODELS_SHOWN {
			list = list.child(muted(
				format!("{} more: narrow them with the filter.", matching.len() - MODELS_SHOWN),
				cx,
			));
		}

		if matching.is_empty() {
			list = list.child(muted("No model matches.", cx));
		}

		Some(list.into_any_element())
	}

	fn provider_card(&self, data: &Data, provider: &Provider, connection: &Connection, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let sign_in = data.sign_ins.iter().find(|s| s.connection_id == connection.id);
		let (tone, status) = match sign_in {
			Some(sign_in) if sign_in.state == "ready" => (Tone::Success, "Connected · signed in".to_owned()),
			Some(_) => (Tone::Danger, "Sign in again".to_owned()),
			None => (Tone::Success, "Connected · API key".to_owned()),
		};
		let used = connection.last_used_at.as_ref().map_or_else(
			|| "not used yet".to_owned(),
			|at| format!("last used {}", self.clock.when(at)),
		);
		let account = sign_in
			.filter(|s| !s.account.is_empty())
			.map(|s| format!("{} · ", s.account))
			.unwrap_or_default();
		let docs = provider.docs_url.clone();
		let id = connection.id.clone();
		let open = self.models.as_ref().is_some_and(|(open, _)| *open == connection.id);
		let again = sign_in.map(|_| (provider.id.clone(), connection.id.clone()));

		card(cx)
			.w(px(440.))
			.flex_grow(1.)
			.child(
				h_flex()
					.justify_between()
					.child(
						h_flex()
							.gap_2()
							.flex_wrap()
							.child(div().font_semibold().text_size(px(15.)).child(provider.name.clone()))
							.child(badge(tone, status, cx)),
					)
					.when(!docs.is_empty(), |this| {
						this.child(
							Button::new(SharedString::from(format!("docs-{}", connection.id)))
								.xsmall()
								.link()
								.label("Docs ↗")
								.on_click(move |_, _, cx| cx.open_url(&docs)),
						)
					}),
			)
			.child(
				v_flex()
					.p(px(10.))
					.gap_1()
					.rounded(px(6.))
					.border_1()
					.border_color(p.border)
					.bg(p.sunken)
					.child(
						div()
							.font_family(MONO)
							.text_size(px(12.))
							.text_color(p.muted)
							.truncate()
							.child(connection.endpoint.clone()),
					)
					.child(
						div()
							.text_size(px(12.))
							.child(format!("{} · {account}{used}", connection.label)),
					),
			)
			.children(self.test_line(&connection.id, cx))
			.child(
				h_flex()
					.justify_between()
					.child(muted("Key kept in the vault", cx))
					.child(
						self.connection_actions(connection, cx)
							.children(again.map(|(provider, connection)| {
								Button::new(SharedString::from(format!("again-{connection}")))
									.small()
									.ghost()
									.label("Sign in again")
									.on_click(cx.listener(move |screen, _, window, cx| {
										screen.sign_in_again(&provider, &connection, window, cx);
									}))
							}))
							.child(
								Button::new(SharedString::from(format!("models-{}", connection.id)))
									.small()
									.ghost()
									.label(if open { "Hide models" } else { "Models" })
									.on_click(cx.listener(move |screen, _, _, cx| screen.show_models(id.clone(), cx))),
							),
					),
			)
			.when(open, |this| this.children(self.model_list(data, provider, cx)))
	}

	pub(super) fn provider_cards(&self, data: &Data, cx: &mut Context<Self>) -> Div {
		let connected = data.ai();

		if connected.is_empty() {
			return v_flex().child(card(cx).child(empty(
				gpui_kit::assets::IconName::Plug,
				"No AI provider connected",
				"Add a key or sign in to generate text, images, voice or video. Every paid call waits for you.",
				cx,
			)));
		}

		h_flex().flex_wrap().items_start().gap_3().children(
			connected
				.into_iter()
				.map(|(provider, connection)| self.provider_card(data, provider, connection, cx))
				.collect::<Vec<_>>(),
		)
	}

	fn tile(cx: &mut Context<Self>) -> Div {
		let p = palette(cx);

		v_flex()
			.w(px(340.))
			.flex_grow(1.)
			.p(px(12.))
			.gap_2()
			.rounded(px(6.))
			.border_1()
			.border_color(p.border)
			.bg(p.sunken)
	}

	fn account_tile(&self, data: &Data, account: &Account, cx: &mut Context<Self>) -> Div {
		let (tone, state) = account_state(&account.state);
		let connection = data.connections.iter().find(|c| c.id == account.connection_id);
		let again = (account.network.clone(), account.connection_id.clone());
		let title = if account.account_title.is_empty() {
			data.network_name(&account.network).to_owned()
		} else {
			format!("{} · {}", data.network_name(&account.network), account.account_title)
		};
		let mut tile = Self::tile(cx).child(
			h_flex()
				.justify_between()
				.gap_2()
				.child(
					v_flex()
						.min_w_0()
						.child(div().font_semibold().truncate().child(account.label.clone()))
						.child(muted(title, cx)),
				)
				.child(badge(tone, state.to_owned(), cx)),
		);

		if !account.choices.is_empty() {
			let view = cx.entity().downgrade();
			let choices = account.choices.clone();
			let connection = account.connection_id.clone();

			tile = tile.child(
				Button::new(SharedString::from(format!("choose-{}", account.connection_id)))
					.small()
					.outline()
					.label("Choose the account to post to")
					.dropdown_menu(move |mut menu, _, _| {
						for choice in choices.clone() {
							let (view, connection) = (view.clone(), connection.clone());

							menu =
								menu.item(PopupMenuItem::new(choice.title.clone()).on_click(move |_, window, cx| {
									// The screen may be left with its menu open.
									let _ = view.update(cx, |screen, cx| {
										screen.select_account(connection.clone(), choice.id.clone(), window, cx);
									});
								}));
						}

						menu
					}),
			);
		}

		if let Some(price) = &account.price {
			let shown = price.clone();
			let id = account.connection_id.clone();
			let editing = self.pricing == Some(Pricing::Post { connection: id.clone() });

			tile = tile.child(
				h_flex()
					.justify_between()
					.child(muted(
						format!(
							"{} a post · {} with a link",
							money(price.post_micros, &price.currency),
							money(price.link_micros, &price.currency)
						),
						cx,
					))
					.child(
						Button::new(SharedString::from(format!("post-price-{id}")))
							.xsmall()
							.ghost()
							.label("Correct")
							.on_click(cx.listener(move |screen, _, window, cx| {
								screen.price_post(id.clone(), &shown, window, cx);
							})),
					),
			);

			if editing {
				tile = tile.child(self.price_form("post", cx));
			}
		}

		tile = tile.children(self.test_line(&account.connection_id, cx));
		let mut actions = h_flex().gap_2().justify_end();

		if let Some(connection) = connection {
			actions = actions.child(self.connection_actions(connection, cx));
		}

		tile.child(
			actions.child(
				Button::new(SharedString::from(format!("again-{}", account.connection_id)))
					.small()
					.ghost()
					.label("Sign in again")
					.on_click(cx.listener(move |screen, _, window, cx| {
						screen.connect_again(&again.0, &again.1, window, cx);
					})),
			),
		)
	}

	fn other_tile(&self, connection: &Connection, cx: &mut Context<Self>) -> Div {
		Self::tile(cx)
			.child(
				h_flex()
					.justify_between()
					.gap_2()
					.child(
						v_flex()
							.min_w_0()
							.child(div().font_semibold().truncate().child(connection.label.clone()))
							.child(muted(kind_name(&connection.kind).to_owned(), cx)),
					)
					.child(badge(Tone::Success, "Connected", cx)),
			)
			.child(
				div()
					.font_family(MONO)
					.text_size(px(12.))
					.truncate()
					.child(connection.endpoint.clone()),
			)
			.child(muted(format!("May receive: {}", connection.accepts.join(", ")), cx))
			.children(self.test_line(&connection.id, cx))
			.child(h_flex().justify_end().child(self.connection_actions(connection, cx)))
	}

	pub(super) fn accounts_card(&self, data: &Data, cx: &mut Context<Self>) -> Div {
		let others = data.others();
		let view = cx.entity().downgrade();
		let selected = usize::from(self.section == Section::Others);
		let labels = [
			format!("Social accounts ({})", data.accounts.len()),
			format!("Blog & other ({})", others.len()),
			"Outbound webhooks".to_owned(),
		];
		let choose = move |index: usize, window: &mut gpui_kit::Window, cx: &mut gpui_kit::App| {
			if index == 2 {
				navigate(Route::Webhooks, window, cx);
				return;
			}

			// The screen may be gone by the time the click lands.
			let _ = view.update(cx, |screen, cx| {
				screen.section = if index == 0 { Section::Social } else { Section::Others };
				cx.notify();
			});
		};
		let tiles: Vec<AnyElement> = match self.section {
			Section::Social => data
				.accounts
				.iter()
				.map(|account| self.account_tile(data, account, cx).into_any_element())
				.collect(),
			Section::Others => others
				.iter()
				.map(|connection| self.other_tile(connection, cx).into_any_element())
				.collect(),
		};
		let nothing = tiles.is_empty();

		card(cx)
			.child(
				h_flex()
					.justify_between()
					.flex_wrap()
					.gap_2()
					.child(div().font_semibold().child("Where your work goes"))
					.child(segmented("section", labels, selected, choose, cx)),
			)
			.child(h_flex().flex_wrap().items_start().gap_2().children(tiles))
			.when(nothing, |this| {
				this.child(muted(
					match self.section {
						Section::Social => "No social account yet. Add connection, then Social network.",
						Section::Others => "No blog destination yet. Add connection, then Blog.",
					},
					cx,
				))
			})
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	/// The three states of SDD-020 for a social account.
	#[test]
	fn every_state_of_an_account_reads_as_words() {
		assert_eq!(account_state("ready").1, "Connected");
		assert_eq!(account_state("needs_account").1, "Choose an account");
		assert_eq!(account_state("needs_sign_in").1, "Sign in again");
	}
}
