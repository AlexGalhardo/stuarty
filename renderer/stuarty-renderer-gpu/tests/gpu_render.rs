//! The GPU path draws what the CPU path draws for the plans the host protocol carries
//! (SDD-013 sections 2 and 3.8): the same decoder, the same stored textures, the same errors.

mod support;

use stuarty_renderer::host::{Limits, Renderer};
use stuarty_renderer_gpu::GpuError;

const INPUT: &str = r##"{"version":1,"output":{"width":8,"height":8,"scale":1},"plan":{"background":"#102030","layers":[
	{"item":"a","kind":"media","cx":4,"cy":4,"w":4,"h":4,"opacity":1}]}}"##;

fn host() -> Renderer {
	let mut r = Renderer::new(Limits::default());
	let pix: Vec<u8> = (0..16)
		.flat_map(|i| [i * 15, 255 - i * 15, 40 + i * 5, 255])
		.collect();
	r.put_texture("a", 4, 4, &pix, true).unwrap();
	r
}

fn cpu(host: &Renderer, input: &str) -> Vec<u8> {
	let mut out = vec![0xAA_u8; 8 * 8 * 4];
	host.render(input.as_bytes(), &mut out).unwrap();
	out
}

#[test]
fn a_one_to_one_copy_is_the_same_bytes_as_the_cpu_path() {
	let Some(gpu) = support::open() else { return };
	let host = host();
	let mut out = vec![0xAA_u8; 8 * 8 * 4];
	gpu.render(&host, INPUT.as_bytes(), &mut out).unwrap();
	assert_eq!(out, cpu(&host, INPUT));
}

#[test]
fn a_band_writes_only_its_rows() {
	let Some(gpu) = support::open() else { return };
	let host = host();
	let band = INPUT.replace("\"scale\":1", "\"scale\":1,\"y0\":3,\"y1\":5");
	let mut out = vec![7_u8; 8 * 8 * 4];
	gpu.render(&host, band.as_bytes(), &mut out).unwrap();
	assert!(out[..3 * 32].iter().all(|&b| b == 7));
	assert!(out[5 * 32..].iter().all(|&b| b == 7));
	let mut want = vec![7_u8; 8 * 8 * 4];
	host.render(band.as_bytes(), &mut want).unwrap();
	assert_eq!(out, want);
}

#[test]
fn a_stacked_opacity_layer_blends_within_one_level() {
	let Some(gpu) = support::open() else { return };
	let host = host();
	let input = INPUT.replace(
		"\"opacity\":1}",
		"\"opacity\":1},{\"item\":\"a\",\"kind\":\"media\",\"cx\":5,\"cy\":5,\"w\":4,\"h\":4,\"opacity\":0.5}",
	);
	let want = cpu(&host, &input);
	let mut out = vec![0xAA_u8; 8 * 8 * 4];
	gpu.render(&host, input.as_bytes(), &mut out).unwrap();
	let worst = out
		.iter()
		.zip(&want)
		.map(|(a, b)| a.abs_diff(*b))
		.max()
		.unwrap();
	assert!(worst <= 1, "worst channel difference {worst}");
}

#[test]
fn the_errors_are_the_ones_of_the_cpu_path() {
	let Some(gpu) = support::open() else { return };
	let mut out = vec![0_u8; 8 * 8 * 4];

	let empty = Renderer::new(Limits::default());
	let cpu_err = empty.render(INPUT.as_bytes(), &mut out).unwrap_err();
	let Err(GpuError::Render(e)) = gpu.render(&empty, INPUT.as_bytes(), &mut out) else {
		panic!("a missing texture is a render error");
	};
	assert_eq!(e, cpu_err);

	let Err(GpuError::Render(e)) = gpu.render(&host(), b"{", &mut out) else {
		panic!("a broken plan is a render error");
	};
	assert_eq!(e.reason.as_str(), "invalid_plan");

	let Err(GpuError::Render(e)) = gpu.render(&host(), INPUT.as_bytes(), &mut out[..63]) else {
		panic!("a short output is a render error");
	};
	assert_eq!(e.reason.as_str(), "invalid_argument");
}

