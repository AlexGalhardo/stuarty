//! The production trail of one project (design 03): its steps with who, skill and tool, the brief and the items.

mod briefing;
mod items;
#[cfg(test)]
mod live;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::notification::Notification;
use gpui_kit::component::{Icon, Sizable, StyledExt, WindowExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, App, Context, Div, PathPromptOptions, SharedString, Window, div, px};
use serde_json::{Value, json};

use self::items::Kind;
use super::projects::card::kind_icon;
use super::projects::format::{explain, money, plural, short_date};
use super::projects::model::{
	Item, ProjectDetail, Step, actor_label, kind_label, project_detail, step_about, step_state, step_title,
	text_kind_label,
};
use super::projects::{bundle, focus, form, steps};
use crate::api::{ApiError, Client, encode};
use crate::app::navigate;
use crate::load::{self, Load};
use crate::route::Route;
use crate::state;
use crate::theme::palette;
use crate::ui::{self, Tone, badge, card, empty, failure, loading, mono, muted, overline, page};

struct Data {
	project: ProjectDetail,
	brief: String,
}

fn read(client: &Client, id: &str) -> Result<Data, ApiError> {
	let project = project_detail(client, id)?;
	let brief: Value = client.get(&format!("/projects/{}/brief", encode(id)))?;
	let brief = brief
		.get("item_id")
		.and_then(Value::as_str)
		.filter(|item| !item.is_empty())
		.and_then(|_| brief.get("text"))
		.and_then(Value::as_str)
		.unwrap_or_default()
		.to_owned();

	Ok(Data { project, brief })
}

/// `Audience: solo creators · Platform: Reels` from the headings of a brief; the first lines of a free one.
fn summary(brief: &str) -> String {
	let mut parts: Vec<(String, String)> = Vec::new();

	for line in brief.lines().map(str::trim).filter(|l| !l.is_empty()) {
		if let Some(heading) = line.strip_prefix("## ") {
			parts.push((heading.to_owned(), String::new()));
		} else if let Some((_, body)) = parts.last_mut()
			&& !line.starts_with('#')
		{
			if !body.is_empty() {
				body.push(' ');
			}

			body.push_str(line);
		}
	}

	let joined = parts
		.iter()
		.filter(|(_, body)| !body.is_empty())
		.map(|(heading, body)| format!("{heading}: {body}"))
		.collect::<Vec<_>>()
		.join(" \u{b7} ");

	let text = if joined.is_empty() {
		brief
			.lines()
			.map(|l| l.trim_start_matches('#').trim())
			.filter(|l| !l.is_empty())
			.collect::<Vec<_>>()
			.join(" ")
	} else {
		joined
	};

	if text.chars().count() > 320 {
		format!("{}\u{2026}", text.chars().take(320).collect::<String>())
	} else {
		text
	}
}

pub struct ProjectScreen {
	id: String,
	data: Load<Data>,
}

impl ProjectScreen {
	pub fn new(id: String, window: &mut Window, cx: &mut Context<Self>) -> Self {
		let mut screen = Self {
			id,
			data: Load::Loading,
		};
		screen.reload(cx);

		// An agent may move the project while its chat is open beside it.
		cx.observe_window_activation(window, |screen, window, cx| {
			if window.is_window_active() {
				screen.reload(cx);
			}
		})
		.detach();

		screen
	}

	fn reload(&mut self, cx: &mut Context<Self>) {
		let id = self.id.clone();

		load::call(
			cx,
			move |client| read(client, &id),
			|screen, result, cx| {
				screen.data = result.into();

				let next = screen
					.data
					.ready()
					.and_then(|d| d.project.workflow.current_step())
					.map(|step| format!("{} step", step_title(&step.id)).into());
				state::set_next_step(cx, next);
			},
		);
	}

	/// Reloads from a dialog, which may outlive this screen.
	fn refresher(cx: &mut Context<Self>) -> impl Fn(&mut App) + use<> {
		let screen = cx.entity().downgrade();

		move |cx| {
			// Nothing to refresh when the person already left the screen.
			let _ = screen.update(cx, |screen, cx| screen.reload(cx));
		}
	}

