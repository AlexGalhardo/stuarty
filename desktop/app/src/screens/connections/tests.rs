use gpui_kit::TestAppContext;
use serde_json::Value;

use super::*;
use crate::screens::approvals::common::set_text;
use crate::screens::approvals::testing::{click, open, type_into};

fn find(client: &crate::api::Client, label: &str) -> Option<String> {
	let found: Value = client.get("/connections").ok()?;

	found["connections"].as_array()?.iter().find(|c| c["label"] == label)?["id"]
		.as_str()
		.map(str::to_owned)
}

#[gpui_kit::test]
#[ignore = "drives a real server"]
fn a_person_adds_a_key_and_a_blog_then_removes_them(cx: &mut TestAppContext) {
	let (screen, client, cx) = open(cx, ConnectionsScreen::new);
	let stamp = crate::screens::history::clock::now();
	let (key, blog) = (format!("Key {stamp}"), format!("Blog {stamp}"));

	click(cx, "add-connection");
	let (label, endpoint, secret) = screen.read_with(cx, |screen, _| match &screen.add {
		Some(form) => (form.label.clone(), form.endpoint.clone(), form.secret.clone()),
		None => panic!("the panel did not open"),
	});
	type_into(cx, &label, &key);
	// A loopback address that answers nothing: the key never leaves this computer.
	type_into(cx, &endpoint, "http://127.0.0.1:9/v1");
	type_into(cx, &secret, "sk-end-to-end-not-a-real-key");
	click(cx, "add-save");
	let id = find(&client, &key).unwrap_or_default();
	assert!(!id.is_empty(), "the key was not connected");
	assert_eq!(secret.read_with(cx, |input, _| input.value().to_string()), "");

	click(cx, format!("test-{id}"));
	let answered = screen.read_with(cx, |screen, _| screen.tests.get(&id).map(|(ok, _)| *ok));
	assert_eq!(answered, Some(false));

	click(cx, format!("models-{id}"));
	screen.update_in(cx, |screen, window, cx| {
		screen.price_model("openai".to_owned(), "e2e-model".to_owned(), window, cx);
		set_text(&screen.first_price, "1.5", window, cx);
		set_text(&screen.second_price, "6", window, cx);
		screen.save_price(false, window, cx);
	});
	cx.run_until_parked();
	let providers: Value = client.get("/providers").unwrap_or_default();
	assert!(providers["prices"].to_string().contains("e2e-model"), "{providers}");
	screen.update_in(cx, |screen, window, cx| {
		screen.price_model("openai".to_owned(), "e2e-model".to_owned(), window, cx);
		screen.save_price(true, window, cx);
	});
	cx.run_until_parked();
	let providers: Value = client.get("/providers").unwrap_or_default();
	assert!(!providers["prices"].to_string().contains("e2e-model"));

	screen.update_in(cx, |screen, window, cx| screen.remove(&id, window, cx));
	cx.run_until_parked();
	assert_eq!(find(&client, &key), None);

	click(cx, "add-connection");
	click(cx, "way-3");
	screen.update_in(cx, |screen, window, cx| {
		let Some(form) = &mut screen.add else {
			panic!("the panel did not open");
		};
		form.blog = "blog_api";
		set_text(&form.label.clone(), &blog, window, cx);
	});
	click(cx, "add-save");
	let id = find(&client, &blog).unwrap_or_default();
	assert!(!id.is_empty(), "the blog was not connected");

	screen.update_in(cx, |screen, window, cx| screen.remove(&id, window, cx));
	cx.run_until_parked();
	assert_eq!(find(&client, &blog), None);
}

/// The consent screens are those of the real networks, so only what the server answers to a wrong sign-in is
/// exercised: the request arrives in the form it expects.
#[gpui_kit::test]
#[ignore = "drives a real server"]
fn a_sign_in_shows_what_the_server_refuses(cx: &mut TestAppContext) {
	let (screen, _, cx) = open(cx, ConnectionsScreen::new);

	click(cx, "add-connection");
	click(cx, "way-2");
	click(cx, "add-begin");
	let problem = screen.read_with(cx, |screen, _| screen.add.as_ref().and_then(|f| f.problem.clone()));
	assert!(
		matches!(&problem, Some(ApiError::Problem(p)) if p.code == "E_VALIDATION"),
		"{problem:?}"
	);

	screen.update_in(cx, |screen, window, cx| {
		if let Some(form) = &mut screen.add {
			form.consent = Some(add::Consent::Social);
			set_text(
				&form.address.clone(),
				"http://x/social/callback?state=nope&code=x",
				window,
				cx,
			);
		}
		screen.finish_sign_in(window, cx);
	});
	cx.run_until_parked();
	let problem = screen.read_with(cx, |screen, _| screen.add.as_ref().and_then(|f| f.problem.clone()));
	assert!(matches!(problem, Some(ApiError::Problem(_))), "{problem:?}");
}
