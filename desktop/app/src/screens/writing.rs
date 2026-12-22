use gpui_kit::prelude::*;
use gpui_kit::{Context, Window};

use crate::ui::{page, page_header};

pub struct WritingScreen;

impl WritingScreen {
	pub fn new(_window: &mut Window, _cx: &mut Context<Self>) -> Self {
		Self
	}
}

impl Render for WritingScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		page("writing").child(page_header("Writing", "Not built yet.", gpui_kit::div(), cx))
	}
}
