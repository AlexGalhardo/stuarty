//! The right side of the approvals screen: what was spent against the ceilings, and the rules that approve without
//! asking. Only a person writes either (SDD-015).

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{Input, InputState};
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::progress::Progress;
use gpui_kit::component::switch::Switch;
use gpui_kit::component::{Disableable, Icon, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Div, Entity, SharedString, Window, div, px};
use serde_json::{Value, json};

use super::ApprovalsScreen;
use super::common::{confirm, done, failed, input, money, parse_micros, set_text, text};
use super::model::{Ceiling, Data, Rule};
use crate::api::{ApiError, encode};
use crate::load;
use crate::theme::palette;
use crate::ui::{Tone, badge, card, field, muted, row, section_title};

/// The kinds of action a rule may cover (SDD-015 section 3). The server refuses one it does not know.
const KINDS: [(&str, &str); 7] = [
	("publish.scheduled", "Publish on schedule"),
	("publish.upload", "Publish now"),
	("text.generate", "Generate text"),
	("image.generate", "Generate images"),
	("voice.generate", "Generate voice"),
	("video.generate", "Generate video"),
	("chat.session", "Chat session budget"),
];

pub fn kind_name(kind: &str) -> String {
	KINDS
		.iter()
		.find(|(id, _)| *id == kind)
		.map_or_else(|| kind.to_owned(), |(_, name)| (*name).to_owned())
}

pub struct Limits {
	pub editing_ceiling: bool,
	currency: Entity<InputState>,
	per_day: Entity<InputState>,
	per_item: Entity<InputState>,
	pub adding_rule: bool,
	rule_kind: &'static str,
	rule_connection: Option<String>,
	rule_currency: Entity<InputState>,
	rule_per_item: Entity<InputState>,
	rule_per_day: Entity<InputState>,
	busy: bool,
	problem: Option<SharedString>,
}

impl Limits {
	pub fn new(window: &mut Window, cx: &mut Context<ApprovalsScreen>) -> Self {
		Self {
			editing_ceiling: false,
			currency: input(window, cx, "USD", "USD"),
			per_day: input(window, cx, "No daily limit", ""),
			per_item: input(window, cx, "No limit per action", ""),
			adding_rule: false,
			rule_kind: "publish.scheduled",
			rule_connection: None,
			rule_currency: input(window, cx, "USD", "USD"),
			rule_per_item: input(window, cx, "No limit per action", ""),
			rule_per_day: input(window, cx, "No daily limit", ""),
			busy: false,
			problem: None,
		}
	}
}

/// An optional amount of a form: empty is no limit.
fn amount(input: &Entity<InputState>, what: &str, cx: &gpui_kit::App) -> Result<Option<i64>, String> {
	let value = text(input, cx);

	if value.is_empty() {
		return Ok(None);
	}

	parse_micros(&value)
		.map(Some)
		.ok_or_else(|| format!("{what}: write an amount such as 5 or 0.25."))
}

impl ApprovalsScreen {
	fn write(
		&mut self,
		window: &mut Window,
		cx: &mut Context<Self>,
		message: &'static str,
		job: impl FnOnce(&crate::api::Client) -> Result<Value, ApiError> + Send + 'static,
	) {
		self.limits.busy = true;
		self.limits.problem = None;
		cx.notify();

		load::call_in(window, cx, job, move |screen, result, window, cx| {
			screen.limits.busy = false;

			match result {
				Ok(_) => {
					screen.limits.editing_ceiling = false;
					screen.limits.adding_rule = false;
					done(window, cx, message);
					screen.reload(cx);
				}
				Err(error) => failed(window, cx, &error),
			}
		});
	}

	pub(super) fn edit_ceiling(&mut self, ceiling: Ceiling, window: &mut Window, cx: &mut Context<Self>) {
		let plain = |micros: Option<i64>| {
			micros.map_or_else(String::new, |micros| {
				money(micros, "").trim_start_matches('$').to_owned()
			})
		};
		let currency = if ceiling.currency.is_empty() {
			"USD"
		} else {
			&ceiling.currency
		};

		set_text(&self.limits.currency, currency, window, cx);
		set_text(&self.limits.per_day, &plain(ceiling.per_day_micros), window, cx);
		set_text(&self.limits.per_item, &plain(ceiling.per_item_micros), window, cx);
		self.limits.editing_ceiling = true;
		self.limits.problem = None;
		cx.notify();
	}

