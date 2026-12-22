use gpui_kit::TestAppContext;
use serde_json::Value;

use super::*;
use crate::screens::approvals::testing::{click, open, type_into};

#[gpui_kit::test]
#[ignore = "drives a real server"]
fn a_person_adds_keeps_and_deletes_a_note(cx: &mut TestAppContext) {
	let (screen, client, cx) = open(cx, MemoryScreen::new);
	let fact = format!("End to end fact {}", crate::screens::history::clock::now());

	click(cx, "studio-new");
	let description = screen.read_with(cx, |screen, _| screen.description.clone());
	type_into(cx, &description, &fact);
	click(cx, "note-save");

	let name = screen.read_with(cx, |screen, _| match &screen.open {
		Open::Note { name, .. } => name.clone(),
		Open::Nothing | Open::New => String::new(),
	});
	let note: Value = client.get(&format!("/library/memory/{name}")).unwrap_or_default();
	assert_eq!(note["entry"]["description"], fact.as_str(), "{note}");

	click(cx, "note-keep");
	let note: Value = client.get(&format!("/library/memory/{name}")).unwrap_or_default();
	// A note a person writes is kept, so the first press releases it.
	assert!(!note["entry"]["kept"].as_bool().unwrap_or(false), "{note}");

	screen.update_in(cx, |screen, window, cx| screen.remove(&name, window, cx));
	cx.run_until_parked();
	assert!(client.get::<Value>(&format!("/library/memory/{name}")).is_err());
}
