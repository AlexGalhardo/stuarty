// A test stops at the first thing that is not there.
#![allow(clippy::expect_used)]

use gpui_kit::{AppContext, Entity, VisualTestContext};
use std::rc::Rc;

use super::{ItemForm, Kind};
use crate::screens::project::ProjectScreen;
use crate::screens::projects::dialog::{self, Submit};
use crate::screens::projects::testkit::dialog_open;

fn run(project: &str, kind: Kind, title: &str, cx: &mut VisualTestContext) -> String {
	let view = cx.update(|window, cx| {
		let view = cx.new(|cx| ItemForm {
			project: project.to_owned(),
			kind,
			title: cx.new(|cx| gpui_kit::component::input::InputState::new(window, cx).default_value(title.to_owned())),
			choice: 0,
			rate: 2,
			note: None,
			error: None,
			busy: false,
			done: Rc::new(|_, _, _| {}),
		});
		dialog::open(window, cx, "Item", 480., view.clone());
		view
	});
	assert!(dialog_open(cx));
	view.update_in(cx, |view, window, cx| view.submit(window, cx));
	let open = dialog_open(cx);
	let error = view.read_with(cx, |v, _| v.error.clone());
	assert!(!open, "{error:?}");

	error.unwrap_or_default()
}

pub fn add_and_rename(project: &str, _: &Entity<ProjectScreen>, cx: &mut VisualTestContext) {
	run(project, Kind::Text, "Test script", cx);
	run(project, Kind::Timeline, "First cut", cx);

	let client = cx.update(|_, cx| crate::state::client(cx)).expect("a client");
	let detail = crate::screens::projects::model::project_detail(&client, project).expect("detail");
	let timeline = detail.items.iter().find(|i| i.kind == "timeline").expect("a timeline");

	run(
		project,
		Kind::Rename {
			item: timeline.id.clone(),
		},
		"Renamed cut",
		cx,
	);
}
