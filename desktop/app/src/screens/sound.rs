//! The Sound Editor (design 08): a picker without an id, the multi-track editor of one sound with it.

mod editor;
mod export;
mod model;
mod picker;
mod rack;
mod waves;

use gpui_kit::prelude::*;
use gpui_kit::{AnyView, Context, Window};

use crate::screens::video::shared::picker::Picker;

pub struct SoundScreen {
	view: AnyView,
}

impl SoundScreen {
	pub fn new(id: Option<String>, window: &mut Window, cx: &mut Context<Self>) -> Self {
		let view = match id {
			Some(id) => cx.new(|cx| editor::Editor::new(id, window, cx)).into(),
			None => cx.new(|cx| Picker::new(&picker::SPEC, window, cx)).into(),
		};

		Self { view }
	}
}

impl Render for SoundScreen {
	fn render(&mut self, _: &mut Window, _: &mut Context<Self>) -> impl IntoElement {
		self.view.clone()
	}
}
