//! What the editor pane draws: the header with its actions, the form and the notes beside it.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{Input, Textarea};
use gpui_kit::component::{Disableable, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, ClipboardItem, Context, Div, SharedString, div, px, relative};

use super::editor::{Document, Open};
use super::library::{Prompt, Skill, placeholders};
use super::{SkillsScreen, Tab};
use crate::load::Load;
use crate::screens::approvals::common::{body, column, done};
use crate::theme::{MONO, palette};
use crate::ui::{Tone, badge, card, empty, failure, field, loading, muted};

impl SkillsScreen {
	pub(super) fn editor_pane(&self, cx: &mut Context<Self>) -> AnyElement {
		let p = palette(cx);
		let prompts = self.tab == Tab::Prompts;

		let (title, path, doc) = match &self.editor.open {
			Open::Nothing => {
				return div()
					.flex_1()
					.child(empty(
						IconName::Sparkles,
						if prompts { "No prompt open" } else { "No skill open" },
						"Choose one on the left, or press New.",
						cx,
					))
					.into_any_element();
			}
			Open::New => (
				if prompts { "New prompt" } else { "New skill" }.to_owned(),
				String::new(),
				None,
			),
			Open::Existing { name, doc } => {
				let path = if prompts {
					format!("prompts/{name}.md")
				} else {
					format!("skills/{name}/SKILL.md")
				};

				match doc {
					Load::Loading => return div().flex_1().child(loading(cx)).into_any_element(),
					Load::Failed(error) => {
						let name = name.clone();

						return div()
							.flex_1()
							.p_6()
							.child(failure(
								error,
								cx.listener(move |screen, _, window, cx| screen.open(name.clone(), window, cx)),
								cx,
							))
							.into_any_element();
					}
					Load::Ready(doc) => (name.clone(), path, Some(&**doc)),
				}
			}
		};

		let unread_skill = matches!(doc, Some(Document::Skill(skill)) if !skill.entry.reviewed);
		let header = h_flex()
			.justify_between()
			.items_start()
			.gap_3()
			.child(
				v_flex()
					.min_w_0()
					.gap_1()
					.child(
						h_flex()
							.gap_2()
							.flex_wrap()
							.child(div().font_family(MONO).text_size(px(18.)).font_bold().child(title))
							.children(match doc {
								Some(Document::Skill(skill)) if skill.entry.reviewed => {
									Some(badge(Tone::Agent, "Reviewed", cx))
								}
								Some(Document::Skill(_)) => Some(badge(Tone::Warning, "Not reviewed", cx)),
								_ => None,
							}),
					)
					.child(div().font_family(MONO).child(muted(path, cx))),
			)
			.child(
				h_flex()
					.gap_2()
					.flex_shrink_0()
					.when(matches!(doc, Some(Document::Skill(_))), |this| {
						this.child(
							Button::new("skill-lint")
								.small()
								.outline()
								.label("Lint")
								.on_click(cx.listener(|screen, _, window, cx| screen.lint(window, cx))),
						)
						.child(
							Button::new("skill-export")
								.small()
								.outline()
								.icon(IconName::Upload)
								.label("Export")
								.on_click(cx.listener(|screen, _, window, cx| screen.export(window, cx))),
						)
					})
					.when(unread_skill, |this| {
						this.child(
							Button::new("skill-review")
								.small()
								.outline()
								.label("I have read it")
								.tooltip("Lets agents read this skill")
								.disabled(self.editor.saving)
								.on_click(cx.listener(|screen, _, window, cx| screen.review(window, cx))),
						)
					})
					.child(
						Button::new("entry-save")
							.small()
							.primary()
							.icon(IconName::Check)
							.label("Save file")
							.loading(self.editor.saving)
							.disabled(self.editor.saving)
							.on_click(cx.listener(|screen, _, window, cx| screen.save(window, cx))),
					),
			);

		let form = v_flex()
			.flex_1()
			.min_w_0()
			.h_full()
			.min_h_0()
			.p(px(20.))
			.gap_3()
			.child(header)
			.when(matches!(self.editor.open, Open::New), |this| {
				this.child(field("Name", Input::new(&self.editor.name), cx))
			})
			.child(field("Description", Input::new(&self.editor.description), cx))
			.child(field(
				if prompts {
					"Tags, comma separated"
				} else {
					"Allowed tools, space separated"
				},
				Input::new(&self.editor.extra),
				cx,
			))
			.children(
				self.editor
					.problem
					.clone()
					.map(|problem| div().text_size(px(12.)).text_color(p.danger).child(problem)),
			)
			.child(
				div()
					.flex_1()
					.min_h(px(160.))
					.font_family(MONO)
					.text_size(px(13.))
					.child(Textarea::new(&self.editor.body).h(relative(1.))),
			)
			.when(prompts, |this| {
				this.child(field("Defaults", Textarea::new(&self.editor.defaults).h(px(64.)), cx))
			});

		let side = column("studio-side")
			.w(px(260.))
			.flex_shrink_0()
			.p(px(16.))
			.gap_3()
			.border_l_1()
			.border_color(p.border)
			.bg(p.surface);
		let side = match doc {
			Some(Document::Skill(skill)) => side
				.child(self.lint_card(skill, cx))
				.child(self.variables_card(cx))
				.child(self.about_card(skill, cx)),
			Some(Document::Prompt(prompt)) => side.child(self.try_card(prompt, cx)),
			None => side.child(self.variables_card(cx)),
		};

		h_flex()
			.flex_1()
			.min_w_0()
			.h_full()
			.items_stretch()
			.child(form)
			.child(side)
			.into_any_element()
	}

