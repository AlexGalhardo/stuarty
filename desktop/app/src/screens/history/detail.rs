//! The panel of one entry: who and what, the change of the revision, checkpoints and the way back.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::Input;
use gpui_kit::component::{Disableable, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, Context, Div, SharedString, div, px};
use serde_json::Value;

use super::HistoryScreen;
use super::model::{Change, Detail, Document, Entry, Kind};
use crate::app::navigate;
use crate::load::Load;
use crate::route::Route;
use crate::screens::approvals::common::confirm;
use crate::theme::{MONO, palette};
use crate::ui::{Tone, badge, loading, muted};

const CHANGES_SHOWN: usize = 40;

/// The details of an entry as `name: value` lines.
fn facts(details: &Value) -> Vec<String> {
	details
		.as_object()
		.into_iter()
		.flatten()
		.map(|(name, value)| match value {
			Value::String(text) => format!("{name}: {text}"),
			other => format!("{name}: {other}"),
		})
		.collect()
}

impl HistoryScreen {
	fn command_box(entry: &Entry, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let mut lines = vec![format!("Actor: {}", entry.actor)];

		if !entry.subject_id.is_empty() {
			lines.push(format!("Target: {}", entry.subject_id));
		}

		if !entry.project_name.is_empty() {
			lines.push(format!("Project: {}", entry.project_name));
		}

		lines.extend(facts(&entry.details));

		if entry.actor_kind == "agent" && !lines.iter().any(|line| line.starts_with("skill:")) {
			lines.push("Skill: not recorded".to_owned());
		}

		v_flex()
			.p(px(12.))
			.gap_1()
			.rounded(px(8.))
			.border_1()
			.border_color(p.border)
			.bg(p.sunken)
			.font_family(MONO)
			.text_size(px(12.))
			.child(
				div()
					.font_bold()
					.text_color(p.agent)
					.child(format!("Command: {}", entry.action)),
			)
			.children(lines.into_iter().map(|line| div().child(line)))
	}

	fn diff_box(detail: &Detail, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);

		if detail.changes.is_empty() {
			return div().child(muted("No earlier revision to compare with.", cx));
		}

		let hidden = detail.changes.len().saturating_sub(CHANGES_SHOWN);

