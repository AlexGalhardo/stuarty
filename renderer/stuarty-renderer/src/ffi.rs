//! The exports of the core module (SDD-013 section 4.2): plain C-ABI functions over
//! [`Renderer`], with no import, so the Go export (`wazero`) and the browser load the same bytes.
//!
//! This is the reviewed `unsafe` boundary of the crate (rule `.agents/rules/rust.md` 4): every
//! block turns an offset into the module's own memory, which the host wrote, into a slice. All
//! numbers are `i32` or `u32`; a pointer is an offset into `memory`.

#![allow(unsafe_code)]

use std::alloc::{Layout, alloc, dealloc};
use std::cell::RefCell;

use crate::API_VERSION;
use crate::error::{Error, Reason};
use crate::host::{BitmapMetrics, Limits, Renderer};
use crate::rasterhost::TextHost;

thread_local! {
	static RENDERER: RefCell<Renderer> = RefCell::new(Renderer::new(Limits::default()));
	static TEXT: RefCell<TextHost> = RefCell::new(TextHost::new());
	static PREPARED: RefCell<Vec<u8>> = const { RefCell::new(Vec::new()) };
	static LAST_ERROR: RefCell<String> = const { RefCell::new(String::new()) };
}

/// Records a failure for `vr_error` and returns its status.
fn fail(e: &Error) -> i32 {
	LAST_ERROR.with(|m| m.borrow_mut().clone_from(&e.detail));
	e.reason.status()
}

fn status(r: Result<(), Error>) -> i32 {
	match r {
		Ok(()) => {
			LAST_ERROR.with(|m| m.borrow_mut().clear());
			0
		}
		Err(e) => fail(&e),
	}
}

/// The block a host passed: `len` bytes at `ptr`.
///
/// # Safety
///
/// The host owns the block for the length of the call (SDD-013 section 4.4): `ptr` and `len` name
/// bytes of this module's memory that no other code touches during the call. An empty block is
/// never dereferenced.
unsafe fn block<'a>(ptr: u32, len: u32) -> &'a [u8] {
	if len == 0 {
		return &[];
	}
	// SAFETY: see above; the memory is the module's own, so a lying host can only read bytes of
	// its own instance, and a pointer outside the memory traps (an out-of-bounds access).
	unsafe { core::slice::from_raw_parts(ptr as usize as *const u8, len as usize) }
}

/// The block a host passed for writing.
///
/// # Safety
///
/// As [`block`], and the block does not overlap any other block of the call.
unsafe fn block_mut<'a>(ptr: u32, len: u32) -> &'a mut [u8] {
	if len == 0 {
		return &mut [];
	}
	// SAFETY: see above.
	unsafe { core::slice::from_raw_parts_mut(ptr as usize as *mut u8, len as usize) }
}

fn text<'a>(ptr: u32, len: u32) -> Result<&'a str, Error> {
	// SAFETY: a block of the host, valid for the call.
	let b = unsafe { block(ptr, len) };
	core::str::from_utf8(b).map_err(|_| Error::new(Reason::InvalidArgument, "an id is not UTF-8"))
}

fn layout(len: u32) -> Option<Layout> {
	Layout::from_size_align((len as usize).max(1), 8).ok()
}

/// The byte length of a `width x height` RGBA8 block, or `limit_exceeded` when it cannot be one.
fn rgba_len(width: u32, height: u32) -> Result<u32, Error> {
	let n = u64::from(width) * u64::from(height) * 4;
	u32::try_from(n).map_err(|_| Error::new(Reason::LimitExceeded, "render_texture_side"))
}

/// `API_VERSION` of this module.
#[unsafe(no_mangle)]
pub extern "C" fn vr_api_version() -> u32 {
	API_VERSION
}

/// Reserves `len` bytes, 8-aligned; 0 when the memory is exhausted.
#[unsafe(no_mangle)]
pub extern "C" fn vr_alloc(len: u32) -> u32 {
	let Some(l) = layout(len) else { return 0 };
	// SAFETY: the layout has a non-zero size.
	let p = unsafe { alloc(l) };
	p as usize as u32
}

/// Releases a block of `vr_alloc` with the same `len`.
#[unsafe(no_mangle)]
pub extern "C" fn vr_free(ptr: u32, len: u32) {
	let Some(l) = layout(len) else { return };
	if ptr == 0 {
		return;
	}
	// SAFETY: the host passes a block it got from `vr_alloc` with the same length.
	unsafe { dealloc(ptr as usize as *mut u8, l) }
}

