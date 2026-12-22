//! Export a project as a `.vvbundle` to a file the person chooses, and import one.

use std::path::PathBuf;

use gpui_kit::component::WindowExt;
use gpui_kit::component::notification::Notification;
use gpui_kit::{Context, PathPromptOptions, Window};
use serde::Deserialize;
use serde_json::{Value, json};

use super::format::explain;
use crate::api::{ApiError, Client, encode};
use crate::load;

#[derive(Debug, Default, Deserialize)]
#[serde(default)]
struct Job {
	job_id: String,
	state: String,
	error: Value,
}

/// Calls of at most 25 s each that an export is waited for, about five minutes in all.
const WAITS: usize = 12;

/// Writes the bundle of `project` to `path`.
pub fn export_to(client: &Client, project: &str, path: &PathBuf) -> Result<(), ApiError> {
	let mut job: Job = client.post(
		&format!("/projects/{}/bundle", encode(project)),
		&json!({"wait_ms": 25_000}),
	)?;

	for _ in 0..WAITS {
		if !matches!(job.state.as_str(), "queued" | "running") {
			break;
		}

		job = client.get(&format!("/jobs/{}?wait_ms=25000", encode(&job.job_id)))?;
	}

	if job.state != "succeeded" {
		let reason = job
			.error
			.get("message")
			.and_then(Value::as_str)
			.unwrap_or(job.state.as_str());

		return Err(ApiError::Offline(format!("the export did not finish: {reason}")));
	}

	let bytes = client.get_bytes(&format!("/jobs/{}/file", encode(&job.job_id)))?;

	Ok(std::fs::write(path, bytes)?)
}

/// Imports the bundle at `path`. A bundle of a project that is already here comes in as a copy of it.
pub fn import_from(client: &Client, path: &str) -> Result<String, ApiError> {
	let import = |as_new: bool| client.post::<Value>("/projects/import", &json!({"path": path, "as_new": as_new}));
	let answer = match import(false) {
		Err(error) if error.code() == "E_ID_EXISTS" => import(true)?,
		other => other?,
	};

	Ok(answer
		.get("project_id")
		.and_then(Value::as_str)
		.unwrap_or_default()
		.to_owned())
}

/// Asks where to save, then exports.
pub fn export<V: 'static>(project: String, name: &str, window: &mut Window, cx: &mut Context<V>) {
	let folder = std::env::var_os("USERPROFILE")
		.or_else(|| std::env::var_os("HOME"))
		.map(PathBuf::from)
		.unwrap_or_default();
	let chosen = cx.prompt_for_new_path(&folder, Some(&format!("{name}.vvbundle")));

	cx.spawn_in(window, async move |view, cx| {
		// Cancelling the file window is not an error.
		let Ok(Ok(Some(path))) = chosen.await else { return };

		// The view may be gone by the time the file window closes.
		let _ = view.update_in(cx, |_, window, cx| {
			let target = path.clone();

			load::call_in(
				window,
				cx,
				move |client| export_to(client, &project, &target),
				move |_, result, window, cx| match result {
					Ok(()) => {
						window.push_notification(Notification::success(format!("Exported to {}", path.display())), cx)
					}
					Err(error) => window.push_notification(Notification::error(explain(&error)), cx),
				},
			);
		});
	})
	.detach();
}

/// Asks for a bundle and imports it; `done` receives the id of the new project.
pub fn import<V: 'static>(
	window: &mut Window,
	cx: &mut Context<V>,
	done: impl FnOnce(&mut V, String, &mut Window, &mut Context<V>) + 'static,
) {
	let chosen = cx.prompt_for_paths(PathPromptOptions {
		files: true,
		directories: false,
		multiple: false,
		prompt: Some("Import".into()),
	});

	cx.spawn_in(window, async move |view, cx| {
		let Ok(Ok(Some(paths))) = chosen.await else { return };
		let Some(path) = paths.first().map(|p| p.display().to_string()) else {
			return;
		};

		let _ = view.update_in(cx, |_, window, cx| {
			load::call_in(
				window,
				cx,
				move |client| import_from(client, &path),
				|view, result, window, cx| match result {
					Ok(id) => {
						window.push_notification(Notification::success("Bundle imported."), cx);
						done(view, id, window, cx);
					}
					Err(error) => window.push_notification(Notification::error(explain(&error)), cx),
				},
			);
		});
	})
	.detach();
}
