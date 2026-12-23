//! What an editor shows without a document: the documents that exist and the ways to start a new one.

use std::path::PathBuf;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{Input, InputState};
use gpui_kit::component::{Disableable, Icon, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Entity, SharedString, Window, div, px};

use super::files::{notify_error, pick_files};
use crate::api::{ApiError, Client};
use crate::app::navigate;
use crate::load::{self, Load};
use crate::route::Route;
use crate::theme::palette;
use crate::ui::Named as _;
use crate::ui::{card, empty, failure, loading, page, page_header, row, section_title};

#[derive(Debug, Clone)]
pub struct Entry {
	pub id: String,
	pub title: String,
	pub meta: String,
}

pub struct Section {
	pub title: &'static str,
	pub empty: &'static str,
	pub entries: Vec<Entry>,
}

/// How a new document is started. Both return its id.
#[derive(Clone, Copy)]
pub enum Start {
	Blank(fn(&Client, &str) -> Result<String, ApiError>),
	FromFile(fn(&Client, &str, &str) -> Result<String, ApiError>),
}

pub struct Spec {
	pub title: &'static str,
	pub subtitle: &'static str,
	pub icon: IconName,
	pub route: fn(String) -> Route,
	pub load: fn(&Client) -> Result<Vec<Section>, ApiError>,
	pub starts: &'static [(&'static str, Start)],
}

pub struct Picker {
	spec: &'static Spec,
	sections: Load<Vec<Section>>,
	name: Entity<InputState>,
	busy: bool,
}

impl Picker {
	pub fn new(spec: &'static Spec, window: &mut Window, cx: &mut Context<Self>) -> Self {
		let name = cx.new(|cx| InputState::new(window, cx).placeholder("Name of the new one (optional)"));
		let mut picker = Self {
			spec,
			sections: Load::Loading,
			name,
			busy: false,
		};
		picker.load(cx);
		picker
	}

	fn load(&mut self, cx: &mut Context<Self>) {
		let fetch = self.spec.load;
		self.sections = Load::Loading;
		load::call(cx, fetch, |picker, result, _| picker.sections = result.into());
	}

	fn start(&mut self, start: Start, window: &mut Window, cx: &mut Context<Self>) {
		let name = self.name.read(cx).value().trim().to_owned();

		match start {
			Start::Blank(create) => self.create(move |client| create(client, &name), window, cx),
			Start::FromFile(create) => pick_files(window, cx, false, move |picker, paths: Vec<PathBuf>, window, cx| {
				if let Some(path) = paths.first() {
					let path = path.display().to_string();
					picker.create(move |client| create(client, &path, &name), window, cx);
				}
			}),
		}
	}

	fn create(
		&mut self,
		job: impl FnOnce(&Client) -> Result<String, ApiError> + Send + 'static,
		window: &mut Window,
		cx: &mut Context<Self>,
	) {
		self.busy = true;
		cx.notify();
		let route = self.spec.route;

		load::call_in(window, cx, job, move |picker, result, window, cx| {
			picker.busy = false;
			match result {
				Ok(id) => navigate(route(id), window, cx),
				Err(error) => notify_error(window, cx, &error),
			}
		});
	}
}

impl Render for Picker {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let p = palette(cx);
		let spec = self.spec;
		let starts = h_flex()
			.gap_2()
			.child(div().w(px(260.)).child(Input::new(&self.name)))
			.children(spec.starts.iter().enumerate().map(|(index, (label, start))| {
				let start = *start;
				let button = Button::new(("start", index))
					.label(*label)
					.disabled(self.busy)
					.on_click(cx.listener(move |picker, _, window, cx| picker.start(start, window, cx)));

				if index == 0 { button.primary() } else { button.outline() }
			}));

		let body = match &self.sections {
			Load::Loading => loading(cx).into_any_element(),
			Load::Failed(error) => failure(error, cx.listener(|picker, _, _, cx| picker.load(cx)), cx),
			Load::Ready(sections) => v_flex()
				.gap_4()
				.children(sections.iter().enumerate().map(|(s, section)| {
					let route = spec.route;

					card(cx)
						.child(section_title(section.title))
						.when(section.entries.is_empty(), |this| {
							this.child(empty(spec.icon, "Nothing here yet", section.empty, cx))
						})
						.children(section.entries.iter().enumerate().map(|(i, entry)| {
							let id = entry.id.clone();

							row(cx)
								.id(SharedString::from(format!("open-{s}-{i}")))
								.named(entry.title.clone())
								.cursor_pointer()
								.hover(|style| style.bg(p.hover))
								.justify_between()
								.child(
									h_flex()
										.gap_3()
										.min_w_0()
										.child(Icon::new(spec.icon).text_color(p.muted))
										.child(div().font_semibold().truncate().child(entry.title.clone())),
								)
								.child(div().text_size(px(12.)).text_color(p.muted).child(entry.meta.clone()))
								.on_click(move |_, window, cx| navigate(route(id.clone()), window, cx))
						}))
				}))
				.into_any_element(),
		};

		page("picker")
			.child(page_header(spec.title, spec.subtitle, starts, cx))
			.child(body)
	}
}
