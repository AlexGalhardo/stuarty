//! The sound editor without a document: the sounds of the workspace and the ways to start one.

use gpui_kit::assets::IconName;
use serde::Deserialize;
use serde_json::{Value, json};

use crate::api::{ApiError, Client};
use crate::route::Route;
use crate::screens::video::shared::format::clock;
use crate::screens::video::shared::picker::{Entry, Section, Spec, Start};

#[derive(Debug, Default, Deserialize)]
#[serde(default)]
struct Sound {
	sound_id: String,
	name: String,
	duration_ms: u64,
	tracks: u32,
}

#[derive(Deserialize)]
struct Sounds {
	#[serde(default)]
	sounds: Vec<Sound>,
}

fn load(client: &Client) -> Result<Vec<Section>, ApiError> {
	let sounds: Sounds = client.get("/audio-docs?limit=100")?;
	let entries = sounds
		.sounds
		.into_iter()
		.map(|sound| Entry {
			meta: format!("{} · {} tracks", clock(sound.duration_ms as f64 / 1000.), sound.tracks),
			id: sound.sound_id,
			title: sound.name,
		})
		.collect();

	Ok(vec![Section {
		title: "Sounds",
		empty: "Start one from a recording or a video on this computer.",
		entries,
	}])
}

fn created(answer: Value) -> Result<String, ApiError> {
	answer
		.get("sound_id")
		.and_then(Value::as_str)
		.filter(|id| !id.is_empty())
		.map(str::to_owned)
		.ok_or_else(|| ApiError::Decode("the server answered without a sound".to_owned()))
}

fn from_file(client: &Client, path: &str, name: &str) -> Result<String, ApiError> {
	let mut body = json!({"path": path, "wait_ms": 20000});

	if !name.is_empty() {
		body["name"] = name.into();
	}

	created(client.post("/audio-docs", &body)?)
}

fn blank(client: &Client, name: &str) -> Result<String, ApiError> {
	let mut body = json!({});

	if !name.is_empty() {
		body["name"] = name.into();
	}

	created(client.post("/audio-docs", &body)?)
}

pub static SPEC: Spec = Spec {
	title: "Sound Editor",
	subtitle: "Voice, music and podcasts, measured to a loudness target.",
	icon: IconName::AudioLines,
	route: |id| Route::Sound(Some(id)),
	load,
	starts: &[
		("New from a file…", Start::FromFile(from_file)),
		("Blank sound", Start::Blank(blank)),
	],
};
