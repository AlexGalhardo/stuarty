use gpui_kit::prelude::*;
use gpui_kit::{Context, Window};

use crate::ui::{page, page_header};

pub struct AssetsScreen;

impl AssetsScreen {
	pub fn new(_window: &mut Window, _cx: &mut Context<Self>) -> Self {
		Self
	}
}

impl Render for AssetsScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		page("assets").child(page_header("Media Library", "Not built yet.", gpui_kit::div(), cx))
	}
}
