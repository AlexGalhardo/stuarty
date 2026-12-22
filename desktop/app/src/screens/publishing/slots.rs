//! Weekly slots: reminders of when to post on a network. A slot sends nothing.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::Input;
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::{Disableable, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, Context, SharedString, Window, div, px};
use serde_json::json;

use super::actions::read_time;
use super::model::Data;
use super::{PublishingScreen, Side};
use crate::api::{ApiError, encode};
use crate::screens::approvals::common::{failed, text};
use crate::ui::{card, field, muted};

const WEEKDAYS: [(&str, &str); 7] = [
	("mon", "Monday"),
	("tue", "Tuesday"),
	("wed", "Wednesday"),
	("thu", "Thursday"),
	("fri", "Friday"),
	("sat", "Saturday"),
	("sun", "Sunday"),
];

fn weekday_name(id: &str) -> &str {
	WEEKDAYS.iter().find(|(day, _)| *day == id).map_or(id, |(_, name)| name)
}

impl PublishingScreen {
	pub(super) fn add_slot(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(time) = read_time(&text(&self.slot_time, cx)) else {
			failed(window, cx, &ApiError::Decode("write the time as HH:MM".to_owned()));
			return;
		};
		let body = json!({
			"weekday": self.slot_weekday,
			"time": time,
			"network": self.slot_network,
			"zone": self.clock.zone,
		});

		self.write(window, cx, "Slot added.", move |client| {
			client.put("/calendar/slots", &body)
		});
		self.side = Side::Slots;
	}

	pub(super) fn remove_slot(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/calendar/slots/{}", encode(id));

		self.write(window, cx, "Slot removed.", move |client| client.delete(&path));
	}

	pub(super) fn slots_panel(&self, data: &Data, cx: &mut Context<Self>) -> AnyElement {
		let view = cx.entity().downgrade();
		let networks: Vec<(String, String)> = data
			.networks
			.iter()
			.map(|n| (n.network.clone(), n.name.clone()))
			.collect();
		let weekdays = view.clone();
		let mut panel = card(cx)
			.child(
				h_flex()
					.justify_between()
					.child(div().font_semibold().child("Weekly slots"))
					.child(
						Button::new("slots-close")
							.xsmall()
							.ghost()
							.icon(IconName::Close)
							.on_click(cx.listener(|screen, _, _, cx| {
								screen.side = Side::Day;
								cx.notify();
							})),
					),
			)
			.child(muted("A slot reminds you when to post. It sends nothing.", cx));

		for rule in &data.rules {
			let id = rule.id.clone();

			panel = panel.child(
				h_flex()
					.justify_between()
					.gap_2()
					.child(
						v_flex()
							.min_w_0()
							.child(div().text_size(px(13.)).child(format!(
								"{} {}",
								weekday_name(&rule.weekday),
								rule.time
							)))
							.child(muted(
								format!("{} · {}", data.network_name(&rule.network), rule.zone),
								cx,
							)),
					)
					.child(
						Button::new(SharedString::from(format!("slot-remove-{}", rule.id)))
							.xsmall()
							.ghost()
							.icon(IconName::Trash)
							.tooltip("Remove this slot")
							.disabled(self.busy)
							.on_click(cx.listener(move |screen, _, window, cx| {
								screen.remove_slot(&id, window, cx);
								screen.side = Side::Slots;
							})),
					),
			);
		}

		panel
			.child(field(
				"Day",
				Button::new("slot-weekday")
					.small()
					.outline()
					.label(weekday_name(self.slot_weekday).to_owned())
					.dropdown_menu(move |mut menu, _, _| {
						for (id, name) in WEEKDAYS {
							let view = weekdays.clone();

							menu = menu.item(PopupMenuItem::new(name).on_click(move |_, _, cx| {
								// The screen may be left with its menu open.
								let _ = view.update(cx, |screen, cx| {
									screen.slot_weekday = id;
									cx.notify();
								});
							}));
						}

						menu
					}),
				cx,
			))
			.child(field("Time", Input::new(&self.slot_time), cx))
			.child(field(
				"Network",
				Button::new("slot-network")
					.small()
					.outline()
					.label(data.network_name(&self.slot_network))
					.dropdown_menu(move |mut menu, _, _| {
						for (id, name) in networks.clone() {
							let view = view.clone();

							menu = menu.item(PopupMenuItem::new(name).on_click(move |_, _, cx| {
								let _ = view.update(cx, |screen, cx| {
									screen.slot_network = id.clone();
									cx.notify();
								});
							}));
						}

						menu
					}),
				cx,
			))
			.child(
				Button::new("slot-add")
					.small()
					.primary()
					.label("Add slot")
					.disabled(self.busy)
					.on_click(cx.listener(|screen, _, window, cx| screen.add_slot(window, cx))),
			)
			.into_any_element()
	}
}
