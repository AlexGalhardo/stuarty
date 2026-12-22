//! Which text the writing studio opens with, chosen by another screen: the route carries no id.

use gpui_kit::{App, Global, Window};

use crate::app::navigate;
use crate::route::Route;

struct WantedText(Option<(String, String)>);

impl Global for WantedText {}

/// Opens the writing studio on one text of a project.
pub fn open_text(project: &str, item: &str, window: &mut Window, cx: &mut App) {
	cx.set_global(WantedText(Some((project.to_owned(), item.to_owned()))));
	navigate(Route::Writing, window, cx);
}

/// The `(project, item)` asked for, once.
pub fn take_text(cx: &mut App) -> Option<(String, String)> {
	cx.try_global::<WantedText>()?;
	cx.global_mut::<WantedText>().0.take()
}
