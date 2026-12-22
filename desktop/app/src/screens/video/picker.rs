//! The video editor without a document: the projects and standalone sessions, and a new session from a file.

use gpui_kit::assets::IconName;
use serde::Deserialize;
use serde_json::{Value, json};

use super::shared::picker::{Entry, Section, Spec, Start};
use crate::api::{ApiError, Client};
use crate::route::Route;

#[derive(Debug, Default, Deserialize)]
#[serde(default)]
struct Summary {
	project_id: String,
	id: String,
	name: String,
	kind: String,
	width: u32,
	height: u32,
	timelines: u32,
	standalone: bool,
}

#[derive(Deserialize)]
struct Summaries {
	#[serde(default)]
	projects: Vec<Summary>,
}

fn entry(summary: Summary) -> Entry {
	let meta = if summary.width > 0 {
		format!("{}×{}", summary.width, summary.height)
	} else if summary.timelines > 0 {
		"video".to_owned()
	} else {
		"no timeline yet".to_owned()
	};

	Entry {
		id: if summary.project_id.is_empty() {
			summary.id
		} else {
			summary.project_id
		},
		title: summary.name,
		meta: if summary.kind.is_empty() {
			meta
		} else {
			format!("{meta} · {}", summary.kind)
		},
	}
}

fn load(client: &Client) -> Result<Vec<Section>, ApiError> {
	let projects: Summaries = client.get("/projects?limit=100")?;
	let standalone: Summaries = client.get("/standalone/videos?limit=50")?;

	Ok(vec![
		Section {
			title: "Projects",
			empty: "Create a project on the Projects screen.",
			entries: projects
				.projects
				.into_iter()
				.filter(|project| !project.standalone)
				.map(entry)
				.collect(),
		},
		Section {
			title: "Videos without a project",
			empty: "Start one from a file on this computer.",
			entries: standalone.projects.into_iter().map(entry).collect(),
		},
	])
}

fn created(answer: Value) -> Result<String, ApiError> {
	answer
		.get("project_id")
		.and_then(Value::as_str)
		.map(str::to_owned)
		.ok_or_else(|| ApiError::Decode("the server answered without a project".to_owned()))
}

fn from_file(client: &Client, path: &str, name: &str) -> Result<String, ApiError> {
	created(client.post(
		"/standalone/videos",
		&json!({"path": path, "name": name, "wait_ms": 2000}),
	)?)
}

fn blank_vertical(client: &Client, name: &str) -> Result<String, ApiError> {
	created(client.post("/standalone/videos", &json!({"preset": "9:16", "name": name}))?)
}

fn blank_landscape(client: &Client, name: &str) -> Result<String, ApiError> {
	created(client.post("/standalone/videos", &json!({"preset": "16:9", "name": name}))?)
}

pub static SPEC: Spec = Spec {
	title: "Video Editor",
	subtitle: "Open a timeline, or start a video from a file without a project.",
	icon: IconName::Clapperboard,
	route: |id| Route::Video(Some(id)),
	load,
	starts: &[
		("New from a file…", Start::FromFile(from_file)),
		("Blank 9:16", Start::Blank(blank_vertical)),
		("Blank 16:9", Start::Blank(blank_landscape)),
	],
};

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn says_when_a_project_has_only_text() {
		let entry = entry(Summary {
			project_id: "p".to_owned(),
			name: "Blog".to_owned(),
			kind: "text".to_owned(),
			..Summary::default()
		});

		assert_eq!(entry.meta, "no timeline yet · text");
		assert_eq!(entry.id, "p");
	}
}
