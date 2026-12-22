//! The image editor without a document: the images of the workspace and the ways to start one.

use gpui_kit::assets::IconName;
use serde::Deserialize;
use serde_json::{Value, json};

use crate::api::{ApiError, Client};
use crate::route::Route;
use crate::screens::video::shared::picker::{Entry, Section, Spec, Start};

#[derive(Debug, Default, Deserialize)]
#[serde(default)]
struct Image {
	image_id: String,
	name: String,
	width: u32,
	height: u32,
	layers: u32,
	template: bool,
}

#[derive(Deserialize)]
struct Images {
	#[serde(default)]
	images: Vec<Image>,
}

fn load(client: &Client) -> Result<Vec<Section>, ApiError> {
	let images: Images = client.get("/images?limit=100")?;
	let entries = images
		.images
		.into_iter()
		.map(|image| Entry {
			meta: format!(
				"{}×{} · {} layers{}",
				image.width,
				image.height,
				image.layers,
				if image.template { " · template" } else { "" }
			),
			id: image.image_id,
			title: image.name,
		})
		.collect();

	Ok(vec![Section {
		title: "Images",
		empty: "Start a blank canvas or open a picture from this computer.",
		entries,
	}])
}

fn created(answer: Value) -> Result<String, ApiError> {
	answer
		.get("image_id")
		.and_then(Value::as_str)
		.filter(|id| !id.is_empty())
		.map(str::to_owned)
		.ok_or_else(|| ApiError::Decode("the server answered without an image".to_owned()))
}

/// The server names a document `Untitled` when no name is given.
fn blank(client: &Client, name: &str, preset: &str) -> Result<String, ApiError> {
	let mut body = json!({ "preset": preset });

	if !name.is_empty() {
		body["name"] = name.into();
	}

	created(client.post("/images", &body)?)
}

fn thumbnail(client: &Client, name: &str) -> Result<String, ApiError> {
	blank(client, name, "video_thumbnail")
}

fn square(client: &Client, name: &str) -> Result<String, ApiError> {
	blank(client, name, "square_post")
}

fn cover(client: &Client, name: &str) -> Result<String, ApiError> {
	blank(client, name, "vertical_cover")
}

fn from_file(client: &Client, path: &str, name: &str) -> Result<String, ApiError> {
	let mut body = json!({"path": path, "wait_ms": 20000});

	if !name.is_empty() {
		body["name"] = name.into();
	}

	created(client.post("/images/import", &body)?)
}

pub static SPEC: Spec = Spec {
	title: "Image Editor",
	subtitle: "Thumbnails, covers and posts, layer by layer.",
	icon: IconName::Image,
	route: |id| Route::Image(Some(id)),
	load,
	starts: &[
		("Open a picture…", Start::FromFile(from_file)),
		("Thumbnail 16:9", Start::Blank(thumbnail)),
		("Square post", Start::Blank(square)),
		("Vertical cover", Start::Blank(cover)),
	],
};
