//! Linear and radial gradients (SDD-013 section 3.11.5): the colour of a pixel from its place in a box,
//! in whole-number arithmetic after one `f64` position, so every host draws the same bytes.

use crate::canvas::{Canvas, Mask};
use crate::math::{mul, sincos};
use crate::{Colour, InvalidSpec};

/// The most stops a gradient has.
pub const MAX_STOPS: usize = 8;

/// The kind of a gradient.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum GradientKind {
	Linear,
	Radial,
}

/// A gradient as the request carries it: the angle in degrees (linear only) and the stops, each an
/// offset in thousandths and a colour.
#[derive(Clone, Debug, PartialEq)]
pub struct Gradient {
	pub kind: GradientKind,
	pub angle: f64,
	pub stops: Vec<(u32, Colour)>,
}

impl Gradient {
	/// Refuses a gradient the rasterizer cannot draw.
	pub fn validate(&self) -> Result<(), InvalidSpec> {
		if self.stops.len() < 2 || self.stops.len() > MAX_STOPS {
			return Err(InvalidSpec(format!(
				"a gradient has {} stops; it needs 2 to {MAX_STOPS}",
				self.stops.len()
			)));
		}
		let mut prev = 0;
		for (offset, _) in &self.stops {
			if *offset > 1000 || *offset < prev {
				return Err(InvalidSpec(format!("gradient offset {offset}")));
			}
			prev = *offset;
		}
		if !self.angle.is_finite() {
			return Err(InvalidSpec("gradient angle".to_owned()));
		}
		Ok(())
	}
}

/// A gradient laid on a box of the canvas, ready to give the colour of a pixel.
#[derive(Clone, Debug)]
pub struct GradientPaint {
	g: Gradient,
	cx: f64,
	cy: f64,
	dx: f64,
	dy: f64,
	/// The length the linear parameter runs over (twice the half extent), or the radius of a radial one.
	span: f64,
}

impl GradientPaint {
	/// The gradient over the box `(x, y, w, h)` in canvas pixels.
	pub fn new(g: &Gradient, x: f64, y: f64, w: f64, h: f64) -> Self {
		let (cx, cy) = (x + w / 2.0, y + h / 2.0);
		let (sin, cos) = sincos(mul(g.angle, core::f64::consts::PI) / 180.0);
		let span = match g.kind {
			GradientKind::Linear => {
				let half = (mul(w, cos).abs() + mul(h, sin).abs()) / 2.0;
				2.0 * half
			}
			GradientKind::Radial => (mul(w / 2.0, w / 2.0) + mul(h / 2.0, h / 2.0)).sqrt(),
		};
		Self {
			g: g.clone(),
			cx,
			cy,
			dx: cos,
			dy: sin,
			span,
		}
	}

	/// The colour at the centre of the pixel `(px, py)`.
	pub fn at(&self, px: usize, py: usize) -> Colour {
		let (fx, fy) = (px as f64 + 0.5 - self.cx, py as f64 + 0.5 - self.cy);
		let t = if self.span <= 0.0 {
			0.0
		} else {
			match self.g.kind {
				GradientKind::Linear => (mul(fx, self.dx) + mul(fy, self.dy)) / self.span + 0.5,
				GradientKind::Radial => (mul(fx, fx) + mul(fy, fy)).sqrt() / self.span,
			}
		};
		self.colour_at(thousandths(t))
	}

	fn colour_at(&self, t: i64) -> Colour {
		let stops = &self.g.stops;
		let t = t as u32;
		let Some(a) = stops.iter().rposition(|(o, _)| *o <= t) else {
			return stops[0].1;
		};
		if a + 1 >= stops.len() {
			return stops[a].1;
		}
		let ((oa, ca), (ob, cb)) = (stops[a], stops[a + 1]);
		let u = ((t - oa) * 1000 + (ob - oa) / 2) / (ob - oa);
		let mix =
			|x: u8, y: u8| ((u32::from(x) * (1000 - u) + u32::from(y) * u + 500) / 1000) as u8;
		Colour {
			r: mix(ca.r, cb.r),
			g: mix(ca.g, cb.g),
			b: mix(ca.b, cb.b),
			a: mix(ca.a, cb.a),
		}
	}
}

