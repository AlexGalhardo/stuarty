//! Data types, formatting, and request builders for the Screen & Studio Recorder (design 05).

use serde::Deserialize;
use serde_json::{Value, json};

pub const FPS_OPTIONS: [u32; 3] = [24, 30, 60];
pub const COUNTDOWN_OPTIONS: [u8; 2] = [0, 3];

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum SourceKind {
	Display,
	Window,
}

impl SourceKind {
	pub fn as_str(self) -> &'static str {
		match self {
			Self::Display => "display",
			Self::Window => "window",
		}
	}

	pub fn label(self) -> &'static str {
		match self {
			Self::Display => "Display",
			Self::Window => "Window",
		}
	}
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum MarkKind {
	Good,
	Bad,
	Mistake,
}

impl MarkKind {
	pub fn as_str(self) -> &'static str {
		match self {
			Self::Good => "good",
			Self::Bad => "bad",
			Self::Mistake => "mistake",
		}
	}

	pub fn label(self) -> &'static str {
		match self {
			Self::Good => "Good take",
			Self::Bad => "Bad take",
			Self::Mistake => "Mistake",
		}
	}
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct SourceInfo {
	pub id: String,
	pub name: String,
	pub width: u32,
	pub height: u32,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct DeviceInfo {
	pub id: String,
	pub name: String,
	pub default: bool,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct SourcesResult {
	pub displays: Vec<SourceInfo>,
	pub windows: Vec<SourceInfo>,
	pub microphones: Vec<DeviceInfo>,
	pub cameras: Vec<DeviceInfo>,
	pub system_audio: bool,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct CaptureState {
	pub available: bool,
	pub reason: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct RecordingSource {
	pub kind: String,
	pub id: String,
	pub name: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct RecordingProject {
	pub name: String,
	pub standalone: bool,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct RecordingTrack {
	pub kind: String,
	pub duration_ms: i64,
	pub bytes: i64,
	pub lost: bool,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct RecordingLevels {
	pub microphone: i32,
	pub system: i32,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct RecordingLimits {
	pub max_seconds: i64,
	pub max_bytes: i64,
	pub min_free_bytes: i64,
	pub free_bytes: Option<i64>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct RecordingPlan {
	pub script_id: String,
	pub notes: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct RecordingMark {
	pub kind: String,
	pub at_ms: i64,
	pub note: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Recording {
	pub recording_id: String,
	pub project_id: String,
	pub project: Option<RecordingProject>,
	pub timeline_id: String,
	pub state: String,
	pub review: String,
	pub source: RecordingSource,
	pub width: u32,
	pub height: u32,
	pub fps: u32,
	pub encoder: String,
	pub duration_ms: i64,
	pub frames: i64,
	pub dropped: i64,
	pub bytes: i64,
	pub stop_reason: String,
	pub tracks: Vec<RecordingTrack>,
	pub events_count: i64,
	pub levels: Option<RecordingLevels>,
	pub limits: Option<RecordingLimits>,
	pub plan: Option<RecordingPlan>,
	pub marks: Vec<RecordingMark>,
	pub actor: String,
}

impl Recording {
	pub fn is_live(&self) -> bool {
		matches!(self.state.as_str(), "recording" | "paused" | "stopping")
	}

	pub fn is_paused(&self) -> bool {
		self.state == "paused"
	}

	pub fn is_prepared(&self) -> bool {
		self.state == "prepared"
	}

	pub fn needs_review(&self) -> bool {
		self.state == "ready" && (self.review.is_empty() || self.review == "pending")
	}

	pub fn is_confirmed(&self) -> bool {
		self.state == "ready" && self.review == "confirmed"
	}

	pub fn display_source(&self) -> String {
		if !self.source.name.is_empty() {
			self.source.name.clone()
		} else if !self.source.id.is_empty() {
			self.source.id.clone()
		} else {
			"Screen capture".to_owned()
		}
	}
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct RecordingsList {
	pub recordings: Vec<Recording>,
	pub capture: CaptureState,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct ProjectOption {
	pub id: String,
	pub name: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct ProjectsResponse {
	pub projects: Vec<ProjectOption>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct ScriptSummary {
	pub id: String,
	pub project_id: String,
	pub title: String,
	pub kind: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct TextsResponse {
	pub texts: Vec<ScriptSummary>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct ScriptDetail {
	pub id: String,
	pub title: String,
	pub body: String,
}

/// Parameters for starting a new native capture session.
#[derive(Debug, Clone)]
pub struct StartParams {
	pub project_id: Option<String>,
	pub kind: SourceKind,
	pub source_id: String,
	pub source_name: String,
	pub fps: u32,
	pub microphone: Option<String>,
	pub system_audio: bool,
	pub camera: Option<String>,
	pub events: bool,
}

pub fn build_start_payload(params: &StartParams) -> Value {
	let mut map = serde_json::Map::new();

	if let Some(project_id) = params.project_id.as_deref().filter(|id| !id.is_empty()) {
		map.insert("project_id".to_owned(), json!(project_id));
	}

	map.insert(
		"source".to_owned(),
		json!({
			"kind": params.kind.as_str(),
			"id": params.source_id,
			"name": params.source_name,
		}),
	);
	map.insert("fps".to_owned(), json!(params.fps));

	if let Some(mic) = params.microphone.as_deref().filter(|id| !id.is_empty()) {
		map.insert("microphone".to_owned(), json!(mic));
	}

	if params.system_audio {
		map.insert("system_audio".to_owned(), json!(true));
	}

	if let Some(cam) = params.camera.as_deref().filter(|id| !id.is_empty()) {
		map.insert("camera".to_owned(), json!(cam));
	}

	if params.events {
		map.insert("events".to_owned(), json!(true));
	}

	Value::Object(map)
}

pub fn build_prepared_start_payload(recording_id: &str) -> Value {
	json!({ "recording_id": recording_id })
}

/// Formats milliseconds as `HH:MM:SS` for the transport clock.
pub fn format_clock(ms: i64) -> String {
	let total_secs = ms.max(0) / 1000;
	let hours = total_secs / 3600;
	let mins = (total_secs % 3600) / 60;
	let secs = total_secs % 60;

	format!("{hours:02}:{mins:02}:{secs:02}")
}

/// Formats byte counts cleanly for live capture size and free-space readouts.
pub fn format_bytes(bytes: i64) -> String {
	let bytes = bytes.max(0) as f64;
	const KB: f64 = 1024.0;
	const MB: f64 = KB * 1024.0;
	const GB: f64 = MB * 1024.0;

	if bytes >= GB {
		format!("{:.2} GB", bytes / GB)
	} else if bytes >= MB {
		format!("{:.1} MB", bytes / MB)
	} else if bytes >= KB {
		format!("{:.0} KB", bytes / KB)
	} else {
		format!("{bytes:.0} B")
	}
}

/// Normalizes a 0..=1000 peak level into a 0.0..=1.0 ratio for meter bars.
pub fn level_ratio(level: i32) -> f32 {
	(level.clamp(0, 1000) as f32) / 1000.0
}

/// Picks the first display or window for the active kind when the selection is empty or stale.
pub fn resolve_source<'a>(sources: &'a SourcesResult, kind: SourceKind, selected: &str) -> Option<&'a SourceInfo> {
	let list = match kind {
		SourceKind::Display => &sources.displays,
		SourceKind::Window => &sources.windows,
	};

	list.iter().find(|s| s.id == selected).or_else(|| list.first())
}

/// Picks the default microphone id when available.
pub fn default_microphone(sources: &SourcesResult) -> Option<String> {
	sources
		.microphones
		.iter()
		.find(|d| d.default)
		.or_else(|| sources.microphones.first())
		.map(|d| d.id.clone())
}

pub fn capture_reason_message(reason: &str) -> &'static str {
	match reason {
		"" => "Native screen capture helper is ready.",
		"helper_missing" => {
			"Native capture helper binary was not found beside the server. Build or install capture/ to record displays."
		}
		"permission_denied" => "Screen recording permission is required in system privacy settings.",
		"unsupported_platform" => "Native screen capture is not available on this platform.",
		_ => "Native screen capture is currently unavailable on this machine.",
	}
}
