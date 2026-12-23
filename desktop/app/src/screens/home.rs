//! The first screen (design 01): where the current production stands, the studio and what waits for the person.

mod data;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::{Icon, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, App, Context, Div, SharedString, Stateful, Window, div, px};
use serde_json::Value;

use self::data::{Data, Tools, read, tools_of};
use super::projects::format::{money, plural};
use super::projects::model::{ProjectDetail, ProjectSummary, kind_label, step_title, trail_steps};
use super::projects::{card::kind_icon, form, steps};
use crate::app::navigate;
use crate::load::{self, Load};
use crate::route::Route;
use crate::state;
use crate::theme::palette;
use crate::ui::Named as _;
use crate::ui::{Tone, badge, card, empty, failure, icon_tile, loading, mono, muted, page, row, section_title, trail};

pub struct HomeScreen {
	data: Load<Data>,
}

impl HomeScreen {
	pub fn new(_window: &mut Window, cx: &mut Context<Self>) -> Self {
		let mut screen = Self { data: Load::Loading };
		screen.reload(cx);

		if cx.try_global::<Tools>().is_none() {
			load::call(
				cx,
				|client| client.get::<Value>("/system?full=true"),
				// The chips are extra: without the report the line stays without them.
				|_, result, cx| {
					if let Ok(report) = result {
						cx.set_global(tools_of(&report));
					}
				},
			);
		}

		screen
	}

	fn reload(&mut self, cx: &mut Context<Self>) {
		load::call(cx, read, |screen, result, cx| {
			screen.data = result.into();

			let next = screen.data.ready().and_then(|data| {
				let current = data.current.as_ref()?.workflow.current_step()?;

				Some(format!("{} step", step_title(&current.id)).into())
			});
			state::set_next_step(cx, next);
		});
	}

	fn new_project(window: &mut Window, cx: &mut App) {
		form::open_new("video", window, cx, |id, window, cx| {
			navigate(Route::Project(id.to_owned()), window, cx)
		});
	}

	fn header(data: &Data, cx: &App) -> Div {
		let subtitle = format!(
			"{} in progress \u{b7} {} waiting for your approval",
			plural(data.projects.len(), "production"),
			plural(data.approvals.total, "request")
		);
		let name = if data.username.is_empty() {
			String::new()
		} else {
			format!(", {}", data.username)
		};
		let actions = h_flex()
			.gap_2()
			.child(
				Button::new("record-take")
					.outline()
					.icon(IconName::CircleDot)
					.label("Record take")
					.on_click(|_, window, cx| navigate(Route::Record, window, cx)),
			)
			.child(
				Button::new("new-project")
					.primary()
					.icon(IconName::Plus)
					.label("New project")
					.on_click(|_, window, cx| Self::new_project(window, cx)),
			);

		crate::ui::page_header(format!("Welcome back{name}."), subtitle, actions, cx)
	}

	fn current(project: &ProjectDetail, agent_ready: bool, cx: &App) -> Div {
		let id = project.project_id.clone();
		let kind = if project.width > 0 {
			format!(
				"{} \u{b7} {}\u{d7}{}",
				kind_label(&project.kind),
				project.width,
				project.height
			)
		} else {
			kind_label(&project.kind).to_owned()
		};
		let step = project.workflow.current_step();
		let sentence = match (step, project.workflow.current_position()) {
			(Some(step), Some(position)) => format!(
				"You are at {}: step {position} of {}.",
				step_title(&step.id),
				project.workflow.steps.len()
			),
			_ => "Every step of this production is done.".to_owned(),
		};
		let onward = step
			.filter(|step| steps::leads_elsewhere(&step.id, project))
			.map(|step| {
				let (step, project) = (step.id.clone(), project.clone());

				Button::new("continue")
					.primary()
					.icon(IconName::ArrowRight)
					.label(format!("Continue {}", step_title(&step).to_lowercase()))
					.on_click(move |_, window, cx| steps::open(&step, &project, window, cx))
			});

		card(cx)
			.p(px(20.))
			.gap(px(14.))
			.child(
				h_flex()
					.justify_between()
					.items_start()
					.gap_3()
					.child(
						v_flex()
							.gap_2()
							.min_w_0()
							.child(
								h_flex()
									.gap_2()
									.child(badge(Tone::Accent, "In progress", cx))
									.child(badge(Tone::Neutral, kind, cx))
									.children(agent_ready.then(|| badge(Tone::Agent, "Agent ready", cx))),
							)
							.child(
								div()
									.text_size(px(20.))
									.font_bold()
									.truncate()
									.child(project.name.clone()),
							)
							.child(muted(sentence, cx)),
					)
					.child(
						h_flex()
							.gap_2()
							.flex_shrink_0()
							.child(
								Button::new("open-trail")
									.outline()
									.label("Open trail")
									.on_click(move |_, window, cx| navigate(Route::Project(id.clone()), window, cx)),
							)
							.children(onward),
					),
			)
			.child(trail(&trail_steps(&project.workflow), cx))
	}

