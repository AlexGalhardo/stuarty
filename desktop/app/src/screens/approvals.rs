//! Approvals and cost ceilings (design 12): what waits for the person, what it would send and cost, the decision,
//! and the limits and rules of SDD-015.

pub mod common;
mod limits;
mod model;
#[cfg(test)]
pub mod testing;

use std::collections::HashMap;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{Input, InputState};
use gpui_kit::component::{Disableable, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Div, Entity, SharedString, Window, div, px};
use serde_json::{Value, json};

use self::common::{column, confirm, done, failed, input, money, segmented, text};
use self::limits::Limits;
use self::model::{Data, Preview, Request};
use super::history::clock::Clock;
use crate::api::{ApiError, encode};
use crate::app::navigate;
use crate::load::{self, Load};
use crate::route::Route;
use crate::state;
use crate::theme::{MONO, palette};
use crate::ui::{Tone, badge, card, empty, failure, icon_tile, loading, mono, muted};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Queue {
	Pending,
	All,
}

pub struct ApprovalsScreen {
	queue: Queue,
	data: Load<Data>,
	clock: Clock,
	/// The request being rejected, which is asked for a reason first.
	rejecting: Option<String>,
	reason: Entity<InputState>,
	/// The request whose decision is on its way.
	deciding: Option<String>,
	/// Forms of the cost ceilings and of the rules.
	limits: Limits,
}

impl ApprovalsScreen {
	pub fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
		let screen = Self {
			queue: Queue::Pending,
			data: Load::Loading,
			clock: Clock::default(),
			rejecting: None,
			reason: input(window, cx, "Why (optional)", ""),
			deciding: None,
			limits: Limits::new(window, cx),
		};

		Clock::load(window, cx, |screen, clock, _, _| screen.clock = clock);
		screen.reload(cx);

		// A request that arrives while the person looks at the queue must show up (the shell polls the count).
		cx.observe_global::<state::AppState>(|screen, cx| {
			let pending = state::read(cx).pending_approvals;

			if screen.data.ready().is_some_and(|data| data.pending != pending) && screen.deciding.is_none() {
				screen.reload(cx);
			}
		})
		.detach();

