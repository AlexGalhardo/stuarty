use gpui_kit::prelude::*;
use gpui_kit::{Context, Window};

use crate::ui::{page, page_header};

pub struct WebhooksScreen;

impl WebhooksScreen {
	pub fn new(_window: &mut Window, _cx: &mut Context<Self>) -> Self {
		Self
	}
}

impl Render for WebhooksScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		page("webhooks").child(page_header("Webhooks", "Not built yet.", gpui_kit::div(), cx))
	}
}
