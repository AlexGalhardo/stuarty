//! The writes of the calendar. Schedule, send now and retry only ask for approval: the server sends nothing before
//! the person approves it.

use std::path::PathBuf;

use gpui_kit::{Context, Window};
use serde_json::{Value, json};

use super::PublishingScreen;
use crate::api::{ApiError, Client, encode};
use crate::load;
use crate::screens::approvals::common::{confirm, done, failed, text};
use crate::screens::history::clock::Day;
use crate::state;

/// The answer of the server to a post on a quiet day, which a person may confirm.
fn needs_quiet_yes(error: &ApiError) -> bool {
	matches!(error, ApiError::Problem(problem) if problem.path == "confirm_quiet_day")
}

/// What asking to publish came to. A rule the person wrote may approve at once, and then nothing waits.
fn asked_message(publication: &Value) -> &'static str {
	let waits = publication["targets"]
		.as_array()
		.is_some_and(|targets| targets.iter().any(|target| target["state"] == "waiting_approval"));

	if waits {
		"It waits for your approval."
	} else {
		"Accepted. One of your rules approved it."
	}
}

/// `HH:MM` of a 24 hour clock, padded.
pub fn read_time(text: &str) -> Option<String> {
	let (hour, minute) = text.trim().split_once(':')?;
	let hour: u32 = hour.parse().ok()?;
	let minute: u32 = minute.parse().ok()?;

	(hour < 24 && minute < 60).then(|| format!("{hour:02}:{minute:02}"))
}

impl PublishingScreen {
	/// The date and time typed, as the server reads them in the zone of the person.
	pub(super) fn typed_time(&self, cx: &gpui_kit::App) -> Option<String> {
		let day = Day::parse(&text(&self.when_date, cx))?;
		let time = read_time(&text(&self.when_time, cx))?;

		Some(format!("{}T{time}", day.iso()))
	}

	/// Runs a write, then reads the calendar and the approval count again.
	pub(super) fn write(
		&mut self,
		window: &mut Window,
		cx: &mut Context<Self>,
		message: &'static str,
		job: impl FnOnce(&Client) -> Result<Value, ApiError> + Send + 'static,
	) {
		self.busy = true;
		cx.notify();

		load::call_in(window, cx, job, move |screen, result, window, cx| {
			screen.busy = false;

			match result {
				Ok(_) => {
					screen.duplicating = None;
					done(window, cx, message);
				}
				Err(error) => failed(window, cx, &error),
			}

			screen.reload(window, cx);
			screen.count_approvals(cx);
		});
	}

	fn count_approvals(&self, cx: &mut Context<Self>) {
		#[derive(serde::Deserialize)]
		struct Pending {
			total: usize,
		}

		load::call(
			cx,
			|client| client.get::<Pending>("/approvals?state=pending&limit=1"),
			|_, result, cx| {
				// The shell reads the count again by itself when this one fails.
				if let Ok(pending) = result {
					state::update(cx, |state| state.pending_approvals = pending.total);
				}
			},
		);
	}

