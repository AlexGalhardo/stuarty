//! Drives the media library against a real server.

// A test stops at the first thing that is not there.
#![allow(clippy::expect_used)]

use gpui_kit::component::WindowExt;
use gpui_kit::{AppContext, TestAppContext};

use super::model::{Asset, asset_path};
use super::{AssetsScreen, dialogs};
use crate::load::Load;
use crate::screens::projects::generate::{self, Target};
use crate::screens::projects::testkit::{dialog_open, unique, window};

#[gpui_kit::test]
#[ignore = "needs a running server, see testkit"]
fn imports_tags_and_renames_a_file(cx: &mut TestAppContext) {
	let (client, cx) = window(cx);
	// A small picture of its own, so that the import is not a duplicate of another run.
	let name = unique("asset").replace(' ', "-");
	let path = std::env::temp_dir().join(format!("{name}.svg"));
	let file = std::env::var("STUARTY_TEST_IMAGE").expect("STUARTY_TEST_IMAGE is an image file");
	std::fs::copy(file, &path).expect("copied");

	let screen = cx.update(|window, cx| cx.new(|cx| AssetsScreen::new(window, cx)));
	cx.run_until_parked();
	screen.update_in(cx, |screen, window, cx| {
		screen.import(vec![path.display().to_string()], window, cx)
	});
	cx.run_until_parked();

	let hash = screen.read_with(cx, |screen, _| match &screen.library {
		Load::Ready(library) => library.assets.first().map(|a| a.hash.clone()),
		_ => None,
	});
	let hash = hash.expect("a file in the library");
	screen.update(cx, |screen, cx| screen.select(hash.clone(), cx));
	cx.run_until_parked();

	screen.update_in(cx, |screen, window, cx| {
		screen
			.tag_input
			.update(cx, |input, cx| input.set_value("live-test", window, cx));
		screen.add_tag(window, cx);
	});
	cx.run_until_parked();
	let asset: Asset = client.get(&asset_path(&hash)).expect("the file");
	assert!(asset.tags.iter().any(|t| t == "live-test"), "{:?}", asset.tags);

	screen.update_in(cx, |screen, window, cx| {
		screen.put(asset_path(&hash), serde_json::json!({"reusable": true}), window, cx);
	});
	cx.run_until_parked();
	let asset: Asset = client.get(&asset_path(&hash)).expect("the file");
	assert!(asset.reusable);

	super::dialogs::live::rename_and_describe(&asset, cx);
	let changed: Asset = client.get(&asset_path(&hash)).expect("the file");
	assert_eq!(changed.name, "renamed-by-test.png");
	assert_eq!(changed.origin.rights_note, "Owned");

	screen.update_in(cx, |screen, window, cx| screen.reveal("sha256:0", window, cx));
	cx.run_until_parked();
	cx.update(|window, cx| dialogs::describe(&changed, window, cx, |_| {}));
	assert!(dialog_open(cx));
	cx.update(|window, cx| window.close_dialog(cx));
	cx.run_until_parked();
	cx.update(|window, cx| generate::open(Target::Image, window, cx));
	assert!(dialog_open(cx));
	std::fs::remove_file(path).ok();
}
