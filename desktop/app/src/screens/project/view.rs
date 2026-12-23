//! How the trail of a project is drawn.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::{Icon, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, Context, Div, SharedString, Window, div, px};

use super::{Data, ProjectScreen, items, summary};
use crate::app::navigate;
use crate::route::Route;
use crate::screens::projects::card::kind_icon;
use crate::screens::projects::format::{money, plural, short_date};
use crate::screens::projects::model::{
	Item, ProjectDetail, Step, actor_label, kind_label, step_about, step_state, step_title, text_kind_label,
};
use crate::screens::projects::{bundle, focus};
use crate::theme::palette;
use crate::ui::{self, Tone, badge, card, empty, mono, muted, overline};

impl ProjectScreen {
	fn header(&self, data: &Data, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let project = &data.project;
		let current = project.workflow.current_step().map(|s| s.id.clone());
		let screen = cx.entity().downgrade();
		let (export_id, export_name) = (project.project_id.clone(), project.name.clone());
		let export = cx.entity().downgrade();

		let actions = h_flex()
			.gap_2()
			.flex_shrink_0()
			.when(project.kind != "text", |this| {
				this.child(
					Button::new("add-media")
						.outline()
						.icon(IconName::Upload)
						.label("Add media")
						.on_click(cx.listener(|screen, _, window, cx| screen.add_media(window, cx))),
				)
			})
			.children(current.map(|step| {
				Button::new("continue")
					.primary()
					.icon(IconName::ArrowRight)
					.label(format!("Continue {}", step_title(&step).to_lowercase()))
					.on_click(cx.listener(move |screen, _, window, cx| screen.go(&step, window, cx)))
			}))
			.child(
				Button::new("project-menu")
					.tooltip("More actions")
					.outline()
					.icon(IconName::Ellipsis)
					.dropdown_menu(move |menu, _, _| {
						let item = |label, act: fn(&mut Self, &mut Window, &mut Context<Self>)| {
							let screen = screen.clone();

							PopupMenuItem::new(label).on_click(move |_, window, cx| {
								// The screen may be gone while its menu is still open.
								let _ = screen.update(cx, |screen, cx| act(screen, window, cx));
							})
						};
						let (id, name, export) = (export_id.clone(), export_name.clone(), export.clone());

						menu.item(item("Edit details", Self::edit_details))
							.item(item("Duplicate", Self::duplicate))
							.item(PopupMenuItem::new("Export bundle").on_click(move |_, window, cx| {
								// As above.
								let _ = export.update(cx, |_, cx| bundle::export(id.clone(), &name, window, cx));
							}))
							.item(item("Move to trash", Self::trash))
					}),
			);

		let mut facts = vec![];

		if let Some(position) = project.workflow.current_position()
			&& let Some(step) = project.workflow.current_step()
		{
			let text = format!(
				"Stage {position} of {}: {}",
				project.workflow.steps.len(),
				step_title(&step.id)
			);
			facts.push(badge(Tone::Accent, text, cx));
		}

		facts.push(badge(Tone::Success, format!("{} done", project.workflow.done()), cx));

		if let Some(text) = &project.text_summary {
			let label = format!(
				"{} \u{b7} {} min read",
				plural(text.words, "word"),
				text.reading_minutes
			);
			facts.push(badge(Tone::Neutral, label, cx));
		}

		for cost in project.workflow.estimated() {
			let label = format!("Est. cost: {}", money(cost.micros, &cost.currency));
			facts.push(badge(Tone::Warning, label, cx));
		}

		v_flex()
			.gap_2()
			.child(
				h_flex().child(
					Button::new("back")
						.link()
						.small()
						.icon(IconName::ArrowLeft)
						.label("Back to projects")
						.on_click(|_, window, cx| navigate(Route::Projects, window, cx)),
				),
			)
			.child(
				h_flex()
					.justify_between()
					.items_start()
					.flex_wrap()
					.gap_3()
					.child(
						h_flex()
							.gap_3()
							.min_w_0()
							.child(div().text_size(px(24.)).font_bold().child(project.name.clone()))
							.child(
								badge(Tone::Neutral, "", cx)
									.child(Icon::new(kind_icon(&project.kind)).size_3())
									.child(kind_label(&project.kind)),
							),
					)
					.child(actions),
			)
			.child(h_flex().gap_2().flex_wrap().children(facts))
			.text_color(p.text)
	}