#[test]
fn zero_and_oversized_output_dimensions_return_errors_instead_of_panicking() {
	let Some(gpu) = support::open() else { return };

	let mut zero_target = stuarty_renderer::compose::Target {
		pix: &mut [],
		width: 0,
		height: 8,
		rows: 0..8,
		cols: 0..0,
	};
	let Err(GpuError::Render(e)) = gpu.compose(&mut zero_target, [0, 0, 0, 255], &[], 1.0) else {
		panic!("zero width must return an invalid_argument error");
	};
	assert_eq!(e.reason.as_str(), "invalid_argument");

	let mut oversized_pix = vec![0_u8; 4];
	let mut oversized_target = stuarty_renderer::compose::Target {
		pix: &mut oversized_pix,
		width: 1_000_000,
		height: 1,
		rows: 0..1,
		cols: 0..1_000_000,
	};
	let Err(GpuError::Render(e)) = gpu.compose(&mut oversized_target, [0, 0, 0, 255], &[], 1.0)
	else {
		panic!("oversized width must return a limit_exceeded error");
	};
	assert_eq!(e.reason.as_str(), "limit_exceeded");
	assert_eq!(e.detail, "render_texture_side");
}

#[test]
fn consecutive_normal_and_blended_layers_match_cpu_across_reused_and_resized_frames() {
	let Some(gpu) = support::open() else { return };
	let host = host();

	let multi_normal = r##"{"version":1,"output":{"width":8,"height":8,"scale":1},"plan":{"background":"#102030","layers":[
		{"item":"a","kind":"media","cx":3,"cy":3,"w":4,"h":4,"opacity":1},
		{"item":"a","kind":"media","cx":5,"cy":5,"w":4,"h":4,"opacity":0.5},
		{"item":"a","kind":"media","cx":4,"cy":4,"w":4,"h":4,"opacity":0.35}]}}"##;
	let want_normal = cpu(&host, multi_normal);
	let mut out_normal = vec![0xAA_u8; 8 * 8 * 4];
	gpu.render(&host, multi_normal.as_bytes(), &mut out_normal)
		.unwrap();
	let worst = out_normal
		.iter()
		.zip(&want_normal)
		.map(|(a, b)| a.abs_diff(*b))
		.max()
		.unwrap();
	assert!(worst <= 1, "consecutive normal layers worst diff {worst}");

	// Reusing the same (8, 8) cache with a non-Normal blend layer allocates the backdrop lazily.
	let with_blend = r##"{"version":1,"output":{"width":8,"height":8,"scale":1},"plan":{"background":"#102030","layers":[
		{"item":"a","kind":"media","cx":3,"cy":3,"w":4,"h":4,"opacity":1},
		{"item":"a","kind":"media","cx":5,"cy":5,"w":4,"h":4,"opacity":0.8,"blend":"multiply"},
		{"item":"a","kind":"media","cx":4,"cy":4,"w":4,"h":4,"opacity":0.4}]}}"##;
	let want_blend = cpu(&host, with_blend);
	let mut out_blend = vec![0xAA_u8; 8 * 8 * 4];
	gpu.render(&host, with_blend.as_bytes(), &mut out_blend)
		.unwrap();
	let worst = out_blend
		.iter()
		.zip(&want_blend)
		.map(|(a, b)| a.abs_diff(*b))
		.max()
		.unwrap();
	assert!(worst <= 1, "mixed normal/blend layers worst diff {worst}");

	// Resizing to (12, 10) recreates the cached targets cleanly and matches CPU output.
	let resized = r##"{"version":1,"output":{"width":12,"height":10,"scale":1},"plan":{"background":"#203040","layers":[
		{"item":"a","kind":"media","cx":6,"cy":5,"w":4,"h":4,"opacity":1}]}}"##;
	let mut want_resized = vec![0xAA_u8; 12 * 10 * 4];
	host.render(resized.as_bytes(), &mut want_resized).unwrap();
	let mut out_resized = vec![0xAA_u8; 12 * 10 * 4];
	gpu.render(&host, resized.as_bytes(), &mut out_resized)
		.unwrap();
	assert_eq!(out_resized, want_resized);

	// Resizing back to (8, 8) and calling render_input directly matches the earlier CPU output.
	let decoded = stuarty_renderer::plan::decode(multi_normal.as_bytes()).unwrap();
	let mut out_again = vec![0xAA_u8; 8 * 8 * 4];
	gpu.render_input(&host, &decoded, &mut out_again).unwrap();
	assert_eq!(out_again, out_normal);
}
