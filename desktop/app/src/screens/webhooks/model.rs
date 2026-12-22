//! What the webhooks screen reads.

use serde::Deserialize;

use crate::api::{ApiError, Client};
use crate::ui::Tone;

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct LastDelivery {
	pub state: String,
	pub status: i64,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Webhook {
	pub id: String,
	pub name: String,
	pub url: String,
	pub events: Vec<String>,
	pub enabled: bool,
	pub last_delivery: Option<LastDelivery>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Event {
	pub name: String,
	pub description: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Attempt {
	pub n: usize,
	pub status: i64,
	pub duration_ms: i64,
	pub error: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Delivery {
	pub id: String,
	pub event: String,
	pub state: String,
	pub at: String,
	pub attempts: usize,
	pub max_attempts: usize,
	pub last_status: i64,
	pub last_error: String,
	pub attempt_log: Vec<Attempt>,
}

#[derive(Debug, Clone, Default)]
pub struct Data {
	pub webhooks: Vec<Webhook>,
	pub events: Vec<Event>,
}

#[derive(Deserialize)]
struct Webhooks {
	#[serde(default)]
	webhooks: Vec<Webhook>,
}

#[derive(Deserialize)]
struct Events {
	#[serde(default)]
	events: Vec<Event>,
}

#[derive(Deserialize)]
struct Deliveries {
	#[serde(default)]
	deliveries: Vec<Delivery>,
}

pub fn fetch(client: &Client) -> Result<Data, ApiError> {
	let webhooks: Webhooks = client.get("/webhooks")?;
	let events: Events = client.get("/webhook-events")?;

	Ok(Data {
		webhooks: webhooks.webhooks,
		events: events.events,
	})
}

pub fn deliveries(client: &Client, path: &str) -> Result<Vec<Delivery>, ApiError> {
	Ok(client.get::<Deliveries>(path)?.deliveries)
}

/// A state of a delivery as a colour and a short text with the status the receiver answered.
pub fn verdict(state: &str, status: i64) -> (Tone, String) {
	let tone = match state {
		"delivered" | "succeeded" | "ok" => Tone::Success,
		"failed" | "dead" | "gave_up" => Tone::Danger,
		_ => Tone::Warning,
	};
	let label = state.replace('_', " ");

	if status > 0 {
		(tone, format!("{status} {label}"))
	} else {
		(tone, label)
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn a_verdict_names_the_status_when_there_is_one() {
		assert_eq!(verdict("delivered", 200), (Tone::Success, "200 delivered".to_owned()));
		assert_eq!(verdict("failed", 0), (Tone::Danger, "failed".to_owned()));
		assert_eq!(verdict("waiting_retry", 500).0, Tone::Warning);
	}
}
