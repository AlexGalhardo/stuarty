//! Pictures served by the local server: magic-byte image decoding, GPU texture release, flicker-free frame swap
//! (`FrameView`), and bounded-concurrency thumbnail caching (`Thumbs`).

use std::collections::{HashMap, VecDeque};
use std::sync::Arc;

use gpui_kit::prelude::*;
use gpui_kit::{App, Context, Div, Image, ImageFormat, ObjectFit, Window, div, img};

use crate::api::{ApiError, Client};
use crate::load;

/// Maximum concurrent thumbnail requests per screen so large workspaces do not flood local TCP sockets.
pub const MAX_IN_FLIGHT: usize = 4;

type FetchJob = Box<dyn FnOnce(&Client) -> Result<Vec<u8>, ApiError> + Send + 'static>;

/// Decodes an image from its raw bytes using magic-byte sniffing (PNG, JPEG, WebP, GIF, SVG).
pub fn decode(bytes: Vec<u8>) -> Option<Arc<Image>> {
	let format = format_of(&bytes)?;

	Some(Arc::new(Image::from_bytes(format, bytes)))
}

/// Identifies the image format of `bytes` from its magic header.
pub fn format_of(bytes: &[u8]) -> Option<ImageFormat> {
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

/// Standard base64 decoding, as rendered frames arrive inside JSON responses.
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

/// Frees the decoded picture and its GPU texture; without this every frame of a playback would stay in memory.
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

/// Bounded-concurrency thumbnail cache. `None` marks a key as requested or absent so it is never asked twice.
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
				release(image, window, cx);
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
					let image = result.ok().and_then(decode);
					if thumbs.complete(generation, key, image) {
						thumbs.pump(cx, slot);
					}
				},
			);
		}
	}

	/// Starts `job` once per key, bounded to [`MAX_IN_FLIGHT`] concurrent fetches. `slot` locates this cache again
	/// inside `V` when the response arrives.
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
	fn sniffs_supported_image_magic_bytes() {
		assert_eq!(format_of(b"\x89PNG\r\n\x1a\n"), Some(ImageFormat::Png));
		assert_eq!(format_of(&[0xFF, 0xD8, 0xFF, 0xE0]), Some(ImageFormat::Jpeg));
		assert_eq!(format_of(b"RIFF\x24\x00\x00\x00WEBPVP8 "), Some(ImageFormat::Webp));
		assert_eq!(format_of(b"GIF89a"), Some(ImageFormat::Gif));
		assert_eq!(
			format_of(b"<svg xmlns=\"http://www.w3.org/2000/svg\"/>"),
			Some(ImageFormat::Svg)
		);
		assert_eq!(format_of(b"<?xml version=\"1.0\"?><svg/>"), Some(ImageFormat::Svg));
		assert_eq!(format_of(b"RIFFxxxxAVI "), None);
		assert_eq!(format_of(b"{}"), None);
		assert_eq!(format_of(b""), None);
	}

	#[test]
	fn decodes_base64() {
		assert_eq!(decode_base64("aGVsbG8="), Some(b"hello".to_vec()));
		assert_eq!(decode_base64("/9j/"), Some(vec![0xFF, 0xD8, 0xFF]));
		assert_eq!(decode_base64("a*b"), None);
	}

	#[test]
	fn fits_a_vertical_frame_into_a_wide_space() {
		assert_eq!(fitted((800., 400.), (1080., 1920.)), (225., 400.));
		assert_eq!(fitted((100., 100.), (0., 5.)), (0., 0.));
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

		// Stale generations are ignored cleanly.
		assert!(!thumbs.complete(done_gen.wrapping_add(1), "stale".to_owned(), None));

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