/// `floor(t * 1000 + 0.5)` held to 0 to 1000; a value that is not a number is 0.
fn thousandths(t: f64) -> i64 {
	if t.is_nan() {
		return 0;
	}
	((mul(t, 1000.0) + 0.5).floor()).clamp(0.0, 1000.0) as i64
}

impl Canvas {
	/// Composites the gradient through the coverage mask onto the canvas, as [`Canvas::over`] does a colour.
	pub fn over_gradient(&mut self, m: &Mask, paint: &GradientPaint) {
		let w = self.w;
		for (i, &cov) in m.pix.iter().enumerate() {
			if cov == 0 {
				continue;
			}
			let col = paint.at(i % w, i / w);
			if col.a == 0 {
				continue;
			}
			let sa = (u32::from(cov) * u32::from(col.a) + 127) / 255;
			self.blend_pixel(i * 4, col, sa);
		}
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	fn c(r: u8, g: u8, b: u8) -> Colour {
		Colour { r, g, b, a: 255 }
	}

	fn two(kind: GradientKind, angle: f64) -> Gradient {
		Gradient {
			kind,
			angle,
			stops: vec![(0, c(0, 0, 0)), (1000, c(255, 255, 255))],
		}
	}

	#[test]
	fn a_linear_gradient_runs_across_the_box() {
		let p = GradientPaint::new(&two(GradientKind::Linear, 0.0), 0.0, 0.0, 100.0, 10.0);
		assert_eq!(p.at(0, 5).r, 1); // t = 0.005, T = 5
		assert_eq!(p.at(99, 5).r, 254);
		let mid = p.at(50, 5).r;
		assert!((126..=131).contains(&mid), "{mid}");
	}

	#[test]
	fn ninety_degrees_runs_from_the_top() {
		let p = GradientPaint::new(&two(GradientKind::Linear, 90.0), 0.0, 0.0, 10.0, 100.0);
		assert!(p.at(5, 0).r < 5 && p.at(5, 99).r > 250);
		assert_eq!(p.at(0, 50).r, p.at(9, 50).r);
	}

	#[test]
	fn a_radial_gradient_is_centred() {
		let p = GradientPaint::new(&two(GradientKind::Radial, 0.0), 0.0, 0.0, 100.0, 100.0);
		assert!(p.at(50, 50).r < 5);
		assert!(p.at(0, 0).r > 250);
	}

	#[test]
	fn stops_hold_the_colours_outside_and_mix_between() {
		let g = Gradient {
			kind: GradientKind::Linear,
			angle: 0.0,
			stops: vec![
				(200, c(255, 0, 0)),
				(200, c(0, 255, 0)),
				(800, c(0, 0, 255)),
			],
		};
		let p = GradientPaint::new(&g, 0.0, 0.0, 1000.0, 1.0);
		assert_eq!(p.at(0, 0), c(255, 0, 0)); // before the first stop
		assert_eq!(p.at(500, 0).g, 128); // halfway from green to blue: (255 * 500 + 500) / 1000
		assert_eq!(p.at(999, 0), c(0, 0, 255));
	}

	#[test]
	fn validation_refuses_a_bad_gradient() {
		let mut g = two(GradientKind::Linear, 0.0);
		assert!(g.validate().is_ok());
		g.stops.truncate(1);
		assert!(g.validate().is_err());
		let g = Gradient {
			kind: GradientKind::Radial,
			angle: 0.0,
			stops: vec![(600, c(0, 0, 0)), (100, c(1, 1, 1))],
		};
		assert!(g.validate().is_err());
	}
}
