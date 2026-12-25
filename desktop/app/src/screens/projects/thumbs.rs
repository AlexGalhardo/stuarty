//! Pictures served by the local server, fetched once per view and kept for the next frames.

use std::collections::HashMap;
use std::sync::Arc;

use gpui_kit::{App, Context, Image, ImageFormat, Window};

use crate::api::{ApiError, Client};
use crate::load;
use crate::screens::video::shared::images;

/// `None` while a picture is on its way or when the server has none; either way it is not asked again.
#[derive(Default)]
pub struct Thumbs {
	images: HashMap<String, Option<Arc<Image>>>,
}

impl Thumbs {
	pub fn get(&self, key: &str) -> Option<Arc<Image>> {
		self.images.get(key).cloned().flatten()
	}

	pub fn clear(&mut self, window: &mut Window, cx: &mut App) {
		for (_, image) in self.images.drain() {
			if let Some(image) = image {
				images::release(image, window, cx);
			}
		}
	}

	/// Starts `job` once per key. `slot` finds this cache again in the view when the answer arrives.
	pub fn request<V: 'static>(
		&mut self,
		key: String,
		cx: &mut Context<V>,
		job: impl FnOnce(&Client) -> Result<Vec<u8>, ApiError> + Send + 'static,
		slot: fn(&mut V) -> &mut Thumbs,
	) {
		if self.images.contains_key(&key) {
			return;
		}

		self.images.insert(key.clone(), None);

		load::call(cx, job, move |view, result, _| {
			// A missing picture is not an error the person can act on: the card keeps its placeholder.
			if let Some(image) = result.ok().and_then(picture) {
				slot(view).images.insert(key, Some(image));
			}
		});
	}
}

/// The image of `bytes`, by its magic number.
pub fn picture(bytes: Vec<u8>) -> Option<Arc<Image>> {
	let format = format_of(&bytes)?;

	Some(Arc::new(Image::from_bytes(format, bytes)))
}

fn format_of(bytes: &[u8]) -> Option<ImageFormat> {
	if bytes.starts_with(b"\x89PNG") {
		Some(ImageFormat::Png)
	} else if bytes.starts_with(&[0xFF, 0xD8]) {
		Some(ImageFormat::Jpeg)
	} else if bytes.starts_with(b"RIFF") && bytes.get(8..12) == Some(b"WEBP") {
		Some(ImageFormat::Webp)
	} else if bytes.starts_with(b"GIF8") {
		Some(ImageFormat::Gif)
	} else if bytes.starts_with(b"<svg") || bytes.starts_with(b"<?xml") {
		Some(ImageFormat::Svg)
	} else {
		None
	}
}

/// Standard base64, as a rendered frame arrives inside its JSON answer.
pub fn decode_base64(text: &str) -> Option<Vec<u8>> {
	let mut out = Vec::with_capacity(text.len() / 4 * 3);
	let (mut bits, mut count) = (0u32, 0u32);

	for byte in text.bytes() {
		let value = match byte {
			b'A'..=b'Z' => byte - b'A',
			b'a'..=b'z' => byte - b'a' + 26,
			b'0'..=b'9' => byte - b'0' + 52,
			b'+' => 62,
			b'/' => 63,
			b'=' | b'\r' | b'\n' => continue,
			_ => return None,
		};

		bits = bits << 6 | u32::from(value);
		count += 6;

		if count >= 8 {
			count -= 8;
			out.push((bits >> count) as u8);
		}
	}

	Some(out)
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn decodes_base64() {
		assert_eq!(decode_base64("aGVsbG8="), Some(b"hello".to_vec()));
		assert_eq!(decode_base64("/9j/"), Some(vec![0xFF, 0xD8, 0xFF]));
		assert_eq!(decode_base64("a*b"), None);
	}

	#[test]
	fn knows_picture_formats() {
		assert_eq!(format_of(b"\x89PNG\r\n"), Some(ImageFormat::Png));
		assert_eq!(format_of(b"RIFFxxxxWEBPVP8 "), Some(ImageFormat::Webp));
		assert_eq!(format_of(b"{}"), None);
	}
}
