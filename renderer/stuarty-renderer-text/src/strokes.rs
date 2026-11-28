//! The brush of a mask (SDD-013 section 3.11.5): a coverage plane drawn from strokes, white with the
//! coverage as alpha, so the compositor can clip a layer to it.

use crate::shape::finish;
use crate::{Bitmap, InvalidSpec, MAX_PIXELS};

/// The most strokes and points a brush has.
pub const MAX_STROKES: usize = 64;
pub const MAX_STROKE_POINTS: usize = 256;
pub const MAX_BRUSH_POINTS: usize = 4096;

/// One stroke: a polyline with a radius and a feather in pixels (before the pixel scale), and whether
/// it hides instead of reveals.
#[derive(Clone, Debug, PartialEq)]
pub struct Stroke {
	pub points: Vec<(f64, f64)>,
	pub radius: f64,
	pub feather: f64,
	pub erase: bool,
}

/// A brush: the plane in pixels (before the pixel scale), where it starts, and its strokes in order.
#[derive(Clone, Debug, PartialEq)]
pub struct Brush {
	pub width: f64,
	pub height: f64,
	/// The plane starts fully covered (`all`) or empty (`none`).
	pub base_all: bool,
	pub strokes: Vec<Stroke>,
}

fn div255(v: u32) -> u32 {
	(v + 127) / 255
}

impl Brush {
	/// Refuses a brush the rasterizer cannot draw.
	pub fn validate(&self) -> Result<(), InvalidSpec> {
		let bad = |m: String| Err(InvalidSpec(m));
		if !(self.width > 0.0 && self.height > 0.0) {
			return bad("a brush needs a positive width and height".to_owned());
		}
		if self.strokes.is_empty() || self.strokes.len() > MAX_STROKES {
			return bad(format!("{} strokes", self.strokes.len()));
		}
		let mut total = 0;
		for s in &self.strokes {
			total += s.points.len();
			if s.points.is_empty() || s.points.len() > MAX_STROKE_POINTS {
				return bad(format!("a stroke of {} points", s.points.len()));
			}
			if !(s.radius > 0.0 && s.radius <= 1e6 && s.feather >= 0.0 && s.feather <= 1e6)
				|| s.points
					.iter()
					.any(|p| !p.0.is_finite() || !p.1.is_finite())
			{
				return bad("a stroke needs a positive radius and finite points".to_owned());
			}
		}
		if total > MAX_BRUSH_POINTS {
			return bad(format!("{total} points"));
		}
		Ok(())
	}
}

/// Draws the brush at the pixel scale `s`.
pub fn render_brush(b: &Brush, s: f64) -> Result<Bitmap, InvalidSpec> {
	if !(s > 0.0 && s <= 8.0) {
		return Err(InvalidSpec(format!("pixel scale {s}")));
	}
	b.validate()?;
	let (cw, ch) = ((b.width * s).ceil(), (b.height * s).ceil());
	if !(cw >= 1.0 && ch >= 1.0) || cw * ch > MAX_PIXELS as f64 {
		return Err(InvalidSpec(format!("bitmap of {cw} by {ch} pixels")));
	}
	let (w, h) = (cw as usize, ch as usize);
	let mut plane = vec![if b.base_all { 255_u8 } else { 0 }; w * h];
	let mut hit = vec![0_u8; w * h];
	for st in &b.strokes {
		let r = st.radius * s;
		let f = (st.feather * s).min(r);
		let pts: Vec<(f64, f64)> = st.points.iter().map(|p| (p.0 * s, p.1 * s)).collect();
		let mut bbox = (usize::MAX, usize::MAX, 0_usize, 0_usize);
		let segs: Vec<((f64, f64), (f64, f64))> = if pts.len() == 1 {
			vec![(pts[0], pts[0])]
		} else {
			pts.windows(2).map(|p| (p[0], p[1])).collect()
		};
		for &(p, q) in &segs {
			let x0 = ((p.0.min(q.0) - r - 1.0).floor().max(0.0)) as usize;
			let y0 = ((p.1.min(q.1) - r - 1.0).floor().max(0.0)) as usize;
			let x1 = (((p.0.max(q.0) + r + 1.0).ceil()).min(w as f64)) as usize;
			let y1 = (((p.1.max(q.1) + r + 1.0).ceil()).min(h as f64)) as usize;
			if x0 >= x1 || y0 >= y1 {
				continue;
			}
			bbox = (
				bbox.0.min(x0),
				bbox.1.min(y0),
				bbox.2.max(x1),
				bbox.3.max(y1),
			);
			for y in y0..y1 {
				for x in x0..x1 {
					let d = distance(x as f64 + 0.5, y as f64 + 0.5, p, q);
					let a = if f > 0.0 {
						((r - d) / f).clamp(0.0, 1.0)
					} else {
						(r - d + 0.5).clamp(0.0, 1.0)
					};
					let v = (a * 255.0 + 0.5).floor() as u8;
					let cell = &mut hit[y * w + x];
					*cell = (*cell).max(v);
				}
			}
		}
		if bbox.0 >= bbox.2 {
			continue;
		}
		for y in bbox.1..bbox.3 {
			for x in bbox.0..bbox.2 {
				let i = y * w + x;
				let a = u32::from(hit[i]);
				hit[i] = 0;
				if a == 0 {
					continue;
				}
				let c = u32::from(plane[i]);
				plane[i] = if st.erase {
					div255(c * (255 - a)) as u8
				} else {
					(c + div255((255 - c) * a)) as u8
				};
			}
		}
	}
	let mut pix = Vec::with_capacity(w * h * 4);
	for &c in &plane {
		pix.extend_from_slice(&[255, 255, 255, c]);
	}
	let cv = crate::canvas::Canvas { w, h, pix };
	Ok(finish(cv, s, (0.0, 0.0, w as f64, h as f64)))
}

