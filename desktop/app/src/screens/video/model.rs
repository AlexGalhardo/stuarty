//! The timeline as the core describes it (`detail=document`) and the pure helpers of its drawing and pointer.
//! Nothing here changes the document: every change is a command of the server.

use std::collections::BTreeMap;

use serde::Deserialize;
use serde_json::{Value, json};

use super::shared::format::server_time;

#[derive(Debug, Clone, Copy, Default, Deserialize)]
#[serde(default)]
pub struct Rational {
	pub num: i64,
	pub den: i64,
}

impl Rational {
	pub fn value(self) -> f64 {
		if self.den == 0 {
			0.
		} else {
			self.num as f64 / self.den as f64
		}
	}
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Settings {
	pub width: u32,
	pub height: u32,
	pub fps: Rational,
	pub background: String,
	pub loudness_target: Option<f64>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Track {
	pub id: String,
	pub kind: String,
	pub name: String,
	pub order: String,
	pub muted: bool,
	pub hidden: bool,
	pub locked: bool,
	pub magnet: bool,
}

impl Track {
	pub fn is_visual(&self) -> bool {
		self.kind == "visual"
	}
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Word {
	pub text: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Effect {
	pub kind: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Transition {
	pub kind: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Item {
	pub id: String,
	#[serde(rename = "type")]
	pub kind: String,
	pub track: String,
	pub start: i64,
	pub duration: i64,
	pub asset: Option<String>,
	pub name: String,
	pub text: String,
	pub words: Vec<Word>,
	pub x: Option<f64>,
	pub y: Option<f64>,
	pub scale: Option<f64>,
	pub rotation: f64,
	pub opacity: Option<f64>,
	pub flip_x: bool,
	pub volume: Option<f64>,
	pub fade_in: i64,
	pub fade_out: i64,
	pub audio_muted: bool,
	pub denoise: f64,
	pub voice: String,
	pub speed: Option<Rational>,
	pub reverse: bool,
	pub source_in: i64,
	pub brightness: f64,
	pub contrast: Option<f64>,
	pub saturation: Option<f64>,
	pub temperature: f64,
	pub tint: f64,
	pub hue: f64,
	pub filter: String,
	pub blur: f64,
	pub effects: Vec<Effect>,
	pub transition_in: Option<Transition>,
	pub transition_out: Option<Transition>,
	pub stabilization: Option<Value>,
}

impl Item {
	pub fn end(&self) -> i64 {
		self.start + self.duration
	}

	pub fn is_visual(&self) -> bool {
		self.kind != "audio"
	}

	/// What the person reads of the words of a caption or text item.
	pub fn words_text(&self) -> String {
		if self.words.is_empty() {
			self.text.clone()
		} else {
			self.words
				.iter()
				.map(|word| word.text.as_str())
				.collect::<Vec<_>>()
				.join(" ")
		}
	}
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Asset {
	pub name: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Document {
	pub settings: Settings,
	pub tracks: BTreeMap<String, Track>,
	pub items: BTreeMap<String, Item>,
	pub assets: BTreeMap<String, Asset>,
}

impl Document {
	pub fn fps(&self) -> f64 {
		match self.settings.fps.value() {
			fps if fps > 0. => fps,
			_ => 30.,
		}
	}

	pub fn seconds(&self, frames: i64) -> f64 {
		frames as f64 / self.fps()
	}

	pub fn frames(&self, seconds: f64) -> i64 {
		(seconds * self.fps()).round() as i64
	}

	/// The end of the last item.
	pub fn length(&self) -> i64 {
		self.items.values().map(Item::end).max().unwrap_or(0)
	}

	/// Top to bottom, as they are drawn.
	pub fn ordered_tracks(&self) -> Vec<&Track> {
		let mut tracks: Vec<&Track> = self.tracks.values().collect();
		tracks.sort_by(|a, b| a.order.cmp(&b.order));
		tracks
	}

	pub fn items_of<'a>(&'a self, track: &'a str) -> impl Iterator<Item = &'a Item> {
		self.items.values().filter(move |item| item.track == track)
	}

	pub fn label(&self, item: &Item) -> String {
		if !item.name.is_empty() {
			return item.name.clone();
		}

		if let Some(asset) = item.asset.as_ref().and_then(|id| self.assets.get(id)) {
			return asset.name.clone();
		}

		let words = item.words_text();

		if words.is_empty() { item.kind.clone() } else { words }
	}

	/// The item the split button and `S` cut: the selected one, else the topmost one under the playhead. It has
	/// to reach past the frame on both sides.
	pub fn split_target(&self, selected: Option<&str>, frame: i64) -> Option<&Item> {
		let inside = |item: &&Item| item.start < frame && frame < item.end();

		if let Some(item) = selected.and_then(|id| self.items.get(id)) {
			return Some(item).filter(inside);
		}

		self.ordered_tracks()
			.iter()
			.find_map(|track| self.items_of(&track.id).find(inside))
	}
}

pub const RULER_HEIGHT: f32 = 24.;
pub const ROW_HEIGHT: f32 = 44.;
/// How close to an edge the pointer trims instead of moves.
const EDGE: f32 = 7.;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Edge {
	Start,
	End,
}

impl Edge {
	pub fn name(self) -> &'static str {
		match self {
			Self::Start => "start",
			Self::End => "end",
		}
	}
}

#[derive(Debug, Clone, PartialEq)]
pub enum Hit {
	Ruler,
	Item(String),
	Edge(String, Edge),
	Lane,
}

/// What is under a point of the timeline, in the coordinates of its content.
pub fn hit(document: &Document, x: f32, y: f32, pixels_per_frame: f32) -> Hit {
	if y < RULER_HEIGHT {
		return Hit::Ruler;
	}

	let row = ((y - RULER_HEIGHT) / ROW_HEIGHT) as usize;
	let Some(track) = document.ordered_tracks().get(row).map(|track| track.id.clone()) else {
		return Hit::Lane;
	};

	for item in document.items_of(&track) {
		let left = item.start as f32 * pixels_per_frame;
		let right = item.end() as f32 * pixels_per_frame;

		if x < left || x > right {
			continue;
		}

		// A narrow item keeps a middle to grab it by.
		let edge = EDGE.min((right - left) / 3.);

		return if x - left <= edge {
			Hit::Edge(item.id.clone(), Edge::Start)
		} else if right - x <= edge {
			Hit::Edge(item.id.clone(), Edge::End)
		} else {
			Hit::Item(item.id.clone())
		};
	}

	Hit::Lane
}

/// The nearest snap point within reach of the frame.
pub fn snap(frame: i64, points: &[i64], reach: i64) -> Option<i64> {
	points
		.iter()
		.copied()
		.filter(|point| (point - frame).abs() <= reach)
		.min_by_key(|point| (point - frame).abs())
}

/// The start to ask for when a block of `duration` frames is dragged to `start`: either of its edges snaps.
pub fn snap_move(start: i64, duration: i64, points: &[i64], reach: i64) -> i64 {
	let by_start = snap(start, points, reach).map(|point| point - start);
	let by_end = snap(start + duration, points, reach).map(|point| point - start - duration);
	let shift = [by_start, by_end]
		.into_iter()
		.flatten()
		.min_by_key(|shift| shift.abs())
		.unwrap_or(0);

	(start + shift).max(0)
}

/// Seconds between the labels of the ruler, so that they never touch.
pub fn ruler_step(pixels_per_second: f32) -> u32 {
	[1, 2, 3, 5, 10, 15, 30, 60, 120, 300, 600]
		.into_iter()
		.find(|step| *step as f32 * pixels_per_second >= 64.)
		.unwrap_or(1200)
}

/// The value of a text field of the inspector.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Field {
	Start,
	End,
	Duration,
	InPoint,
	PositionX,
	PositionY,
	Name,
	Text,
}

fn pixels(typed: &str) -> Option<f64> {
	typed
		.trim()
		.trim_end_matches("px")
		.trim()
		.parse()
		.ok()
		.filter(|value: &f64| value.is_finite())
}

/// The command a committed field asks for; `None` when what was typed is not a value of that field. The server
/// validates and computes the result.
pub fn field_op(document: &Document, item: &Item, field: Field, typed: &str) -> Option<(&'static str, Value)> {
	let id = &item.id;
	let time = server_time(typed);

	if typed.trim().is_empty() && field != Field::Name {
		return None;
	}

	Some(match field {
		Field::Start => ("item.move", json!({"item_id": id, "start": time})),
		Field::End => ("item.trim", json!({"item_id": id, "edge": "end", "to": time})),
		Field::Duration => {
			let end = item.start + document.frames(seconds_of(document, &time)?);
			(
				"item.trim",
				json!({"item_id": id, "edge": "end", "to": format!("{end}f")}),
			)
		}
		Field::InPoint => ("item.slip", json!({"item_id": id, "source_in": time})),
		Field::PositionX => ("item.set_transform", json!({"item_id": id, "x": pixels(typed)?})),
		Field::PositionY => ("item.set_transform", json!({"item_id": id, "y": pixels(typed)?})),
		Field::Name => ("item.rename", json!({"item_id": id, "name": typed.trim()})),
		Field::Text => match item.kind.as_str() {
			"caption" => ("caption.set_words", json!({"item_id": id, "text": typed.trim()})),
			_ => ("text.set", json!({"item_id": id, "text": typed})),
		},
	})
}

/// Reads a length typed as `00:02.500`, `2.5s` or `75f`.
fn seconds_of(document: &Document, time: &str) -> Option<f64> {
	if let Some(seconds) = time.strip_suffix('s') {
		return seconds.parse().ok();
	}

	if let Some(frames) = time.strip_suffix('f') {
		return frames.parse::<i64>().ok().map(|frames| document.seconds(frames));
	}

	time.split(':').try_fold(0., |total, part| {
		part.parse::<f64>().ok().map(|part| total * 60. + part)
	})
}

#[cfg(test)]
mod tests;
