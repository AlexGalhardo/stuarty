//! What the home screen reads: the productions, what waits for the person and the local tools.

use gpui_kit::{Global, SharedString};
use serde::Deserialize;
use serde_json::Value;

use crate::api::{ApiError, Client};
use crate::screens::projects::format::plural;
use crate::screens::projects::model::{Cost, ProjectDetail, ProjectSummary, list_projects, project_detail};
use crate::ui::Tone;

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub(super) struct Approval {
	pub(super) id: String,
	pub(super) kind: String,
	pub(super) summary: String,
	pub(super) project_id: Option<String>,
	pub(super) estimate: Option<Cost>,
}

#[derive(Default, Deserialize)]
#[serde(default)]
pub(super) struct Approvals {
	pub(super) requests: Vec<Approval>,
	pub(super) total: usize,
}

pub(super) struct Data {
	pub(super) username: String,
	pub(super) projects: Vec<ProjectSummary>,
	pub(super) current: Option<ProjectDetail>,
	pub(super) approvals: Approvals,
	pub(super) texts: String,
	pub(super) images: String,
	pub(super) sounds: String,
	pub(super) skills: String,
	pub(super) agent_ready: bool,
}

/// The local tools found by the diagnostic report, which takes seconds: it is asked once per run.
#[derive(Debug, Clone, Default)]
pub(super) struct Tools(pub(super) Vec<(Tone, SharedString)>);

impl Global for Tools {}

/// `12 docs`, or `100+ docs` when the first page is not the whole list.
fn counted(client: &Client, path: &str, member: &str, noun: &str) -> Result<String, ApiError> {
	let answer: Value = client.get(path)?;
	let count = answer.get(member).and_then(Value::as_array).map_or(0, Vec::len);

	Ok(match answer.get("next_cursor").and_then(Value::as_str) {
		Some(cursor) if !cursor.is_empty() => format!("{count}+ {noun}s"),
		_ => plural(count, noun),
	})
}

pub(super) fn read(client: &Client) -> Result<Data, ApiError> {
	let account: Value = client.auth_get("/account")?;
	let projects = list_projects(client, "active")?;
	let current = projects
		.iter()
		.find(|p| !p.current_step.is_empty())
		.map(|p| project_detail(client, &p.id))
		.transpose()?;
	let agents: Value = client.get("/agents/profiles")?;
	let agent_ready = agents.get("available").and_then(Value::as_bool) == Some(true)
		&& agents
			.get("profiles")
			.and_then(Value::as_array)
			.is_some_and(|p| !p.is_empty());

	Ok(Data {
		username: account
			.get("username")
			.and_then(Value::as_str)
			.unwrap_or_default()
			.to_owned(),
		current,
		approvals: client.get("/approvals?state=pending&limit=3")?,
		texts: counted(client, "/texts?limit=100", "texts", "doc")?,
		images: counted(client, "/images?templates=none&limit=100", "images", "image")?,
		sounds: counted(client, "/audio-docs?limit=100", "sounds", "sound")?,
		skills: counted(client, "/library/skills", "entries", "skill")?,
		agent_ready,
		projects,
	})
}

/// The chips of the local tools, from the checks of `/system?full=true`.
pub(super) fn tools_of(report: &Value) -> Tools {
	let checks = report.get("checks").and_then(Value::as_array);
	let check = |name: &str| {
		checks?
			.iter()
			.find(|c| c.get("name").and_then(Value::as_str) == Some(name))
	};
	let ok = |name: &str| check(name).and_then(|c| c.get("ok")).and_then(Value::as_bool) == Some(true);
	let mut tools = Vec::new();

	if let Some(binary) = check("ffmpeg.binary") {
		let version = binary
			.get("detail")
			.and_then(Value::as_str)
			.and_then(|d| d.split(", ").nth(1))
			.and_then(|v| v.split('-').next())
			.unwrap_or_default();
		let (tone, state) = if ok("ffmpeg.binary") {
			(Tone::Success, "OK")
		} else {
			(Tone::Danger, "missing")
		};
		tools.push((tone, format!("FFmpeg {version} {state}").into()));
	}

	if check("transcribe.model").is_some() {
		tools.push(if ok("transcribe.helper") && ok("transcribe.model") {
			(Tone::Agent, "Whisper local ready".into())
		} else {
			(Tone::Neutral, "Whisper not installed".into())
		});
	}

	Tools(tools)
}

#[cfg(test)]
mod tests {
	use super::*;
	use serde_json::json;

	#[test]
	fn reads_the_tools_of_the_report() {
		let report = json!({"checks": [
			{"name": "ffmpeg.binary", "ok": true, "detail": "path, 9.0.2-full_build, ffprobe"},
			{"name": "transcribe.helper", "ok": false},
			{"name": "transcribe.model", "ok": false},
		]});
		let labels: Vec<String> = tools_of(&report).0.into_iter().map(|(_, l)| l.to_string()).collect();

		assert_eq!(labels, ["FFmpeg 9.0.2 OK", "Whisper not installed"]);
		assert!(tools_of(&json!({})).0.is_empty());
	}
}
