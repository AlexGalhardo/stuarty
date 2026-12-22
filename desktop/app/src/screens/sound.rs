use gpui_kit::prelude::*;
use gpui_kit::{Context, Window};

use crate::ui::{page, page_header};

pub struct SoundScreen;

impl SoundScreen {
	pub fn new(_id: Option<String>, _window: &mut Window, _cx: &mut Context<Self>) -> Self {
		Self
	}
}

impl Render for SoundScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		page("sound").child(page_header("Sound Editor", "Not built yet.", gpui_kit::div(), cx))
	}
}