/// Prepares an empty renderer with its two budgets; a second call resets it.
#[unsafe(no_mangle)]
pub extern "C" fn vr_init(max_texture_bytes: u32, max_bitmap_bytes: u32) -> i32 {
	let limits = Limits {
		max_texture_bytes: max_texture_bytes as usize,
		max_bitmap_bytes: max_bitmap_bytes as usize,
	};
	RENDERER.with(|r| *r.borrow_mut() = Renderer::new(limits));
	status(Ok(()))
}

/// Stores the premultiplied pixels of a media layer under an item id.
#[unsafe(no_mangle)]
pub extern "C" fn vr_put_texture(
	id_ptr: u32,
	id_len: u32,
	width: u32,
	height: u32,
	rgba_ptr: u32,
	opaque: u32,
) -> i32 {
	status((|| {
		let id = text(id_ptr, id_len)?;
		let n = rgba_len(width, height)?;
		// SAFETY: a block of the host, valid for the call.
		let rgba = unsafe { block(rgba_ptr, n) };
		RENDERER.with(|r| {
			r.borrow_mut()
				.put_texture(id, width as usize, height as usize, rgba, opaque == 1)
		})
	})())
}

/// Stores a straight-alpha bitmap of the rasterizer under its key.
#[unsafe(no_mangle)]
pub extern "C" fn vr_put_bitmap(
	key_ptr: u32,
	key_len: u32,
	width: u32,
	height: u32,
	natural_w: f64,
	natural_h: f64,
	center_dx: f64,
	center_dy: f64,
	rgba_ptr: u32,
) -> i32 {
	status((|| {
		let key = text(key_ptr, key_len)?;
		let n = rgba_len(width, height)?;
		// SAFETY: a block of the host, valid for the call.
		let rgba = unsafe { block(rgba_ptr, n) };
		let metrics = BitmapMetrics {
			natural_w,
			natural_h,
			center_dx,
			center_dy,
		};
		RENDERER.with(|r| {
			r.borrow_mut()
				.put_bitmap(key, width as usize, height as usize, rgba, metrics)
		})
	})())
}

/// Stores a lookup table under the id of its asset: `size` points on a side and the entries, little endian.
#[unsafe(no_mangle)]
pub extern "C" fn vr_put_lut(
	id_ptr: u32,
	id_len: u32,
	size: u32,
	data_ptr: u32,
	data_len: u32,
) -> i32 {
	status((|| {
		let id = text(id_ptr, id_len)?;
		// SAFETY: a block of the host, valid for the call.
		let data = unsafe { block(data_ptr, data_len) };
		RENDERER.with(|r| r.borrow_mut().put_lut(id, size as usize, data))
	})())
}

/// Forgets the texture, bitmap or lookup table with that id or key.
#[unsafe(no_mangle)]
pub extern "C" fn vr_release(id_ptr: u32, id_len: u32) -> i32 {
	status((|| {
		let id = text(id_ptr, id_len)?;
		RENDERER.with(|r| r.borrow_mut().release(id));
		Ok(())
	})())
}

/// Draws the render input into the output block, which must be exactly the frame size.
#[unsafe(no_mangle)]
pub extern "C" fn vr_render(in_ptr: u32, in_len: u32, out_ptr: u32, out_len: u32) -> i32 {
	// SAFETY: two blocks of the host, valid for the call; the host keeps them apart.
	let (input, out) = unsafe { (block(in_ptr, in_len), block_mut(out_ptr, out_len)) };
	status(RENDERER.with(|r| r.borrow().render(input, out)))
}

/// Copies the detail of the last failed call and returns its full length.
#[unsafe(no_mangle)]
pub extern "C" fn vr_error(buf_ptr: u32, buf_len: u32) -> u32 {
	LAST_ERROR.with(|m| {
		let m = m.borrow();
		let n = m.len().min(buf_len as usize);
		// SAFETY: a block of the host, valid for the call.
		let dst = unsafe { block_mut(buf_ptr, n as u32) };
		dst.copy_from_slice(&m.as_bytes()[..n]);
		m.len() as u32
	})
}

/// Stores the bytes of a user font under its lower-case hex SHA-256; no bytes record that the host
/// does not have the file.
#[unsafe(no_mangle)]
pub extern "C" fn vr_text_font_put(
	hash_ptr: u32,
	hash_len: u32,
	data_ptr: u32,
	data_len: u32,
) -> i32 {
	status((|| {
		let hash = text(hash_ptr, hash_len)?;
		// SAFETY: a block of the host, valid for the call.
		let data = unsafe { block(data_ptr, data_len) };
		TEXT.with(|t| t.borrow_mut().put_font(hash, data))
	})())
}

