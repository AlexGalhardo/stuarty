//! The Image Editor (design 07): a picker without an id, the layered editor of one document with it.

mod canvas;
mod editor;
mod export;
mod inspector;
mod layers;
mod model;
mod picker;

use gpui_kit::prelude::*;
use gpui_kit::{AnyView, Context, Window};

use crate::screens::video::shared::picker::Picker;

pub struct ImageScreen {
	view: AnyView,
}

impl ImageScreen {
	pub fn new(id: Option<String>, window: &mut Window, cx: &mut Context<Self>) -> Self {
		let view = match id {
			Some(id) => cx.new(|cx| editor::Editor::new(id, window, cx)).into(),
			None => cx.new(|cx| Picker::new(&picker::SPEC, window, cx)).into(),
		};

		Self { view }
	}
}

impl Render for ImageScreen {
	fn render(&mut self, _: &mut Window, _: &mut Context<Self>) -> impl IntoElement {
		self.view.clone()
	}
}
