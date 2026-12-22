//! Edits are commands of the server, sent one at a time so that each one names the revision the previous one made.

use std::collections::VecDeque;

use serde::Deserialize;
use serde_json::{Value, json};

use crate::api::{ApiError, Client};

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