	fn studio_tile(
		route: Route,
		icon: IconName,
		title: &'static str,
		about: &'static str,
		measure: String,
		cx: &App,
	) -> Stateful<Div> {
		let p = palette(cx);

		card(cx)
			.id(SharedString::from(title))
			.named(title)
			.flex_row()
			.items_center()
			.cursor_pointer()
			.hover(|style| style.bg(p.hover))
			.child(icon_tile(icon, Tone::Accent, cx))
			.child(
				v_flex()
					.flex_1()
					.min_w_0()
					.child(
						h_flex()
							.justify_between()
							.gap_2()
							.child(div().font_semibold().child(title))
							.child(mono(measure).text_color(p.muted)),
					)
					.child(muted(about, cx).truncate()),
			)
			.on_click(move |_, window, cx| navigate(route.clone(), window, cx))
	}

	fn studio(data: &Data, cx: &App) -> Div {
		let p = palette(cx);
		let tools = cx.try_global::<Tools>().cloned().unwrap_or_default();
		let tiles = [
			(
				Route::Projects,
				IconName::Folder,
				"Projects",
				"Briefs, media, texts and deliverables",
				format!("{} active", data.projects.len()),
			),
			(
				Route::Writing,
				IconName::PenLine,
				"Writing",
				"Scripts, captions and blog drafts",
				data.texts.clone(),
			),
			(
				Route::Video(None),
				IconName::Clapperboard,
				"Video Editor",
				"Multi-track timeline, captions and FX",
				plural(data.projects.iter().map(|p| p.timelines).sum(), "timeline"),
			),
			(
				Route::Image(None),
				IconName::Image,
				"Image Editor",
				"Thumbnails, covers and brand assets",
				data.images.clone(),
			),
			(
				Route::Sound(None),
				IconName::AudioLines,
				"Sound Editor",
				"EQ rack, loudness and voice polish",
				data.sounds.clone(),
			),
			(
				Route::Skills,
				IconName::Sparkles,
				"Agent Studio",
				"Local skills, prompts and memory",
				data.skills.clone(),
			),
		];

		v_flex()
			.gap_3()
			.child(section_title("Your studio"))
			.child(div().grid().grid_cols(2).gap(px(12.)).children(
				tiles.map(|(route, icon, title, about, measure)| {
					Self::studio_tile(route, icon, title, about, measure, cx)
				}),
			))
			.child(
				h_flex()
					.justify_between()
					.gap_2()
					.p(px(12.))
					.rounded(px(8.))
					.border_1()
					.border_color(p.border)
					.child(
						h_flex()
							.gap_2()
							.text_size(px(12.))
							.text_color(p.muted)
							.child(Icon::new(IconName::Lock).size_4().text_color(p.success))
							.child("Local vault \u{b7} no telemetry"),
					)
					.child(
						h_flex()
							.gap_2()
							.children(tools.0.into_iter().map(|(tone, label)| badge(tone, label, cx))),
					),
			)
	}