	pub(super) fn save_ceiling(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let amounts = amount(&self.limits.per_day, "Daily ceiling", cx)
			.and_then(|day| Ok((day, amount(&self.limits.per_item, "Per action", cx)?)));
		let (per_day, per_item) = match amounts {
			Ok(amounts) => amounts,
			Err(problem) => {
				self.limits.problem = Some(problem.into());
				cx.notify();
				return;
			}
		};
		// With neither limit the server removes the ceiling.
		let body = json!({
			"currency": text(&self.limits.currency, cx).to_uppercase(),
			"per_day_micros": per_day,
			"per_item_micros": per_item,
		});

		self.write(window, cx, "Cost ceiling saved.", move |client| {
			client.put("/cost/ceilings", &body)
		});
	}

	pub(super) fn save_rule(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let amounts = amount(&self.limits.rule_per_item, "Per action", cx)
			.and_then(|item| Ok((item, amount(&self.limits.rule_per_day, "Per day", cx)?)));
		let (per_item, per_day) = match amounts {
			Ok(amounts) => amounts,
			Err(problem) => {
				self.limits.problem = Some(problem.into());
				cx.notify();
				return;
			}
		};
		let mut body = json!({"kind": self.limits.rule_kind});

		if let Some(connection) = &self.limits.rule_connection {
			body["connection_id"] = connection.clone().into();
		}

		if per_item.is_some() || per_day.is_some() {
			body["currency"] = text(&self.limits.rule_currency, cx).to_uppercase().into();
			body["per_item_micros"] = per_item.into();
			body["per_day_micros"] = per_day.into();
		}

		self.write(window, cx, "Rule saved.", move |client| {
			client.post("/approval-rules", &body)
		});
	}

	/// Saving a rule with its own id replaces it, here only to turn it on or off.
	pub(super) fn switch_rule(&mut self, rule: &Rule, enabled: bool, window: &mut Window, cx: &mut Context<Self>) {
		let body = json!({
			"id": rule.id,
			"kind": rule.kind,
			"connection_id": rule.connection_id,
			"project_id": rule.project_id,
			"currency": rule.currency,
			"per_item_micros": rule.per_item_micros,
			"per_day_micros": rule.per_day_micros,
			"enabled": enabled,
		});
		let body: serde_json::Map<String, Value> = body
			.as_object()
			.into_iter()
			.flatten()
			.filter(|(_, value)| !value.is_null())
			.map(|(key, value)| (key.clone(), value.clone()))
			.collect();
		let message = if enabled { "Rule on." } else { "Rule off." };

		self.write(window, cx, message, move |client| client.post("/approval-rules", &body));
	}

	pub(super) fn remove_rule(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/approval-rules/{}", encode(id));

		self.write(window, cx, "Rule removed.", move |client| client.delete(&path));
	}

