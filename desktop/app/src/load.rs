//! Runs blocking server calls off the UI thread and brings the answer back to the view that asked.

use gpui_kit::{AppContext, Context, Window};

use crate::api::{ApiError, Client};
use crate::state;

/// What a view knows about something it asked the server for.
#[derive(Debug, Default)]
pub enum Load<T> {
	#[default]
	Loading,
	Ready(T),
	Failed(ApiError),
}

impl<T> Load<T> {
	pub fn ready(&self) -> Option<&T> {
		match self {
			Self::Ready(value) => Some(value),
			Self::Loading | Self::Failed(_) => None,
		}
	}
}

impl<T> From<Result<T, ApiError>> for Load<T> {
	fn from(result: Result<T, ApiError>) -> Self {
		match result {
			Ok(value) => Self::Ready(value),
			Err(error) => Self::Failed(error),
		}
	}
}

/// Calls the server in the background, then `apply`s the answer to the view and redraws it. An answer for a view
/// that was closed meanwhile is dropped.
pub fn call<V, T>(
	cx: &mut Context<V>,
	job: impl FnOnce(&Client) -> Result<T, ApiError> + Send + 'static,
	apply: impl FnOnce(&mut V, Result<T, ApiError>, &mut Context<V>) + 'static,
) where
	V: 'static,
	T: Send + 'static,
{
	let client = state::client(cx);

	cx.spawn(async move |view, cx| {
		let result = cx.background_spawn(async move { job(&client?) }).await;

		// The only error is that the view is gone, and then nothing waits for the answer.
		let _ = view.update(cx, |view, cx| {
			apply(view, result, cx);
			cx.notify();
		});
	})
	.detach();
}

/// Like [`call`], for an `apply` that needs the window: notifications, dialogs, navigation, input values.
pub fn call_in<V, T>(
	window: &mut Window,
	cx: &mut Context<V>,
	job: impl FnOnce(&Client) -> Result<T, ApiError> + Send + 'static,
	apply: impl FnOnce(&mut V, Result<T, ApiError>, &mut Window, &mut Context<V>) + 'static,
) where
	V: 'static,
	T: Send + 'static,
{
	let client = state::client(cx);

	cx.spawn_in(window, async move |view, cx| {
		let result = cx.background_spawn(async move { job(&client?) }).await;

		let _ = view.update_in(cx, |view, window, cx| {
			apply(view, result, window, cx);
			cx.notify();
		});
	})
	.detach();
}
