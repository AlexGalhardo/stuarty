//! Files of the person, chosen with the dialogs of the system, and what tells the person how it went.

use std::path::PathBuf;

use gpui_kit::component::WindowExt;
use gpui_kit::component::notification::Notification;
use gpui_kit::{AppContext, Context, PathPromptOptions, Window};

use crate::api::ApiError;

pub fn notify_error<V>(window: &mut Window, cx: &mut Context<V>, error: &ApiError) {
	let text = match error.hint() {
		Some(hint) => format!("{error} {hint}"),
		None => error.to_string(),
	};

	window.push_notification(Notification::error(text).title("Not done"), cx);
}

pub fn notify_done<V>(window: &mut Window, cx: &mut Context<V>, text: impl Into<String>) {
	window.push_notification(Notification::success(text.into()), cx);
}

/// Asks for files and hands their paths to the view; nothing happens when the person closes the dialog.
pub fn pick_files<V: 'static>(
	window: &mut Window,
	cx: &mut Context<V>,
	multiple: bool,
	then: impl FnOnce(&mut V, Vec<PathBuf>, &mut Window, &mut Context<V>) + 'static,
) {
	let paths = cx.prompt_for_paths(PathPromptOptions {
		files: true,
		directories: false,
		multiple,
		prompt: None,
	});

	cx.spawn_in(window, async move |view, cx| {
		let Ok(Ok(Some(paths))) = paths.await else {
			return;
		};

		// The only error is that the view is gone, and then nothing waits for the files.
		let _ = view.update_in(cx, |view, window, cx| then(view, paths, window, cx));
	})
	.detach();
}

/// Copies a file the server wrote to where the person wants it.
pub fn save_copy<V: 'static>(window: &mut Window, cx: &mut Context<V>, source: PathBuf) {
	let directory = source.parent().map(PathBuf::from).unwrap_or_default();
	let name = source.file_name().and_then(|name| name.to_str()).map(str::to_owned);
	let target = cx.prompt_for_new_path(&directory, name.as_deref());

	cx.spawn_in(window, async move |view, cx| {
		let Ok(Ok(Some(target))) = target.await else {
			return;
		};
		let shown = target.display().to_string();
		let copied = cx.background_spawn(async move { std::fs::copy(source, target) }).await;

		let _ = view.update_in(cx, |_, window, cx| match copied {
			Ok(_) => notify_done(window, cx, format!("Saved to {shown}")),
			Err(error) => window.push_notification(Notification::error(format!("Could not save: {error}")), cx),
		});
	})
	.detach();
}
