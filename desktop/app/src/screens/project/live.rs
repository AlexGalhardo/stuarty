//! Drives the project trail and its dialogs against a real server.

// A test stops at the first thing that is not there.
#![allow(clippy::expect_used)]

use gpui_kit::component::WindowExt;
use gpui_kit::{AppContext, TestAppContext};
use serde_json::{Value, json};

use super::ProjectScreen;
use crate::screens::projects::model::project_detail;
use crate::screens::projects::testkit::{dialog_open, unique, window};

#[gpui_kit::test]
#[ignore = "needs a running server, see testkit"]
fn edits_a_project_from_its_trail(cx: &mut TestAppContext) {
	let (client, cx) = window(cx);
	let part = "Enough characters for this part of the goal.";
	let made: Value = client
		.post(
			"/projects",
			&json!({
				"name": unique("Trail"),
				"kind": "video",
				"description": "A video project made by a test to drive the trail screen and its dialogs.",
				"goal": {"specific": part, "measurable": part, "achievable": part, "relevant": part,
					"time_bound": part, "due": "2030-01-01"},
			}),
		)
		.expect("a project");
	let id = made["project_id"].as_str().expect("an id").to_owned();
	let screen = cx.update(|window, cx| cx.new(|cx| ProjectScreen::new(id.clone(), window, cx)));
	cx.run_until_parked();

	// Every dialog of the screen opens and draws.
	let dialogs: [fn(&mut ProjectScreen, &mut gpui_kit::Window, &mut gpui_kit::Context<ProjectScreen>); 5] = [
		ProjectScreen::guided_briefing,
		ProjectScreen::brief_text,
		ProjectScreen::edit_details,
		ProjectScreen::add_text,
		// With no timeline yet, adding media asks for one.
		ProjectScreen::add_media,
	];

	for open in dialogs {
		screen.update_in(cx, open);
		assert!(dialog_open(cx));
		cx.update(|window, cx| window.close_dialog(cx));
		cx.run_until_parked();
	}

	screen.update_in(cx, |screen, window, cx| screen.skip("recording", false, window, cx));
	cx.run_until_parked();
	let detail = project_detail(&client, &id).expect("detail");
	assert!(
		detail
			.workflow
			.steps
			.iter()
			.any(|s| s.id == "recording" && s.state == "skipped")
	);

	super::items::live::add_and_rename(&id, &screen, cx);
	let detail = project_detail(&client, &id).expect("detail");
	let timeline = detail.items.iter().find(|i| i.kind == "timeline").expect("a timeline");
	assert_eq!(timeline.title, "Renamed cut");

	let item = timeline.id.clone();
	screen.update_in(cx, |screen, window, cx| screen.add_timeline(None, window, cx));
	cx.update(|window, cx| window.close_dialog(cx));
	super::briefing::live::answer(&id, cx);
	let brief: Value = client.get(&format!("/projects/{id}/brief")).expect("brief");
	assert!(
		brief["text"]
			.as_str()
			.is_some_and(|t| t.contains("Written by the text dialog"))
	);

	screen.update_in(cx, |screen, window, cx| screen.trash_item(&item, window, cx));
	cx.run_until_parked();
	// Trashing the project itself navigates away, which needs the whole studio; the list test covers the request.
	client
		.post::<Value>(&format!("/projects/{id}/trash"), &json!({}))
		.expect("trashed");
}
