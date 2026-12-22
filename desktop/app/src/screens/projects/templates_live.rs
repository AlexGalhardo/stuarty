use std::cell::RefCell;
use std::rc::Rc;

use gpui_kit::{AppContext, VisualTestContext};

use super::{Instantiate, Template};
use crate::screens::projects::dialog::{self, Submit};
use crate::screens::projects::testkit::{dialog_open, unique};

pub fn instantiate(template: Template, cx: &mut VisualTestContext) {
	let made: Rc<RefCell<String>> = Rc::default();
	let id = made.clone();
	let view = cx.update(|window, cx| {
		let created = Rc::new(move |new: &str, _: &mut gpui_kit::Window, _: &mut gpui_kit::App| {
			*id.borrow_mut() = new.to_owned();
		});
		let view = cx.new(|cx| Instantiate::new(template, created, window, cx));
		dialog::open(window, cx, "Template", 560., view.clone());
		view
	});
	assert!(dialog_open(cx));

	let name = unique("Tpl");
	view.update_in(cx, |view, window, cx| {
		view.name.update(cx, |s, cx| s.set_value(name, window, cx));

		for (_, input) in &view.texts {
			input.update(cx, |s, cx| s.set_value("Short words", window, cx));
		}

		view.submit(window, cx);
	});
	assert!(!dialog_open(cx), "{:?}", view.read_with(cx, |v, _| v.error.clone()));
	assert!(made.borrow().starts_with("prj_"));
}
