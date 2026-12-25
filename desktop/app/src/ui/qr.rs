//! Pure-Rust QR code encoder (ISO/IEC 18004, byte mode, EC level L, versions 1..=8) and native GPUI canvas
//! renderer for TOTP authenticator URIs (`otpauth://...`). Zero external dependencies, zero panics.

use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, Bounds, Hsla, canvas, div, fill, point, px, rgb, size};

/// Version parameters for Error Correction Level L (total codewords, data codewords, EC codewords per block,
/// single-block versions 1..=5 or 2-block versions 6..=8).
#[derive(Clone, Copy)]
struct VersionSpec {
	version: usize,
	size: usize,
	data_codewords: usize,
	ec_per_block: usize,
	blocks: usize,
	alignment: &'static [usize],
}

const SPECS: [VersionSpec; 8] = [
	VersionSpec {
		version: 1,
		size: 21,
		data_codewords: 19,
		ec_per_block: 7,
		blocks: 1,
		alignment: &[],
	},
	VersionSpec {
		version: 2,
		size: 25,
		data_codewords: 34,
		ec_per_block: 10,
		blocks: 1,
		alignment: &[6, 18],
	},
	VersionSpec {
		version: 3,
		size: 29,
		data_codewords: 55,
		ec_per_block: 15,
		blocks: 1,
		alignment: &[6, 22],
	},
	VersionSpec {
		version: 4,
		size: 33,
		data_codewords: 80,
		ec_per_block: 20,
		blocks: 1,
		alignment: &[6, 26],
	},
	VersionSpec {
		version: 5,
		size: 37,
		data_codewords: 108,
		ec_per_block: 26,
		blocks: 1,
		alignment: &[6, 30],
	},
	VersionSpec {
		version: 6,
		size: 41,
		data_codewords: 136,
		ec_per_block: 18,
		blocks: 2,
		alignment: &[6, 34],
	},
	VersionSpec {
		version: 7,
		size: 45,
		data_codewords: 156,
		ec_per_block: 20,
		blocks: 2,
		alignment: &[6, 22, 38],
	},
	VersionSpec {
		version: 8,
		size: 49,
		data_codewords: 194,
		ec_per_block: 24,
		blocks: 2,
		alignment: &[6, 24, 42],
	},
];

/// Encoded QR code bitmap (row-major `true` = dark module).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct QrMatrix {
	pub width: usize,
	pub modules: Vec<bool>,
}

impl QrMatrix {
	/// Encodes UTF-8 `text` as a QR code (EC level L). Returns `None` when `text` exceeds version 8 capacity (192 bytes).
	#[must_use]
	pub fn encode(text: &str) -> Option<Self> {
		let bytes = text.as_bytes();
		// Byte mode uses 4-bit mode + 8-bit count + payload + 4-bit terminator -> needs bytes.len() + 2 codewords.
		let spec = SPECS.iter().copied().find(|s| bytes.len() + 2 <= s.data_codewords)?;

		let data = encode_data(bytes, spec.data_codewords);
		let codewords = interleave_with_ec(&data, spec);

		let n = spec.size;
		let mut modules = vec![false; n * n];
		let mut reserved = vec![false; n * n];

		place_finder(&mut modules, &mut reserved, n, 0, 0);
		place_finder(&mut modules, &mut reserved, n, n - 7, 0);
		place_finder(&mut modules, &mut reserved, n, 0, n - 7);
		place_timing(&mut modules, &mut reserved, n);
		place_alignments(&mut modules, &mut reserved, n, spec.alignment);
		reserve_format_and_version(&mut modules, &mut reserved, n, spec.version);
		place_data(&mut modules, &reserved, n, &codewords);

		// Mask 0: (row + col) % 2 == 0 on all non-reserved modules.
		for y in 0..n {
			for x in 0..n {
				let idx = y * n + x;
				if !reserved[idx] && (x + y) % 2 == 0 {
					modules[idx] = !modules[idx];
				}
			}
		}

		// Format info for EC Level L (01) + Mask 0 (000) -> 15-bit BCH(15,5) masked with 0x5412 = 0x77C4.
		write_format(&mut modules, n, 0x77C4);

		if spec.version >= 7 {
			let bits = version_info_bits(spec.version);
			write_version(&mut modules, n, bits);
		}

		Some(Self { width: n, modules })
	}
}

/// Renders a [`QrMatrix`] as a crisp native GPUI canvas with a 4-module white quiet zone.
#[must_use]
pub fn qr_canvas(qr: QrMatrix, side_px: f32) -> AnyElement {
	const QUIET: usize = 4;
	let width = qr.width;
	let modules = qr.modules;
	let total = width + QUIET * 2;

	div()
		.w(px(side_px))
		.h(px(side_px))
		.flex_shrink_0()
		.rounded(px(8.))
		.bg(gpui_kit::white())
		.p(px(6.))
		.child(
			canvas(
				|_, _, _| (),
				move |bounds, (), window, _| {
					if total == 0 {
						return;
					}
					let side = f32::from(bounds.size.width).min(f32::from(bounds.size.height));
					let cell = side / total as f32;
					let ox = f32::from(bounds.origin.x) + (f32::from(bounds.size.width) - side) * 0.5;
					let oy = f32::from(bounds.origin.y) + (f32::from(bounds.size.height) - side) * 0.5;
					let black = Hsla::from(rgb(0x0a0a0a));

					for y in 0..width {
						for x in 0..width {
							if modules.get(y * width + x).copied().unwrap_or(false) {
								let rect = Bounds::new(
									point(px(ox + (x + QUIET) as f32 * cell), px(oy + (y + QUIET) as f32 * cell)),
									size(px(cell.ceil()), px(cell.ceil())),
								);
								window.paint_quad(fill(rect, black));
							}
						}
					}
				},
			)
			.size_full(),
		)
		.into_any_element()
}

