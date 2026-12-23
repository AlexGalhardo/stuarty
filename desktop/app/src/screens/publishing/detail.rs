//! The panel of the day chosen: its posts and what can be done to each, its note, and how a post goes out.

use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::Input;
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::switch::Switch;
use gpui_kit::component::{Disableable, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, Context, Div, SharedString, div, px};
use serde_json::json;

use super::PublishingScreen;
use super::calendar::Placed;
use super::model::{Data, has_gone_out, state_of};
use crate::app::navigate;
use crate::route::Route;
use crate::screens::approvals::common::{confirm, money};
use crate::screens::history::clock::Wall;
use crate::theme::{MONO, palette};
use crate::ui::{Tone, badge, card, muted};

const THEMES: [(&str, &str); 7] = [
	("", "No theme"),
	("blue", "Blue"),
	("green", "Green"),
	("amber", "Amber"),
	("red", "Red"),
	("teal", "Teal"),
	("gray", "Gray"),
];

impl PublishingScreen {
	fn post_actions(&self, data: &Data, placed: &Placed<'_>, cx: &mut Context<Self>) -> Div {
		let target = placed.target;
		let publication = placed.publication;
		let state = target.state.as_str();
		let busy = self.busy;
		let cost = data
			.network(&target.network)
			.map(|n| (n.post_cost_micros, n.post_cost_currency.clone()))
			.filter(|(micros, _)| *micros > 0);
		let has_time = target.scheduled_at.is_some();
		let mut actions = h_flex().flex_wrap().gap_2();
		let button = |name: &str, label: &'static str| {
			Button::new(SharedString::from(format!("{name}-{}", target.id)))
				.xsmall()
				.outline()
				.label(label)
				.disabled(busy)
		};
		let ask = |button: Button, action: &'static str, at: Option<String>, cx: &mut Context<Self>| {
			let (publication, target) = (publication.id.clone(), target.id.clone());
			let cost = cost.clone();

