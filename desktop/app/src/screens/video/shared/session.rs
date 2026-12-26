//! Edits are commands of the server, sent one at a time so that each one names the revision the previous one made.

use std::collections::VecDeque;
use std::time::{Duration, Instant};

use gpui_kit::{Context, Window};
use serde::Deserialize;
use serde_json::{Value, json};

use crate::api::{ApiError, Client};
use crate::load;

const POLL_EVERY: Duration = Duration::from_secs(4);
/// Matches the chrome: a person who is away is not kept signed in by an open editor.
const IDLE_AFTER: Duration = Duration::from_secs(60);

/// One step the person asked for.
#[derive(Debug, Clone, PartialEq)]
pub enum Change {
	Edit(Vec<Value>),
	Undo,
	Redo,
}

impl Change {
	pub fn op(name: &str, args: Value) -> Self {
		Self::Edit(vec![json!({ "op": name, "args": args })])
	}
}

#[derive(Debug, Default)]
pub struct Queue {
	pending: VecDeque<Change>,
	running: bool,
}

impl Queue {
	/// Returns the change to send now, or keeps it until the one in flight ends.
	pub fn push(&mut self, change: Change) -> Option<Change> {
		if self.running {
			self.pending.push_back(change);
			None
		} else {
			self.running = true;
			Some(change)
		}
	}

	/// The change in flight ended: returns the next one to send.
	pub fn finish(&mut self) -> Option<Change> {
		let next = self.pending.pop_front();
		self.running = next.is_some();
		next
	}

	/// A change failed: what was queued behind it assumed it, so it is dropped.
	pub fn clear(&mut self) {
		self.pending.clear();
		self.running = false;
	}

	pub fn is_busy(&self) -> bool {
		self.running
	}
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Applied {
	pub revision: i64,
	pub created: Vec<String>,
}

/// Sends a change to a document: `base` is `/projects/<id>`, `/images/<id>` or `/audio-docs/<id>`.
pub fn send(
	client: &Client,
	base: &str,
	revision: i64,
	timeline: Option<&str>,
	change: &Change,
) -> Result<Applied, ApiError> {
	let (action, mut body) = match change {
		Change::Edit(operations) => ("edit", json!({ "base_revision": revision, "operations": operations })),
		Change::Undo => ("undo", json!({})),
		Change::Redo => ("redo", json!({})),
	};

	if let (Some(timeline), Some(body)) = (timeline, body.as_object_mut()) {
		body.insert("timeline_id".to_owned(), timeline.into());
	}

	client.post(&format!("{base}/{action}"), &body)
}

#[derive(Deserialize)]
struct RevisionHead {
	#[serde(default)]
	revision: i64,
}

/// An editor view whose document lives on the local server and can be edited concurrently by the agent or CLI.
pub trait Revisioned: Sized + 'static {
	/// API base path of the open document (`/projects/<id>`, `/images/<id>`, or `/audio-docs/<id>`).
	fn revision_base(&self) -> String;
	/// Currently loaded document revision, or `None` while loading.
	fn current_revision(&self) -> Option<i64>;
	/// Whether a local edit command is currently in flight.
	fn is_busy(&self) -> bool;
	/// Timestamp of the last user interaction in the editor.
	fn last_input(&self) -> Instant;
	/// Reloads the document after another actor advances its revision.
	fn reload_document(&mut self, window: &mut Window, cx: &mut Context<Self>);
}

/// Polls `{base}/history?limit=1` while the editor is active and reloads whenever another actor advances the
/// document revision.
pub fn follow<V: Revisioned>(window: &mut Window, cx: &mut Context<V>) {
	cx.spawn_in(window, async move |editor, cx| {
		loop {
			cx.background_executor().timer(POLL_EVERY).await;

			let alive = editor.update_in(cx, |editor, window, cx| {
				if editor.current_revision().is_none() || editor.is_busy() || editor.last_input().elapsed() > IDLE_AFTER
				{
					return;
				}

				let path = format!("{}/history?limit=1", editor.revision_base());
				load::call_in(
					window,
					cx,
					move |client| client.get::<RevisionHead>(&path),
					|editor, result, window, cx| {
						let current = editor.current_revision();

						if let Ok(history) = result
							&& !editor.is_busy()
							&& current.is_some_and(|current| history.revision > current)
						{
							editor.reload_document(window, cx);
						}
					},
				);
			});

			if alive.is_err() {
				break;
			}
		}
	})
	.detach();
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn sends_one_change_at_a_time_in_order() {
		let mut queue = Queue::default();

		assert_eq!(queue.push(Change::Undo), Some(Change::Undo));
		assert_eq!(queue.push(Change::Redo), None);
		assert_eq!(queue.finish(), Some(Change::Redo));
		assert!(queue.is_busy());
		assert_eq!(queue.finish(), None);
		assert!(!queue.is_busy());
	}

	#[test]
	fn drops_what_followed_a_failure() {
		let mut queue = Queue::default();
		queue.push(Change::Undo);
		queue.push(Change::Redo);
		queue.clear();

		assert_eq!(queue.push(Change::Undo), Some(Change::Undo));
		assert_eq!(queue.finish(), None);
	}
}