fn encode_data(bytes: &[u8], capacity: usize) -> Vec<u8> {
	let mut bits = Vec::with_capacity(capacity * 8);
	push_bits(&mut bits, 0b0100, 4); // Byte mode
	push_bits(&mut bits, bytes.len() as u32, 8);
	for &b in bytes {
		push_bits(&mut bits, u32::from(b), 8);
	}
	let cap_bits = capacity * 8;
	let terminator = 4.min(cap_bits.saturating_sub(bits.len()));
	push_bits(&mut bits, 0, terminator);
	while bits.len() % 8 != 0 {
		bits.push(false);
	}

	let mut out = Vec::with_capacity(capacity);
	for chunk in bits.chunks(8) {
		let mut byte = 0u8;
		for &bit in chunk {
			byte = (byte << 1) | u8::from(bit);
		}
		out.push(byte);
	}
	let pad = [0xECu8, 0x11u8];
	let mut idx = 0usize;
	while out.len() < capacity {
		out.push(pad[idx % 2]);
		idx += 1;
	}
	out
}

fn push_bits(bits: &mut Vec<bool>, value: u32, count: usize) {
	for shift in (0..count).rev() {
		bits.push(((value >> shift) & 1) != 0);
	}
}

fn interleave_with_ec(data: &[u8], spec: VersionSpec) -> Vec<u8> {
	let block_len = spec.data_codewords / spec.blocks;
	let mut data_blocks = Vec::with_capacity(spec.blocks);
	let mut ec_blocks = Vec::with_capacity(spec.blocks);
	let generator = rs_generator(spec.ec_per_block);

	for b in 0..spec.blocks {
		let start = b * block_len;
		let end = start + block_len;
		let slice = &data[start..end];
		data_blocks.push(slice);
		ec_blocks.push(rs_remainder(slice, &generator));
	}

	let mut out = Vec::with_capacity(spec.data_codewords + spec.blocks * spec.ec_per_block);
	for i in 0..block_len {
		for block in &data_blocks {
			if let Some(&byte) = block.get(i) {
				out.push(byte);
			}
		}
	}
	for i in 0..spec.ec_per_block {
		for ec in &ec_blocks {
			if let Some(&byte) = ec.get(i) {
				out.push(byte);
			}
		}
	}
	out
}

fn gf_mul(mut a: u8, mut b: u8) -> u8 {
	let mut p = 0u8;
	for _ in 0..8 {
		if (b & 1) != 0 {
			p ^= a;
		}
		let hi = (a & 0x80) != 0;
		a <<= 1;
		if hi {
			a ^= 0x1D;
		}
		b >>= 1;
	}
	p
}

fn rs_generator(degree: usize) -> Vec<u8> {
	let mut poly = vec![1u8];
	let mut root = 1u8;
	for _ in 0..degree {
		let mut next = vec![0u8; poly.len() + 1];
		for (i, &coeff) in poly.iter().enumerate() {
			next[i] ^= coeff;
			next[i + 1] ^= gf_mul(coeff, root);
		}
		poly = next;
		root = gf_mul(root, 2);
	}
	poly
}

fn rs_remainder(data: &[u8], generator: &[u8]) -> Vec<u8> {
	let ec_len = generator.len().saturating_sub(1);
	let mut rem = vec![0u8; ec_len];
	for &byte in data {
		let factor = byte ^ rem.first().copied().unwrap_or(0);
		rem.rotate_left(1);
		if let Some(last) = rem.last_mut() {
			*last = 0;
		}
		for (r, &g) in rem.iter_mut().zip(generator.iter().skip(1)) {
			*r ^= gf_mul(g, factor);
		}
	}
	rem
}

fn set_fn(modules: &mut [bool], reserved: &mut [bool], n: usize, x: isize, y: isize, dark: bool) {
	if x < 0 || y < 0 || x >= n as isize || y >= n as isize {
		return;
	}
	let idx = (y as usize) * n + (x as usize);
	modules[idx] = dark;
	reserved[idx] = true;
}

fn place_finder(modules: &mut [bool], reserved: &mut [bool], n: usize, ox: usize, oy: usize) {
	for dy in -1isize..=7 {
		for dx in -1isize..=7 {
			let in_outer = (0..=6).contains(&dx) && (0..=6).contains(&dy);
			let dark = in_outer
				&& (dx == 0 || dx == 6 || dy == 0 || dy == 6 || ((2..=4).contains(&dx) && (2..=4).contains(&dy)));
			set_fn(modules, reserved, n, ox as isize + dx, oy as isize + dy, dark);
		}
	}
}