		screen
	}

	fn reload(&self, cx: &mut Context<Self>) {
		let all = self.queue == Queue::All;

		load::call(
			cx,
			move |client| model::fetch(client, all),
			move |screen, result, cx| {
				// The other queue may have been chosen meanwhile.
				if (screen.queue == Queue::All) != all {
					return;
				}

				if let Ok(data) = &result {
					let pending = data.pending;

					// The badges of the title bar and the sidebar count the same queue.
					if state::read(cx).pending_approvals != pending {
						state::update(cx, |state| state.pending_approvals = pending);
					}

					state::set_next_step(cx, (pending > 0).then(|| "Decide the waiting requests".into()));
				}

				screen.data = Load::from(result);
			},
		);
	}

	fn choose_queue(&mut self, queue: Queue, cx: &mut Context<Self>) {
		if self.queue != queue {
			self.queue = queue;
			self.data = Load::Loading;
			self.reload(cx);
			cx.notify();
		}
	}

	fn decide(&mut self, id: String, approve: bool, window: &mut Window, cx: &mut Context<Self>) {
		if self.deciding.is_some() {
			return;
		}

		let mut body = json!({"decision": if approve { "approve" } else { "reject" }});
		let reason = text(&self.reason, cx);

		if !approve && !reason.is_empty() {
			body["reason"] = reason.into();
		}

		self.deciding = Some(id.clone());
		cx.notify();

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>(&format!("/approvals/{}/decide", encode(&id)), &body),
			move |screen, result: Result<Value, ApiError>, window, cx| {
				screen.deciding = None;

				match result {
					Ok(_) => {
						screen.rejecting = None;
						screen.reason.update(cx, |input, cx| input.set_value("", window, cx));
						done(window, cx, if approve { "Approved." } else { "Rejected." });
					}
					Err(error) => failed(window, cx, &error),
				}

				screen.reload(cx);
			},
		);
	}

	fn start_rejecting(&mut self, id: String, window: &mut Window, cx: &mut Context<Self>) {
		self.rejecting = Some(id);
		self.reason.update(cx, |input, cx| input.set_value("", window, cx));
		cx.notify();
	}

	/// A publication is shown in full before it is approved: a paid call asks once more.
	fn ask_to_approve(&mut self, request: &Request, window: &mut Window, cx: &mut Context<Self>) {
		let id = request.id.clone();
		let cost = request.cost();

		if cost.0 == 0 {
			self.decide(id, true, window, cx);
			return;
		}

		let title = format!("Approve a cost of {}?", money(cost.0, cost.1));

		confirm(
			window,
			cx,
			title,
			"The paid call runs as soon as you approve it and cannot be undone.",
			"Approve and pay",
			move |screen, window, cx| screen.decide(id.clone(), true, window, cx),
		);
	}

	fn request_card(&self, data: &Data, request: &Request, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let preview = data.previews.get(&request.id);
		let waiting = request.state == "pending";
		let publishes = request.kind.starts_with("publish.");
		let cost = request.cost();
		let (icon, tone) = if publishes {
			(IconName::Send, Tone::Warning)
		} else {
			(IconName::Sparkle, Tone::Accent)
		};
		let (state_tone, state_label) = match request.state.as_str() {
			"pending" => (Tone::Warning, "Waiting for you"),
			"approved" => (Tone::Success, "Approved"),
			"rejected" => (Tone::Danger, "Rejected"),
			"expired" => (Tone::Neutral, "Expired"),
			other => (Tone::Neutral, other),
		};
		let destination = data.destination(request);
		let budget = data.budget_impact(cost.0, cost.1);

		let header = h_flex()
			.gap_3()
			.items_start()
			.child(icon_tile(icon, tone, cx))
			.child(
				v_flex()
					.flex_1()
					.min_w_0()
					.child(
						div()
							.text_size(px(15.))
							.font_semibold()
							.child(model::title(request, preview, &destination)),
					)
					.child(muted(request.summary.clone(), cx)),
			)
			.child(badge(state_tone, state_label.to_owned(), cx));

		let fact = |label: &'static str, value: Div| {
			v_flex()
				.w(px(180.))
				.gap_1()
				.child(muted(label, cx))
				.child(value.text_size(px(12.)).font_semibold())
		};
		let plain = |value: String| div().child(value);
		let code = |value: String| div().font_family(MONO).child(value);

		let mut facts = h_flex()
			.flex_wrap()
			.items_start()
			.gap_3()
			.child(fact("Requested by", plain(request.actor.clone()).text_color(p.agent)))
			.child(fact("Tool", code(request.kind.clone())))
			.child(fact(
				"Skill",
				match preview.and_then(|preview| preview.skill.clone()) {
					Some(skill) => code(skill),
					None => plain("Not recorded on this request".to_owned()).text_color(p.muted),
				},
			))
			.child(fact(
				"Estimated cost",
				if cost.0 == 0 {
					plain("Free".to_owned()).text_color(p.success)
				} else {
					code(money(cost.0, cost.1)).text_color(p.warning)
				},
			))
			.child(fact("Destination", plain(destination.clone())))
			.child(fact(
				"Undoability",
				plain(model::undoability(&request.kind, cost.0).to_owned()).text_color(p.danger),
			))
			.child(fact("Asked", plain(self.clock.when(&request.created_at))));

		facts = match &request.decided_at {
			Some(at) => facts.child(fact("Decided", plain(self.clock.when(at)))),
			None => facts.child(fact("Expires", plain(self.clock.when(&request.expires_at)))),
		};

		if let Some(impact) = budget {
			facts = facts.child(fact("Budget impact", plain(impact)));
		}

		let body = h_flex()
			.gap_3()
			.items_start()
			.child(div().flex_1().min_w_0().child(facts))
			.children(preview.and_then(|preview| preview_box(preview, &self.clock, cx)));

		let mut card = card(cx)
			.when(waiting, |card| card.border_color(p.warning.opacity(0.5)))
			.child(header)
			.child(body);

		if let Some(reason) = request.reason.as_ref().filter(|reason| !reason.is_empty()) {
			card = card.child(muted(format!("Reason: {reason}"), cx));
		}

		if !waiting {
			return card;
		}

		card.child(self.decision_row(request, preview, cx))
	}

	fn decision_row(&self, request: &Request, preview: Option<&Preview>, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let id = request.id.clone();
		let busy = self.deciding.is_some();
		let this_one = self.deciding.as_ref() == Some(&request.id);
		let publication = preview.is_some_and(|preview| preview.publication);

		if self.rejecting.as_ref() == Some(&request.id) {
			return h_flex()
				.gap_2()
				.pt_2()
				.border_t_1()
				.border_color(p.border)
				.child(div().flex_1().child(Input::new(&self.reason)))
				.child(
					Button::new("reject-back")
						.small()
						.outline()
						.label("Keep waiting")
						.on_click(cx.listener(|screen, _, _, cx| {
							screen.rejecting = None;
							cx.notify();
						})),
				)
				.child(
					Button::new(SharedString::from(format!("reject-confirm-{id}")))
						.small()
						.danger()
						.label("Reject request")
						.loading(this_one)
						.disabled(busy)
						.on_click(cx.listener(move |screen, _, window, cx| {
							screen.decide(id.clone(), false, window, cx);
						})),
				);
		}

		let asked = request.clone();
		let rejected = id.clone();

		h_flex()
			.gap_2()
			.pt_2()
			.justify_between()
			.border_t_1()
			.border_color(p.border)
			.child(muted(
				"Only a person decides. The agent cannot approve its own request.",
				cx,
			))
			.child(
				h_flex()
					.gap_2()
					.when(publication, |this| {
						this.child(
							Button::new(SharedString::from(format!("open-publish-{id}")))
								.small()
								.outline()
								.label("Open in Publishing")
								.on_click(|_, window, cx| navigate(Route::Publishing, window, cx)),
						)
					})
					.child(
						Button::new(SharedString::from(format!("reject-{id}")))
							.small()
							.danger()
							.outline()
							.icon(IconName::Close)
							.label("Reject")
							.disabled(busy)
							.on_click(cx.listener(move |screen, _, window, cx| {
								screen.start_rejecting(rejected.clone(), window, cx);
							})),
					)
					.child(
						Button::new(SharedString::from(format!("approve-{id}")))
							.small()
							.primary()
							.icon(IconName::Check)
							.label("Approve")
							.loading(this_one)
							.disabled(busy)
							.on_click(cx.listener(move |screen, _, window, cx| {
								screen.ask_to_approve(&asked, window, cx);
							})),
					),
			)
	}

	fn queue_column(&self, data: &Data, cx: &mut Context<Self>) -> Div {
		let view = cx.entity().downgrade();
		let selected = usize::from(self.queue == Queue::All);
		let choose = move |index: usize, _: &mut Window, cx: &mut gpui_kit::App| {
			let queue = if index == 0 { Queue::Pending } else { Queue::All };
			// The screen may be gone by the time the click lands.
			let _ = view.update(cx, |screen, cx| screen.choose_queue(queue, cx));
		};

		let header = h_flex()
			.justify_between()
			.items_start()
			.child(
				v_flex()
					.gap_1()
					.min_w_0()
					.child(div().text_size(px(24.)).font_bold().child("Approvals"))
					.child(muted(
						"The agent prepares. Only you say yes. Nothing is published or paid before that.",
						cx,
					)),
			)
			.child(
				v_flex()
					.items_end()
					.gap_2()
					.child(badge(
						if data.pending > 0 { Tone::Warning } else { Tone::Success },
						format!("Live queue · {} pending", data.pending),
						cx,
					))
					.child(segmented("queue", ["Waiting", "Everything"], selected, choose, cx)),
			);

		let mut list = v_flex().gap_3().child(header);

		if data.requests.is_empty() {
			list = list.child(card(cx).child(empty(
				IconName::ShieldCheck,
				"Nothing waits for you",
				"Publications and paid calls an agent prepares appear here before anything happens.",
				cx,
			)));
		}

		for request in &data.requests {
			list = list.child(self.request_card(data, request, cx));
		}

		if data.more {
			list = list.child(muted("Only the newest 100 requests are shown.", cx));
		}

		list
	}
}