			button.on_click(cx.listener(move |screen, _, window, cx| {
				let mut body = json!({"target_id": target});

				if action == "schedule" {
					// A draft with no time takes the one typed below.
					if let Some(at) = at.clone().or_else(|| screen.typed_time(cx)) {
						body["at"] = at.into();
					}
					body["zone"] = screen.clock.zone.clone().into();
				}

				match &cost {
					Some((micros, currency)) => {
						let publication = publication.clone();
						let title = format!("This post costs {}", money(*micros, currency));

						confirm(
							window,
							cx,
							title,
							"The network charges your developer account for it. It still waits for your approval.",
							"Continue",
							move |screen, window, cx| {
								screen.ask(publication.clone(), action, body.clone(), window, cx);
							},
						);
					}
					None => screen.ask(publication.clone(), action, body, window, cx),
				}
			}))
		};

		if state == "waiting_approval" {
			actions = actions.child(
				Button::new(SharedString::from(format!("review-{}", target.id)))
					.xsmall()
					.primary()
					.label("Review in Approvals")
					.on_click(|_, window, cx| navigate(Route::Approvals, window, cx)),
			);
		}

		if matches!(state, "draft" | "prepared") {
			// The time of a draft is already in it: scheduling asks for that time.
			actions = actions.child(ask(
				button("schedule", if has_time { "Schedule" } else { "Schedule at" }).primary(),
				"schedule",
				None,
				cx,
			));
		}

		if matches!(state, "draft" | "prepared" | "scheduled" | "missed") {
			actions = actions.child(ask(button("send-now", "Send now"), "send-now", None, cx));
		}

		if matches!(state, "failed") {
			actions = actions.child(ask(button("retry", "Retry"), "retry", None, cx));
		}

		if !has_gone_out(state) && state != "cancelled" {
			let (publication_id, target_id) = (publication.id.clone(), target.id.clone());
			let edited = publication.id.clone();

			actions = actions
				.child(
					button("edit", "Edit").on_click(cx.listener(move |screen, _, window, cx| {
						screen.edit_post(&edited, window, cx);
					})),
				)
				.child(
					button("cancel", "Cancel").on_click(cx.listener(move |_, _, window, cx| {
						let (publication, target) = (publication_id.clone(), target_id.clone());

						confirm(
							window,
							cx,
							"Cancel this post?",
							"It will not be sent. You can copy it to another day later.",
							"Cancel the post",
							move |screen, window, cx| screen.cancel_target(&publication, &target, window, cx),
						);
					})),
				);
		}

		let copied = (publication.id.clone(), target.id.clone());
		actions = actions.child(
			button("duplicate", "Duplicate").on_click(cx.listener(move |screen, _, _, cx| {
				screen.duplicating = Some(copied.clone());
				cx.notify();
			})),
		);

		if !target.url.is_empty() {
			let url = target.url.clone();
			actions = actions.child(button("open", "Open").on_click(move |_, _, cx| cx.open_url(&url)));
		}

		actions
	}

	fn post_card(&self, data: &Data, placed: &Placed<'_>, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let target = placed.target;
		let (tone, label) = state_of(&target.state);
		let (foreground, _) = tone.colors(&p);
		let time = placed.wall.map_or_else(|| "No time".to_owned(), Wall::time);
		let mut post = v_flex()
			.p(px(10.))
			.gap_2()
			.rounded(px(8.))
			.border_1()
			.border_color(foreground.opacity(0.5))
			.bg(p.sunken)
			.child(
				div()
					.font_family(MONO)
					.text_size(px(11.))
					.font_bold()
					.text_color(foreground)
					.child(format!("{time} · {}", data.network_name(&target.network))),
			)
			.child(div().font_semibold().child(placed.publication.title.clone()))
			.child(muted(
				format!("{label} · {}", data.destination_label(&target.connection_id)),
				cx,
			));

		if let Some(failure) = &target.error {
			post = post
				.child(
					div()
						.text_size(px(12.))
						.text_color(p.danger)
						.child(failure.message.clone()),
				)
				.when(!failure.hint.is_empty(), |this| {
					this.child(muted(failure.hint.clone(), cx))
				});
		}

		post = post.child(self.post_actions(data, placed, cx));

		if self
			.duplicating
			.as_ref()
			.is_some_and(|(_, chosen)| *chosen == target.id)
		{
			let (publication, copied) = (placed.publication.id.clone(), target.id.clone());

			post = post
				.child(muted("Copy to (day and time):", cx))
				.child(
					h_flex()
						.gap_2()
						.child(Input::new(&self.when_date).small())
						.child(div().w(px(80.)).child(Input::new(&self.when_time).small())),
				)
				.child(
					Button::new("duplicate-confirm")
						.xsmall()
						.primary()
						.label("Copy as a draft")
						.disabled(self.busy)
						.on_click(cx.listener(move |screen, _, window, cx| {
							screen.duplicate(&publication, &copied, window, cx);
						})),
				);
		}

		post
	}

	fn day_note(&self, data: &Data, cx: &mut Context<Self>) -> Div {
		let mark = data.day(self.selected);
		let quiet = mark.is_some_and(|mark| mark.quiet);
		let theme = mark.map(|mark| mark.theme.clone()).unwrap_or_default();
		let chosen = THEMES
			.iter()
			.find(|(id, _)| *id == theme)
			.map_or("No theme", |(_, name)| *name);
		let view = cx.entity().downgrade();

		card(cx)
			.child(div().font_semibold().child("This day"))
			.child(Input::new(&self.note))
			.child(
				h_flex()
					.justify_between()
					.child(Button::new("day-theme").small().outline().label(chosen).dropdown_menu(
						move |mut menu, _, _| {
							for (id, name) in THEMES {
								let view = view.clone();

								menu = menu.item(PopupMenuItem::new(name).on_click(move |_, window, cx| {
									// The screen may be left with its menu open.
									let _ = view.update(cx, |screen, cx| {
										screen.mark_day(Some(id.to_owned()), window, cx);
									});
								}));
							}

							menu
						},
					))
					.child(
						Button::new("day-save")
							.small()
							.outline()
							.label("Save note")
							.disabled(self.busy)
							.on_click(cx.listener(|screen, _, window, cx| screen.mark_day(None, window, cx))),
					),
			)
			.child(
				h_flex()
					.justify_between()
					.child(muted("Quiet day: no posts", cx))
					.child(
						Switch::new("day-quiet")
							.accessibility_label("Quiet day")
							.checked(quiet)
							.on_click(cx.listener(|screen, checked: &bool, window, cx| {
								screen.mark_quiet(*checked, window, cx);
							})),
					),
			)
	}

	pub(super) fn day_panel(&self, data: &Data, cx: &mut Context<Self>) -> AnyElement {
		let day = self.selected;
		let placed = self.placed(data);
		let posts: Vec<&Placed<'_>> = placed
			.iter()
			.filter(|p| p.wall.is_some_and(|wall| wall.day == day))
			.collect();
		let undated: Vec<&Placed<'_>> = placed.iter().filter(|p| p.wall.is_none()).collect();
		let count = posts.len();
		let mut selected = card(cx).child(
			h_flex()
				.justify_between()
				.child(div().font_semibold().child(format!("Selected: {}", day.label())))
				.child(badge(
					if count == 0 { Tone::Neutral } else { Tone::Warning },
					format!("{count} {}", if count == 1 { "post" } else { "posts" }),
					cx,
				)),
		);

		for post in posts {
			selected = selected.child(self.post_card(data, post, cx));
		}

		if !undated.is_empty() {
			selected = selected.child(muted("Drafts with no time yet", cx));

			for post in &undated {
				selected = selected.child(self.post_card(data, post, cx));
			}

			selected = selected.child(muted("\"Schedule at\" uses:", cx)).child(
				h_flex()
					.gap_2()
					.child(Input::new(&self.when_date).small())
					.child(div().w(px(80.)).child(Input::new(&self.when_time).small())),
			);
		}

		let step =
			|number: &'static str, tone: Tone, title: &'static str, note: &'static str, cx: &mut Context<Self>| {
				h_flex().gap_2().items_start().child(badge(tone, number, cx)).child(
					v_flex()
						.min_w_0()
						.child(div().text_size(px(13.)).font_semibold().child(title))
						.child(muted(note, cx)),
				)
			};
		let how = card(cx)
			.child(div().font_semibold().child("How a post goes out"))
			.child(step(
				"1",
				Tone::Success,
				"Plan it",
				"Pick a day, a time and a connected account.",
				cx,
			))
			.child(step(
				"2",
				Tone::Accent,
				"You approve it",
				"Nothing goes out without your yes.",
				cx,
			))
			.child(step(
				"3",
				Tone::Accent,
				"It goes out",
				"Stuarty sends it at its time while its server runs on this computer.",
				cx,
			));

		v_flex()
			.gap_3()
			.child(selected)
			.child(self.day_note(data, cx))
			.child(how)
			.into_any_element()
	}
}
