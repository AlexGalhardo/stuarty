use gpui_kit::TestAppContext;
use serde_json::{Value, json};

use super::*;
use crate::screens::approvals::testing::{click, open, type_into};

/// Asks for a new approval by copying a publication of the workspace and scheduling the copy.
fn ask(client: &crate::api::Client) -> String {
	let request = || -> Result<String, ApiError> {
		let found: Value = client.get("/publications")?;
		let id = found["publications"][0]["id"].as_str().unwrap_or_default().to_owned();
		let copy: Value = client.post(
			&format!("/publications/{id}/duplicate"),
			&json!({"at": "2027-03-01T10:00", "zone": "UTC"}),
		)?;
		let id = copy["id"].as_str().unwrap_or_default().to_owned();
		let scheduled: Value = client.post(&format!("/publications/{id}/schedule"), &json!({"zone": "UTC"}))?;

		Ok(scheduled["targets"][0]["approval_id"]
			.as_str()
			.unwrap_or_default()
			.to_owned())
	};

	match request() {
		Ok(id) => id,
		Err(error) => panic!("cannot ask for an approval: {error}"),
	}
}

fn state_of(client: &crate::api::Client, id: &str) -> String {
	client
		.get::<Value>(&format!("/approvals/{id}"))
		.ok()
		.and_then(|request| request["state"].as_str().map(str::to_owned))
		.unwrap_or_default()
}

#[gpui_kit::test]
#[ignore = "drives a real server"]
fn a_person_approves_and_rejects_from_the_queue(cx: &mut TestAppContext) {
	let asked = crate::screens::approvals::testing::sign_in();
	let (first, second) = (ask(&asked), ask(&asked));
	let (screen, client, cx) = open(cx, ApprovalsScreen::new);

	click(cx, format!("approve-{first}"));
	assert_eq!(state_of(&client, &first), "approved");

	click(cx, format!("reject-{second}"));
	let reason = screen.read_with(cx, |screen, _| screen.reason.clone());
	type_into(cx, &reason, "Not this week");
	click(cx, format!("reject-confirm-{second}"));
	assert_eq!(state_of(&client, &second), "rejected");

	screen.read_with(cx, |screen, cx| {
		let data = screen.data.ready();
		assert_eq!(data.map(|data| data.pending), Some(state::read(cx).pending_approvals));
	});
}

#[gpui_kit::test]
#[ignore = "drives a real server"]
fn a_person_sets_a_ceiling_and_writes_a_rule(cx: &mut TestAppContext) {
	let (screen, client, cx) = open(cx, ApprovalsScreen::new);

	click(cx, "ceiling-edit");
	click(cx, "ceiling-save");
	let cost: Value = client.get("/cost").unwrap_or_default();
	assert_eq!(cost["ceilings"][0]["per_day_micros"], 5_000_000);

	click(cx, "rule-add");
	click(cx, "rule-save");
	let rules: Value = client.get("/approval-rules").unwrap_or_default();
	let id = rules["rules"]
		.as_array()
		.and_then(|rules| rules.iter().find(|rule| rule["kind"] == "publish.scheduled"))
		.and_then(|rule| rule["id"].as_str())
		.unwrap_or_default()
		.to_owned();
	assert!(!id.is_empty(), "the rule was not saved: {rules}");

	click(cx, format!("rule-on-{id}"));
	let rules: Value = client.get("/approval-rules").unwrap_or_default();
	let off = rules["rules"]
		.as_array()
		.is_some_and(|rules| rules.iter().any(|r| r["id"] == id.as_str() && r["enabled"] == false));
	assert!(off, "the rule is still on: {rules}");

	screen.update_in(cx, |screen, window, cx| screen.remove_rule(&id, window, cx));
	cx.run_until_parked();
	let rules: Value = client.get("/approval-rules").unwrap_or_default();
	assert!(!rules.to_string().contains(&id));
}
