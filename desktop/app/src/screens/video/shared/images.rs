//! Pictures that arrive as bytes: thumbnails, waveforms and rendered frames.

use std::collections::{HashMap, HashSet};
use std::sync::Arc;

use gpui_kit::prelude::*;
use gpui_kit::{App, Div, Image, ImageFormat, ObjectFit, Window, div, img};

pub fn decode(bytes: Vec<u8>) -> Option<Arc<Image>> {
	let format = format_of(&bytes)?;

	Some(Arc::new(Image::from_bytes(format, bytes)))
}

fn format_of(bytes: &[u8]) -> Option<ImageFormat> {
	match bytes {
		[0x89, b'P', b'N', b'G', ..] => Some(ImageFormat::Png),
		[0xFF, 0xD8, ..] => Some(ImageFormat::Jpeg),
		[b'R', b'I', b'F', b'F', _, _, _, _, b'W', b'E', b'B', b'P', ..] => Some(ImageFormat::Webp),
		_ => None,
	}
}

/// Frees the decoded picture and its texture; without this every frame of a playback would stay in memory.
pub fn release(image: Arc<Image>, window: &mut Window, cx: &mut App) {
	if let Some(rendered) = image.clone().get_render_image(window, cx) {
		cx.drop_image(rendered, Some(window));
	}

	image.remove_asset(cx);
}

/// The picture of a changing document. The one before stays underneath until the new one is decoded, so the
/// canvas never flashes empty.
#[derive(Default)]
pub struct FrameView {
	current: Option<Arc<Image>>,
	previous: Option<Arc<Image>>,
}

impl FrameView {
	pub fn show(&mut self, image: Arc<Image>, window: &mut Window, cx: &mut App) {
		if self.current.as_ref().is_some_and(|current| current.id == image.id) {
			return;
		}

		if let Some(old) = std::mem::replace(&mut self.previous, self.current.replace(image)) {
			release(old, window, cx);
		}
	}

	pub fn clear(&mut self, window: &mut Window, cx: &mut App) {
		if let Some(image) = self.current.take() {
			release(image, window, cx);
		}
		if let Some(image) = self.previous.take() {
			release(image, window, cx);
		}
	}

	pub fn element(&self) -> Div {
		let layer = |image: &Arc<Image>| {
			img(image.clone())
				.absolute()
				.top_0()
				.left_0()
				.size_full()
				.object_fit(ObjectFit::Contain)
		};

		div()
			.relative()
			.size_full()
			.children(self.previous.as_ref().map(layer))
			.children(self.current.as_ref().map(layer))
	}
}

/// Small pictures by key, each asked for once.
#[derive(Default)]
pub struct Thumbs {
	ready: HashMap<String, Arc<Image>>,
	asked: HashSet<String>,
}

impl Thumbs {
	/// True the first time a key is wanted: the caller then fetches it.
	pub fn want(&mut self, key: &str) -> bool {
		self.asked.insert(key.to_owned())
	}

	pub fn put(&mut self, key: String, bytes: Vec<u8>) {
		if let Some(image) = decode(bytes) {
			self.ready.insert(key, image);
		}
	}

	pub fn get(&self, key: &str) -> Option<Arc<Image>> {
		self.ready.get(key).cloned()
	}

	pub fn clear(&mut self, window: &mut Window, cx: &mut App) {
		for (_, image) in self.ready.drain() {
			release(image, window, cx);
		}
		self.asked.clear();
	}
}

/// The largest box of the given proportion that fits the space, in pixels.
pub fn fitted(space: (f32, f32), size: (f32, f32)) -> (f32, f32) {
	if size.0 <= 0. || size.1 <= 0. {
		return (0., 0.);
	}

	let scale = (space.0 / size.0).min(space.1 / size.1).max(0.);

	(size.0 * scale, size.1 * scale)
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn reads_the_format_from_the_bytes() {
		assert_eq!(format_of(&[0x89, b'P', b'N', b'G', 1]), Some(ImageFormat::Png));
		assert_eq!(format_of(&[0xFF, 0xD8, 0xFF]), Some(ImageFormat::Jpeg));
		assert_eq!(format_of(b"RIFF....WEBPx"), Some(ImageFormat::Webp));
		assert_eq!(format_of(b"{}"), None);
	}

	#[test]
	fn fits_a_vertical_frame_into_a_wide_space() {
		assert_eq!(fitted((800., 400.), (1080., 1920.)), (225., 400.));
		assert_eq!(fitted((100., 100.), (0., 5.)), (0., 0.));
	}
}