	fn brief_card(&self, data: &Data, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let project = &data.project;
		let brief = (!data.brief.trim().is_empty()).then(|| summary(&data.brief));
		let link = |id: &'static str, label: &'static str, act: fn(&mut Self, &mut Window, &mut Context<Self>)| {
			Button::new(id)
				.link()
				.small()
				.label(label)
				.on_click(cx.listener(move |screen, _, window, cx| act(screen, window, cx)))
		};

		let goal = project
			.complete
			.then(|| format!("Goal, due {}: {}", short_date(&project.goal.due), project.goal.specific));

		card(cx)
			.bg(p.sunken)
			.gap_2()
			.child(
				h_flex()
					.justify_between()
					.child(div().font_semibold().child("Guided briefing summary"))
					.child(
						h_flex()
							.gap_3()
							.child(link("guided", "Edit brief", Self::guided_briefing))
							.child(link("brief-text", "Edit text", Self::brief_text))
							.child(link("details", "Edit details", Self::edit_details)),
					),
			)
			.child(div().text_size(px(13.)).child(match brief {
				Some(text) => text,
				None => "No brief yet. Answer the guided briefing so the agent knows what to make.".to_owned(),
			}))
			.children(goal.map(|goal| muted(goal, cx)))
			.when(!project.complete, |this| {
				this.child(
					muted(
						"Add a description and a goal (Edit details): every agent reads them first.",
						cx,
					)
					.text_color(p.warning),
				)
			})
	}

	fn step_row(&self, project: &ProjectDetail, step: &Step, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let current = step.id == project.workflow.current;
		let (tone, label) = step_state(&step.state);
		let (icon, color) = match step.state.as_str() {
			"done" => (Some(IconName::Check), p.success),
			"skipped" => (Some(IconName::Minus), p.muted),
			"current" => (Some(IconName::Sparkle), p.accent_text),
			"waiting" => (Some(IconName::Sparkle), p.warning),
			_ => (None, p.border_strong),
		};
		let column = |heading: &'static str, value: String, width: f32, color| {
			v_flex()
				.w(px(width))
				.min_w_0()
				.gap_1()
				.child(overline(heading, cx))
				.child(mono(value).truncate().text_color(color))
		};
		let skill = if step.skill.is_empty() {
			("None".to_owned(), p.muted)
		} else {
			(step.skill.clone(), p.agent)
		};
		let tool = if step.tool.is_empty() {
			"None".to_owned()
		} else {
			step.tool.clone()
		};
		let id = step.id.clone();
		let restore = step.state == "skipped";
		let skippable = step.optional && step.state != "done";
		// A step that is still ahead can be opened too: the trail shows the path, it does not lock it.
		let open = (step.state != "skipped").then(|| {
			let id = step.id.clone();

			Button::new(SharedString::from(format!("open-{id}")))
				.ghost()
				.small()
				.label("Open")
				.on_click(cx.listener(move |screen, _, window, cx| screen.go(&id, window, cx)))
		});