fn place_timing(modules: &mut [bool], reserved: &mut [bool], n: usize) {
	for i in 8..n.saturating_sub(8) {
		let dark = i % 2 == 0;
		set_fn(modules, reserved, n, i as isize, 6, dark);
		set_fn(modules, reserved, n, 6, i as isize, dark);
	}
}

fn place_alignments(modules: &mut [bool], reserved: &mut [bool], n: usize, centers: &[usize]) {
	for &cy in centers {
		for &cx in centers {
			let near_finder = (cx <= 8 && cy <= 8) || (cx >= n - 9 && cy <= 8) || (cx <= 8 && cy >= n - 9);
			if near_finder {
				continue;
			}
			for dy in -2isize..=2 {
				for dx in -2isize..=2 {
					let dist = dx.abs().max(dy.abs());
					let dark = dist != 1;
					set_fn(modules, reserved, n, cx as isize + dx, cy as isize + dy, dark);
				}
			}
		}
	}
}

fn reserve_format_and_version(modules: &mut [bool], reserved: &mut [bool], n: usize, version: usize) {
	for i in 0..9 {
		if i != 6 {
			reserved[8 * n + i] = true;
			reserved[i * n + 8] = true;
		}
	}
	for i in 0..8 {
		reserved[8 * n + (n - 1 - i)] = true;
		reserved[(n - 1 - i) * n + 8] = true;
	}
	// Fixed dark module at (8, 4*version + 9).
	set_fn(modules, reserved, n, 8, (n - 8) as isize, true);

	if version >= 7 {
		for y in 0..6 {
			for x in 0..3 {
				reserved[y * n + (n - 11 + x)] = true;
				reserved[(n - 11 + x) * n + y] = true;
			}
		}
	}
}

fn place_data(modules: &mut [bool], reserved: &[bool], n: usize, codewords: &[u8]) {
	let mut bit_index = 0usize;
	let total_bits = codewords.len() * 8;
	let mut upward = true;
	let mut col = n as isize - 1;

	while col > 0 {
		if col == 6 {
			col -= 1;
		}
		for step in 0..n {
			let y = if upward { n - 1 - step } else { step };
			for dx in [0isize, -1isize] {
				let x = (col + dx) as usize;
				let idx = y * n + x;
				if !reserved[idx] {
					let dark = if bit_index < total_bits {
						let byte = codewords[bit_index / 8];
						((byte >> (7 - (bit_index % 8))) & 1) != 0
					} else {
						false
					};
					modules[idx] = dark;
					bit_index += 1;
				}
			}
		}
		upward = !upward;
		col -= 2;
	}
}

fn write_format(modules: &mut [bool], n: usize, format: u16) {
	let bit = |i: usize| ((format >> i) & 1) != 0;
	let coords_a = [
		(8, 0),
		(8, 1),
		(8, 2),
		(8, 3),
		(8, 4),
		(8, 5),
		(8, 7),
		(8, 8),
		(7, 8),
		(5, 8),
		(4, 8),
		(3, 8),
		(2, 8),
		(1, 8),
		(0, 8),
	];
	for (i, &(x, y)) in coords_a.iter().enumerate() {
		modules[y * n + x] = bit(i);
	}
	for i in 0..8 {
		modules[8 * n + (n - 1 - i)] = bit(i);
	}
	for i in 8..15 {
		modules[(n - 15 + i) * n + 8] = bit(i);
	}
}

fn version_info_bits(version: usize) -> u32 {
	let mut rem = (version as u32) << 12;
	for shift in (12..18).rev() {
		if ((rem >> shift) & 1) != 0 {
			rem ^= 0x1F25 << (shift - 12);
		}
	}
	((version as u32) << 12) | rem
}

fn write_version(modules: &mut [bool], n: usize, bits: u32) {
	for i in 0..18 {
		let dark = ((bits >> i) & 1) != 0;
		let a = i / 3;
		let b = n - 11 + (i % 3);
		modules[a * n + b] = dark;
		modules[b * n + a] = dark;
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn encodes_otpauth_uri_with_valid_finder_patterns() {
		let uri = "otpauth://totp/Stuarty:alex?algorithm=SHA1&digits=6&issuer=Stuarty&period=30&secret=JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP";
		let Some(qr) = QrMatrix::encode(uri) else {
			panic!("version 6 should hold otpauth URI");
		};
		assert!(qr.width >= 37 && qr.width <= 49);
		assert_eq!(qr.modules.len(), qr.width * qr.width);
		// Top-left finder center (3, 3) is dark, ring (1, 1) is light, border (0, 0) is dark.
		assert!(qr.modules[0]);
		assert!(!qr.modules[qr.width + 1]);
		assert!(qr.modules[3 * qr.width + 3]);
	}

	#[test]
	fn returns_none_when_payload_exceeds_supported_versions() {
		let huge = "a".repeat(300);
		assert!(QrMatrix::encode(&huge).is_none());
	}
}
