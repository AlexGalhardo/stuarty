//! The vector shapes and frames of an image document (SDD-013 section 3.11.5): the outlines of a
//! polygon, a star, an arrow, a line and the five frames, in the box of the shape.

use core::f64::consts::PI;

use crate::geom::{Point, Polyline, ellipse, pt, rounded_rect};
use crate::math::{mul, sincos};

/// The shapes this module draws.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum VectorKind {
	Polygon,
	Star,
	Arrow,
	Line,
	FrameArch,
	FrameCircle,
	FrameStar,
	FrameBadge,
	FrameDevice,
}

/// The members of a vector shape besides its box: the sides (or points), the inner ratio in
/// thousandths and the thickness of a line in pixels (already multiplied by the pixel scale).
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct VectorParams {
	pub sides: u32,
	pub inner: u32,
	pub thickness: f64,
}

/// The number of segments of the half circle of an arch.
const ARCH_STEPS: u32 = 32;

/// The outline of the shape in the box `(x, y, w, h)`, clockwise on screen.
pub fn outline(kind: VectorKind, x: f64, y: f64, w: f64, h: f64, p: &VectorParams) -> Polyline {
	let (cx, cy) = (x + w / 2.0, y + h / 2.0);
	match kind {
		VectorKind::Polygon => star_points(cx, cy, w / 2.0, h / 2.0, sides(p), 1.0),
		VectorKind::Star => star_points(cx, cy, w / 2.0, h / 2.0, sides(p), ratio(p.inner)),
		VectorKind::Arrow => arrow(x, y, w, h, ratio(p.inner)),
		VectorKind::Line => {
			let t = p.thickness.max(0.0);
			rounded_rect(x, cy - t / 2.0, w, t, t / 2.0)
		}
		VectorKind::FrameArch => arch(x, y, w, h),
		VectorKind::FrameCircle => {
			let d = w.min(h);
			ellipse(cx - d / 2.0, cy - d / 2.0, d, d)
		}
		VectorKind::FrameStar => {
			let d = w.min(h) / 2.0;
			star_points(cx, cy, d, d, 5, 0.4)
		}
		VectorKind::FrameBadge => {
			let d = w.min(h) / 2.0;
			star_points(cx, cy, d, d, 16, 0.88)
		}
		VectorKind::FrameDevice => rounded_rect(x, y, w, h, mul(0.14, w.min(h))),
	}
}

/// The sides held to 3 to 12, so that a shape that was not validated still cannot ask for a huge polygon.
fn sides(p: &VectorParams) -> u32 {
	p.sides.clamp(3, 12)
}

fn ratio(thousandths: u32) -> f64 {
	f64::from(thousandths) / 1000.0
}

/// `n` vertices on the ellipse of the radii `(rx, ry)` clockwise from the top, or `2n` when `inner` is
/// below 1: the odd ones on the ellipse scaled by `inner`.
fn star_points(cx: f64, cy: f64, rx: f64, ry: f64, n: u32, inner: f64) -> Polyline {
	let count = if inner < 1.0 { 2 * n } else { n };
	let step = if inner < 1.0 {
		PI / f64::from(n)
	} else {
		2.0 * PI / f64::from(n)
	};
	let mut pts: Vec<Point> = Vec::with_capacity(count as usize);
	for k in 0..count {
		let (s, c) = sincos(mul(f64::from(k), step));
		let f = if k % 2 == 1 && inner < 1.0 {
			inner
		} else {
			1.0
		};
		pts.push(pt(cx + mul(mul(rx, f), s), cy - mul(mul(ry, f), c)));
	}
	Polyline { pts, closed: true }
}

fn arrow(x: f64, y: f64, w: f64, h: f64, shaft: f64) -> Polyline {
	let cy = y + h / 2.0;
	let t = mul(h, shaft);
	let neck = x + mul(0.6, w);
	Polyline {
		pts: vec![
			pt(x, cy - t / 2.0),
			pt(neck, cy - t / 2.0),
			pt(neck, y),
			pt(x + w, cy),
			pt(neck, y + h),
			pt(neck, cy + t / 2.0),
			pt(x, cy + t / 2.0),
		],
		closed: true,
	}
}

