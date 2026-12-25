//! The Video Editor (design 06): a picker without an id, the editor of one project's timeline with it.

mod data;
mod editor;
mod export;
mod inspector;
mod model;
mod panels;
mod picker;
mod player;
pub(super) mod shared;
mod timeline;

use gpui_kit::prelude::*;
use gpui_kit::{AnyView, App, Context, Window};

pub struct VideoScreen {
	view: AnyView,
}

impl VideoScreen {
	pub fn new(id: Option<String>, window: &mut Window, cx: &mut Context<Self>) -> Self {
		let view = match id {
			Some(id) => cx.new(|cx| editor::Editor::new(id, window, cx)).into(),
			None => cx
				.new(|cx| shared::picker::Picker::new(&picker::SPEC, window, cx))
				.into(),
		};

		Self { view }
	}

	pub fn release_resources(&mut self, window: &mut Window, cx: &mut App) {
		if let Ok(editor) = self.view.clone().downcast::<editor::Editor>() {
			editor.update(cx, |editor, cx| editor.release_resources(window, cx));
		}
	}
}

impl Render for VideoScreen {
	fn render(&mut self, _: &mut Window, _: &mut Context<Self>) -> impl IntoElement {
		self.view.clone()
	}
}