	fn waiting(data: &Data, cx: &App) -> Div {
		let p = palette(cx);
		let name_of = |id: &Option<String>| {
			data.projects
				.iter()
				.find(|p| Some(&p.id) == id.as_ref())
				.map(|p| p.name.clone())
		};

		let queue = card(cx)
			.children(data.approvals.requests.iter().map(|request| {
				let cost = request
					.estimate
					.as_ref()
					.filter(|c| c.micros > 0)
					.map_or_else(|| "Free".to_owned(), |c| money(c.micros, &c.currency));
				let about = [name_of(&request.project_id), Some(cost)]
					.into_iter()
					.flatten()
					.collect::<Vec<_>>()
					.join(" \u{b7} ");
				let summary = if request.summary.is_empty() {
					request.kind.clone()
				} else {
					request.summary.clone()
				};

				row(cx)
					.id(SharedString::from(format!("approval-{}", request.id)))
					.named(summary.clone())
					.cursor_pointer()
					.justify_between()
					.child(Icon::new(IconName::Sparkle).size_4().text_color(p.warning))
					.child(
						v_flex()
							.flex_1()
							.min_w_0()
							.child(div().truncate().font_semibold().child(summary))
							.child(muted(about, cx).truncate()),
					)
					.child(badge(Tone::Warning, "Waiting", cx))
					.on_click(|_, window, cx| navigate(Route::Approvals, window, cx))
			}))
			.when(data.approvals.requests.is_empty(), |this| {
				this.child(empty(
					IconName::ShieldCheck,
					"Nothing waits for you",
					"Requests to publish or to spend show up here.",
					cx,
				))
			})
			.child(
				h_flex()
					.gap_2()
					.child(Icon::new(IconName::ShieldCheck).size_3().text_color(p.muted))
					.child(muted("Nothing leaves your machine without your yes.", cx)),
			);

		v_flex()
			.gap_3()
			.child(
				h_flex()
					.justify_between()
					.child(section_title("Waiting for you"))
					.child(
						Button::new("open-queue")
							.link()
							.label("Open queue")
							.on_click(|_, window, cx| navigate(Route::Approvals, window, cx)),
					),
			)
			.child(queue)
	}

	fn others(data: &Data, cx: &App) -> Option<Div> {
		let p = palette(cx);
		let current = data.current.as_ref().map(|c| c.project_id.as_str());
		let others: Vec<&ProjectSummary> = data
			.projects
			.iter()
			.filter(|p| Some(p.id.as_str()) != current)
			.take(3)
			.collect();

		if others.is_empty() {
			return None;
		}

		Some(
			v_flex()
				.gap_2()
				.child(section_title("Other active productions"))
				.children(others.into_iter().map(|project| {
					let id = project.id.clone();
					let about = match &project.text_summary {
						Some(text) if project.width == 0 => {
							format!("{} \u{b7} {}", kind_label(&project.kind), plural(text.words, "word"))
						}
						_ if project.width > 0 => format!(
							"{} \u{b7} {}\u{d7}{}",
							kind_label(&project.kind),
							project.width,
							project.height
						),
						_ => kind_label(&project.kind).to_owned(),
					};

					row(cx)
						.id(SharedString::from(format!("other-{id}")))
						.named(project.name.clone())
						.cursor_pointer()
						.hover(|style| style.bg(p.hover))
						.child(Icon::new(kind_icon(&project.kind)).size_4().text_color(p.muted))
						.child(
							v_flex()
								.flex_1()
								.min_w_0()
								.child(div().truncate().font_semibold().child(project.name.clone()))
								.child(muted(about, cx)),
						)
						.children(
							(!project.current_step.is_empty())
								.then(|| badge(Tone::Accent, step_title(&project.current_step), cx)),
						)
						.on_click(move |_, window, cx| navigate(Route::Project(id.clone()), window, cx))
				})),
		)
	}

	fn content(data: &Data, cx: &App) -> AnyElement {
		let hero = match &data.current {
			Some(project) => Self::current(project, data.agent_ready, cx),
			None => card(cx).child(empty(
				IconName::Clapperboard,
				"No production in progress",
				"Start one with \u{201c}New project\u{201d}: a video, a text or an image.",
				cx,
			)),
		};

		v_flex()
			.gap_4()
			.child(Self::header(data, cx))
			.child(hero)
			.child(
				h_flex()
					.items_start()
					.gap_4()
					.child(Self::studio(data, cx).flex_1().min_w_0())
					.child(
						v_flex()
							.w(px(400.))
							.flex_shrink_0()
							.gap_4()
							.child(Self::waiting(data, cx))
							.children(Self::others(data, cx)),
					),
			)
			.into_any_element()
	}
}

impl Render for HomeScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let body = match &self.data {
			Load::Loading => loading(cx).into_any_element(),
			Load::Failed(error) => failure(error, cx.listener(|screen, _, _, cx| screen.reload(cx)), cx),
			Load::Ready(data) => Self::content(data, cx),
		};

		page("home").child(body)
	}
}
