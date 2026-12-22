use gpui_kit::prelude::*;
use gpui_kit::{Context, Window};

use crate::ui::{page, page_header};

pub struct ImageScreen;

impl ImageScreen {
	pub fn new(_id: Option<String>, _window: &mut Window, _cx: &mut Context<Self>) -> Self {
		Self
	}
}

impl Render for ImageScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		page("image").child(page_header("Image Editor", "Not built yet.", gpui_kit::div(), cx))
	}
}
