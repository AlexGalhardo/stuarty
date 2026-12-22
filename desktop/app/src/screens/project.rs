use gpui_kit::prelude::*;
use gpui_kit::{Context, Window};

use crate::ui::{page, page_header};

pub struct ProjectScreen;

impl ProjectScreen {
	pub fn new(_id: String, _window: &mut Window, _cx: &mut Context<Self>) -> Self {
		Self
	}
}

impl Render for ProjectScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		page("project").child(page_header("Project", "Not built yet.", gpui_kit::div(), cx))
	}
}
