//! What the calendar reads (SDD-020), and the words it uses for networks and states.

use serde::Deserialize;

use crate::api::{ApiError, Client, encode};
use crate::screens::history::clock::{Day, parse_instant};
use crate::ui::Tone;

const PAGE: usize = 500;

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Fields {
	pub title: String,
	pub description: String,
	pub tags: Vec<String>,
	pub visibility: String,
	pub made_for_kids: Option<bool>,
	pub ai_disclosure: bool,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Failure {
	pub message: String,
	pub hint: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Target {
	pub id: String,
	pub connection_id: String,
	pub network: String,
	pub state: String,
	pub scheduled_at: Option<String>,
	pub published_at: Option<String>,
	pub url: String,
	pub error: Option<Failure>,
	pub fields: Fields,
}

impl Target {
	/// When the target goes or went out.
	pub fn at(&self) -> Option<i64> {
		self.published_at
			.as_deref()
			.or(self.scheduled_at.as_deref())
			.and_then(parse_instant)
	}
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Publication {
	pub id: String,
	pub project_id: String,
	pub title: String,
	pub text: String,
	pub post: String,
	pub export: String,
	pub targets: Vec<Target>,
}

#[derive(Deserialize)]
struct Publications {
	#[serde(default)]
	publications: Vec<Publication>,
	#[serde(default)]
	total: usize,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct DayMark {
	pub date: String,
	pub note: String,
	pub theme: String,
	pub quiet: bool,
}

/// A weekly slot: a reminder of when to post, which sends nothing.
#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct SlotRule {
	pub id: String,
	pub network: String,
	pub time: String,
	pub weekday: String,
	pub zone: String,
}

/// One occurrence of a slot inside the range shown.
#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Slot {
	pub date: String,
	pub time: String,
	pub network: String,
	pub filled: Option<serde_json::Value>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
struct Plan {
	days: Vec<DayMark>,
	rules: Vec<SlotRule>,
	slots: Vec<Slot>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Connection {
	pub id: String,
	pub kind: String,
	pub label: String,
}

#[derive(Deserialize)]
struct Connections {
	#[serde(default)]
	connections: Vec<Connection>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Limits {
	pub visibilities: Vec<String>,
	pub needs_kids_declaration: bool,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Network {
	pub network: String,
	pub name: String,
	pub limits: Limits,
	pub post_cost_micros: i64,
	pub post_cost_currency: String,
}

#[derive(Deserialize)]
struct Networks {
	#[serde(default)]
	networks: Vec<Network>,
}

/// A connection a publication can go to.
#[derive(Debug, Clone, PartialEq)]
pub struct Destination {
	pub connection_id: String,
	pub network: String,
	pub label: String,
}

impl Destination {
	/// A blog destination takes a text post; a social network takes a video.
	pub fn takes_posts(&self) -> bool {
		self.network.starts_with("blog_")
	}
}

#[derive(Debug, Clone, Default)]
pub struct Data {
	pub publications: Vec<Publication>,
	pub total: usize,
	pub days: Vec<DayMark>,
	pub rules: Vec<SlotRule>,
	pub slots: Vec<Slot>,
	pub destinations: Vec<Destination>,
	pub networks: Vec<Network>,
}

impl Data {
	pub fn day(&self, day: Day) -> Option<&DayMark> {
		let date = day.iso();

		self.days.iter().find(|mark| mark.date == date)
	}

	pub fn network(&self, id: &str) -> Option<&Network> {
		self.networks.iter().find(|network| network.network == id)
	}

	pub fn network_name(&self, id: &str) -> String {
		match self.network(id) {
			Some(network) => network.name.clone(),
			None => network_name(id),
		}
	}

	pub fn destination_label(&self, connection: &str) -> String {
		self.destinations
			.iter()
			.find(|destination| destination.connection_id == connection)
			.map_or_else(|| "a removed connection".to_owned(), |d| d.label.clone())
	}

	/// The names the network filter offers: those of the destinations and of what was planned.
	pub fn filters(&self) -> Vec<String> {
		let planned = self
			.publications
			.iter()
			.flat_map(|p| p.targets.iter().map(|t| t.network.as_str()));
		let mut names: Vec<String> = self
			.destinations
			.iter()
			.map(|d| d.network.as_str())
			.chain(planned)
			.map(short_name)
			.collect();

		names.sort();
		names.dedup();
		names
	}

	pub fn waiting(&self) -> usize {
		self.publications
			.iter()
			.flat_map(|p| p.targets.iter())
			.filter(|t| t.state == "waiting_approval")
			.count()
	}
}

pub fn network_name(id: &str) -> String {
	match id {
		"youtube" => "YouTube",
		"tiktok" => "TikTok",
		"instagram" => "Instagram",
		"facebook" => "Facebook",
		"linkedin" => "LinkedIn",
		"x" => "X",
		"blog_files" => "Blog (files)",
		"blog_wordpress" => "Blog (WordPress)",
		"blog_webhook" | "blog_webhook_local" => "Blog (webhook)",
		"blog_api" => "Blog (read API)",
		other => other,
	}
	.to_owned()
}

/// The name a chip and a filter show: every blog destination is a blog.
pub fn short_name(id: &str) -> String {
	if id.starts_with("blog_") {
		"Blog".to_owned()
	} else {
		network_name(id)
	}
}

/// What a state of a target means to the person, and its colour.
pub fn state_of(state: &str) -> (Tone, &'static str) {
	match state {
		"draft" | "prepared" => (Tone::Neutral, "Draft"),
		"waiting_approval" => (Tone::Warning, "Waiting for your approval"),
		"approved" | "scheduled" => (Tone::Accent, "Scheduled"),
		"uploading" | "publishing" => (Tone::Accent, "Going out"),
		"processing" => (Tone::Accent, "Processing at the network"),
		"published" => (Tone::Success, "Published"),
		"sent_as_draft" => (Tone::Success, "Sent as a draft"),
		"failed" => (Tone::Danger, "Failed"),
		"missed" => (Tone::Danger, "Missed its time"),
		"cancelled" => (Tone::Neutral, "Cancelled"),
		_ => (Tone::Neutral, "Unknown state"),
	}
}

pub fn has_gone_out(state: &str) -> bool {
	matches!(
		state,
		"published" | "sent_as_draft" | "uploading" | "publishing" | "processing"
	)
}

pub fn fetch(client: &Client, from: Day, until: Day, zone: &str) -> Result<Data, ApiError> {
	let plan: Plan = client.get(&format!(
		"/calendar/plan?from={}&to={}&zone={}",
		from.iso(),
		until.iso(),
		encode(zone)
	))?;
	// Read whole, not by range: drafts with no time and the list view need every one.
	let publications: Publications = client.get(&format!("/publications?limit={PAGE}"))?;
	let connections: Connections = client.get("/connections")?;
	let networks: Networks = client.get("/social/networks")?;
	let destinations = connections
		.connections
		.into_iter()
		.filter(|c| c.kind.starts_with("blog_") || networks.networks.iter().any(|n| n.network == c.kind))
		.map(|c| Destination {
			connection_id: c.id,
			network: c.kind,
			label: c.label,
		})
		.collect();

	Ok(Data {
		publications: publications.publications,
		total: publications.total,
		days: plan.days,
		rules: plan.rules,
		slots: plan.slots,
		destinations,
		networks: networks.networks,
	})
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn filters_name_each_network_once() {
		let destination = |network: &str| Destination {
			connection_id: "con".to_owned(),
			network: network.to_owned(),
			label: "l".to_owned(),
		};
		let data = Data {
			destinations: vec![
				destination("blog_api"),
				destination("blog_files"),
				destination("youtube"),
			],
			..Data::default()
		};

		assert_eq!(data.filters(), ["Blog", "YouTube"]);
	}

	#[test]
	fn a_published_target_is_placed_when_it_went_out() {
		let target = Target {
			scheduled_at: Some("1970-01-01T00:00:10Z".to_owned()),
			published_at: Some("1970-01-01T00:00:20Z".to_owned()),
			..Target::default()
		};

		assert_eq!(target.at(), Some(20));
		assert_eq!(Target::default().at(), None);
	}
}
