//! What the approvals screen reads from the server, and how it words it.

use serde::Deserialize;

use super::Previews;
use super::common::money;
use crate::api::{ApiError, Client, encode};

const PAGE: usize = 100;
/// Each pending request costs a call or two for its preview.
const PREVIEWS: usize = 25;
const EXCERPT: usize = 180;

#[derive(Debug, Clone, Default, Deserialize)]
pub struct Estimate {
	#[serde(default)]
	pub micros: i64,
	#[serde(default)]
	pub currency: String,
}

#[derive(Debug, Clone, Deserialize)]
pub struct Request {
	pub id: String,
	#[serde(default)]
	pub actor: String,
	pub kind: String,
	#[serde(default)]
	pub summary: String,
	#[serde(default)]
	pub connection_id: Option<String>,
	#[serde(default)]
	pub payload_ref: String,
	#[serde(default)]
	pub estimate: Option<Estimate>,
	pub state: String,
	#[serde(default)]
	pub reason: Option<String>,
	#[serde(default)]
	pub created_at: String,
	#[serde(default)]
	pub decided_at: Option<String>,
	#[serde(default)]
	pub expires_at: String,
}

impl Request {
	/// Micros and currency, zero when the action is free.
	pub fn cost(&self) -> (i64, &str) {
		self.estimate
			.as_ref()
			.map_or((0, ""), |estimate| (estimate.micros, estimate.currency.as_str()))
	}
}

#[derive(Deserialize)]
struct Queue {
	#[serde(default)]
	requests: Vec<Request>,
	#[serde(default)]
	total: usize,
	next_cursor: Option<String>,
}

#[derive(Debug, Clone, Deserialize)]
pub struct Connection {
	pub id: String,
	pub label: String,
	#[serde(default)]
	pub kind: String,
}

#[derive(Deserialize)]
struct Connections {
	#[serde(default)]
	connections: Vec<Connection>,
}

#[derive(Debug, Clone, Default, Deserialize)]
pub struct Ceiling {
	#[serde(default)]
	pub currency: String,
	#[serde(default)]
	pub per_day_micros: Option<i64>,
	#[serde(default)]
	pub per_item_micros: Option<i64>,
	#[serde(default)]
	pub project_id: Option<String>,
}

#[derive(Debug, Clone, Default, Deserialize)]
pub struct Spent {
	#[serde(default)]
	pub day: String,
	#[serde(default)]
	pub currency: String,
	#[serde(default)]
	pub micros: i64,
}

#[derive(Debug, Clone, Default, Deserialize)]
pub struct Cost {
	#[serde(default)]
	pub ceilings: Vec<Ceiling>,
	/// The day in UTC, which is the day the server counts the daily ceiling in.
	#[serde(default)]
	pub day: String,
	#[serde(default)]
	pub days: Vec<Spent>,
}

impl Cost {
	/// What was spent on the days that start with `prefix`: a whole date for today, nothing for
	/// all the server keeps, which is the last 30 days.
	pub fn spent(&self, prefix: &str, currency: &str) -> i64 {
		self.days
			.iter()
			.filter(|spent| spent.day.starts_with(prefix) && spent.currency == currency)
			.map(|spent| spent.micros)
			.sum()
	}

	pub fn workspace_ceiling(&self, currency: &str) -> Option<&Ceiling> {
		self.ceilings
			.iter()
			.find(|ceiling| ceiling.project_id.is_none() && ceiling.currency == currency)
	}
}

#[derive(Debug, Clone, Default, Deserialize)]
pub struct Rule {
	pub id: String,
	pub kind: String,
	#[serde(default)]
	pub connection_id: Option<String>,
	#[serde(default)]
	pub project_id: Option<String>,
	#[serde(default)]
	pub currency: Option<String>,
	#[serde(default)]
	pub per_item_micros: Option<i64>,
	#[serde(default)]
	pub per_day_micros: Option<i64>,
	#[serde(default)]
	pub enabled: bool,
}