/// The distance from `(px, py)` to the segment `pq` (to `p` when the segment is a point).
fn distance(px: f64, py: f64, p: (f64, f64), q: (f64, f64)) -> f64 {
	let (dx, dy) = (q.0 - p.0, q.1 - p.1);
	let len2 = dx * dx + dy * dy;
	let t = if len2 > 0.0 {
		(((px - p.0) * dx + (py - p.1) * dy) / len2).clamp(0.0, 1.0)
	} else {
		0.0
	};
	let (ex, ey) = (px - (p.0 + t * dx), py - (p.1 + t * dy));
	(ex * ex + ey * ey).sqrt()
}

#[cfg(test)]
mod tests {
	use super::*;

	fn brush(base_all: bool, strokes: Vec<Stroke>) -> Brush {
		Brush {
			width: 20.0,
			height: 10.0,
			base_all,
			strokes,
		}
	}

	fn alpha(b: &Bitmap, x: usize, y: usize) -> u8 {
		b.pix[(y * b.width + x) * 4 + 3]
	}

	fn dot(x: f64, y: f64, radius: f64, feather: f64, erase: bool) -> Stroke {
		Stroke {
			points: vec![(x, y)],
			radius,
			feather,
			erase,
		}
	}

	#[test]
	fn a_reveal_stroke_paints_over_an_empty_plane() {
		let b = render_brush(&brush(false, vec![dot(10.0, 5.0, 3.0, 0.0, false)]), 1.0).unwrap();
		assert_eq!((b.width, b.height), (20, 10));
		assert_eq!(alpha(&b, 10, 5), 255);
		assert_eq!(alpha(&b, 0, 0), 0);
		assert_eq!(b.pix[0], 255);
	}

	#[test]
	fn an_erase_stroke_cuts_a_full_plane() {
		let b = render_brush(&brush(true, vec![dot(10.0, 5.0, 3.0, 0.0, true)]), 1.0).unwrap();
		assert_eq!(alpha(&b, 10, 5), 0);
		assert_eq!(alpha(&b, 0, 0), 255);
	}

	#[test]
	fn a_feather_softens_the_edge() {
		let b = render_brush(&brush(false, vec![dot(10.0, 5.0, 4.0, 4.0, false)]), 1.0).unwrap();
		let edge = alpha(&b, 12, 5); // 2 px from the centre: (4 - 2.5) / 4 of the way up
		assert!(edge > 0 && edge < 255, "{edge}");
		assert!(alpha(&b, 10, 5) > edge);
	}

	#[test]
	fn the_strokes_act_in_order() {
		let on = brush(
			false,
			vec![
				dot(10.0, 5.0, 4.0, 0.0, false),
				dot(10.0, 5.0, 2.0, 0.0, true),
			],
		);
		let b = render_brush(&on, 1.0).unwrap();
		assert_eq!(alpha(&b, 10, 5), 0);
		assert_eq!(alpha(&b, 12, 5), 255);
	}

	#[test]
	fn a_long_stroke_covers_the_segment() {
		let line = Stroke {
			points: vec![(2.0, 5.0), (18.0, 5.0)],
			radius: 1.5,
			feather: 0.0,
			erase: false,
		};
		let b = render_brush(&brush(false, vec![line]), 1.0).unwrap();
		assert!((2..18).all(|x| alpha(&b, x, 5) == 255));
		assert_eq!(alpha(&b, 10, 1), 0);
	}

	#[test]
	fn the_scale_enlarges_the_plane() {
		let b = render_brush(&brush(false, vec![dot(10.0, 5.0, 3.0, 0.0, false)]), 2.0).unwrap();
		assert_eq!((b.width, b.height), (40, 20));
		assert_eq!(alpha(&b, 20, 10), 255);
	}

	#[test]
	fn a_bad_brush_is_refused() {
		assert!(render_brush(&brush(true, vec![]), 1.0).is_err());
		assert!(render_brush(&brush(true, vec![dot(1.0, 1.0, 0.0, 0.0, false)]), 1.0).is_err());
		assert!(render_brush(&brush(true, vec![dot(1.0, 1.0, 1.0, 0.0, false)]), 9.0).is_err());
	}

	#[test]
	fn the_bytes_do_not_depend_on_the_run() {
		let st = vec![Stroke {
			points: vec![(1.0, 1.0), (15.5, 7.25), (3.0, 9.0)],
			radius: 2.5,
			feather: 1.0,
			erase: false,
		}];
		let a = render_brush(&brush(false, st.clone()), 1.5).unwrap();
		let b = render_brush(&brush(false, st), 1.5).unwrap();
		assert_eq!(a, b);
	}
}
