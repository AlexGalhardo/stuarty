//! A job of the server (export, transcription) followed until it ends.

use std::time::Duration;

use gpui_kit::{AppContext, Context, Window};
use serde::Deserialize;
use serde_json::Value;

use crate::api::{ApiError, Client, encode};
use crate::state;

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct JobProblem {
	pub message: String,
	pub hint: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Job {
	pub job_id: String,
	pub state: String,
	pub progress: f32,
	pub message: Option<String>,
	pub error: Option<JobProblem>,
	pub result: Option<Value>,
}

impl Job {
	pub fn is_running(&self) -> bool {
		matches!(self.state.as_str(), "queued" | "running")
	}

	pub fn succeeded(&self) -> bool {
		self.state == "succeeded"
	}

	/// What to tell the person when it did not succeed.
	pub fn problem(&self) -> Option<String> {
		if self.is_running() || self.succeeded() {
			return None;
		}

		// A batch says what went wrong in its item, not in the job itself.
		let item = self
			.result
			.as_ref()
			.and_then(|result| result.pointer("/batch/items/0/error/message"))
			.and_then(Value::as_str);

		Some(match &self.error {
			Some(error) if !error.message.is_empty() => format!("{} {}", error.message, error.hint),
			_ => item.map_or_else(|| format!("The job ended as {}.", self.state), str::to_owned),
		})
	}
}

/// Asks for the job until it ends or the view is gone, handing every answer to `apply`.
pub fn watch<V: 'static>(
	window: &mut Window,
	cx: &mut Context<V>,
	job_id: String,
	apply: impl Fn(&mut V, Result<Job, ApiError>, &mut Window, &mut Context<V>) + 'static,
) {
	let client = state::client(cx);
	let path = format!("/jobs/{}?wait_ms=1000", encode(&job_id));

	cx.spawn_in(window, async move |view, cx| {
		loop {
			let (client, path) = (client.clone(), path.clone());
			let result = cx
				.background_spawn(async move { client.and_then(|client: Client| client.get::<Job>(&path)) })
				.await;
			let again = result.as_ref().is_ok_and(Job::is_running);
			let alive = view.update_in(cx, |view, window, cx| {
				apply(view, result, window, cx);
				cx.notify();
			});

			if alive.is_err() || !again {
				break;
			}

			cx.background_executor().timer(Duration::from_millis(300)).await;
		}
	})
	.detach();
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn reads_the_reason_of_a_failed_batch() {
		let job: Job = serde_json::from_value(serde_json::json!({
			"state": "failed",
			"result": {"batch": {"items": [{"error": {"message": "no encoder"}}]}},
		}))
		.unwrap_or_default();

		assert_eq!(job.problem().as_deref(), Some("no encoder"));
	}

	#[test]
	fn a_running_job_has_no_problem() {
		let job = Job {
			state: "running".to_owned(),
			..Job::default()
		};

		assert!(job.is_running());
		assert_eq!(job.problem(), None);
	}
}