	/// Asks to publish: `action` is `schedule`, `send-now` or `retry`. A quiet day asks the person first.
	pub(super) fn ask(
		&mut self,
		publication: String,
		action: &'static str,
		body: Value,
		window: &mut Window,
		cx: &mut Context<Self>,
	) {
		let path = format!("/publications/{}/{action}", encode(&publication));
		let sent = body.clone();
		self.busy = true;
		cx.notify();

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>(&path, &sent),
			move |screen, result: Result<Value, ApiError>, window, cx| {
				screen.busy = false;

				match result {
					Ok(asked) => done(window, cx, asked_message(&asked)),
					Err(error) if needs_quiet_yes(&error) && body.get("confirm_quiet_day").is_none() => {
						let mut again = body.clone();
						again["confirm_quiet_day"] = true.into();

						confirm(
							window,
							cx,
							"Publish on a quiet day?",
							"You marked that day as quiet.",
							"Publish anyway",
							move |screen, window, cx| {
								screen.ask(publication.clone(), action, again.clone(), window, cx);
							},
						);
					}
					Err(error) => failed(window, cx, &error),
				}

				screen.reload(window, cx);
				screen.count_approvals(cx);
			},
		);
	}

	pub(super) fn cancel_target(
		&mut self,
		publication: &str,
		target: &str,
		window: &mut Window,
		cx: &mut Context<Self>,
	) {
		let path = format!("/publications/{}/cancel", encode(publication));
		let body = json!({"target_id": target});

		self.write(window, cx, "Cancelled.", move |client| client.post(&path, &body));
	}

	pub(super) fn duplicate(&mut self, publication: &str, target: &str, window: &mut Window, cx: &mut Context<Self>) {
		let Some(at) = self.typed_time(cx) else {
			failed(
				window,
				cx,
				&ApiError::Local("Write the day as YYYY-MM-DD and the time as HH:MM.".to_owned()),
			);
			return;
		};
		let path = format!("/publications/{}/duplicate", encode(publication));
		// The target is named: without it the server leaves cancelled ones out.
		let body = json!({"target_id": target, "at": at, "zone": self.clock.zone});

		self.write(window, cx, "Copied as a draft.", move |client| {
			client.post(&path, &body)
		});
	}

	/// Keeps the note and the theme of the day chosen; an empty text clears them.
	pub(super) fn mark_day(&mut self, theme: Option<String>, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/calendar/days/{}", self.selected.iso());
		let mut body = json!({"note": text(&self.note, cx), "zone": self.clock.zone});

		if let Some(theme) = theme {
			body["theme"] = theme.into();
		}

		self.write(window, cx, "Day saved.", move |client| client.put(&path, &body));
	}

	pub(super) fn mark_quiet(&mut self, quiet: bool, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/calendar/quiet/{}", self.selected.iso());
		let body = json!({"quiet": quiet, "zone": self.clock.zone});
		let message = if quiet { "Marked as quiet." } else { "No longer quiet." };

		self.write(window, cx, message, move |client| client.put(&path, &body));
	}

	/// Saves the targets of the month shown as an `.ics` file where the person chooses.
	pub(super) fn export_ics(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let home = std::env::var_os(if cfg!(windows) { "USERPROFILE" } else { "HOME" })
			.map(PathBuf::from)
			.unwrap_or_default();
		let chosen = cx.prompt_for_new_path(&home, Some("stuarty-calendar.ics"));

		cx.spawn_in(window, async move |screen, cx| {
			// A dialog closed with no choice writes nothing.
			let Ok(Ok(Some(path))) = chosen.await else { return };

			let _ = screen.update_in(cx, |screen, window, cx| screen.write_ics(path, window, cx));
		})
		.detach();
	}

	pub(super) fn write_ics(&mut self, path: PathBuf, window: &mut Window, cx: &mut Context<Self>) {
		let (from, until) = self.range();
		let query = format!(
			"/calendar/export?from={}&to={}&zone={}",
			from.iso(),
			until.iso(),
			encode(&self.clock.zone)
		);

		load::call_in(
			window,
			cx,
			move |client| {
				let calendar = client.get_bytes(&query)?;
				std::fs::write(&path, calendar)
					.map_err(|error| ApiError::Local(format!("Cannot write {}: {error}", path.display())))?;

				Ok(path.display().to_string())
			},
			|_, result, window, cx| match result {
				Ok(path) => done(window, cx, format!("Calendar saved to {path}")),
				Err(error) => failed(window, cx, &error),
			},
		);
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn a_post_a_rule_approved_is_not_said_to_wait() {
		let answer = |state: &str| json!({"targets": [{"state": "published"}, {"state": state}]});

		assert_eq!(
			asked_message(&answer("waiting_approval")),
			"It waits for your approval."
		);
		assert_eq!(
			asked_message(&answer("scheduled")),
			"Accepted. One of your rules approved it."
		);
	}

	#[test]
	fn reads_a_time_of_day() {
		assert_eq!(read_time(" 9:05 "), Some("09:05".to_owned()));
		assert_eq!(read_time("23:59"), Some("23:59".to_owned()));
		assert_eq!(read_time("24:00"), None);
		assert_eq!(read_time("12"), None);
		assert_eq!(read_time("12:60"), None);
	}
}