/// Draws or measures a shape, text or caption (the request of `rasterhost`); the result is read
/// with `vr_text_result_ptr` and `vr_text_result_len`.
#[unsafe(no_mangle)]
pub extern "C" fn vr_text_run(req_ptr: u32, req_len: u32) -> i32 {
	// SAFETY: a block of the host, valid for the call.
	let request = unsafe { block(req_ptr, req_len) };
	status(TEXT.with(|t| t.borrow_mut().run(request)))
}

/// Validates a user font file; a refusal leaves its reason and message as the result.
#[unsafe(no_mangle)]
pub extern "C" fn vr_text_validate_font(data_ptr: u32, data_len: u32) -> i32 {
	// SAFETY: a block of the host, valid for the call.
	let data = unsafe { block(data_ptr, data_len) };
	status(TEXT.with(|t| t.borrow_mut().validate_font(data)))
}

/// The offset of the result of the last text call; valid until the next call.
#[unsafe(no_mangle)]
pub extern "C" fn vr_text_result_ptr() -> u32 {
	TEXT.with(|t| t.borrow().result().as_ptr() as usize as u32)
}

/// The byte length of the result of the last text call.
#[unsafe(no_mangle)]
pub extern "C" fn vr_text_result_len() -> u32 {
	TEXT.with(|t| t.borrow().result().len() as u32)
}

/// Releases the result of the last text call.
#[unsafe(no_mangle)]
pub extern "C" fn vr_text_result_clear() {
	TEXT.with(|t| t.borrow_mut().clear_result());
}

/// Prepares the one layer of a render input (SDD-013 section 4.2.2); the block is read with
/// `vr_prepared_ptr` and `vr_prepared_len`.
#[unsafe(no_mangle)]
pub extern "C" fn vr_prepare(in_ptr: u32, in_len: u32) -> i32 {
	// SAFETY: a block of the host, valid for the call.
	let input = unsafe { block(in_ptr, in_len) };
	status(RENDERER.with(|r| {
		let block = r.borrow().prepare(input)?;
		PREPARED.with(|p| *p.borrow_mut() = block);
		Ok(())
	}))
}

/// The offset of the block of the last `vr_prepare`; valid until the next call.
#[unsafe(no_mangle)]
pub extern "C" fn vr_prepared_ptr() -> u32 {
	PREPARED.with(|p| p.borrow().as_ptr() as usize as u32)
}

/// The byte length of the block of the last `vr_prepare`, 0 when the layer draws nothing.
#[unsafe(no_mangle)]
pub extern "C" fn vr_prepared_len() -> u32 {
	PREPARED.with(|p| p.borrow().len() as u32)
}

/// Releases the block of the last `vr_prepare`.
#[unsafe(no_mangle)]
pub extern "C" fn vr_prepared_clear() {
	PREPARED.with(|p| *p.borrow_mut() = Vec::new());
}

