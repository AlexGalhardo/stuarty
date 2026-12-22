//! Projects and templates (design 02).

// Removed once every screen that reads these modules is in.
#![allow(dead_code)]

// Read by the other content screens, which live beside this one.
pub(super) mod bundle;
pub(super) mod card;
pub(super) mod dialog;
pub(super) mod focus;
pub(super) mod form;
pub(super) mod format;
pub(super) mod generate;
pub(super) mod model;
pub(super) mod steps;
pub(super) mod templates;
pub(super) mod thumbs;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{Input, InputEvent, InputState};
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::notification::Notification;
use gpui_kit::component::tab::{Tab, TabBar};
use gpui_kit::component::{Icon, Sizable, StyledExt, WindowExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, App, Context, Div, Entity, SharedString, Window, div, px};
use serde_json::{Value, json};

use self::format::{explain, now_seconds};
use self::model::{ProjectSummary, kind_label, list_projects};
use self::templates::{Template, aspect, list_templates};
use self::thumbs::Thumbs;
use crate::api::{ApiError, Client, encode};
use crate::app::navigate;
use crate::load::{self, Load};
use crate::route::Route;
use crate::theme::palette;
use crate::ui::{Tone, badge, card as panel, empty, failure, loading, muted, page, page_header};
use crate::{state, ui};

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

	fn project_card(&self, project: &ProjectSummary, now: i64, cx: &mut Context<Self>) -> Div {
		let id = project.id.clone();
		let (label, route) = match project.kind.as_str() {
			"video" if !project.timeline_id.is_empty() => {
				("Open Editor", Route::Video(Some(project.timeline_id.clone())))
			}
			"image" => ("Edit Image", Route::Image(None)),
			"text" => ("Write", Route::Writing),
			_ => ("Continue", Route::Project(id.clone())),
		};
		let button = |name: &str| Button::new(SharedString::from(format!("{name}-{id}"))).small();
		let trail = Route::Project(id.clone());
		let text = project
			.text_summary
			.as_ref()
			.filter(|_| project.kind == "text")
			.map(|text| (id.clone(), text.item_id.clone()));
		let (export_id, export_name) = (id.clone(), project.name.clone());
		let (menu_id, screen) = (id.clone(), cx.entity().downgrade());

		panel(cx)
			.min_w_0()
			.child(card::cover(project, self.thumbs.get(&project.id), cx))
			.child(card::title_block(project, now, cx))
			.child(
				h_flex()
					.gap_2()
					.justify_between()
					.child(
						h_flex()
							.gap_2()
							.child(
								button("open")
									.primary()
									.label(label)
									.on_click(move |_, window, cx| match &text {
										Some((project, item)) => focus::open_text(project, item, window, cx),
										None => navigate(route.clone(), window, cx),
									}),
							)
							.child(
								button("trail")
									.outline()
									.label("Trail")
									.on_click(move |_, window, cx| navigate(trail.clone(), window, cx)),
							),
					)
					.child(
						h_flex()
							.gap_1()
							.child(
								button("export")
									.ghost()
									.icon(IconName::Download)
									.label("Export")
									.on_click(cx.listener(move |_, _, window, cx| {
										bundle::export(export_id.clone(), &export_name, window, cx)
									})),
							)
							.child(
								button("more")
									.ghost()
									.icon(IconName::Ellipsis)
									.dropdown_menu(move |menu, _, _| {
										let item =
											|label, act: fn(&mut Self, &str, &mut Window, &mut Context<Self>)| {
												let (id, screen) = (menu_id.clone(), screen.clone());

												PopupMenuItem::new(label).on_click(move |_, window, cx| {
													// The screen may be gone while its menu is still open.
													let _ =
														screen.update(cx, |screen, cx| act(screen, &id, window, cx));
												})
											};

										menu.item(item("Duplicate", Self::duplicate))
											.item(item("Move to trash", Self::trash))
									}),
							),
					),
			)
	}

	fn start_tile(cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let choice = |kind: &'static str, label: &'static str, icon: IconName| {
			Button::new(label)
				.small()
				.outline()
				.icon(icon)
				.label(label)
				.on_click(move |_, window, cx| Self::new_project(kind, window, cx))
		};

		panel(cx)
			.bg(p.sunken)
			.border_color(p.border_strong)
			.child(ui::icon_tile(IconName::Plus, Tone::Accent, cx))
			.child(div().font_semibold().child("Start a new production"))
			.child(muted(
				"Pick video, image or text, or decide later. A description and a goal tell your agent the audience and \
				 the aim.",
				cx,
			))
			.child(
				h_flex()
					.gap_2()
					.flex_wrap()
					.child(choice("video", "Video", IconName::Clapperboard))
					.child(choice("image", "Image", IconName::Image))
					.child(choice("text", "Text", IconName::PenLine))
					.child(choice("undecided", "Decide later", IconName::CircleDashed)),
			)
	}

	fn starter_templates(templates: &[Template], cx: &mut Context<Self>) -> Div {
		let p = palette(cx);

		panel(cx)
			.child(
				h_flex()
					.justify_between()
					.child(div().font_semibold().child("Starter templates"))
					.child(badge(Tone::Neutral, format!("{} local", templates.len()), cx)),
			)
			.children(templates.iter().take(4).map(|template| {
				let wanted = template.clone();

				ui::row(cx)
					.id(SharedString::from(format!("starter-{}", template.template_id)))
					.cursor_pointer()
					.hover(|style| style.bg(p.hover))
					.justify_between()
					.child(
						h_flex()
							.gap_2()
							.min_w_0()
							.child(Icon::new(IconName::Clapperboard).size_4().text_color(p.accent_text))
							.child(div().truncate().child(template.name.clone())),
					)
					.child(ui::mono(aspect(template.width, template.height)).text_color(p.muted))
					.on_click(move |_, window, cx| Self::use_template(wanted.clone(), window, cx))
			}))
	}

	fn grid() -> Div {
		div().grid().grid_cols(3).gap(px(16.)).items_start()
	}

	fn projects_grid(&self, data: &Data, cx: &mut Context<Self>) -> AnyElement {
		let kind = KINDS.get(self.kind).copied().unwrap_or_default();
		let query = self.search.read(cx).value().to_string();
		let now = now_seconds();
		let cards: Vec<Div> = data
			.projects
			.iter()
			.filter(|p| matches(p, kind, &query))
			.map(|project| self.project_card(project, now, cx))
			.collect();
		let none = cards.is_empty() && !data.projects.is_empty();

		v_flex()
			.gap_4()
			.when(none, |this| {
				this.child(empty(
					IconName::Search,
					"No project matches",
					"Change the filter or the text you searched for.",
					cx,
				))
			})
			.child(
				Self::grid()
					.children(cards)
					.child(Self::start_tile(cx))
					.child(Self::starter_templates(&data.templates, cx)),
			)
			.into_any_element()
	}

	fn templates_grid(templates: &[Template], cx: &mut Context<Self>) -> AnyElement {
		if templates.is_empty() {
			return empty(
				IconName::LayoutTemplate,
				"No templates",
				"Save a project as a template from the command line or an agent.",
				cx,
			)
			.into_any_element();
		}

		Self::grid()
			.children(templates.iter().map(|template| {
				let wanted = template.clone();

				panel(cx)
					.child(
						h_flex()
							.justify_between()
							.child(div().min_w_0().truncate().font_semibold().child(template.name.clone()))
							.child(badge(
								Tone::Neutral,
								format!(
									"{} \u{b7} {}",
									aspect(template.width, template.height),
									format::clock(template.duration.seconds)
								),
								cx,
							)),
					)
					.child(muted(template.description.clone(), cx).h(px(54.)).overflow_hidden())
					.child(muted(format::plural(template.slots.len(), "slot"), cx))
					.child(
						h_flex().child(
							Button::new(SharedString::from(format!("use-{}", template.template_id)))
								.small()
								.primary()
								.label("Use template")
								.on_click(move |_, window, cx| Self::use_template(wanted.clone(), window, cx)),
						),
					)
			}))
			.into_any_element()
	}

	fn trash_grid(&self, trash: &[ProjectSummary], cx: &mut Context<Self>) -> AnyElement {
		if trash.is_empty() {
			return empty(
				IconName::Trash,
				"The trash is empty",
				"Projects moved here can be restored.",
				cx,
			)
			.into_any_element();
		}

		let now = now_seconds();

		Self::grid()
			.children(trash.iter().map(|project| {
				let id = project.id.clone();

				panel(cx).child(card::title_block(project, now, cx)).child(
					h_flex().child(
						Button::new(SharedString::from(format!("restore-{id}")))
							.small()
							.outline()
							.icon(IconName::Undo2)
							.label("Restore")
							.on_click(cx.listener(move |screen, _, window, cx| screen.restore(&id, window, cx))),
					),
				)
			}))
			.into_any_element()
	}

	fn filters(&self, data: &Data, cx: &mut Context<Self>) -> Div {
		let views = [
			format!("Your projects ({})", data.projects.len()),
			format!("Templates ({})", data.templates.len()),
			format!("Trash ({})", data.trash.len()),
		];
		let selected = VIEWS.iter().position(|v| *v == self.view).unwrap_or(0);
		let kinds = KINDS.map(|kind| match kind {
			"" => "All",
			kind => kind_label(kind),
		});

		h_flex()
			.gap_2()
			.justify_between()
			.child(
				h_flex()
					.gap_2()
					.child(
						TabBar::new("projects-view")
							.segmented()
							.selected_index(selected)
							.children(views.map(|label| Tab::new().label(label)))
							.on_click(cx.listener(|screen, index: &usize, _, cx| {
								screen.view = VIEWS.get(*index).copied().unwrap_or(View::Projects);
								cx.notify();
							})),
					)
					.when(self.view == View::Projects, |this| {
						this.child(
							TabBar::new("projects-kind")
								.segmented()
								.selected_index(self.kind)
								.children(kinds.map(|label| Tab::new().label(label)))
								.on_click(cx.listener(|screen, index: &usize, _, cx| {
									screen.kind = *index;
									cx.notify();
								})),
						)
					}),
			)
			.when(self.view == View::Projects, |this| {
				this.child(
					div()
						.w(px(260.))
						.child(Input::new(&self.search).prefix(Icon::new(IconName::Search).size_3())),
				)
			})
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