		v_flex()
			.p(px(12.))
			.gap_1()
			.rounded(px(8.))
			.border_1()
			.border_color(p.border)
			.bg(p.sunken)
			.font_family(MONO)
			.text_size(px(12.))
			.children(detail.changes.iter().take(CHANGES_SHOWN).map(|change| {
				let (mark, line, color) = match change {
					Change::Added(line) => ("+", line, p.success),
					Change::Removed(line) => ("-", line, p.danger),
					Change::Changed(line) => ("~", line, p.text),
				};

				div().text_color(color).child(format!("{mark} {line}"))
			}))
			.when(hidden > 0, |this| this.child(muted(format!("{hidden} more lines"), cx)))
	}

	fn checkpoints(&self, detail: &Detail, cx: &mut Context<Self>) -> Div {
		let mut list = v_flex().gap_1();

		if detail.checkpoints.is_empty() {
			return list;
		}

		list = list.child(div().font_semibold().child("Checkpoints"));

		for checkpoint in &detail.checkpoints {
			let name = checkpoint.name.clone();

			list = list.child(
				h_flex()
					.justify_between()
					.child(muted(format!("{} · Rev {}", checkpoint.name, checkpoint.revision), cx))
					.child(
						Button::new(SharedString::from(format!("checkpoint-remove-{}", checkpoint.name)))
							.xsmall()
							.ghost()
							.icon(IconName::Trash)
							.tooltip("Remove the checkpoint; no revision is removed")
							.on_click(cx.listener(move |screen, _, window, cx| {
								screen.remove_checkpoint(&name, window, cx);
							})),
					),
			);
		}

		list
	}

	fn actions(&self, entry: &Entry, document: &Document, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let previous = document.revision - 1;
		let reverted = document.clone();
		let (label, route) = match document.kind {
			Kind::Video => ("Open timeline", Route::Video(Some(entry.project_id.clone()))),
			Kind::Image => ("Open image", Route::Image(Some(document.id.clone()))),
			Kind::Text => ("Open project", Route::Project(entry.project_id.clone())),
		};
		let mut actions = h_flex().gap_2();

		if previous >= 1 {
			actions = actions.child(
				Button::new("history-revert")
					.small()
					.outline()
					.danger()
					.flex_1()
					.icon(IconName::Undo2)
					.label(format!("Revert to Rev {previous}"))
					.disabled(self.busy)
					.on_click(cx.listener(move |_, _, window, cx| {
						let document = reverted.clone();

						confirm(
							window,
							cx,
							format!("Revert to revision {}?", document.revision - 1),
							"This change and every one after it are taken back, as a new revision.",
							"Revert",
							move |screen, window, cx| screen.revert(&document, window, cx),
						);
					})),
			);
		}

		v_flex()
			.gap_3()
			.when(previous >= 1, |this| {
				this.child(
					v_flex()
						.p(px(12.))
						.gap_1()
						.rounded(px(8.))
						.border_1()
						.border_color(p.accent.opacity(0.6))
						.bg(p.accent_soft)
						.child(div().font_semibold().text_color(p.accent_text).child("Safe undo"))
						.child(muted(
							"Reverting writes a new revision, so nothing is ever silently lost.",
							cx,
						)),
				)
			})
			.child(
				actions.child(
					Button::new("history-open")
						.small()
						.primary()
						.flex_1()
						.label(label)
						.on_click(move |_, window, cx| navigate(route.clone(), window, cx)),
				),
			)
	}

	pub(super) fn detail_panel(&self, entry: &Entry, cx: &mut Context<Self>) -> Vec<AnyElement> {
		let document = entry.document();
		let heading = document.as_ref().map_or_else(
			|| "Entry".to_owned(),
			|document| format!("Revision {} diff", document.revision),
		);
		let agent = entry.actor_kind == "agent";
		let mut parts = vec![
			h_flex()
				.justify_between()
				.child(div().font_semibold().text_size(px(16.)).child(heading))
				.child(badge(
					if agent { Tone::Agent } else { Tone::Accent },
					if agent { "Agent" } else { "Person" },
					cx,
				))
				.into_any_element(),
			Self::command_box(entry, cx).into_any_element(),
		];

		let Some(document) = document else {
			return parts;
		};

		if self.naming {
			parts.push(
				v_flex()
					.gap_2()
					.child(muted(format!("Name revision {}", document.revision), cx))
					.child(Input::new(&self.name))
					.child(
						h_flex()
							.justify_end()
							.gap_2()
							.child(
								Button::new("checkpoint-cancel")
									.xsmall()
									.outline()
									.label("Cancel")
									.on_click(cx.listener(|screen, _, _, cx| {
										screen.naming = false;
										cx.notify();
									})),
							)
							.child(
								Button::new("checkpoint-save")
									.xsmall()
									.primary()
									.label("Save checkpoint")
									.disabled(self.busy)
									.on_click(cx.listener(|screen, _, window, cx| screen.save_checkpoint(window, cx))),
							),
					)
					.into_any_element(),
			);
		}

		match &self.detail {
			Load::Loading => parts.push(loading(cx).into_any_element()),
			Load::Failed(error) => parts.push(muted(error.to_string(), cx).into_any_element()),
			Load::Ready(detail) => {
				parts.push(div().font_semibold().child("What changed").into_any_element());
				parts.push(Self::diff_box(detail, cx).into_any_element());
				parts.push(self.checkpoints(detail, cx).into_any_element());
			}
		}

		parts.push(self.actions(entry, &document, cx).into_any_element());
		parts
	}
}
