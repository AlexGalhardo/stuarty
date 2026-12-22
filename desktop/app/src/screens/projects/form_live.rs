use std::rc::Rc;

use gpui_kit::{AppContext, VisualTestContext};

use super::{Mode, ProjectForm};
use crate::screens::projects::dialog::{self, Submit};
use crate::screens::projects::testkit::dialog_open;

/// Fills the new project dialog: first empty, which the server refuses, then completely.
pub fn create(name: &str, cx: &mut VisualTestContext) {
	let name = name.to_owned();
	let form = cx.update(|window, cx| {
		let form = cx.new(|cx| ProjectForm::new(Mode::Create { kind: 2 }, None, Rc::new(|_, _, _| {}), window, cx));
		dialog::open(window, cx, "New project", 640., form.clone());
		form
	});
	assert!(dialog_open(cx));

	// An empty form is refused field by field and stays open.
	form.update_in(cx, |form, window, cx| form.submit(window, cx));
	assert!(dialog_open(cx));
	form.read_with(cx, |form, _| {
		assert!(form.errors.iter().any(|(path, _)| path == "goal.due"))
	});

	form.update_in(cx, |form, window, cx| {
		let long = "A text project made by a test to check that the form sends what the server expects.";
		let part = "Enough characters for this part of the goal.";
		form.name.update(cx, |s, cx| s.set_value(name.clone(), window, cx));
		form.description.update(cx, |s, cx| s.set_value(long, window, cx));

		for area in [
			&form.specific,
			&form.measurable,
			&form.achievable,
			&form.relevant,
			&form.time_bound,
		] {
			area.update(cx, |s, cx| s.set_value(part, window, cx));
		}

		form.due.update(cx, |s, cx| s.set_value("2030-01-01", window, cx));
		form.submit(window, cx);
	});
	assert!(!dialog_open(cx));
}