	pub(super) fn ceilings_card(&self, data: &Data, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let month = data.cost.day.get(..7).unwrap_or_default().to_owned();
		let mut card = card(cx).child(
			h_flex()
				.justify_between()
				.child(section_title("Cost ceilings"))
				.child(Icon::new(IconName::ShieldCheck).text_color(p.success)),
		);
		let workspace: Vec<&Ceiling> = data
			.cost
			.ceilings
			.iter()
			.filter(|ceiling| ceiling.project_id.is_none())
			.collect();
		let spent = |label: &str, micros: i64, cap: Option<i64>, currency: &str| {
			let value = match cap {
				Some(cap) => format!("{} / {}", money(micros, currency), money(cap, currency)),
				None => money(micros, currency),
			};
			let share = cap.filter(|cap| *cap > 0).map(|cap| {
				let hundredths = micros.saturating_mul(100) / cap;
				f32::from(u8::try_from(hundredths.clamp(0, 100)).unwrap_or(100))
			});

			row(cx)
				.flex_col()
				.items_stretch()
				.gap_2()
				.child(
					h_flex()
						.justify_between()
						.text_size(px(12.))
						.child(label.to_owned())
						.child(div().font_family(crate::theme::MONO).font_bold().child(value)),
				)
				.children(share.map(|share| Progress::new(SharedString::from(label.to_owned())).value(share)))
		};

		if workspace.is_empty() {
			card = card.child(muted("No ceiling is set: every paid call still waits for you.", cx));
		}

		for ceiling in &workspace {
			let currency = ceiling.currency.as_str();
			card = card
				.child(spent(
					"Spent today (UTC)",
					data.cost.spent(&data.cost.day, currency),
					ceiling.per_day_micros,
					currency,
				))
				.child(spent(
					"Spent this month",
					data.cost.spent(&month, currency),
					None,
					currency,
				))
				.children(
					ceiling
						.per_item_micros
						.map(|limit| muted(format!("At most {} for one action.", money(limit, currency)), cx)),
				);
		}

		if self.limits.editing_ceiling {
			return card
				.child(field("Currency", Input::new(&self.limits.currency), cx))
				.child(field("Daily ceiling", Input::new(&self.limits.per_day), cx))
				.child(field("Ceiling for one action", Input::new(&self.limits.per_item), cx))
				.child(muted("Leave both empty to remove the ceiling.", cx))
				.children(
					self.limits
						.problem
						.clone()
						.map(|problem| div().text_size(px(12.)).text_color(p.danger).child(problem)),
				)
				.child(
					h_flex()
						.gap_2()
						.justify_end()
						.child(
							Button::new("ceiling-cancel")
								.small()
								.outline()
								.label("Cancel")
								.on_click(cx.listener(|screen, _, _, cx| {
									screen.limits.editing_ceiling = false;
									cx.notify();
								})),
						)
						.child(
							Button::new("ceiling-save")
								.small()
								.primary()
								.label("Save ceiling")
								.loading(self.limits.busy)
								.disabled(self.limits.busy)
								.on_click(cx.listener(|screen, _, window, cx| screen.save_ceiling(window, cx))),
						),
				);
		}

		let current = workspace.first().map(|c| (*c).clone()).unwrap_or_default();

		card.child(
			Button::new("ceiling-edit")
				.small()
				.outline()
				.label(if workspace.is_empty() {
					"Set cost ceilings"
				} else {
					"Edit cost ceilings"
				})
				.on_click(cx.listener(move |screen, _, window, cx| {
					screen.edit_ceiling(current.clone(), window, cx);
				})),
		)
	}

	fn rule_row(&self, data: &Data, rule: &Rule, cx: &mut Context<Self>) -> Div {
		let currency = rule.currency.clone().unwrap_or_default();
		let mut terms = Vec::new();

		if let Some(limit) = rule.per_item_micros {
			terms.push(format!("up to {} each", money(limit, &currency)));
		}

		if let Some(limit) = rule.per_day_micros {
			terms.push(format!("up to {} a day", money(limit, &currency)));
		}

		if terms.is_empty() {
			terms.push("free actions only".to_owned());
		}

		if let Some(connection) = &rule.connection_id {
			terms.push(format!("only {}", data.connection_label(connection)));
		}

		if rule.project_id.is_some() {
			terms.push("one project".to_owned());
		}

		let toggled = rule.clone();
		let removed = rule.id.clone();
		let name = kind_name(&rule.kind);

		row(cx)
			.items_start()
			.child(
				v_flex()
					.flex_1()
					.min_w_0()
					.child(div().font_semibold().text_size(px(13.)).child(name.clone()))
					.child(muted(terms.join(" · "), cx)),
			)
			.child(
				Switch::new(SharedString::from(format!("rule-on-{}", rule.id)))
					.checked(rule.enabled)
					.on_click(cx.listener(move |screen, checked: &bool, window, cx| {
						screen.switch_rule(&toggled, *checked, window, cx);
					})),
			)
			.child(
				Button::new(SharedString::from(format!("rule-remove-{}", rule.id)))
					.xsmall()
					.ghost()
					.icon(IconName::Trash)
					.tooltip("Remove this rule")
					.on_click(cx.listener(move |_, _, window, cx| {
						let id = removed.clone();

						confirm(
							window,
							cx,
							"Remove this rule?",
							format!("{name} will wait for you again."),
							"Remove",
							move |screen, window, cx| screen.remove_rule(&id, window, cx),
						);
					})),
			)
	}

