use gpui_kit::TestAppContext;
use serde_json::Value;

use super::*;
use crate::screens::approvals::testing::{click, open, type_into};

/// Needs a receiver on `127.0.0.1:7924` that answers 200; the deliveries stay on this computer.
#[gpui_kit::test]
#[ignore = "drives a real server"]
fn a_person_creates_tests_rotates_redelivers_and_deletes(cx: &mut TestAppContext) {
	let (screen, client, cx) = open(cx, WebhooksScreen::new);
	let title = format!("Hook {}", crate::screens::history::clock::now());

	click(cx, "new-webhook");
	let (name, url) = screen.read_with(cx, |screen, _| (screen.name.clone(), screen.url.clone()));
	type_into(cx, &name, &title);
	type_into(cx, &url, "http://127.0.0.1:7924/hook");
	click(cx, "event-publication.published");
	click(cx, "webhook-save");

	let (id, first) = screen.read_with(cx, |screen, _| match &screen.secret {
		Some((id, secret)) => (id.clone(), secret.to_string()),
		None => panic!("the secret of the new webhook is not shown"),
	});

	click(cx, "webhook-test");
	let sent: Value = client.get(&format!("/webhooks/{id}/deliveries")).unwrap_or_default();
	let delivery = sent["deliveries"][0]["id"].as_str().unwrap_or_default().to_owned();
	assert_eq!(sent["deliveries"][0]["last_status"], 200, "{sent}");

	click(cx, format!("attempts-{delivery}"));
	click(cx, format!("redeliver-{delivery}"));

	screen.update_in(cx, |screen, window, cx| screen.rotate(&id, window, cx));
	cx.run_until_parked();
	let second = screen.read_with(cx, |screen, _| {
		screen.secret.as_ref().map(|(_, secret)| secret.to_string())
	});
	assert!(second.is_some_and(|second| second != first));
	click(cx, "secret-hide");

	click(cx, "webhook-enabled");
	click(cx, "webhook-save");
	let webhook: Value = client.get(&format!("/webhooks/{id}")).unwrap_or_default();
	assert_eq!(webhook["enabled"], false, "{webhook}");

	screen.update_in(cx, |screen, window, cx| screen.remove(&id, window, cx));
	cx.run_until_parked();
	assert!(client.get::<Value>(&format!("/webhooks/{id}")).is_err());
}