/// The post or the video of a publication, as far as text can show it.
fn preview_box(preview: &Preview, clock: &Clock, cx: &mut Context<ApprovalsScreen>) -> Option<Div> {
	if !preview.publication {
		return None;
	}

	let p = palette(cx);

	Some(
		v_flex()
			.w(px(280.))
			.flex_shrink_0()
			.p_3()
			.gap_1()
			.rounded(px(6.))
			.border_1()
			.border_color(p.border)
			.bg(p.sunken)
			.child(muted(preview.heading.clone(), cx).font_semibold())
			.child(div().font_semibold().child(preview.title.clone()))
			.when(!preview.excerpt.is_empty(), |this| {
				this.child(muted(preview.excerpt.clone(), cx))
			})
			.children(
				preview
					.scheduled_at
					.as_ref()
					.map(|at| mono(clock.when(at)).text_color(p.muted)),
			),
	)
}

impl Render for ApprovalsScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let body = match &self.data {
			Load::Loading => loading(cx).into_any_element(),
			Load::Failed(error) => v_flex()
				.p_8()
				.child(failure(error, cx.listener(|screen, _, _, cx| screen.reload(cx)), cx))
				.into_any_element(),
			Load::Ready(data) => {
				// The cards borrow the data while they register listeners on the screen.
				let data = data.clone();

				h_flex()
					.size_full()
					.items_stretch()
					.child(
						column("approvals-queue")
							.flex_1()
							.min_w_0()
							.p(px(28.))
							.child(self.queue_column(&data, cx)),
					)
					.child(
						column("approvals-limits")
							.w(px(360.))
							.flex_shrink_0()
							.p(px(20.))
							.gap(px(16.))
							.child(self.ceilings_card(&data, cx))
							.child(self.rules_card(&data, cx)),
					)
					.into_any_element()
			}
		};

		div().size_full().child(body)
	}
}

/// The answers of the queue the screen keeps, by request id.
type Previews = HashMap<String, Preview>;

#[cfg(test)]
mod tests;
