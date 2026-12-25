//! Pictures served by the local server, fetched once per view and kept for the next frames.

use std::collections::{HashMap, VecDeque};
use std::sync::Arc;

use gpui_kit::{App, Context, Image, ImageFormat, Window};

use crate::api::{ApiError, Client};
use crate::load;
use crate::screens::video::shared::images;

/// Maximum concurrent thumbnail requests per screen so large workspaces do not flood local TCP sockets.
pub const MAX_IN_FLIGHT: usize = 4;

type FetchJob = Box<dyn FnOnce(&Client) -> Result<Vec<u8>, ApiError> + Send + 'static>;

/// `None` while a picture is on its way or when the server has none; either way it is not asked again.
#[derive(Default)]
pub struct Thumbs {
	images: HashMap<String, Option<Arc<Image>>>,
	queue: VecDeque<(String, FetchJob)>,
	in_flight: usize,
	generation: u64,
}

impl Thumbs {
	pub fn get(&self, key: &str) -> Option<Arc<Image>> {
		self.images.get(key).cloned().flatten()
	}

	pub fn clear(&mut self, window: &mut Window, cx: &mut App) {
		self.generation = self.generation.wrapping_add(1);
		self.queue.clear();
		self.in_flight = 0;

		for (_, image) in self.images.drain() {
			if let Some(image) = image {
				images::release(image, window, cx);
			}
		}
	}

	fn enqueue(&mut self, key: String, job: FetchJob) -> bool {
		if self.images.contains_key(&key) {
			return false;
		}

		self.images.insert(key.clone(), None);
		self.queue.push_back((key, job));
		true
	}

	fn take_next(&mut self) -> Option<(String, FetchJob, u64)> {
		if self.in_flight >= MAX_IN_FLIGHT {
			return None;
		}
		let (key, job) = self.queue.pop_front()?;
		self.in_flight += 1;
		Some((key, job, self.generation))
	}

	fn complete(&mut self, generation: u64, key: String, image: Option<Arc<Image>>) -> bool {
		if self.generation != generation {
			return false;
		}
		self.in_flight = self.in_flight.saturating_sub(1);
		if let Some(image) = image {
			self.images.insert(key, Some(image));
		}
		true
	}

	fn pump<V: 'static>(&mut self, cx: &mut Context<V>, slot: fn(&mut V) -> &mut Thumbs) {
		while let Some((key, job, generation)) = self.take_next() {
			load::call(
				cx,
				move |client| job(client),
				move |view, result, cx| {
					let thumbs = slot(view);
					// A missing picture is not an error the person can act on: the card keeps its placeholder.
					let image = result.ok().and_then(picture);
					if thumbs.complete(generation, key, image) {
						thumbs.pump(cx, slot);
					}
				},
			);
		}
	}

	/// Starts `job` once per key, bounded to [`MAX_IN_FLIGHT`] concurrent fetches. `slot` finds this cache again in
	/// the view when the answer arrives.
	pub fn request<V: 'static>(
		&mut self,
		key: String,
		cx: &mut Context<V>,
		job: impl FnOnce(&Client) -> Result<Vec<u8>, ApiError> + Send + 'static,
		slot: fn(&mut V) -> &mut Thumbs,
	) {
		if self.enqueue(key, Box::new(job)) {
			self.pump(cx, slot);
		}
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

	#[test]
	fn queue_caps_concurrent_fetches_at_max_in_flight() {
		let mut thumbs = Thumbs::default();
		let noop = || -> FetchJob { Box::new(|_| Ok(Vec::new())) };

		for i in 0..10 {
			assert!(thumbs.enqueue(format!("k{i}"), noop()));
		}
		assert!(!thumbs.enqueue("k0".to_owned(), noop()));

		let mut started = Vec::new();
		while let Some((key, _, generation)) = thumbs.take_next() {
			started.push((key, generation));
		}

		assert_eq!(started.len(), MAX_IN_FLIGHT);
		assert_eq!(thumbs.in_flight, MAX_IN_FLIGHT);
		assert_eq!(thumbs.queue.len(), 6);
		assert!(thumbs.take_next().is_none());

		// Finishing one request allows exactly one queued fetch to start in FIFO order.
		let (done_key, done_gen) = started.remove(0);
		assert_eq!(done_key, "k0");
		assert!(thumbs.complete(done_gen, done_key, None));
		assert_eq!(thumbs.in_flight, MAX_IN_FLIGHT - 1);

		let next = thumbs.take_next();
		assert!(next.is_some());
		if let Some((key, _, generation)) = next {
			assert_eq!(key, format!("k{MAX_IN_FLIGHT}"));
			started.push((key, generation));
		}
		assert_eq!(thumbs.in_flight, MAX_IN_FLIGHT);
		assert!(thumbs.take_next().is_none());

		// Drain the rest of the queue without ever exceeding MAX_IN_FLIGHT.
		while let Some((key, generation)) = started.pop() {
			assert!(thumbs.complete(generation, key, None));
			if let Some((next_key, _, next_gen)) = thumbs.take_next() {
				started.push((next_key, next_gen));
			}
			assert!(thumbs.in_flight <= MAX_IN_FLIGHT);
		}
		assert_eq!(thumbs.in_flight, 0);
		assert!(thumbs.queue.is_empty());
	}
}