	fn lint_card(&self, skill: &Skill, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let errors = skill.findings.iter().filter(|f| f.severity == "error").count();
		let (tone, title) = if errors > 0 {
			(Tone::Danger, "Skill lint failed")
		} else if skill.findings.is_empty() {
			(Tone::Success, "Skill lint passed")
		} else {
			(Tone::Warning, "Skill lint has warnings")
		};
		let (foreground, background) = tone.colors(&p);

		v_flex()
			.p_3()
			.gap_2()
			.flex_shrink_0()
			.rounded(px(8.))
			.border_1()
			.border_color(foreground.opacity(0.4))
			.bg(background)
			.child(div().font_semibold().text_color(foreground).child(title))
			.when(skill.findings.is_empty(), |this| {
				this.child(muted("The lint found nothing to fix.", cx))
			})
			.children(skill.findings.iter().map(|finding| {
				let place = match (finding.path.as_str(), finding.line) {
					("", 0) => String::new(),
					("", line) => format!("line {line}: "),
					(path, 0) => format!("{path}: "),
					(path, line) => format!("{path}:{line}: "),
				};

				muted(format!("{}: {place}{}", finding.severity, finding.message), cx)
			}))
	}

	fn variables_card(&self, cx: &mut Context<Self>) -> Div {
		let variables = placeholders(&body(&self.editor.body, cx));
		let card = card(cx)
			.flex_shrink_0()
			.child(div().font_semibold().child("Template variables"));

		if variables.is_empty() {
			return card.child(muted("Write {{name}} in the text to add one.", cx));
		}

		card.child(
			h_flex().flex_wrap().gap_2().children(
				variables
					.into_iter()
					.map(|name| badge(Tone::Accent, format!("{{{{{name}}}}}"), cx)),
			),
		)
	}

	fn about_card(&self, skill: &Skill, cx: &mut Context<Self>) -> Div {
		let entry = &skill.entry;
		let mut card = card(cx)
			.flex_shrink_0()
			.child(div().font_semibold().child("About this skill"))
			.child(muted(format!("Origin: {}", entry.origin), cx))
			.child(muted(format!("Updated: {}", self.clock.when(&entry.updated_at)), cx));

		if !skill.source.is_empty() {
			card = card.child(muted(format!("Source: {}", skill.source), cx));
		}

		if !skill.license.is_empty() {
			card = card.child(muted(format!("Licence: {}", skill.license), cx));
		}

		for file in &skill.files {
			let kind = if file.script { ", script" } else { "" };
			card = card.child(muted(format!("{} · {} bytes{kind}", file.path, file.bytes), cx));
		}

		if let Some(path) = self.editor.exported.clone() {
			card = card.child(
				Button::new("skill-reveal")
					.small()
					.outline()
					.label("Show the export")
					.on_click(move |_, _, cx| cx.reveal_path(&path)),
			);
		}

		card
	}

	/// Tries a prompt: the values of its variables and the text an agent would get.
	fn try_card(&self, prompt: &Prompt, cx: &mut Context<Self>) -> Div {
		let mut card = card(cx).flex_shrink_0().child(div().font_semibold().child("Try it"));

		if prompt.variables.is_empty() {
			card = card.child(muted("This prompt has no variables.", cx));
		}

		for (name, input) in &self.editor.values {
			card = card.child(field(name.clone(), Input::new(input), cx));
		}

		card = card.child(
			Button::new("prompt-render")
				.small()
				.outline()
				.label("Render")
				.on_click(cx.listener(|screen, _, window, cx| screen.render_prompt(window, cx))),
		);

		if let Some(rendered) = self.editor.rendered.clone() {
			let copied: SharedString = rendered.clone();

			card = card.child(div().text_size(px(12.)).child(rendered)).child(
				Button::new("prompt-copy")
					.small()
					.ghost()
					.label("Copy")
					.on_click(move |_, window, cx| {
						cx.write_to_clipboard(ClipboardItem::new_string(copied.to_string()));
						done(window, cx, "Copied.");
					}),
			);
		}

		card
	}
}