#[derive(Deserialize)]
struct Rules {
	#[serde(default)]
	rules: Vec<Rule>,
}

/// What a request would send, read from what it refers to.
#[derive(Debug, Clone, Default)]
pub struct Preview {
	pub publication: bool,
	pub heading: String,
	pub title: String,
	pub excerpt: String,
	pub scheduled_at: Option<String>,
	/// The skill the agent had loaded, when the request comes from a chat session.
	pub skill: Option<String>,
}

#[derive(Deserialize)]
struct Publication {
	#[serde(default)]
	project_id: String,
	#[serde(default)]
	title: String,
	#[serde(default)]
	text: String,
	#[serde(default)]
	post: String,
	#[serde(default)]
	targets: Vec<Target>,
}

#[derive(Deserialize)]
struct Target {
	id: String,
	#[serde(default)]
	network: String,
	#[serde(default)]
	scheduled_at: Option<String>,
}

#[derive(Deserialize)]
struct TextBody {
	#[serde(default)]
	body: String,
}

#[derive(Deserialize)]
struct Activity {
	skill: SkillSlot,
}

#[derive(Deserialize)]
struct SkillSlot {
	#[serde(default)]
	name: String,
}

#[derive(Debug, Clone, Default)]
pub struct Data {
	pub requests: Vec<Request>,
	pub pending: usize,
	pub more: bool,
	pub connections: Vec<Connection>,
	pub cost: Cost,
	pub rules: Vec<Rule>,
	pub previews: Previews,
}

impl Data {
	pub fn destination(&self, request: &Request) -> String {
		match &request.connection_id {
			Some(id) => self.connection_label(id),
			None => "This computer".to_owned(),
		}
	}

	pub fn connection_label(&self, id: &str) -> String {
		self.connections
			.iter()
			.find(|connection| connection.id == id)
			.map_or_else(|| id.to_owned(), |connection| connection.label.clone())
	}

	pub fn budget_impact(&self, micros: i64, currency: &str) -> Option<String> {
		let cap = self.cost.workspace_ceiling(currency)?.per_day_micros?;

		if micros <= 0 || cap <= 0 {
			return None;
		}

		Some(format!(
			"{} of the daily cap of {}",
			percent(micros, cap),
			money(cap, currency)
		))
	}
}

/// A share with two decimals, computed in hundredths of a percent.
fn percent(part: i64, whole: i64) -> String {
	let hundredths = part.saturating_mul(10_000) / whole.max(1);

	if hundredths == 0 {
		return "Under 0.01%".to_owned();
	}

	format!("{}.{:02}%", hundredths / 100, hundredths % 100)
}

/// The heading of a request: what will happen, in the words of the person.
pub fn title(request: &Request, preview: Option<&Preview>, destination: &str) -> String {
	match preview {
		Some(preview) if preview.publication => format!("Publish \"{}\" to {destination}", preview.title),
		_ => {
			let what = match request.kind.as_str() {
				"text.generate" => "Generate text",
				"image.generate" => "Generate images",
				"voice.generate" => "Generate a voice-over",
				"video.generate" => "Generate a video clip",
				"chat.session" => "Give a chat session a budget",
				"chat.step" => "Continue a chat session",
				"publish.upload" => "Publish a video",
				"publish.scheduled" => "Publish on schedule",
				other => other,
			};

			format!("{what} · {destination}")
		}
	}
}

pub fn undoability(kind: &str, micros: i64) -> &'static str {
	if kind.starts_with("publish.") {
		"Goes public · cannot be undone here"
	} else if micros > 0 {
		"Paid call · cannot be undone"
	} else {
		"Runs once approved"
	}
}

/// The first words of a post, without its front matter.
fn excerpt(body: &str) -> String {
	let body = body
		.strip_prefix("---")
		.and_then(|rest| rest.split_once("\n---"))
		.map_or(body, |(_, rest)| rest);
	let words = body.split_whitespace().collect::<Vec<_>>().join(" ");

	match words.char_indices().nth(EXCERPT) {
		Some((end, _)) => format!("{}…", words.get(..end).unwrap_or_default()),
		None => words,
	}
}

