use std::rc::Rc;

use gpui_kit::component::input::InputState;
use gpui_kit::{AppContext, VisualTestContext};

use super::Colour;
use crate::screens::brand::kit::Kit;
use crate::screens::projects::dialog::{self, Submit};
use crate::screens::projects::testkit::dialog_open;

/// A bad colour is refused by the server and the dialog stays; a good one is saved.
pub fn add_colour(kit: Kit, cx: &mut VisualTestContext) {
	let view = cx.update(|window, cx| {
		let view = cx.new(|cx| Colour {
			kit,
			current: None,
			name: cx.new(|cx| InputState::new(window, cx).default_value("Live Red")),
			hex: cx.new(|cx| InputState::new(window, cx).default_value("red")),
			error: None,
			busy: false,
			saved: Rc::new(|_| {}),
		});
		dialog::open(window, cx, "Colour", 460., view.clone());
		view
	});
	assert!(dialog_open(cx));
	view.update_in(cx, |view, window, cx| view.submit(window, cx));
	assert!(dialog_open(cx));
	assert!(view.read_with(cx, |v, _| v.error.is_some()));

	view.update_in(cx, |view, window, cx| {
		view.hex.update(cx, |hex, cx| hex.set_value("#ff0000", window, cx));
		view.submit(window, cx);
	});
	assert!(!dialog_open(cx));
}
