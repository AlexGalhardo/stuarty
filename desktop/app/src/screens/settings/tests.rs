use gpui_kit::TestAppContext;
use serde_json::{Value, json};

use super::*;
use crate::screens::approvals::testing::{click, open, type_into};
use crate::theme;

#[gpui_kit::test]
#[ignore = "drives a real server"]
fn a_person_changes_the_theme_and_keeps_and_revokes_a_key(cx: &mut TestAppContext) {
	let (screen, client, cx) = open(cx, SettingsScreen::new);
	let name = format!("e2e {}", crate::screens::history::clock::now());

	click(cx, "theme-paper");
	cx.update(|_, cx| assert!(!theme::is_dark(cx)));
	click(cx, "theme-ink");
	cx.update(|_, cx| assert!(theme::is_dark(cx)));

	click(cx, "section-API keys");
	let field = screen.read_with(cx, |screen, _| screen.key_name.clone());
	type_into(cx, &field, &name);
	click(cx, "key-create");
	assert!(screen.read_with(cx, |screen, _| screen.keys.secret.is_some()));
	let id = screen.read_with(cx, |screen, _| {
		screen
			.keys
			.list
			.ready()
			.and_then(|keys| keys.iter().find(|k| k.name == name))
			.map(|k| k.key_id.clone())
	});
	let Some(id) = id else {
		panic!("the new key is not listed");
	};
	click(cx, "key-hide");

	screen.update_in(cx, |screen, window, cx| screen.revoke_key(&id, window, cx));
	cx.run_until_parked();
	let keys: Value = client.get("/keys").unwrap_or_default();
	let revoked = keys["keys"].as_array().is_some_and(|keys| {
		keys.iter()
			.any(|k| k["key_id"] == id.as_str() && !k["revoked_at"].is_null())
	});
	assert!(
		revoked || !keys.to_string().contains(&id),
		"the key still works: {keys}"
	);
}

#[gpui_kit::test]
#[ignore = "drives a real server"]
fn a_person_reads_the_checks_and_restores_from_the_trash(cx: &mut TestAppContext) {
	let (screen, client, cx) = open(cx, SettingsScreen::new);
	let name = format!("Gone {}", crate::screens::history::clock::now());

	click(cx, "section-Workspace & system");
	assert!(screen.read_with(cx, |screen, _| {
		screen.system.report.ready().is_some_and(|r| !r.checks.is_empty())
	}));
	click(cx, "run-checks");

	click(cx, "section-Tools & transcription");
	assert!(screen.read_with(cx, |screen, _| screen.system.tools.ready().is_some()));
	// Nothing is downloaded by a test: a name the server does not install shows that the request is read.
	screen.update_in(cx, |screen, window, cx| {
		screen.install("nothing".to_owned(), window, cx)
	});
	cx.run_until_parked();

	let project: Value = client
		.post(
			"/projects",
			&json!({
				"name": name,
				"kind": "text",
				"description": "A project made by the end to end test of the desktop app, to be thrown away at once.",
				"goal": {
					"specific": "Be thrown into the trash by a test",
					"measurable": "It is listed there and comes back",
					"achievable": "One request puts it there",
					"relevant": "The trash screen is checked",
					"time_bound": "Within the run of this test",
					"due": "2027-12-31",
				},
			}),
		)
		.unwrap_or_default();
	let id = project["project_id"].as_str().unwrap_or_default().to_owned();
	assert!(!id.is_empty(), "{project}");
	let _: Value = client
		.post(&format!("/projects/{id}/trash"), &json!({}))
		.unwrap_or_default();

	click(cx, "section-Trash");
	click(cx, format!("restore-{id}"));
	let listed: Value = client.get("/projects?state=trashed").unwrap_or_default();
	assert!(!listed.to_string().contains(&id), "{listed}");

	let _: Value = client
		.post(&format!("/projects/{id}/trash"), &json!({}))
		.unwrap_or_default();
	screen.update_in(cx, |screen, window, cx| screen.empty_trash(window, cx));
	cx.run_until_parked();
	let listed: Value = client.get("/projects?state=all").unwrap_or_default();
	assert!(!listed.to_string().contains(&id), "{listed}");
}
