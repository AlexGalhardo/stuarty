//! The trash: projects that can come back, and emptying it for good.

use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::{Disableable, Sizable, StyledExt, h_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Div, SharedString, Window, div};
use serde::Deserialize;
use serde_json::{Value, json};

use super::SettingsScreen;
use super::system::size;
use crate::api::encode;
use crate::load::{self, Load};
use crate::screens::approvals::common::{confirm, done, failed};
use crate::ui::{card, failure, loading, muted, row};

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Trashed {
	pub id: String,
	pub project_id: String,
	pub name: String,
}

impl Trashed {
	fn id(&self) -> &str {
		if self.id.is_empty() { &self.project_id } else { &self.id }
	}
}

#[derive(Deserialize)]
struct Listed {
	#[serde(default)]
	projects: Vec<Trashed>,
}

#[derive(Debug, Default)]
pub struct Trash {
	pub list: Load<Vec<Trashed>>,
	pub busy: bool,
}

impl SettingsScreen {
	pub(super) fn reload_trash(&self, cx: &mut Context<Self>) {
		load::call(
			cx,
			|client| client.get::<Listed>("/projects?state=trashed"),
			|screen, result, _| screen.trash.list = Load::from(result.map(|found| found.projects)),
		);
	}

	pub(super) fn restore(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/projects/{}/restore", encode(id));

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>(&path, &json!({})),
			|screen, result, window, cx| {
				match result {
					Ok(_) => done(window, cx, "Project restored."),
					Err(error) => failed(window, cx, &error),
				}

				screen.reload_trash(cx);
			},
		);
	}

	pub(super) fn empty_trash(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		#[derive(Deserialize)]
		struct Emptied {
			#[serde(default)]
			projects: u64,
			#[serde(default)]
			assets: u64,
			#[serde(default)]
			bytes_freed: u64,
		}

		self.trash.busy = true;
		cx.notify();

		load::call_in(
			window,
			cx,
			|client| client.post::<Emptied>("/trash/empty", &json!({})),
			|screen, result, window, cx| {
				screen.trash.busy = false;

				match result {
					Ok(emptied) => done(
						window,
						cx,
						format!(
							"Deleted {} project(s) and {} file(s), {} freed.",
							emptied.projects,
							emptied.assets,
							size(emptied.bytes_freed)
						),
					),
					Err(error) => failed(window, cx, &error),
				}

				screen.reload_trash(cx);
			},
		);
	}

	pub(super) fn trash_cards(&self, cx: &mut Context<Self>) -> Vec<Div> {
		let list = card(cx).child(div().font_semibold().child("Projects in the trash"));
		let list = match &self.trash.list {
			Load::Loading => list.child(loading(cx)),
			Load::Failed(error) => list.child(failure(
				error,
				cx.listener(|screen, _, _, cx| screen.reload_trash(cx)),
				cx,
			)),
			Load::Ready(projects) if projects.is_empty() => list.child(muted("No project in the trash.", cx)),
			Load::Ready(projects) => projects.iter().fold(list, |list, project| {
				let id = project.id().to_owned();

				list.child(
					row(cx).justify_between().child(project.name.clone()).child(
						Button::new(SharedString::from(format!("restore-{}", project.id())))
							.xsmall()
							.outline()
							.label("Restore")
							.on_click(cx.listener(move |screen, _, window, cx| screen.restore(&id, window, cx))),
					),
				)
			}),
		};
		let empty = card(cx)
			.child(div().font_semibold().child("Empty the trash"))
			.child(muted(
				"Deletes trashed projects and files for good, to free the space they take.",
				cx,
			))
			.child(
				h_flex().justify_end().child(
					Button::new("trash-empty")
						.small()
						.outline()
						.danger()
						.label("Empty trash")
						.loading(self.trash.busy)
						.disabled(self.trash.busy)
						.on_click(cx.listener(|_, _, window, cx| {
							confirm(
								window,
								cx,
								"Empty the trash?",
								"Everything in it is deleted for good. This cannot be undone.",
								"Delete for good",
								|screen: &mut Self, window, cx| screen.empty_trash(window, cx),
							);
						})),
				),
			);

		vec![list, empty]
	}
}
