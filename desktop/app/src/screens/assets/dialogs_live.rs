use std::rc::Rc;

use gpui_kit::component::input::InputState;
use gpui_kit::{AppContext, VisualTestContext};

use super::{EditAsset, What};
use crate::screens::assets::model::Asset;
use crate::screens::projects::dialog::{self, Submit};
use crate::screens::projects::testkit::dialog_open;

fn submit(asset: &Asset, what: What, first: &str, second: &str, cx: &mut VisualTestContext) {
	let view = cx.update(|window, cx| {
		let view = cx.new(|cx| EditAsset {
			what,
			hash: asset.hash.clone(),
			first: cx.new(|cx| InputState::new(window, cx).default_value(first.to_owned())),
			second: cx.new(|cx| InputState::new(window, cx).default_value(second.to_owned())),
			error: None,
			busy: false,
			saved: Rc::new(|_| {}),
		});
		dialog::open(window, cx, "File", 480., view.clone());
		view
	});
	assert!(dialog_open(cx));
	view.update_in(cx, |view, window, cx| view.submit(window, cx));
	let open = dialog_open(cx);
	assert!(!open, "{:?}", view.read_with(cx, |v, _| v.error.clone()));
}

pub fn rename_and_describe(asset: &Asset, cx: &mut VisualTestContext) {
	submit(asset, What::Name, "renamed-by-test.png", "", cx);
	submit(asset, What::Description, "A test picture", "Owned", cx);
}
