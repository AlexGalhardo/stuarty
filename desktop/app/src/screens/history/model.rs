//! The activity of the workspace (SDD-000 and epic 111), and the change behind a revision.

use serde::Deserialize;
use serde_json::Value;

use crate::api::{ApiError, Client, encode};

pub const PAGE: usize = 60;

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Entry {
	pub id: String,
	pub at: String,
	pub actor: String,
	pub actor_kind: String,
	pub actor_label: String,
	pub action: String,
	pub project_id: String,
	pub project_name: String,
	pub subject_id: String,
	pub subject_kind: String,
	pub revision: i64,
	pub details: Value,
}

impl Entry {
	/// Who did it, as the person reads it.
	pub fn who(&self) -> String {
		if self.actor_kind == "human" && matches!(self.actor.as_str(), "local:ui" | "local:cli") {
			"You".to_owned()
		} else {
			self.actor_label.clone()
		}
	}

	/// The document whose revisions can be compared and gone back to.
	pub fn document(&self) -> Option<Document> {
		let kind = match self.subject_kind.as_str() {
			"video" => Kind::Video,
			"image" => Kind::Image,
			"text" => Kind::Text,
			_ => return None,
		};

		(self.revision > 0).then(|| Document {
			kind,
			project: self.project_id.clone(),
			id: self.subject_id.clone(),
			revision: self.revision,
		})
	}

	/// `caption.style` on a project reads "Caption style · Reels".
	pub fn title(&self) -> String {
		let mut words = self.action.replace(['.', '_', '-'], " ");

		if let Some(first) = words.get(..1) {
			let upper = first.to_uppercase();
			words.replace_range(..1, &upper);
		}

		let place = if self.project_name.is_empty() {
			self.subject_id.as_str()
		} else {
			self.project_name.as_str()
		};

		if place.is_empty() {
			words
		} else {
			format!("{words} · {place}")
		}
	}

