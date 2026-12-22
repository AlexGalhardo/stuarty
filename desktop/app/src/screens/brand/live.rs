//! Drives the brand kit against a real server.

// A test stops at the first thing that is not there.
#![allow(clippy::expect_used)]

use gpui_kit::component::WindowExt;
use gpui_kit::{AppContext, TestAppContext};

use super::kit::Kit;
use super::{BrandScreen, dialogs, upload_logo};
use crate::screens::projects::testkit::{dialog_open, window};

#[gpui_kit::test]
#[ignore = "needs a running server, see testkit"]
fn saves_colours_logo_and_clears_them(cx: &mut TestAppContext) {
	let (client, cx) = window(cx);
	let before: Kit = client.get("/brand-kit").expect("the kit");
	let screen = cx.update(|window, cx| cx.new(|cx| BrandScreen::new(window, cx)));
	cx.run_until_parked();

	screen.update_in(cx, |screen, window, cx| {
		screen.save(|kit| *kit = Kit::default(), window, cx);
	});
	cx.run_until_parked();
	assert_eq!(client.get::<Kit>("/brand-kit").expect("the kit"), Kit::default());

	super::dialogs::live::add_colour(Kit::default(), cx);
	let kit: Kit = client.get("/brand-kit").expect("the kit");
	assert_eq!(kit.colors.get("live_red").map(String::as_str), Some("#FF0000"));

	let image = std::env::var("STUARTY_TEST_IMAGE").expect("STUARTY_TEST_IMAGE is an image file");
	// The logo is added to the kit of the server, not to an older copy.
	upload_logo(&client, &image).expect("a logo");
	let with_logo: Kit = client.get("/brand-kit").expect("the kit");
	assert!(!with_logo.logo.is_empty());
	assert_eq!(with_logo.colors, kit.colors);

	cx.update(|window, cx| dialogs::open_font(window, cx, |_| {}));
	assert!(dialog_open(cx));
	cx.update(|window, cx| window.close_dialog(cx));
	cx.run_until_parked();

	let restored = before.clone();
	screen.update_in(cx, |screen, window, cx| {
		screen.save(move |kit| *kit = restored, window, cx);
	});
	cx.run_until_parked();
	assert_eq!(client.get::<Kit>("/brand-kit").expect("the kit").colors, before.colors);
}
