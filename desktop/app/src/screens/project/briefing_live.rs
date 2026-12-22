// A test stops at the first thing that is not there.
#![allow(clippy::expect_used)]

use std::rc::Rc;

use gpui_kit::component::input::TextareaState;
use gpui_kit::{AppContext, VisualTestContext};

use super::{BriefText, Control, Guided};
use crate::load::Load;
use crate::screens::projects::dialog::{self, Submit};
use crate::screens::projects::testkit::dialog_open;

/// Saves the guided answers, then edits the text of the brief.
pub fn answer(project: &str, cx: &mut VisualTestContext) {
	cx.update(|window, cx| super::open_guided(project.to_owned(), window, cx, |_, _| {}));
	assert!(dialog_open(cx));
	cx.update(gpui_kit::component::WindowExt::close_dialog);

	let guided = cx.update(|window, cx| {
		let view = cx.new(|_| Guided {
			project: project.to_owned(),
			questions: Load::Loading,
			controls: Default::default(),
			errors: Vec::new(),
			error: None,
			busy: false,
			saved: Rc::new(|_, _| {}),
		});
		dialog::open(window, cx, "Guided", 620., view.clone());
		view
	});
	let client = cx.update(|_, cx| crate::state::client(cx)).expect("a client");
	let questions: super::Questions = client
		.get(&format!("/briefing/questions?project_id={project}"))
		.expect("questions");

	guided.update_in(cx, |view, window, cx| {
		view.ask(Load::Ready(questions), window, cx);

		for control in view.controls.values_mut() {
			match control {
				Control::Line(state) => state.update(cx, |s, cx| s.set_value("20", window, cx)),
				Control::Area(state) => state.update(cx, |s, cx| s.set_value("Answered", window, cx)),
				Control::Choice(value) => value.clear(),
			}
		}

		if let Load::Ready(found) = &view.questions {
			for question in found.questions.iter().filter(|q| q.kind == "choice") {
				if let Some(first) = question.options.first() {
					view.controls
						.insert(question.id.clone(), Control::Choice(first.clone()));
				}
			}
		}

		if let Some(Control::Line(state)) = view.controls.get("deadline") {
			state.update(cx, |s, cx| s.set_value("2030-01-01", window, cx));
		}

		view.submit(window, cx);
	});
	let open = dialog_open(cx);
	assert!(!open, "{:?}", guided.read_with(cx, |v, _| v.error.clone()));

	let text = cx.update(|window, cx| {
		let view = cx.new(|cx| BriefText {
			project: project.to_owned(),
			text: cx.new(|cx| TextareaState::new(window, cx).default_value("# Brief\n\nWritten by the text dialog.")),
			error: None,
			busy: false,
			saved: Rc::new(|_, _| {}),
		});
		dialog::open(window, cx, "Brief", 640., view.clone());
		view
	});
	text.update_in(cx, |view, window, cx| view.submit(window, cx));
	assert!(!dialog_open(cx));
}