		ui::row(cx)
			.p(px(14.))
			.gap_3()
			.when(current, |this| this.bg(p.selected).border_color(p.accent.opacity(0.7)))
			.child(
				div()
					.flex()
					.items_center()
					.justify_center()
					.flex_shrink_0()
					.size(px(24.))
					.rounded_full()
					.border_2()
					.border_color(color)
					.children(icon.map(|icon| Icon::new(icon).size_3().text_color(color))),
			)
			.child(
				v_flex()
					.flex_1()
					.min_w(px(150.))
					.child(div().font_semibold().child(step_title(&step.id)))
					.child(muted(step_about(&step.id, &project.kind), cx)),
			)
			.child(column("Who", actor_label(&step.actor).to_owned(), 90., p.text))
			.child(column("Skill", skill.0, 160., skill.1))
			.child(column("Tool", tool, 140., p.text))
			.child(
				h_flex()
					.w(px(190.))
					.flex_shrink_0()
					.justify_end()
					.gap_1()
					.children(open)
					.when(skippable, |this| {
						this.child(
							Button::new(SharedString::from(format!("skip-{id}")))
								.ghost()
								.small()
								.label(if restore { "Restore" } else { "Skip" })
								.on_click(
									cx.listener(move |screen, _, window, cx| screen.skip(&id, restore, window, cx)),
								),
						)
					})
					.child(badge(tone, label, cx)),
			)
	}

	fn item_row(&self, item: &Item, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let (icon, about) = match item.kind.as_str() {
			"brief" => (IconName::FileText, "Brief".to_owned()),
			"text" => (IconName::PenLine, text_kind_label(&item.text_kind).to_owned()),
			"timeline" => (IconName::Clapperboard, "Timeline".to_owned()),
			_ => (IconName::Film, format!("Output {}", item.format)),
		};
		let id = item.id.clone();
		let small = |name: &str, label: &'static str| {
			Button::new(SharedString::from(format!("{name}-{id}")))
				.ghost()
				.small()
				.label(label)
		};

		let open = match item.kind.as_str() {
			"text" => {
				let (project, item) = (self.id.clone(), item.id.clone());
				Some(small("open", "Open").on_click(move |_, window, cx| focus::open_text(&project, &item, window, cx)))
			}
			"timeline" => {
				let route = Route::Video(Some(item.timeline_id.clone()));
				Some(small("open", "Open").on_click(move |_, window, cx| navigate(route.clone(), window, cx)))
			}
			"brief" => {
				Some(small("open", "Edit").on_click(cx.listener(|screen, _, window, cx| screen.brief_text(window, cx))))
			}
			"output" if !item.job_id.is_empty() => {
				let (job, name) = (item.job_id.clone(), item.title.clone());
				Some(
					small("save", "Save as\u{2026}").on_click(
						cx.listener(move |_, _, window, cx| items::save_output(job.clone(), &name, window, cx)),
					),
				)
			}
			_ => None,
		};
		let editable = item.kind != "brief";
		let rename = item.clone();
		let trashed = item.id.clone();

		ui::row(cx)
			.child(Icon::new(icon).size_4().text_color(p.muted))
			.child(
				v_flex()
					.flex_1()
					.min_w_0()
					.child(div().truncate().child(item.title.clone()))
					.child(muted(about, cx)),
			)
			.child(h_flex().gap_1().children(open).when(editable, |this| {
				this.child(
					small("rename", "Rename")
						.on_click(cx.listener(move |screen, _, window, cx| screen.rename_item(&rename, window, cx))),
				)
				.child(
					small("trash", "Trash")
						.on_click(cx.listener(move |screen, _, window, cx| screen.trash_item(&trashed, window, cx))),
				)
			}))
	}

	fn items_card(&self, data: &Data, cx: &mut Context<Self>) -> Div {
		let project = &data.project;

		card(cx)
			.child(
				h_flex()
					.justify_between()
					.child(div().font_semibold().child("In this project"))
					.child(
						h_flex()
							.gap_2()
							.child(
								Button::new("add-text")
									.outline()
									.small()
									.icon(IconName::Plus)
									.label("Text")
									.on_click(cx.listener(|screen, _, window, cx| screen.add_text(window, cx))),
							)
							.when(project.kind != "text", |this| {
								this.child(
									Button::new("add-timeline")
										.outline()
										.small()
										.icon(IconName::Plus)
										.label("Timeline")
										.on_click(
											cx.listener(|screen, _, window, cx| screen.add_timeline(None, window, cx)),
										),
								)
							}),
					),
			)
			.when(project.items.is_empty(), |this| {
				this.child(empty(
					IconName::FolderOpen,
					"Nothing in this project yet",
					"Add a text or a timeline, or ask your agent to.",
					cx,
				))
			})
			.children(project.items.iter().map(|item| self.item_row(item, cx)))
	}

	pub(super) fn content(&self, data: &Data, cx: &mut Context<Self>) -> AnyElement {
		let steps: Vec<Div> = data
			.project
			.workflow
			.steps
			.iter()
			.map(|step| self.step_row(&data.project, step, cx))
			.collect();

		v_flex()
			.gap_3()
			.child(self.header(data, cx))
			.child(self.brief_card(data, cx))
			.child(v_flex().gap_2().children(steps))
			.child(self.items_card(data, cx))
			.into_any_element()
	}
}
