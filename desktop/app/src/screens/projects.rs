//! Projects and templates (design 02).

// Read by the other content screens, which live beside this one.
pub(super) mod bundle;
pub(super) mod card;
pub(super) mod dialog;
pub(super) mod focus;
pub(super) mod form;
pub(super) mod format;
pub(super) mod generate;
mod grid;
pub(super) mod model;
pub(super) mod steps;
pub(super) mod templates;
pub(super) mod thumbs;

#[cfg(test)]
mod live;
#[cfg(test)]
pub(super) mod testkit;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{InputEvent, InputState};
use gpui_kit::component::notification::Notification;
use gpui_kit::component::{WindowExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, Context, Entity, Window};
use serde_json::{Value, json};

use self::format::explain;
use self::model::{ProjectSummary, list_projects};
use self::templates::{Template, list_templates};
use self::thumbs::Thumbs;
use crate::api::{ApiError, Client, encode};
use crate::app::navigate;
use crate::load::{self, Load};
use crate::route::Route;
use crate::state;
use crate::ui::{failure, loading, page, page_header};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum View {
	Projects,
	Templates,
	Trash,
}

const VIEWS: [View; 3] = [View::Projects, View::Templates, View::Trash];
/// `""` is every kind.
const KINDS: [&str; 5] = ["", "video", "image", "text", "undecided"];

struct Data {
	projects: Vec<ProjectSummary>,
	trash: Vec<ProjectSummary>,
	templates: Vec<Template>,
}

pub struct ProjectsScreen {
	data: Load<Data>,
	view: View,
	kind: usize,
	search: Entity<InputState>,
	thumbs: Thumbs,
}

/// The frame shown on the card of a video project.
pub fn frame_bytes(client: &Client, project: &ProjectSummary) -> Result<Vec<u8>, ApiError> {
	let at = if project.duration.seconds > 1. { "1s" } else { "0f" };
	let answer: Value = client.get(&format!("/projects/{}/frame?at={at}&width=360", encode(&project.id)))?;

	answer
		.get("image_base64")
		.and_then(Value::as_str)
		.and_then(thumbs::decode_base64)
		.ok_or_else(|| ApiError::Decode("the frame answer has no image".to_owned()))
}

fn matches(project: &ProjectSummary, kind: &str, query: &str) -> bool {
	(kind.is_empty() || project.kind == kind) && project.name.to_lowercase().contains(&query.to_lowercase())
}

impl ProjectsScreen {
	pub fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
		let search = cx.new(|cx| InputState::new(window, cx).placeholder("Filter projects by name\u{2026}"));

		cx.subscribe(&search, |_, _, event: &InputEvent, cx| {
			if matches!(event, InputEvent::Change) {
				cx.notify();
			}
		})
		.detach();

		let mut screen = Self {
			data: Load::Loading,
			view: View::Projects,
			kind: 0,
			search,
			thumbs: Thumbs::default(),
		};
		screen.reload(cx);
		screen
	}

	pub fn release_resources(&mut self, window: &mut Window, cx: &mut App) {
		self.thumbs.clear(window, cx);
	}

	fn reload(&mut self, cx: &mut Context<Self>) {
		load::call(
			cx,
			|client| {
				Ok(Data {
					projects: list_projects(client, "active")?,
					trash: list_projects(client, "trashed")?,
					templates: list_templates(client)?,
				})
			},
			|screen, result, cx| {
				screen.data = result.into();
				screen.load_frames(cx);

				let next = match &screen.data {
					Load::Ready(data) if data.projects.is_empty() => Some("Start a project"),
					_ => None,
				};
				state::set_next_step(cx, next.map(Into::into));
			},
		);
	}

	fn load_frames(&mut self, cx: &mut Context<Self>) {
		let Load::Ready(data) = &self.data else { return };

		// An empty timeline renders black, which says less than the placeholder.
		for project in data
			.projects
			.iter()
			.filter(|p| p.timelines > 0 && p.duration.seconds > 0.)
		{
			let wanted = project.clone();

			self.thumbs.request(
				project.id.clone(),
				cx,
				move |client| frame_bytes(client, &wanted),
				|screen| &mut screen.thumbs,
			);
		}
	}

	/// Sends a change to the server and reads the lists again.
	fn change(&mut self, path: String, body: Value, done: &'static str, window: &mut Window, cx: &mut Context<Self>) {
		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>(&path, &body),
			move |screen, result, window, cx| {
				match result {
					Ok(_) => window.push_notification(Notification::success(done), cx),
					Err(error) => window.push_notification(Notification::error(explain(&error)), cx),
				}

				screen.reload(cx);
			},
		);
	}

	fn trash(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/projects/{}/trash", encode(id));
		self.change(path, json!({}), "Moved to the trash.", window, cx);
	}

	fn restore(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/projects/{}/restore", encode(id));
		self.change(path, json!({}), "Project restored.", window, cx);
	}

	fn duplicate(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/projects/{}/duplicate", encode(id));
		self.change(path, json!({}), "Project duplicated.", window, cx);
	}

	fn new_project(kind: &str, window: &mut Window, cx: &mut App) {
		form::open_new(kind, window, cx, |id, window, cx| {
			navigate(Route::Project(id.to_owned()), window, cx)
		});
	}

	fn use_template(template: Template, window: &mut Window, cx: &mut App) {
		templates::open_instantiate(template, window, cx, |id, window, cx| {
			navigate(Route::Project(id.to_owned()), window, cx)
		});
	}
}

impl Render for ProjectsScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let actions = h_flex()
			.gap_2()
			.child(
				Button::new("import-bundle")
					.outline()
					.icon(IconName::Upload)
					.label("Import bundle")
					.on_click(cx.listener(|_, _, window, cx| {
						bundle::import(window, cx, |screen: &mut Self, _, _, cx| screen.reload(cx))
					})),
			)
			.child(
				Button::new("new-project")
					.primary()
					.icon(IconName::Plus)
					.label("New project")
					.on_click(|_, window, cx| Self::new_project("video", window, cx)),
			);
		let header = page_header(
			"Projects",
			"Every production keeps its brief, scripts, media, edits and exports together.",
			actions,
			cx,
		);
		let body = match &self.data {
			Load::Loading => loading(cx).into_any_element(),
			Load::Failed(error) => failure(error, cx.listener(|screen, _, _, cx| screen.reload(cx)), cx),
			Load::Ready(data) => {
				let content = match self.view {
					View::Projects => self.projects_grid(data, cx),
					View::Templates => Self::templates_grid(&data.templates, cx),
					View::Trash => self.trash_grid(&data.trash, cx),
				};

				v_flex()
					.gap_4()
					.child(self.filters(data, cx))
					.child(content)
					.into_any_element()
			}
		};

		page("projects").child(header).child(body)
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn filters_by_kind_and_name() {
		let project = ProjectSummary {
			name: "Reels Filming".to_owned(),
			kind: "video".to_owned(),
			..ProjectSummary::default()
		};

		assert!(matches(&project, "", "film"));
		assert!(matches(&project, "video", ""));
		assert!(!matches(&project, "text", ""));
		assert!(!matches(&project, "", "podcast"));
	}
}