/// A preview that cannot be read is left out: the summary of the request still says what it does.
fn preview(client: &Client, request: &Request) -> Option<Preview> {
	if let Some(reference) = request.payload_ref.strip_prefix("publication:") {
		let (publication, target) = reference.split_once('/')?;
		let publication: Publication = client.get(&format!("/publications/{}", encode(publication))).ok()?;
		let target = publication.targets.iter().find(|t| t.id == target);
		let post = (!publication.post.is_empty())
			.then(|| {
				client
					.get::<TextBody>(&format!(
						"/projects/{}/texts/{}",
						encode(&publication.project_id),
						encode(&publication.post)
					))
					.ok()
			})
			.flatten();
		let network = target.map(|t| t.network.clone()).unwrap_or_default();

		return Some(Preview {
			publication: true,
			heading: match &post {
				Some(_) => "BLOG POST PREVIEW".to_owned(),
				None => format!("{} PREVIEW", network.to_uppercase()),
			},
			title: publication.title,
			excerpt: excerpt(&post.map_or(publication.text, |post| post.body)),
			scheduled_at: target.and_then(|t| t.scheduled_at.clone()),
			skill: None,
		});
	}

	let session = request.payload_ref.strip_prefix("chat:")?;
	let activity: Activity = client
		.get(&format!("/chat/sessions/{}/activity", encode(session)))
		.ok()?;

	Some(Preview {
		skill: Some(activity.skill.name).filter(|name| !name.is_empty()),
		..Preview::default()
	})
}

pub fn fetch(client: &Client, all: bool) -> Result<Data, ApiError> {
	let state = if all { "all" } else { "pending" };
	let queue: Queue = client.get(&format!("/approvals?state={state}&limit={PAGE}"))?;
	let pending = if all {
		client.get::<Queue>("/approvals?state=pending&limit=1")?.total
	} else {
		queue.total
	};
	let connections: Connections = client.get("/connections")?;
	let cost: Cost = client.get("/cost")?;
	let rules: Rules = client.get("/approval-rules")?;
	let previews = queue
		.requests
		.iter()
		.take(PREVIEWS)
		.filter_map(|request| Some((request.id.clone(), preview(client, request)?)))
		.collect();

	Ok(Data {
		more: queue.next_cursor.is_some(),
		requests: queue.requests,
		pending,
		connections: connections.connections,
		cost,
		rules: rules.rules,
		previews,
	})
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn an_excerpt_skips_the_front_matter_and_is_cut() {
		assert_eq!(excerpt("---\ntitle: A\n---\n\nHello\n there."), "Hello there.");
		assert_eq!(excerpt("Plain"), "Plain");
		assert_eq!(excerpt(&"é".repeat(EXCERPT + 5)).chars().count(), EXCERPT + 1);
	}

	#[test]
	fn spend_is_counted_by_day_and_in_all_of_one_currency() {
		let spent = |day: &str, currency: &str, micros| Spent {
			day: day.to_owned(),
			currency: currency.to_owned(),
			micros,
		};
		let cost = Cost {
			days: vec![
				spent("2026-12-22", "USD", 10),
				spent("2026-12-01", "USD", 5),
				spent("2026-11-30", "USD", 100),
				spent("2026-12-22", "EUR", 7),
			],
			..Cost::default()
		};

		assert_eq!(cost.spent("2026-12-22", "USD"), 10);
		assert_eq!(cost.spent("", "USD"), 115);
	}

	#[test]
	fn a_share_is_shown_with_two_decimals() {
		assert_eq!(percent(4_740, 5_000_000), "0.09%");
		assert_eq!(percent(1, 5_000_000), "Under 0.01%");
		assert_eq!(percent(2_500_000, 5_000_000), "50.00%");
	}
}
