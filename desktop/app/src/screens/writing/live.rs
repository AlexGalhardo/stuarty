//! Drives the writing studio against a real server.

// A test stops at the first thing that is not there.
#![allow(clippy::expect_used)]

use gpui_kit::{AppContext, TestAppContext};
use serde_json::{Value, json};

use super::{Mode, WritingScreen, new_text, teleprompter};
use crate::load::Load;
use crate::screens::projects::testkit::{dialog_open, unique, window};

fn revision(screen: &WritingScreen) -> i64 {
	match &screen.open {
		Some(Load::Ready(open)) => open.doc.revision,
		_ => 0,
	}
}

#[gpui_kit::test]
#[ignore = "needs a running server, see testkit"]
fn writes_compares_and_brings_back_revisions(cx: &mut TestAppContext) {
	let (client, cx) = window(cx);
	let part = "Enough characters for this part of the goal.";
	let made: Value = client
		.post(
			"/projects",
			&json!({
				"name": unique("Write"),
				"kind": "text",
				"description": "A text project made by a test to drive the writing studio and its revisions.",
				"goal": {"specific": part, "measurable": part, "achievable": part, "relevant": part,
					"time_bound": part, "due": "2030-01-01"},
			}),
		)
		.expect("a project");
	let project = made["project_id"].as_str().expect("an id").to_owned();
	let text: Value = client
		.post(
			&format!("/projects/{project}/texts"),
			&json!({"title": "A post", "text_kind": "post", "text": "First words."}),
		)
		.expect("a text");
	let item = text["item"]["id"].as_str().expect("an item").to_owned();

	let screen = cx.update(|window, cx| cx.new(|cx| WritingScreen::new(window, cx)));
	cx.run_until_parked();
	screen.update_in(cx, |screen, window, cx| screen.select(&project, &item, window, cx));
	cx.run_until_parked();
	screen.read_with(cx, |screen, _| assert_eq!(revision(screen), 1));

	screen.update_in(cx, |screen, window, cx| {
		screen
			.body
			.update(cx, |body, cx| body.set_value("Second words.", window, cx));
		assert!(screen.dirty(cx));
		screen.save(window, cx);
	});
	cx.run_until_parked();
	screen.read_with(cx, |screen, cx| {
		assert_eq!(revision(screen), 2, "{:?}", screen.error);
		assert!(!screen.dirty(cx));
	});

	screen.update(cx, |screen, cx| screen.show(Mode::Diff, cx));
	cx.run_until_parked();
	screen.read_with(cx, |screen, _| {
		assert!(
			screen
				.diff
				.as_ref()
				.is_some_and(|hunks| hunks.iter().any(|h| h.op == "added"))
		);
	});
	screen.update(cx, |screen, cx| screen.show(Mode::Preview, cx));
	cx.run_until_parked();

	screen.update(cx, |screen, cx| screen.look_at(1, cx));
	cx.run_until_parked();
	screen.read_with(cx, |screen, _| {
		assert_eq!(screen.old.as_ref().map(|old| old.body.as_str()), Some("First words."));
	});
	screen.update_in(cx, |screen, window, cx| screen.revert(1, window, cx));
	cx.run_until_parked();
	screen.read_with(cx, |screen, cx| {
		assert_eq!(revision(screen), 3, "{:?}", screen.error);
		assert_eq!(screen.body.read(cx).value(), "First words.");
	});

	// What is typed while a save is on its way stays, as a change on top of the new revision.
	screen.update_in(cx, |screen, window, cx| {
		screen.show(Mode::Write, cx);
		screen
			.body
			.update(cx, |body, cx| body.set_value("Sent words.", window, cx));
		screen.save(window, cx);
		screen
			.body
			.update(cx, |body, cx| body.set_value("Typed meanwhile.", window, cx));
	});
	cx.run_until_parked();
	screen.read_with(cx, |screen, cx| {
		assert_eq!(revision(screen), 4, "{:?}", screen.error);
		assert_eq!(screen.saved.1, "Sent words.");
		assert_eq!(screen.body.read(cx).value(), "Typed meanwhile.");
		assert!(screen.dirty(cx));
	});

	// Unsaved text survives a look at another document.
	screen.update_in(cx, |screen, window, cx| {
		screen.show(Mode::Write, cx);
		screen
			.body
			.update(cx, |body, cx| body.set_value("Not saved yet.", window, cx));
		screen.select(&project, &item, window, cx);
	});
	cx.run_until_parked();
	screen.read_with(cx, |screen, cx| {
		assert_eq!(screen.body.read(cx).value(), "Not saved yet.");
	});

	cx.update(|window, cx| teleprompter::open("VO: Hello.", window, cx));
	assert!(dialog_open(cx));
	cx.update(gpui_kit::component::WindowExt::close_dialog);
	cx.update(|window, cx| new_text::open(window, cx, |_, _, _, _| {}));
	assert!(dialog_open(cx));
}
