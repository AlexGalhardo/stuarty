pub mod clock;

use gpui_kit::prelude::*;
use gpui_kit::{Context, Window};

use crate::ui::{page, page_header};

pub struct HistoryScreen;

impl HistoryScreen {
	pub fn new(_window: &mut Window, _cx: &mut Context<Self>) -> Self {
		Self
	}
}

impl Render for HistoryScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		page("history").child(page_header("History", "Not built yet.", gpui_kit::div(), cx))
	}
}
