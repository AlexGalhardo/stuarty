//! The middle column: the title, the Markdown editor with its toolbar, the preview and the comparison.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{Input, Textarea};
use gpui_kit::component::tab::{Tab, TabBar};
use gpui_kit::component::text::TextView;
use gpui_kit::component::{Disableable, Sizable, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Div, SharedString, Stateful, Window, div, px, relative};

use super::model::Opened;
use super::text::line_start;
use super::{Mode, WritingScreen, teleprompter};
use crate::screens::projects::generate::{self, Target};
use crate::screens::projects::model::text_kind_label;
use crate::theme::{MONO, palette};
use crate::ui::{Tone, badge, loading, muted};

const MODES: [(Mode, &str); 3] = [(Mode::Write, "Write"), (Mode::Preview, "Preview"), (Mode::Diff, "Diff")];

/// What a toolbar button does to the text.
#[derive(Debug, Clone, Copy)]
enum Format {
	Line(&'static str),
	Around(&'static str),
}

const TOOLS: [(&str, Format); 7] = [
	("H1", Format::Line("# ")),
	("H2", Format::Line("## ")),
	("Bold", Format::Around("**")),
	("Italic", Format::Around("*")),
	("List", Format::Line("- ")),
	("Quote", Format::Line("> ")),
	// The narration marker of a script (SDD-019 section 4).
	("Teleprompter Cue", Format::Line("VO: ")),
];

impl WritingScreen {
	fn format(&mut self, format: Format, window: &mut Window, cx: &mut Context<Self>) {
		self.body.update(cx, |body, cx| {
			match format {
				Format::Line(prefix) => {
					let at = line_start(&body.value(), body.cursor());
					body.set_selections(vec![(at..at, false)], cx);
					body.insert(prefix, window, cx);
				}
				Format::Around(mark) => {
					let chosen = body.selected_value();
					body.replace(format!("{mark}{chosen}{mark}"), window, cx);
				}
			}

			body.focus(window, cx);
		});
		self.edited(cx);
	}

	fn toolbar(cx: &mut Context<Self>) -> Div {
		let p = palette(cx);

		h_flex()
			.gap_1()
			.flex_wrap()
			.pb_2()
			.border_b_1()
			.border_color(p.border)
			.child(badge(Tone::Neutral, "Markdown", cx))
			.children(TOOLS.map(|(label, format)| {
				Button::new(SharedString::from(format!("format-{label}")))
					.ghost()
					.small()
					.label(label)
					.on_click(cx.listener(move |screen, _, window, cx| screen.format(format, window, cx)))
			}))
	}

	fn header(&self, open: &Opened, cx: &mut Context<Self>) -> Div {
		let selected = MODES.iter().position(|(mode, _)| *mode == self.mode).unwrap_or(0);
		let draft = Target::Draft {
			project: open.doc.project_id.clone(),
			item: open.doc.id.clone(),
		};

		h_flex()
			.justify_between()
			.gap_2()
			.flex_wrap()
			.child(
				h_flex()
					.gap_2()
					.child(badge(Tone::Accent, text_kind_label(&open.doc.text_kind), cx))
					.child(div().max_w(px(200.)).truncate().child(open.doc.project_name.clone()))
					.child(badge(Tone::Success, format!("Rev {}", open.doc.revision), cx))
					.children(self.dirty(cx).then(|| badge(Tone::Warning, "Unsaved", cx))),
			)
			.child(
				h_flex()
					.gap_2()
					.child(
						TabBar::new("editor-mode")
							.segmented()
							.small()
							.selected_index(selected)
							.children(MODES.map(|(_, label)| Tab::new().label(label)))
							.on_click(cx.listener(|screen, index: &usize, _, cx| {
								let mode = MODES.get(*index).map_or(Mode::Write, |(mode, _)| *mode);
								screen.show(mode, cx);
							})),
					)
					.child(
						Button::new("draft-ai")
							.outline()
							.small()
							.icon(IconName::Sparkles)
							.label("Draft with AI")
							// The model reads the saved text, not what is only on screen.
							.disabled(self.dirty(cx))
							.tooltip("Ask a model for a draft; it waits for your approval")
							.on_click(move |_, window, cx| generate::open(draft.clone(), window, cx)),
					),
			)
	}

	fn sheet(cx: &Context<Self>) -> Div {
		let p = palette(cx);

		v_flex()
			.flex_1()
			.min_h_0()
			.gap_2()
			.p_3()
			.rounded(px(8.))
			.border_1()
			.border_color(p.border_strong)
			.bg(p.background)
	}

	fn old_revision(&self, open: &Opened, cx: &mut Context<Self>) -> Option<Div> {
		let old = self.old.as_ref()?;
		let number = old.revision;

		Some(
			Self::sheet(cx)
				.child(
					h_flex()
						.justify_between()
						.child(muted(
							format!("Reading revision {number}. The current one is {}.", open.doc.revision),
							cx,
						))
						.child(
							h_flex()
								.gap_2()
								.child(
									Button::new("back-to-current")
										.outline()
										.small()
										.label("Back to current")
										.on_click(cx.listener(|screen, _, _, cx| screen.look_at(0, cx))),
								)
								.child(
									Button::new("restore-revision")
										.primary()
										.small()
										.label("Bring this revision back")
										.disabled(self.busy || self.dirty(cx))
										.on_click(
											cx.listener(move |screen, _, window, cx| screen.revert(number, window, cx)),
										),
								),
						),
				)
				.child(v_flex().id("old-text").flex_1().min_h_0().overflow_y_scroll().child(
					TextView::markdown(SharedString::from(format!("old-{number}")), old.body.clone()).selectable(true),
				)),
		)
	}

	fn preview(&self, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let body = self.body.read(cx).value();

		Self::sheet(cx)
			.children((!self.issues.is_empty()).then(|| {
				v_flex()
					.gap_1()
					.p_2()
					.rounded(px(6.))
					.bg(p.warning_soft)
					.child(muted("To publish this post (checked at the last save):", cx))
					.children(
						self.issues
							.iter()
							.map(|issue| div().text_size(px(12.)).child(issue.message.clone())),
					)
			}))
			.child(
				v_flex()
					.id("preview")
					.flex_1()
					.min_h_0()
					.overflow_y_scroll()
					.child(TextView::markdown("preview-text", body).selectable(true)),
			)
	}

	fn comparison(&self, open: &Opened, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let current = open.doc.revision;

		let content: Vec<Div> = match &self.diff {
			None => Vec::new(),
			Some(hunks) => hunks
				.iter()
				.map(|hunk| {
					let (mark, color, background) = match hunk.op.as_str() {
						"added" => ("+ ", p.success, p.success_soft),
						"removed" => ("- ", p.danger, p.danger_soft),
						_ => ("  ", p.muted, p.background),
					};

					div()
						.p_1()
						.rounded(px(4.))
						.bg(background)
						.text_color(color)
						.font_family(MONO)
						.child(format!("{mark}{}", hunk.text))
				})
				.collect(),
		};
		let note = match (&self.diff, current) {
			(_, 1) => "This text has one revision: there is nothing to compare yet.".to_owned(),
			_ => format!("What revision {current} changed since revision {}.", self.compare_from),
		};

		Self::sheet(cx)
			.child(muted(note, cx))
			.when(self.diff.is_none() && current > 1, |this| this.child(loading(cx)))
			.child(
				v_flex()
					.id("diff")
					.flex_1()
					.min_h_0()
					.overflow_y_scroll()
					.gap_1()
					.children(content),
			)
	}

	pub(super) fn editor(&self, open: &Opened, cx: &mut Context<Self>) -> Stateful<Div> {
		let writing = self.old.is_none() && self.mode == Mode::Write;
		let dirty = self.dirty(cx);
		let body = self.body.read(cx).value();
		let sheet = match self.old_revision(open, cx) {
			Some(old) => old,
			None => match self.mode {
				Mode::Write => Self::sheet(cx).child(Self::toolbar(cx)).child(
					div()
						.flex_1()
						.min_h_0()
						.child(Textarea::new(&self.body).bordered(false).h(relative(1.))),
				),
				Mode::Preview => self.preview(cx),
				Mode::Diff => self.comparison(open, cx),
			},
		};

		v_flex()
			.id("editor")
			.flex_1()
			.min_w_0()
			.h_full()
			.p_4()
			.gap_3()
			.on_key_down(cx.listener(|screen, event: &gpui_kit::KeyDownEvent, window, cx| {
				if event.keystroke.key == "s" && event.keystroke.modifiers.secondary(cx) {
					screen.save(window, cx);
				}
			}))
			.child(self.header(open, cx))
			.when(writing, |this| this.child(Input::new(&self.title)))
			.child(sheet)
			.children(self.error.clone().map(|error| {
				h_flex()
					.justify_between()
					.gap_2()
					.child(div().text_color(palette(cx).danger).child(error))
					.child(
						Button::new("reload-text")
							.outline()
							.small()
							.label("Reload from server")
							.on_click(cx.listener(|screen, _, window, cx| screen.discard(window, cx))),
					)
			}))
			.child(
				h_flex()
					.justify_between()
					.child(muted("Every save creates a revision you can bring back.", cx))
					.child(
						h_flex()
							.gap_2()
							.when(dirty, |this| {
								this.child(
									Button::new("discard")
										.ghost()
										.label("Discard changes")
										.on_click(cx.listener(|screen, _, window, cx| screen.discard(window, cx))),
								)
							})
							.child(
								Button::new("teleprompter")
									.outline()
									.icon(IconName::Monitor)
									.label("Teleprompter")
									.on_click(move |_, window, cx| teleprompter::open(&body, window, cx)),
							)
							.child(
								Button::new("save")
									.primary()
									.icon(IconName::Check)
									.label("Save revision")
									.loading(self.busy)
									.disabled(self.busy || !dirty)
									.on_click(cx.listener(|screen, _, window, cx| screen.save(window, cx))),
							),
					),
			)
	}
}
