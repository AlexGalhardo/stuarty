//! A new text: its title, its kind and the project it belongs to.

use std::rc::Rc;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::Button;
use gpui_kit::component::input::{Input, InputState};
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::tab::{Tab, TabBar};
use gpui_kit::component::{WindowExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, Context, Entity, Window, div, px};
use serde_json::{Value, json};

use crate::api::encode;
use crate::app::navigate;
use crate::load::{self, Load};
use crate::route::Route;
use crate::screens::projects::dialog::{self, Submit};
use crate::screens::projects::format::explain;
use crate::screens::projects::model::{ProjectSummary, list_projects};
use crate::theme::palette;
use crate::ui::{field, loading, muted};

const KINDS: [(&str, &str); 4] = [
	("script", "Script"),
	("post", "Blog post"),
	("caption", "Caption"),
	("copy", "Copy"),
];

type Created = Rc<dyn Fn(&str, &str, &mut Window, &mut App)>;

struct NewText {
	title: Entity<InputState>,
	kind: usize,
	projects: Load<Vec<ProjectSummary>>,
	project: usize,
	error: Option<String>,
	busy: bool,
	created: Created,
}

/// Opens the dialog; `created` receives the project and the item.
pub fn open(window: &mut Window, cx: &mut App, created: impl Fn(&str, &str, &mut Window, &mut App) + 'static) {
	let view = cx.new(|cx| {
		load::call(
			cx,
			|client| list_projects(client, "active"),
			|view: &mut NewText, result, _| view.projects = result.into(),
		);

		NewText {
			title: cx.new(|cx| InputState::new(window, cx).placeholder("Title")),
			kind: 0,
			projects: Load::Loading,
			project: 0,
			error: None,
			busy: false,
			created: Rc::new(created),
		}
	});

	dialog::open(window, cx, "New text", 520., view);
}

impl NewText {
	fn chosen(&self) -> Option<&ProjectSummary> {
		self.projects.ready()?.get(self.project)
	}
}

impl Submit for NewText {
	fn submit(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(project) = self.chosen().map(|p| p.id.clone()) else {
			return;
		};

		if self.busy {
			return;
		}

		self.busy = true;
		self.error = None;

		let kind = KINDS.get(self.kind).map_or("copy", |(kind, _)| kind);
		let body = json!({"title": self.title.read(cx).value().trim(), "text_kind": kind});
		let path = format!("/projects/{}/texts", encode(&project));

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>(&path, &body),
			move |view, result, window, cx| {
				view.busy = false;

				match result {
					Ok(answer) => {
						window.close_dialog(cx);

						if let Some(item) = answer.pointer("/item/id").and_then(Value::as_str) {
							(view.created)(&project, item, window, cx);
						}
					}
					Err(error) => view.error = Some(explain(&error)),
				}
			},
		);
		cx.notify();
	}
}

impl Render for NewText {
	fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let p = palette(cx);
		let kinds = TabBar::new("new-text-kind")
			.segmented()
			.selected_index(self.kind)
			.children(KINDS.map(|(_, label)| Tab::new().label(label)))
			.on_click(cx.listener(|view, index: &usize, _, cx| {
				view.kind = *index;
				cx.notify();
			}));

		let fields = dialog::body(window)
			.child(field("Title", Input::new(&self.title), cx))
			.child(field("Kind of text", h_flex().child(kinds), cx));
		let (fields, can_add) = match &self.projects {
			Load::Loading => (fields.child(loading(cx)), false),
			Load::Failed(error) => (fields.child(div().text_color(p.danger).child(explain(error))), false),
			Load::Ready(projects) if projects.is_empty() => (
				fields
					.child(muted("A text belongs to a project. Create one first.", cx))
					.child(
						h_flex().child(
							Button::new("to-projects")
								.outline()
								.label("Open Projects")
								.on_click(|_, window, cx| navigate(Route::Projects, window, cx)),
						),
					),
				false,
			),
			Load::Ready(projects) => {
				let names: Vec<String> = projects.iter().map(|p| p.name.clone()).collect();
				let chosen = self.chosen().map(|p| p.name.clone()).unwrap_or_default();
				let view = cx.entity().downgrade();
				let picker = Button::new("new-text-project")
					.outline()
					.icon(IconName::Folder)
					.label(chosen)
					.dropdown_menu(move |mut menu, _, _| {
						for (index, name) in names.iter().enumerate() {
							let view = view.clone();

							menu = menu.item(PopupMenuItem::new(name.clone()).on_click(move |_, _, cx| {
								// The dialog may have been closed with its menu open.
								let _ = view.update(cx, |view, cx| {
									view.project = index;
									cx.notify();
								});
							}));
						}

						menu.scrollable(true).max_h(px(280.))
					});

				(fields.child(field("Project", h_flex().child(picker), cx)), true)
			}
		};

		let submit = can_add.then(|| (dialog::submit_button("Create text", cx), self.busy));
		let error = self.error.clone().map(|text| {
			div()
				.text_size(px(12.))
				.text_color(p.danger)
				.child(text)
				.into_any_element()
		});

		v_flex().gap_2().child(fields).child(dialog::footer(submit, error))
	}
}
