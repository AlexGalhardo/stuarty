//! The production trail of one project (design 03): its steps with who, skill and tool, the brief and the items.

mod briefing;
mod items;
#[cfg(test)]
mod live;
mod view;

use gpui_kit::component::WindowExt;
use gpui_kit::component::notification::Notification;
use gpui_kit::prelude::*;
use gpui_kit::{App, Context, PathPromptOptions, Window};
use serde_json::{Value, json};

use self::items::Kind;
use super::projects::format::explain;
use super::projects::model::{Item, ProjectDetail, project_detail, step_title};
use super::projects::{focus, form, steps};
use crate::api::{ApiError, Client, encode};
use crate::app::navigate;
use crate::load::{self, Load};
use crate::route::Route;
use crate::state;
use crate::ui::{failure, loading, page};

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
