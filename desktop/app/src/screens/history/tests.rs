use gpui_kit::TestAppContext;
use serde_json::Value;

use super::*;
use crate::screens::approvals::testing::{click, open, type_into};

/// Needs a video timeline with at least two revisions in the workspace.
#[gpui_kit::test]
#[ignore = "drives a real server"]
fn a_person_reads_names_and_reverts_a_revision(cx: &mut TestAppContext) {
	let (screen, client, cx) = open(cx, HistoryScreen::new);
	let video = screen.read_with(cx, |screen, _| {
		screen
			.log
			.ready()
			.and_then(|log| log.entries.iter().find(|e| e.subject_kind == "video" && e.revision > 1))
			.map(|e| (e.id.clone(), e.document()))
	});
	let Some((id, Some(document))) = video else {
		panic!("the log has no video revision");
	};

	screen.update_in(cx, |screen, _, cx| screen.select(id, cx));
	cx.run_until_parked();
	let changes = screen.read_with(cx, |screen, _| screen.detail.ready().map(|d| d.changes.len()));
	assert!(changes.is_some_and(|count| count > 0), "no diff: {changes:?}");

	let mark = format!("mark {}", clock::now());
	click(cx, "checkpoint-new");
	let name = screen.read_with(cx, |screen, _| screen.name.clone());
	type_into(cx, &name, &mark);
	click(cx, "checkpoint-save");
	let path = document.checkpoints_path().unwrap_or_default();
	let found: Value = client
		.get(&format!("{path}?timeline_id={}", document.id))
		.unwrap_or_default();
	assert!(found.to_string().contains(&mark), "{found}");

	screen.update_in(cx, |screen, window, cx| screen.remove_checkpoint(&mark, window, cx));
	cx.run_until_parked();
	let found: Value = client
		.get(&format!("{path}?timeline_id={}", document.id))
		.unwrap_or_default();
	assert!(!found.to_string().contains(&mark), "{found}");

	let revision = |client: &crate::api::Client| {
		client
			.get::<Value>(&format!("/projects/{}/history?limit=1", document.project))
			.ok()
			.and_then(|found| found["revision"].as_i64())
			.unwrap_or_default()
	};
	let before = revision(&client);
	screen.update_in(cx, |screen, window, cx| screen.revert(&document, window, cx));
	cx.run_until_parked();
	assert_eq!(revision(&client), before + 1);

	click(cx, "actors-2");
	click(cx, "actors-1");
	let filter = screen.read_with(cx, |screen, _| screen.filter.clone());
	type_into(cx, &filter, "checkpoint");
}