	fn rule_form(&self, data: &Data, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let view = cx.entity().downgrade();
		let kinds = view.clone();
		let connection = self
			.limits
			.rule_connection
			.as_deref()
			.map_or_else(|| "Any destination".to_owned(), |id| data.connection_label(id));
		let destinations: Vec<(String, String)> = data
			.connections
			.iter()
			.map(|c| (c.id.clone(), format!("{} ({})", c.label, c.kind)))
			.collect();

		v_flex()
			.gap_2()
			.child(field(
				"Action",
				Button::new("rule-kind")
					.small()
					.outline()
					.label(kind_name(self.limits.rule_kind))
					.dropdown_menu(move |mut menu, _, _| {
						for (id, name) in KINDS {
							let view = kinds.clone();

							menu = menu.item(PopupMenuItem::new(name).on_click(move |_, _, cx| {
								// The screen may be left with its menu open.
								let _ = view.update(cx, |screen, cx| {
									screen.limits.rule_kind = id;
									cx.notify();
								});
							}));
						}

						menu
					}),
				cx,
			))
			.child(field(
				"Destination",
				Button::new("rule-connection")
					.small()
					.outline()
					.label(connection)
					.dropdown_menu(move |mut menu, _, _| {
						let any = view.clone();
						menu = menu.item(PopupMenuItem::new("Any destination").on_click(move |_, _, cx| {
							let _ = any.update(cx, |screen, cx| {
								screen.limits.rule_connection = None;
								cx.notify();
							});
						}));

						for (id, name) in destinations.clone() {
							let view = view.clone();

							menu = menu.item(PopupMenuItem::new(name).on_click(move |_, _, cx| {
								let _ = view.update(cx, |screen, cx| {
									screen.limits.rule_connection = Some(id.clone());
									cx.notify();
								});
							}));
						}

						menu
					}),
				cx,
			))
			.child(field("Currency", Input::new(&self.limits.rule_currency), cx))
			.child(field("Most for one action", Input::new(&self.limits.rule_per_item), cx))
			.child(field("Most in one day", Input::new(&self.limits.rule_per_day), cx))
			.child(muted("Without a limit the rule covers only free actions.", cx))
			.children(
				self.limits
					.problem
					.clone()
					.map(|problem| div().text_size(px(12.)).text_color(p.danger).child(problem)),
			)
			.child(
				h_flex()
					.gap_2()
					.justify_end()
					.child(
						Button::new("rule-cancel")
							.small()
							.outline()
							.label("Cancel")
							.on_click(cx.listener(|screen, _, _, cx| {
								screen.limits.adding_rule = false;
								cx.notify();
							})),
					)
					.child(
						Button::new("rule-save")
							.small()
							.primary()
							.label("Save rule")
							.loading(self.limits.busy)
							.disabled(self.limits.busy)
							.on_click(cx.listener(|screen, _, window, cx| screen.save_rule(window, cx))),
					),
			)
	}

	pub(super) fn rules_card(&self, data: &Data, cx: &mut Context<Self>) -> Div {
		let mut card = card(cx).child(section_title("Rules that approve for you")).child(muted(
			"Only you can write an auto-approval rule; no agent can create or widen one.",
			cx,
		));

		for rule in &data.rules {
			card = card.child(self.rule_row(data, rule, cx));
		}

		card = card.child(
			row(cx)
				.justify_between()
				.child(
					v_flex()
						.child(div().font_semibold().text_size(px(13.)).child("Everything else"))
						.child(muted("No rule covers it", cx)),
				)
				.child(badge(Tone::Warning, "Always ask", cx)),
		);

		if self.limits.adding_rule {
			return card.child(self.rule_form(data, cx));
		}

		card.child(
			Button::new("rule-add")
				.small()
				.outline()
				.icon(IconName::Plus)
				.label("Add rule")
				.on_click(cx.listener(|screen, _, _, cx| {
					screen.limits.adding_rule = true;
					screen.limits.problem = None;
					cx.notify();
				})),
		)
	}
}
