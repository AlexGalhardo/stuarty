//! The files of the library, by content hash.

use serde::Deserialize;

use crate::api::{ApiError, Client, encode};
use crate::screens::projects::format::{bytes, clock};

const MAX_PAGES: usize = 20;

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Origin {
	pub kind: String,
	pub provider: String,
	pub model: String,
	pub prompt: String,
	pub source: String,
	pub rights_note: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Allocation {
	pub project_id: String,
	pub project_name: String,
	pub target_kind: String,
	pub target_title: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Asset {
	pub hash: String,
	pub name: String,
	pub kind: String,
	pub bytes: Option<u64>,
	pub state: String,
	pub width: u32,
	pub height: u32,
	pub duration_ms: u64,
	pub origin: Origin,
	pub reusable: bool,
	pub description: String,
	pub tags: Vec<String>,
	pub projects: usize,
	pub allocations: Vec<Allocation>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct TagCount {
	pub tag: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default)]
pub struct Library {
	pub assets: Vec<Asset>,
	pub total_size_text: String,
	pub tags_in_use: Vec<TagCount>,
	pub next_cursor: Option<String>,
}

pub fn library(client: &Client) -> Result<Library, ApiError> {
	let mut library: Library = client.get("/assets?limit=100")?;

	for _ in 0..MAX_PAGES {
		let Some(cursor) = library.next_cursor.take().filter(|c| !c.is_empty()) else {
			break;
		};
		let page: Library = client.get(&format!("/assets?limit=100&cursor={}", encode(&cursor)))?;
		library.assets.extend(page.assets);
		library.next_cursor = page.next_cursor;
	}

	Ok(library)
}

pub fn asset_path(hash: &str) -> String {
	format!("/assets/{}", encode(hash))
}

impl Asset {
	/// A file still being read by the server.
	pub fn pending(&self) -> bool {
		!matches!(self.state.as_str(), "ready" | "failed" | "")
	}

	pub fn kind_label(&self) -> &'static str {
		match self.kind.as_str() {
			"video" => "Video",
			"image" => "Image",
			"audio" => "Sound",
			"" => "Importing",
			_ => "File",
		}
	}

	/// `1080×1920 · 00:06 · 14.2 MB`, with what is known.
	pub fn measures(&self) -> String {
		let mut parts = Vec::new();

		if self.width > 0 && self.height > 0 {
			parts.push(format!("{}\u{d7}{}", self.width, self.height));
		}

		if self.duration_ms > 0 {
			parts.push(clock(self.duration_ms as f64 / 1000.));
		}

		if let Some(size) = self.bytes {
			parts.push(bytes(size));
		}

		parts.join(" \u{b7} ")
	}

	pub fn origin_label(&self) -> &str {
		match self.origin.kind.as_str() {
			"imported" => "Imported",
			"recorded" => "Recorded locally",
			"generated" => "Generated",
			"" => "Unknown",
			other => other,
		}
	}
}

/// Whether the asset is in the tab `kind` (`""` is all), carries `tag` and contains `query`.
pub fn matches(asset: &Asset, kind: &str, tag: Option<&str>, query: &str) -> bool {
	let query = query.to_lowercase();
	let found = |text: &str| text.to_lowercase().contains(&query);

	(kind.is_empty() || asset.kind == kind)
		&& tag.is_none_or(|tag| asset.tags.iter().any(|t| t == tag))
		&& (found(&asset.name) || found(&asset.description) || asset.tags.iter().any(|t| found(t)))
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn filters_and_measures_a_file() {
		let asset = Asset {
			name: "take.mp4".to_owned(),
			kind: "video".to_owned(),
			width: 1080,
			height: 1920,
			duration_ms: 6000,
			bytes: Some(14_200_000),
			tags: vec!["broll".to_owned()],
			state: "ingesting".to_owned(),
			..Asset::default()
		};

		assert_eq!(asset.measures(), "1080\u{d7}1920 \u{b7} 00:06 \u{b7} 14.2 MB");
		assert!(asset.pending());
		assert!(matches(&asset, "video", Some("broll"), "TAKE"));
		assert!(matches(&asset, "", None, "rol"));
		assert!(!matches(&asset, "audio", None, ""));
		assert!(!matches(&asset, "", Some("music"), ""));
	}

	#[test]
	fn reads_a_file_still_importing() -> Result<(), serde_json::Error> {
		let asset: Asset = serde_json::from_str(r#"{"hash":"h","bytes":null,"kind":"","state":"importing"}"#)?;

		assert!(asset.pending() && asset.bytes.is_none());

		Ok(())
	}
}