fn arch(x: f64, y: f64, w: f64, h: f64) -> Polyline {
	let r = (w / 2.0).min(h);
	let cx = x + w / 2.0;
	let mut pts = vec![pt(x, y + h), pt(x, y + r)];
	for i in 1..ARCH_STEPS {
		// from the left end of the half circle, over the top, to the right end
		let (s, c) = sincos(mul(PI, f64::from(i) / f64::from(ARCH_STEPS)));
		pts.push(pt(cx - mul(w / 2.0, c), y + r - mul(r, s)));
	}
	pts.push(pt(x + w, y + r));
	pts.push(pt(x + w, y + h));
	Polyline { pts, closed: true }
}

#[cfg(test)]
mod tests {
	use super::*;

	fn bounds(p: &Polyline) -> (f64, f64, f64, f64) {
		let mut b = (f64::MAX, f64::MAX, f64::MIN, f64::MIN);
		for q in &p.pts {
			b = (b.0.min(q.x), b.1.min(q.y), b.2.max(q.x), b.3.max(q.y));
		}
		b
	}

	#[test]
	fn a_polygon_starts_at_the_top_and_goes_clockwise() {
		let p = outline(
			VectorKind::Polygon,
			0.0,
			0.0,
			100.0,
			100.0,
			&VectorParams {
				sides: 4,
				..Default::default()
			},
		);
		assert_eq!(p.pts.len(), 4);
		assert!((p.pts[0].x - 50.0).abs() < 1e-9 && p.pts[0].y.abs() < 1e-9);
		assert!(p.pts[1].x > 99.0 && (p.pts[1].y - 50.0).abs() < 1e-9);
	}

	#[test]
	fn a_star_has_twice_the_points_and_inner_vertices_inside() {
		let p = outline(
			VectorKind::Star,
			0.0,
			0.0,
			100.0,
			100.0,
			&VectorParams {
				sides: 5,
				inner: 400,
				..Default::default()
			},
		);
		assert_eq!(p.pts.len(), 10);
		let (dx, dy) = (p.pts[1].x - 50.0, p.pts[1].y - 50.0);
		let r1 = (dx * dx + dy * dy).sqrt();
		assert!((r1 - 20.0).abs() < 1e-9, "{r1}");
	}

	#[test]
	fn the_shapes_stay_in_their_box() {
		for kind in [
			VectorKind::Polygon,
			VectorKind::Star,
			VectorKind::Arrow,
			VectorKind::FrameArch,
			VectorKind::FrameCircle,
			VectorKind::FrameStar,
			VectorKind::FrameBadge,
			VectorKind::FrameDevice,
		] {
			let p = outline(
				kind,
				10.0,
				20.0,
				80.0,
				60.0,
				&VectorParams {
					sides: 6,
					inner: 500,
					thickness: 0.0,
				},
			);
			let b = bounds(&p);
			assert!(
				b.0 >= 10.0 - 1e-9
					&& b.1 >= 20.0 - 1e-9
					&& b.2 <= 90.0 + 1e-9
					&& b.3 <= 80.0 + 1e-9,
				"{kind:?} {b:?}"
			);
		}
	}

	#[test]
	fn an_arch_is_flat_at_the_bottom_and_round_at_the_top() {
		let p = outline(
			VectorKind::FrameArch,
			0.0,
			0.0,
			100.0,
			200.0,
			&VectorParams::default(),
		);
		assert_eq!(p.pts[0], pt(0.0, 200.0));
		let b = bounds(&p);
		assert!((b.1 - 0.0).abs() < 1e-9 && (b.3 - 200.0).abs() < 1e-9);
	}

	#[test]
	fn a_line_is_as_thick_as_asked() {
		let p = outline(
			VectorKind::Line,
			0.0,
			0.0,
			100.0,
			10.0,
			&VectorParams {
				thickness: 4.0,
				..Default::default()
			},
		);
		let b = bounds(&p);
		assert!((b.3 - b.1 - 4.0).abs() < 1e-9 && (b.1 - 3.0).abs() < 1e-9);
	}
}
