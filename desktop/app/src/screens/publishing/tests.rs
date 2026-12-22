use gpui_kit::TestAppContext;
use serde_json::Value;

use super::*;
use crate::screens::approvals::common::set_text;
use crate::screens::approvals::testing::{click, open, type_into};

fn publication(client: &crate::api::Client, title: &str) -> Value {
	let found: Value = client.get("/publications?limit=500").unwrap_or_default();

	found["publications"]
		.as_array()
		.and_then(|all| all.iter().find(|p| p["title"] == title))
		.cloned()
		.unwrap_or_default()
}

/// Needs a project with a blog post and a blog destination in the workspace.
#[gpui_kit::test]
#[ignore = "drives a real server"]
fn a_person_plans_edits_schedules_and_cancels_a_post(cx: &mut TestAppContext) {
	let (screen, client, cx) = open(cx, PublishingScreen::new);
	let title = format!("End to end {}", crate::screens::history::clock::now());

	click(cx, "new-post");
	let destination = screen.read_with(cx, |screen, _| {
		screen
			.data
			.ready()
			.and_then(|data| data.destinations.iter().find(|d| d.takes_posts()))
			.map(|d| d.connection_id.clone())
	});
	let Some(destination) = destination else {
		panic!("the workspace has no blog destination");
	};
	let (name, date) = screen.read_with(cx, |screen, _| (screen.title.clone(), screen.when_date.clone()));
	type_into(cx, &name, &title);
	type_into(cx, &date, "2027-01-15");
	screen.update_in(cx, |screen, _, cx| screen.toggle_destination(&destination, cx));
	click(cx, "post-save");
	let saved = publication(&client, &title);
	assert_eq!(saved["targets"][0]["state"], "draft", "{saved}");

	let target = saved["targets"][0]["id"].as_str().unwrap_or_default().to_owned();
	let id = saved["id"].as_str().unwrap_or_default().to_owned();
	screen.update_in(cx, |screen, window, cx| {
		screen.edit_post(&id, window, cx);
		set_text(&screen.when_time, "15:45", window, cx);
	});
	cx.run_until_parked();
	click(cx, "post-save");
	let changed = publication(&client, &title);
	assert!(
		changed["targets"][0]["local_time"]
			.as_str()
			.is_some_and(|at| at.ends_with("15:45")),
		"{changed}"
	);

	click(cx, format!("schedule-{target}"));
	assert_eq!(publication(&client, &title)["targets"][0]["state"], "waiting_approval");

	screen.update_in(cx, |screen, window, cx| screen.cancel_target(&id, &target, window, cx));
	cx.run_until_parked();
	assert_eq!(publication(&client, &title)["targets"][0]["state"], "cancelled");

	screen.update_in(cx, |screen, window, cx| {
		set_text(&screen.when_date, "2027-01-20", window, cx);
	});
	click(cx, format!("duplicate-{target}"));
	click(cx, "duplicate-confirm");
	let found: Value = client.get("/publications?limit=500").unwrap_or_default();
	let copies = found["publications"]
		.as_array()
		.map_or(0, |all| all.iter().filter(|p| p["title"] == title.as_str()).count());
	assert_eq!(copies, 2, "{found}");
}

#[gpui_kit::test]
#[ignore = "drives a real server"]
fn a_person_marks_days_keeps_slots_and_exports(cx: &mut TestAppContext) {
	let (screen, client, cx) = open(cx, PublishingScreen::new);
	let day = screen.read_with(cx, |screen, _| screen.selected);
	let plan = |client: &crate::api::Client| -> Value {
		client
			.get(&format!("/calendar/plan?from={}&to={}", day.iso(), day.add(1).iso()))
			.unwrap_or_default()
	};

	let note = screen.read_with(cx, |screen, _| screen.note.clone());
	type_into(cx, &note, "Record the next tip");
	click(cx, "day-save");
	assert!(plan(&client).to_string().contains("Record the next tip"));

	click(cx, "day-quiet");
	assert_eq!(plan(&client)["days"][0]["quiet"], true);
	click(cx, "day-quiet");
	assert_ne!(plan(&client)["days"][0]["quiet"], true);

	click(cx, "weekly-slots");
	click(cx, "slot-add");
	let slot = plan(&client)["rules"][0]["id"].as_str().unwrap_or_default().to_owned();
	assert!(!slot.is_empty());
	screen.update_in(cx, |screen, window, cx| screen.remove_slot(&slot, window, cx));
	cx.run_until_parked();
	assert!(!plan(&client).to_string().contains(&slot));

	let file = std::env::temp_dir().join(format!("stuarty-e2e-{}.ics", std::process::id()));
	screen.update_in(cx, |screen, window, cx| screen.write_ics(file.clone(), window, cx));
	cx.run_until_parked();
	let calendar = std::fs::read_to_string(&file).unwrap_or_default();
	assert!(calendar.starts_with("BEGIN:VCALENDAR"), "{calendar}");
	// A test leaves nothing behind; a file that stays is harmless.
	let _ = std::fs::remove_file(file);

	click(cx, "view-1");
	click(cx, "view-3");
	click(cx, "period-next");
	click(cx, "period-today");
}
