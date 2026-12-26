//! The cards, the filters and the three lists of the projects screen.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::Input;
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::tab::{Tab, TabBar};
use gpui_kit::component::{Icon, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, Context, Div, SharedString, Window, div, px};

use super::model::{ProjectSummary, kind_label};
use super::templates::{Template, aspect};
use super::{Data, KINDS, ProjectsScreen, VIEWS, View, bundle, card, focus, matches};
use crate::app::navigate;
use crate::format::{self, now_seconds};
use crate::route::Route;
use crate::theme::palette;
use crate::ui::Named as _;
use crate::ui::{self, Tone, badge, card as panel, empty, muted};

impl ProjectsScreen {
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
									.tooltip("More actions")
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
					.named(template.name.clone())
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

	pub(super) fn projects_grid(&self, data: &Data, cx: &mut Context<Self>) -> AnyElement {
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

	pub(super) fn templates_grid(templates: &[Template], cx: &mut Context<Self>) -> AnyElement {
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

	pub(super) fn trash_grid(&self, trash: &[ProjectSummary], cx: &mut Context<Self>) -> AnyElement {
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

	pub(super) fn filters(&self, data: &Data, cx: &mut Context<Self>) -> Div {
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
