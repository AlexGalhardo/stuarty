use gpui_kit::prelude::*;
use gpui_kit::{Context, Window};

use crate::ui::{page, page_header};

pub struct SkillsScreen;

impl SkillsScreen {
	pub fn new(_window: &mut Window, _cx: &mut Context<Self>) -> Self {
		Self
	}
}

impl Render for SkillsScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		page("skills").child(page_header("Skills & Prompts", "Not built yet.", gpui_kit::div(), cx))
	}
}
