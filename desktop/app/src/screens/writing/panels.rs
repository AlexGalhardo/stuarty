//! The two columns beside the editor: the documents on the left, the measures and history on the right.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::Input;
use gpui_kit::component::tab::{Tab, TabBar};
use gpui_kit::component::{Icon, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Div, SharedString, Stateful, div, px};

use super::model::{Doc, Opened, author, what_happened};
use super::{FILTERS, WritingScreen, new_text};
use crate::load::Load;
use crate::screens::projects::format::{ago, clock, now_seconds};
use crate::screens::projects::model::{step_state, step_title, text_kind_label};
use crate::theme::palette;
use crate::ui::Named as _;
use crate::ui::{Tone, badge, card, empty, failure, loading, mono, muted};

pub fn matches(doc: &Doc, kind: &str, query: &str) -> bool {
	let query = query.to_lowercase();

	(kind.is_empty() || doc.text_kind == kind)
		&& (doc.title.to_lowercase().contains(&query) || doc.project_name.to_lowercase().contains(&query))
}

impl WritingScreen {
	fn doc_row(&self, doc: &Doc, cx: &mut Context<Self>) -> Stateful<Div> {
		let p = palette(cx);
		let selected = self.selected.as_ref().is_some_and(|(_, item)| *item == doc.id);
		let (project, item) = (doc.project_id.clone(), doc.id.clone());

		v_flex()
			.id(SharedString::from(format!("doc-{}", doc.id)))
			.named(doc.title.clone())
			.cursor_pointer()
			.gap_1()
			.p(px(12.))
			.rounded(px(6.))
			.border_1()
			.border_color(if selected { p.accent.opacity(0.7) } else { p.border })
			.bg(if selected { p.selected } else { p.raised })
			.child(div().font_semibold().truncate().child(doc.title.clone()))
			.child(muted(doc.project_name.clone(), cx).truncate())
			.child(
				h_flex()
					.justify_between()
					.child(muted(format!("Rev {} \u{b7} {} words", doc.revision, doc.words), cx))
					.child(badge(Tone::Neutral, text_kind_label(&doc.text_kind), cx)),
			)
			.on_click(cx.listener(move |screen, _, window, cx| screen.select(&project, &item, window, cx)))
	}

	pub(super) fn documents(&self, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let kind = FILTERS.get(self.filter).map_or("", |(kind, _)| kind);
		let query = self.search.read(cx).value().to_string();
		let list = match &self.docs {
			Load::Loading => loading(cx).into_any_element(),
			Load::Failed(error) => failure(
				error,
				cx.listener(|screen, _, window, cx| screen.reload(window, cx)),
				cx,
			),
			Load::Ready(docs) => {
				let rows: Vec<Stateful<Div>> = docs
					.iter()
					.filter(|doc| matches(doc, kind, &query))
					.map(|doc| self.doc_row(doc, cx))
					.collect();

				if rows.is_empty() {
					let hint = if docs.is_empty() {
						"Press New to write the first one."
					} else {
						"Change the filter or the search."
					};

					empty(IconName::PenLine, "No documents", hint, cx).into_any_element()
				} else {
					v_flex().gap_2().children(rows).into_any_element()
				}
			}
		};

		v_flex()
			.w(px(280.))
			.flex_shrink_0()
			.h_full()
			.bg(p.sunken)
			.border_r_1()
			.border_color(p.border)
			.p_3()
			.gap_3()
			.child(
				h_flex()
					.justify_between()
					.child(div().text_size(px(16.)).font_semibold().child("Documents"))
					.child(
						Button::new("new-doc")
							.primary()
							.small()
							.icon(IconName::Plus)
							.label("New")
							.on_click(cx.listener(|_, _, window, cx| {
								let screen = cx.entity().downgrade();

								new_text::open(window, cx, move |project, item, window, cx| {
									// The person may have left the studio with the dialog open.
									let _ = screen.update(cx, |screen, cx| {
										screen.select(project, item, window, cx);
										screen.reload_list(cx);
									});
								});
							})),
					),
			)
			.child(Input::new(&self.search).prefix(Icon::new(IconName::Search).size_3()))
			.child(
				TabBar::new("doc-kind")
					.segmented()
					.xsmall()
					.selected_index(self.filter)
					.children(FILTERS.map(|(_, label)| Tab::new().label(label)))
					.on_click(cx.listener(|screen, index: &usize, _, cx| {
						screen.filter = *index;
						cx.notify();
					})),
			)
			.child(
				v_flex()
					.id("documents")
					.flex_1()
					.min_h_0()
					.overflow_y_scroll()
					.child(list),
			)
	}