	pub fn matches(&self, query: &str) -> bool {
		let query = query.to_lowercase();

		query.is_empty()
			|| [&self.action, &self.project_name, &self.subject_id, &self.actor_label]
				.iter()
				.any(|part| part.to_lowercase().contains(&query))
	}
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Kind {
	Video,
	Image,
	Text,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Document {
	pub kind: Kind,
	pub project: String,
	pub id: String,
	pub revision: i64,
}

impl Document {
	fn path(&self) -> String {
		match self.kind {
			Kind::Video => format!("/projects/{}", encode(&self.project)),
			Kind::Image => format!("/images/{}", encode(&self.id)),
			Kind::Text => format!("/projects/{}/texts/{}", encode(&self.project), encode(&self.id)),
		}
	}

	/// The query naming the timeline, which a project with several needs.
	fn timeline(&self) -> String {
		match self.kind {
			Kind::Video => format!("&timeline_id={}", encode(&self.id)),
			Kind::Image | Kind::Text => String::new(),
		}
	}

	pub fn revert_path(&self) -> String {
		format!("{}/revert", self.path())
	}

	pub fn revert_body(&self) -> Value {
		let mut body = serde_json::json!({"revision": self.revision - 1});

		if self.kind == Kind::Video {
			body["timeline_id"] = self.id.clone().into();
		}

		body
	}

	/// Where a checkpoint naming this revision is kept; a text has none.
	pub fn checkpoints_path(&self) -> Option<String> {
		(self.kind != Kind::Text).then(|| format!("{}/checkpoints", self.path()))
	}
}

/// One line of the change a revision made.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Change {
	Added(String),
	Removed(String),
	Changed(String),
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Checkpoint {
	pub name: String,
	pub revision: i64,
}

/// What the server says about the chosen revision.
#[derive(Debug, Clone, Default)]
pub struct Detail {
	pub changes: Vec<Change>,
	pub checkpoints: Vec<Checkpoint>,
}

#[derive(Deserialize)]
struct Diff {
	#[serde(default)]
	entries: Vec<DiffEntry>,
}

#[derive(Deserialize)]
struct DiffEntry {
	#[serde(default)]
	verb: String,
	#[serde(default)]
	line: String,
}

#[derive(Deserialize)]
struct Revisions {
	diff: Option<TextDiff>,
}

#[derive(Deserialize)]
struct TextDiff {
	#[serde(default)]
	hunks: Vec<Hunk>,
}

#[derive(Deserialize)]
struct Hunk {
	#[serde(default)]
	op: String,
	#[serde(default)]
	text: String,
}

#[derive(Deserialize)]
struct Checkpoints {
	#[serde(default)]
	checkpoints: Vec<Checkpoint>,
}

fn change_of(verb: &str, line: String) -> Change {
	match verb {
		"added" | "add" => Change::Added(line),
		"removed" | "remove" | "deleted" => Change::Removed(line),
		_ => Change::Changed(line),
	}
}

pub fn detail(client: &Client, document: &Document) -> Result<Detail, ApiError> {
	let (from, to) = (document.revision - 1, document.revision);
	let changes = match document.kind {
		// The first revision has nothing before it.
		_ if from < 1 && document.kind != Kind::Video => Vec::new(),
		Kind::Text => client
			.get::<Revisions>(&format!("{}/revisions?from={from}&to={to}", document.path()))?
			.diff
			.map(|diff| diff.hunks)
			.unwrap_or_default()
			.into_iter()
			.filter(|hunk| hunk.op != "equal")
			.map(|hunk| change_of(&hunk.op, hunk.text))
			.collect(),
		Kind::Video | Kind::Image => client
			.get::<Diff>(&format!(
				"{}/diff?from={from}&until={to}{}",
				document.path(),
				document.timeline()
			))?
			.entries
			.into_iter()
			.map(|entry| change_of(&entry.verb, entry.line))
			.collect(),
	};
	let checkpoints = match document.checkpoints_path() {
		Some(path) => {
			let query = document.timeline().replacen('&', "?", 1);

			client.get::<Checkpoints>(&format!("{path}{query}"))?.checkpoints
		}
		None => Vec::new(),
	};

	Ok(Detail { changes, checkpoints })
}

#[derive(Debug, Deserialize)]
pub struct Page {
	#[serde(default)]
	pub entries: Vec<Entry>,
	pub next_cursor: Option<String>,
}

pub fn page(client: &Client, actors: &str, cursor: Option<&str>) -> Result<Page, ApiError> {
	let mut path = format!("/history?limit={PAGE}&actor_kind={actors}");

	if let Some(cursor) = cursor {
		path.push_str("&cursor=");
		path.push_str(&encode(cursor));
	}

	client.get(&path)
}

#[cfg(test)]
mod tests {
	use super::*;

	fn entry(kind: &str, revision: i64) -> Entry {
		Entry {
			action: "caption.set_style".to_owned(),
			project_id: "prj_1".to_owned(),
			project_name: "Reels".to_owned(),
			subject_id: "tl_1".to_owned(),
			subject_kind: kind.to_owned(),
			revision,
			..Entry::default()
		}
	}

	#[test]
	fn titles_say_the_action_and_the_place() {
		assert_eq!(entry("video", 1).title(), "Caption set style · Reels");
		assert_eq!(Entry::default().title(), "");
		assert!(entry("video", 1).matches("REEL"));
		assert!(!entry("video", 1).matches("blog"));
	}

	#[test]
	fn a_revision_of_a_document_can_be_gone_back_from() {
		let document = entry("video", 8).document();
		assert_eq!(
			document.as_ref().map(Document::revert_path),
			Some("/projects/prj_1/revert".to_owned())
		);
		assert_eq!(
			document.map(|d| d.revert_body()),
			Some(serde_json::json!({"revision": 7, "timeline_id": "tl_1"}))
		);
		assert_eq!(entry("", 3).document(), None);
		assert_eq!(entry("text", 0).document(), None);
		assert_eq!(entry("text", 2).document().and_then(|d| d.checkpoints_path()), None);
	}
}
