//! The texts of the studio and their revisions (SDD-019).

use serde::Deserialize;

use crate::api::{ApiError, Client, encode};
use crate::screens::projects::model::{Workflow, project_detail};

/// Pages the list of texts is followed for.
const MAX_PAGES: usize = 10;

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Doc {
	pub id: String,
	pub project_id: String,
	pub project_name: String,
	pub title: String,
	pub text_kind: String,
	pub words: usize,
	pub reading_minutes: usize,
	pub revision: i64,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Revision {
	pub revision: i64,
	pub actor: String,
	pub source: String,
	pub model: String,
	pub created_at: String,
	pub reverted_to: Option<i64>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Hunk {
	pub op: String,
	pub text: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Issue {
	pub message: String,
}

/// One text with what the panels beside it show.
pub struct Opened {
	pub doc: Doc,
	pub body: String,
	pub revisions: Vec<Revision>,
	pub workflow: Workflow,
}

#[derive(Deserialize)]
struct Read {
	#[serde(default)]
	body: String,
	item: Doc,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Revisions {
	revisions: Vec<Revision>,
	diff: Option<Diff>,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Diff {
	hunks: Vec<Hunk>,
}

pub fn text_path(project: &str, item: &str) -> String {
	format!("/projects/{}/texts/{}", encode(project), encode(item))
}

pub fn list(client: &Client) -> Result<Vec<Doc>, ApiError> {
	#[derive(Deserialize)]
	struct Page {
		#[serde(default)]
		texts: Vec<Doc>,
		#[serde(default)]
		next_cursor: Option<String>,
	}

	let mut all = Vec::new();
	let mut cursor = String::new();

	for _ in 0..MAX_PAGES {
		let after = if cursor.is_empty() {
			String::new()
		} else {
			format!("&cursor={}", encode(&cursor))
		};
		let page: Page = client.get(&format!("/texts?limit=100{after}"))?;
		all.extend(page.texts);

		match page.next_cursor {
			Some(next) if !next.is_empty() => cursor = next,
			_ => break,
		}
	}

	Ok(all)
}

pub fn open(client: &Client, project: &str, item: &str) -> Result<Opened, ApiError> {
	let path = text_path(project, item);
	let read: Read = client.get(&path)?;
	let revisions: Revisions = client.get(&format!("{path}/revisions?limit=50"))?;
	let mut doc = read.item;

	if doc.project_id.is_empty() {
		doc.project_id = project.to_owned();
	}

	// The answer for one text does not name its project.
	let detail = project_detail(client, project)?;
	doc.project_name = detail.name;

	Ok(Opened {
		doc,
		body: read.body,
		revisions: revisions.revisions,
		workflow: detail.workflow,
	})
}

/// The body of an older revision.
pub fn revision_body(client: &Client, project: &str, item: &str, revision: i64) -> Result<String, ApiError> {
	let read: Read = client.get(&format!("{}?revision={revision}", text_path(project, item)))?;

	Ok(read.body)
}

pub fn diff(client: &Client, project: &str, item: &str, from: i64, to: i64) -> Result<Vec<Hunk>, ApiError> {
	let path = format!("{}/revisions?from={from}&to={to}", text_path(project, item));
	let answer: Revisions = client.get(&path)?;

	Ok(answer.diff.map(|d| d.hunks).unwrap_or_default())
}

/// What the server finds wrong with a blog post before it can be published.
pub fn post_issues(client: &Client, project: &str, item: &str) -> Result<Vec<Issue>, ApiError> {
	#[derive(Deserialize)]
	struct Post {
		#[serde(default)]
		issues: Vec<Issue>,
	}

	let post: Post = client.get(&format!("{}/post", text_path(project, item)))?;

	Ok(post.issues)
}

/// Who wrote a revision, as the person knows them.
pub fn author(revision: &Revision) -> String {
	if revision.source == "generated" && !revision.model.is_empty() {
		revision.model.clone()
	} else if revision.actor == "local:ui" || revision.actor.starts_with("user:") {
		"You".to_owned()
	} else {
		revision.actor.clone()
	}
}

pub fn what_happened(revision: &Revision) -> String {
	match revision.source.as_str() {
		"created" => "Created".to_owned(),
		"generated" => "Drafted with a model".to_owned(),
		"revert" | "reverted" => match revision.reverted_to {
			Some(old) => format!("Brought back revision {old}"),
			None => "Brought back an older revision".to_owned(),
		},
		_ => "Saved".to_owned(),
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn names_the_author_of_a_revision() {
		let mut revision = Revision {
			actor: "local:ui".to_owned(),
			source: "write".to_owned(),
			..Revision::default()
		};
		assert_eq!(author(&revision), "You");

		revision.actor = "agent:claude".to_owned();
		assert_eq!(author(&revision), "agent:claude");

		revision.source = "generated".to_owned();
		revision.model = "gpt-x".to_owned();
		assert_eq!(author(&revision), "gpt-x");
	}
}
