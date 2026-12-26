use gpui_kit::TestAppContext;
use serde_json::Value;

use super::*;
use crate::screens::approvals::common::set_text;
use crate::testkit::{click, open, type_into};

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
	let title = format!("End to end {}", crate::format::now_seconds());

	click(cx, "new-post");
	// Earlier live tests may create active projects without a blog post at the top of /projects;
	// pick the project that actually holds a post before filling the form.
	let texts: Value = client.get("/texts?limit=100").unwrap_or_default();
	let post_project_id = texts["texts"]
		.as_array()
		.and_then(|items| {
			items
				.iter()
				.find(|item| item["text_kind"] == "post")
				.and_then(|item| item["project_id"].as_str())
		})
		.map(str::to_owned);
	if let Some(project_id) = post_project_id {
		let project = screen.read_with(cx, |screen, _| match &screen.side {
			Side::Post(form) => form
				.projects
				.ready()
				.and_then(|projects| projects.iter().find(|p| p.id == project_id).cloned()),
			_ => None,
		});
		if let Some(project) = project {
			screen.update_in(cx, |screen, window, cx| screen.choose_project(project, window, cx));
			cx.run_until_parked();
		}
	}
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

#[gpui_kit::test]
#[ignore = "drives a real server"]
fn a_quiet_day_asks_the_person_before_scheduling(cx: &mut TestAppContext) {
	use gpui_kit::component::WindowExt;

	let (screen, client, cx) = open(cx, PublishingScreen::new);
	let found: Value = client.get("/publications?limit=500").unwrap_or_default();
	let source = found["publications"][0]["id"].as_str().unwrap_or_default().to_owned();
	let day = format!("2027-05-{:02}", crate::format::now_seconds() % 28 + 1);
	let at = serde_json::json!({"at": format!("{day}T10:00"), "zone": "UTC"});
	let copy: Value = client
		.post(&format!("/publications/{source}/duplicate"), &at)
		.unwrap_or_default();
	let id = copy["id"].as_str().unwrap_or_default().to_owned();
	assert!(!id.is_empty(), "nothing to copy: {found}");
	let quiet = serde_json::json!({"quiet": true, "zone": "UTC"});
	let _: Value = client
		.put(&format!("/calendar/quiet/{day}"), &quiet)
		.unwrap_or_default();
	let state = || -> Value {
		client
			.get::<Value>(&format!("/publications/{id}"))
			.map(|p| p["targets"][0]["state"].clone())
			.unwrap_or_default()
	};

	screen.update_in(cx, |screen, window, cx| {
		screen.ask(id.clone(), "schedule", serde_json::json!({"zone": "UTC"}), window, cx)
	});
	cx.run_until_parked();
	cx.update(|window, cx| assert!(window.has_active_dialog(cx), "no question about the quiet day"));
	assert_eq!(state(), "draft");

	let yes = serde_json::json!({"zone": "UTC", "confirm_quiet_day": true});
	screen.update_in(cx, |screen, window, cx| {
		screen.ask(id.clone(), "schedule", yes, window, cx)
	});
	cx.run_until_parked();
	assert_eq!(state(), "waiting_approval");

	let quiet = serde_json::json!({"quiet": false, "zone": "UTC"});
	let _: Value = client
		.put(&format!("/calendar/quiet/{day}"), &quiet)
		.unwrap_or_default();
}