	fn measure(&self, open: &Opened, cx: &Context<Self>) -> Div {
		let p = palette(cx);
		let (heading, value, note) = match (&self.estimate, open.doc.text_kind.as_str()) {
			(Some(estimate), "script") => (
				"Estimated spoken time",
				format!("{} aloud", clock(estimate.duration_ms as f64 / 1000.)),
				format!(
					"{} words \u{b7} {} WPM natural pace",
					estimate.words, estimate.words_per_minute
				),
			),
			_ => (
				"Reading time",
				format!("{} min read", open.doc.reading_minutes),
				format!("{} words at the last save", open.doc.words),
			),
		};

		card(cx)
			.bg(p.background)
			.gap_1()
			.child(muted(heading, cx))
			.child(mono(value).text_size(px(22.)).font_bold())
			.child(muted(note, cx))
	}

	fn revisions(&self, open: &Opened, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let now = now_seconds();
		let current = open.doc.revision;
		let shown = self.old.as_ref().map_or(current, |old| old.revision);
		let rows: Vec<Stateful<Div>> = open
			.revisions
			.iter()
			.map(|revision| {
				let number = revision.revision;
				let title = if number == current {
					format!("Revision {number} (current)")
				} else {
					format!("Revision {number}")
				};

				v_flex()
					.id(SharedString::from(format!("revision-{number}")))
					.named(title.clone())
					.cursor_pointer()
					.p(px(10.))
					.rounded(px(6.))
					.border_1()
					.border_color(if number == shown {
						p.accent.opacity(0.7)
					} else {
						p.border
					})
					.bg(if number == shown { p.selected } else { p.raised })
					.child(
						h_flex()
							.justify_between()
							.gap_1()
							.child(div().text_size(px(12.)).font_semibold().child(title))
							.child(muted(author(revision), cx).truncate()),
					)
					.child(muted(
						format!("{} \u{b7} {}", what_happened(revision), ago(&revision.created_at, now)),
						cx,
					))
					.on_click(cx.listener(move |screen, _, _, cx| screen.look_at(number, cx)))
			})
			.collect();

		card(cx)
			.child(
				h_flex()
					.justify_between()
					.child(div().font_semibold().child("Revisions"))
					.child(badge(Tone::Neutral, format!("{} total", open.revisions.len()), cx)),
			)
			.children(rows)
	}

	fn path(open: &Opened, cx: &Context<Self>) -> Div {
		let p = palette(cx);

		card(cx)
			.gap_2()
			.child(div().font_semibold().child("Project path"))
			.children(open.workflow.steps.iter().map(|step| {
				let (tone, label) = step_state(&step.state);
				let (color, _) = tone.colors(&p);

				h_flex()
					.justify_between()
					.text_size(px(12.))
					.child(
						h_flex()
							.gap_2()
							.child(div().size(px(6.)).rounded_full().bg(color))
							.child(step_title(&step.id)),
					)
					.child(div().text_color(color).child(label))
			}))
	}

	pub(super) fn details(&self, open: &Opened, cx: &mut Context<Self>) -> Stateful<Div> {
		let p = palette(cx);

		v_flex()
			.id("writing-details")
			.w(px(260.))
			.flex_shrink_0()
			.h_full()
			.overflow_y_scroll()
			.p_3()
			.gap_3()
			.bg(p.surface)
			.border_l_1()
			.border_color(p.border)
			.child(self.measure(open, cx))
			.child(self.revisions(open, cx))
			.child(Self::path(open, cx))
	}
}