/// Stores a block of `vr_prepare` as the texture of an item id.
#[unsafe(no_mangle)]
pub extern "C" fn vr_put_prepared(id_ptr: u32, id_len: u32, blk_ptr: u32, blk_len: u32) -> i32 {
	status((|| {
		let id = text(id_ptr, id_len)?;
		// SAFETY: a block of the host, valid for the call.
		let blk = unsafe { block(blk_ptr, blk_len) };
		RENDERER.with(|r| r.borrow_mut().put_prepared(id, blk))
	})())
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn vr_api_version_matches_crate_constant() {
		assert_eq!(vr_api_version(), API_VERSION);
	}

	#[test]
	fn layout_aligns_to_8_and_clamps_zero_to_one() {
		let zero = layout(0).expect("layout(0) must succeed");
		assert_eq!(
			zero.size(),
			1,
			"zero-length allocation must clamp to 1 byte"
		);
		assert_eq!(zero.align(), 8, "allocation must be 8-byte aligned");

		let normal = layout(64).expect("layout(64) must succeed");
		assert_eq!(normal.size(), 64);
		assert_eq!(normal.align(), 8);
	}

	#[test]
	fn vr_free_ignores_null_pointer() {
		vr_free(0, 0);
		vr_free(0, 128);
	}

	#[test]
	fn rgba_len_valid_and_overflow_guard() {
		assert_eq!(rgba_len(0, 0), Ok(0));
		assert_eq!(rgba_len(1, 1), Ok(4));
		assert_eq!(rgba_len(1920, 1080), Ok(1920 * 1080 * 4));
		assert_eq!(rgba_len(32767, 32768), Ok(32767 * 32768 * 4));

		// 32768 * 32768 * 4 == 2^32, one byte past u32::MAX.
		let boundary = rgba_len(32768, 32768).expect_err("2^32 bytes must overflow u32");
		assert_eq!(boundary.reason, Reason::LimitExceeded);
		assert_eq!(boundary.detail, "render_texture_side");

		let huge = rgba_len(65536, 65536).expect_err("65536x65536 must overflow u32");
		assert_eq!(huge.reason, Reason::LimitExceeded);
		assert_eq!(huge.detail, "render_texture_side");

		let max_w = rgba_len(u32::MAX, 1).expect_err("u32::MAX*4 must overflow u32");
		assert_eq!(max_w.reason, Reason::LimitExceeded);
		assert_eq!(max_w.detail, "render_texture_side");
	}

	#[test]
	fn text_accepts_empty_slice_without_dereferencing() {
		assert_eq!(text(0, 0), Ok(""));
	}

	#[test]
	fn vr_put_texture_rejects_rgba_overflow_and_vr_error_reports_full_length() {
		assert_eq!(vr_init(1024 * 1024, 1024 * 1024), 0);
		assert_eq!(vr_error(0, 0), 0, "vr_init must clear LAST_ERROR");

		// Empty id_len avoids dereferencing id_ptr while exercising the C-ABI overflow path.
		let rc = vr_put_texture(0, 0, 65536, 65536, 0, 0);
		assert_eq!(rc, Reason::LimitExceeded.status());

		// A zero-length caller buffer truncates to 0 bytes copied and returns the full message length.
		let want = "render_texture_side";
		assert_eq!(
			vr_error(0, 0),
			want.len() as u32,
			"vr_error(0, 0) must return full error length"
		);
		LAST_ERROR.with(|m| assert_eq!(*m.borrow(), want));

		// A subsequent successful call clears the recorded error.
		assert_eq!(vr_init(1024, 1024), 0);
		assert_eq!(vr_error(0, 0), 0);
	}

	#[test]
	fn vr_put_bitmap_rejects_rgba_overflow() {
		assert_eq!(vr_init(1024, 1024), 0);
		let rc = vr_put_bitmap(0, 0, 32768, 32768, 1.0, 1.0, 0.0, 0.0, 0);
		assert_eq!(rc, Reason::LimitExceeded.status());
		assert_eq!(vr_error(0, 0), "render_texture_side".len() as u32);
	}

	#[test]
	fn status_and_fail_manage_last_error() {
		let err = Error::new(Reason::InvalidArgument, "an id is not UTF-8");
		assert_eq!(status(Err(err)), Reason::InvalidArgument.status());
		assert_eq!(vr_error(0, 0), "an id is not UTF-8".len() as u32);
		LAST_ERROR.with(|m| assert_eq!(*m.borrow(), "an id is not UTF-8"));

		assert_eq!(status(Ok(())), 0);
		assert_eq!(vr_error(0, 0), 0);
	}

	// Pointer-carrying C-ABI calls (`vr_alloc`/`vr_free` round-trip, non-empty `text`, non-empty
	// `vr_error` buffer writes) encode linear-memory offsets as `u32` and are only sound on
	// 32-bit targets (such as `wasm32-unknown-unknown`) where `usize` fits losslessly in `u32`.
	#[cfg(target_pointer_width = "32")]
	#[test]
	fn vr_alloc_and_vr_free_round_trip() {
		let len = 32_u32;
		let ptr = vr_alloc(len);
		assert_ne!(ptr, 0, "vr_alloc must return a non-zero offset");
		assert_eq!(ptr % 8, 0, "vr_alloc must return an 8-byte aligned offset");

		// SAFETY: `ptr` was allocated by `vr_alloc(len)` on a 32-bit target and has not been freed.
		let dst = unsafe { block_mut(ptr, len) };
		for (i, b) in dst.iter_mut().enumerate() {
			*b = i as u8;
		}
		// SAFETY: same live allocation, read-only borrow after `dst` is no longer used.
		let src = unsafe { block(ptr, len) };
		assert_eq!(src[0], 0);
		assert_eq!(src[31], 31);

		vr_free(ptr, len);
	}

	#[cfg(target_pointer_width = "32")]
	#[test]
	fn vr_put_texture_rejects_non_utf8_id_and_vr_error_truncates_buffer() {
		assert_eq!(vr_init(1024, 1024), 0);
		let bad_id: [u8; 2] = [0xff, 0xfe];
		let rc = vr_put_texture(
			bad_id.as_ptr() as usize as u32,
			bad_id.len() as u32,
			1,
			1,
			0,
			0,
		);
		assert_eq!(rc, Reason::InvalidArgument.status());

		let mut short = [0_u8; 5];
		let full_len = vr_error(short.as_mut_ptr() as usize as u32, short.len() as u32);
		assert_eq!(full_len, "an id is not UTF-8".len() as u32);
		assert_eq!(&short, b"an id");
	}
}