	fn change(&mut self, path: String, body: Value, window: &mut Window, cx: &mut Context<Self>) {
		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>(&path, &body),
			|screen, result, window, cx| {
				if let Err(error) = result {
					window.push_notification(Notification::error(explain(&error)), cx);
				}

				screen.reload(cx);
			},
		);
	}

	fn skip(&mut self, step: &str, restore: bool, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/projects/{}/steps/{}/skip", encode(&self.id), encode(step));
		self.change(path, json!({"restore": restore}), window, cx);
	}

	fn trash_item(&mut self, item: &str, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/projects/{}/items/{}/trash", encode(&self.id), encode(item));
		self.change(path, json!({}), window, cx);
	}

	fn duplicate(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/projects/{}/duplicate", encode(&self.id));

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>(&path, &json!({})),
			|_, result, window, cx| match result {
				Ok(copy) => {
					if let Some(id) = copy.get("project_id").and_then(Value::as_str) {
						navigate(Route::Project(id.to_owned()), window, cx);
					}
				}
				Err(error) => window.push_notification(Notification::error(explain(&error)), cx),
			},
		);
	}

	fn trash(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/projects/{}/trash", encode(&self.id));

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>(&path, &json!({})),
			|_, result, window, cx| match result {
				Ok(_) => {
					window.push_notification(Notification::success("Moved to the trash."), cx);
					navigate(Route::Projects, window, cx);
				}
				Err(error) => window.push_notification(Notification::error(explain(&error)), cx),
			},
		);
	}

	fn add_text(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let project = self.id.clone();
		let opened = project.clone();

		items::open(
			project,
			Kind::Text,
			String::new(),
			None,
			window,
			cx,
			move |answer, window, cx| {
				if let Some(item) = answer.pointer("/item/id").and_then(Value::as_str) {
					focus::open_text(&opened, item, window, cx);
				}
			},
		);
	}

	fn add_timeline(&mut self, note: Option<&'static str>, window: &mut Window, cx: &mut Context<Self>) {
		let refresh = Self::refresher(cx);

		items::open(
			self.id.clone(),
			Kind::Timeline,
			"Main timeline".to_owned(),
			note,
			window,
			cx,
			move |_, _, cx| refresh(cx),
		);
	}

	fn rename_item(&mut self, item: &Item, window: &mut Window, cx: &mut Context<Self>) {
		let refresh = Self::refresher(cx);
		let kind = Kind::Rename { item: item.id.clone() };

		items::open(
			self.id.clone(),
			kind,
			item.title.clone(),
			None,
			window,
			cx,
			move |_, _, cx| refresh(cx),
		);
	}

	/// Media goes on a timeline, so a project without one gets it first.
	fn add_media(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let has_timeline = self
			.data
			.ready()
			.is_some_and(|d| d.project.items.iter().any(|i| i.kind == "timeline"));

		if !has_timeline {
			self.add_timeline(
				Some("Media goes on a timeline. Add one first, then add the files."),
				window,
				cx,
			);
			return;
		}

		let chosen = cx.prompt_for_paths(PathPromptOptions {
			files: true,
			directories: false,
			multiple: true,
			prompt: Some("Add".into()),
		});

		cx.spawn_in(window, async move |screen, cx| {
			// Cancelling the file window is not an error.
			let Ok(Ok(Some(paths))) = chosen.await else { return };
			let files: Vec<String> = paths.iter().map(|p| p.display().to_string()).collect();

			// The screen may be gone by the time the file window closes.
			let _ = screen.update_in(cx, |screen, window, cx| screen.import(files, window, cx));
		})
		.detach();
	}

	fn import(&mut self, paths: Vec<String>, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/projects/{}/media", encode(&self.id));
		let files: Vec<Value> = paths.iter().map(|p| json!({"path": p})).collect();
		let body = json!({"files": files, "wait_ms": 20_000});

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>(&path, &body),
			|screen, result, window, cx| {
				match result {
					Ok(answer) => {
						let failed = answer.get("failed").and_then(Value::as_u64).unwrap_or(0);
						let total = answer.get("assets").and_then(Value::as_array).map_or(0, Vec::len);
						let note = if failed > 0 {
							Notification::warning(format!("{failed} of {total} file(s) could not be added."))
						} else {
							Notification::success(format!("{total} file(s) added to the project."))
						};
						window.push_notification(note, cx);
					}
					Err(error) => window.push_notification(Notification::error(explain(&error)), cx),
				}

				screen.reload(cx);
			},
		);
	}

	fn edit_details(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(data) = self.data.ready() else { return };
		let refresh = Self::refresher(cx);
		let project = data.project.clone();

		form::open_edit(&project, window, cx, move |_, _, cx| refresh(cx));
	}

	fn guided_briefing(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let refresh = Self::refresher(cx);

		briefing::open_guided(self.id.clone(), window, cx, move |_, cx| refresh(cx));
	}

	fn brief_text(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let current = self.data.ready().map(|d| d.brief.clone()).unwrap_or_default();
		let refresh = Self::refresher(cx);

		briefing::open_text(self.id.clone(), current, window, cx, move |_, cx| refresh(cx));
	}

	/// The action of a step, wherever it is done.
	fn go(&mut self, step: &str, window: &mut Window, cx: &mut Context<Self>) {
		let Some(data) = self.data.ready() else { return };

		match step {
			"briefing" => self.guided_briefing(window, cx),
			_ if steps::leads_elsewhere(step, &data.project) => steps::open(step, &data.project, window, cx),
			"script" | "writing" | "review" | "choice" => self.add_text(window, cx),
			_ => self.add_timeline(None, window, cx),
		}
	}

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

	fn content(&self, data: &Data, cx: &mut Context<Self>) -> AnyElement {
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

impl Render for ProjectScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let body = match &self.data {
			Load::Loading => loading(cx).into_any_element(),
			Load::Failed(error) => failure(error, cx.listener(|screen, _, _, cx| screen.reload(cx)), cx),
			Load::Ready(data) => self.content(data, cx),
		};

		page("project").child(body)
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn summarises_a_guided_and_a_free_brief() {
		let guided = "# Brief\n\n## Audience\n\nSolo creators\n\n## Tone\n\ndirect,\npractical\n";
		assert_eq!(
			summary(guided),
			"Audience: Solo creators \u{b7} Tone: direct, practical"
		);
		assert_eq!(summary("# Plan\n\nMake a video."), "Plan Make a video.");
		assert!(summary(&"long ".repeat(200)).ends_with('\u{2026}'));
	}
}
