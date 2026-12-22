//! What the video editor reads from the server, in one pass, off the UI thread.

use serde::Deserialize;
use serde_json::Value;

use super::model::Document;
use crate::api::{ApiError, Client, encode};

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
struct Entry {
	kind: String,
	title: String,
	state: String,
	timeline_id: String,
}

#[derive(Deserialize)]
#[serde(default)]
#[derive(Default)]
struct Concise {
	name: String,
	revision: i64,
	items: Vec<Entry>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Media {
	pub asset_id: String,
	pub name: String,
	pub kind: String,
	pub state: String,
	pub width: Option<u32>,
	pub height: Option<u32>,
	pub duration_seconds: Option<f64>,
	pub has_audio: bool,
	pub trashed: bool,
}

#[derive(Debug, Clone, Default)]
pub struct Project {
	pub name: String,
	pub revision: i64,
	/// `None` for a project that has only text so far.
	pub timeline: Option<String>,
	pub timelines: Vec<(String, String)>,
	pub document: Document,
	pub media: Vec<Media>,
	pub snaps: Vec<i64>,
}

#[derive(Deserialize)]
struct WithDocument {
	revision: i64,
	document: Document,
}

#[derive(Deserialize)]
struct MediaList {
	#[serde(default)]
	assets: Vec<Media>,
}

#[derive(Deserialize)]
struct SnapPoints {
	#[serde(default)]
	points: Vec<SnapPoint>,
}

#[derive(Deserialize)]
struct SnapPoint {
	frame: i64,
}

pub fn fetch(client: &Client, id: &str, wanted: Option<&str>) -> Result<Project, ApiError> {
	let base = format!("/projects/{}", encode(id));
	let concise: Concise = client.get(&base)?;
	let timelines: Vec<(String, String)> = concise
		.items
		.into_iter()
		.filter(|entry| entry.kind == "timeline" && entry.state != "trashed" && !entry.timeline_id.is_empty())
		.map(|entry| (entry.timeline_id, entry.title))
		.collect();
	let timeline = timelines
		.iter()
		.find(|(id, _)| Some(id.as_str()) == wanted)
		.or(timelines.first())
		.map(|(id, _)| id.clone());
	let mut project = Project {
		name: concise.name,
		revision: concise.revision,
		timeline,
		timelines,
		..Project::default()
	};
	let Some(timeline) = project.timeline.clone() else {
		return Ok(project);
	};
	let query = format!("timeline_id={}", encode(&timeline));
	let document: WithDocument = client.get(&format!("{base}?detail=document&{query}"))?;
	let media: MediaList = client.get(&format!("{base}/media?limit=100&{query}"))?;
	let snaps: SnapPoints = client.get(&format!("{base}/snap-points?{query}"))?;

	project.revision = document.revision;
	project.document = document.document;
	project.media = media.assets;
	project.snaps = snaps.points.into_iter().map(|point| point.frame).collect();

	Ok(project)
}

/// The named caption styles, which the server describes as a command that changes nothing.
pub fn caption_styles(
	client: &Client,
	id: &str,
	revision: i64,
	timeline: &str,
) -> Result<Vec<(String, String)>, ApiError> {
	let answer: Value = client.post(
		&format!("/projects/{}/edit", encode(id)),
		&serde_json::json!({
			"base_revision": revision,
			"timeline_id": timeline,
			"dry_run": true,
			"operations": [{"op": "caption.list_styles", "args": {}}],
		}),
	)?;
	let styles = answer
		.pointer("/effective/0/effective/styles")
		.and_then(Value::as_array)
		.map(|styles| {
			styles
				.iter()
				.filter_map(|style| {
					Some((
						style.get("id")?.as_str()?.to_owned(),
						style.get("name")?.as_str()?.to_owned(),
					))
				})
				.collect()
		})
		.unwrap_or_default();

	Ok(styles)
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct HistoryEntry {
	pub revision: i64,
	pub actor: String,
	pub description: String,
	pub kind: String,
}

#[derive(Deserialize)]
#[serde(default)]
#[derive(Default)]
pub struct History {
	pub revision: i64,
	pub entries: Vec<HistoryEntry>,
}
