//! Shapes: the port of `renderShape` and `shapeGeometry` of `engine/raster/draw.go`.

use crate::math::mul;

use crate::canvas::{Canvas, Painter};
use crate::geom::{Point, Polyline, ellipse, rounded_rect, stroke_shapes};
use crate::gradient::{Gradient, GradientPaint};
use crate::vector::{VectorKind, VectorParams, outline};
use crate::{Bitmap, Colour, InvalidSpec};

/// The kind of a shape (`plan.ShapeSpec.Shape`, SDD-001 section 3.6).
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum ShapeKind {
	Rect,
	RoundedRect,
	Ellipse,
	/// A shape of an image document (SDD-021 section 3.3).
	Vector(VectorKind),
}

/// A shape with the colours parsed (`raster.shape`).
#[derive(Clone, Debug)]
pub struct Shape {
	pub kind: ShapeKind,
	pub width: f64,
	pub height: f64,
	pub radius: f64,
	pub fill: Colour,
	pub stroke_color: Colour,
	pub stroke_width: f64,
	/// The members of a vector shape: sides, inner ratio in thousandths, thickness of a line in pixels.
	pub sides: u32,
	pub inner: u32,
	pub thickness: f64,
	/// A gradient in place of the flat fill.
	pub gradient: Option<Gradient>,
}

impl Shape {
	/// Refuses the members of a shape the rasterizer cannot draw: the sides, the inner ratio and the
	/// thickness of a vector shape outside the ranges of SDD-021 section 3.3, and a gradient that is not one.
	pub fn validate(&self) -> Result<(), InvalidSpec> {
		let bad = |m: String| Err(InvalidSpec(m));
		if let ShapeKind::Vector(k) = self.kind {
			if matches!(k, VectorKind::Polygon | VectorKind::Star)
				&& !(3..=12).contains(&self.sides)
			{
				return bad(format!("{} sides", self.sides));
			}
			if matches!(k, VectorKind::Star | VectorKind::Arrow)
				&& !(100..=900).contains(&self.inner)
			{
				return bad(format!("inner ratio {}", self.inner));
			}
			if k == VectorKind::Line && !(self.thickness >= 0.0 && self.thickness <= 4096.0) {
				return bad(format!("thickness {}", self.thickness));
			}
		}
		if let Some(g) = &self.gradient {
			g.validate()?;
		}
		Ok(())
	}
}

/// The canvas of a shape and the box of the shape in it, in pixels.
#[derive(Clone, Copy, Debug)]
pub struct ShapeBox {
	pub cw: usize,
	pub ch: usize,
	pub x: f64,
	pub y: f64,
	pub w: f64,
	pub h: f64,
}

/// Sizes the canvas of a shape: the shape plus half its stroke on every side, with the shape centred.
pub fn shape_geometry(sh: &Shape, s: f64) -> ShapeBox {
	let (w, h) = (mul(sh.width, s), mul(sh.height, s));
	// A line is as thick as it says, even in a box that is thinner, and has no outline.
	let (h, half) = if sh.kind == ShapeKind::Vector(VectorKind::Line) {
		(h.max(mul(sh.thickness, s)), 0.0)
	} else {
		(h, mul(sh.stroke_width, s) / 2.0)
	};
	let (cw, ch) = (
		(w + 2.0 * half).ceil() as usize,
		(h + 2.0 * half).ceil() as usize,
	);
	ShapeBox {
		cw,
		ch,
		x: (cw as f64 - w) / 2.0,
		y: (ch as f64 - h) / 2.0,
		w,
		h,
	}
}

/// Draws a shape at the pixel scale `s`. The caller refuses a pixel scale outside `(0, 8]` and a
/// non-positive size, as `validate` does in Go.
pub fn render_shape(sh: &Shape, s: f64) -> Result<Bitmap, InvalidSpec> {
	sh.validate()?;
	let g = shape_geometry(sh, s);
	let mut cv = Canvas::new(g.cw, g.ch)?;
	let shape_outline: Polyline = match sh.kind {
		ShapeKind::Rect => rounded_rect(g.x, g.y, g.w, g.h, 0.0),
		ShapeKind::RoundedRect => rounded_rect(g.x, g.y, g.w, g.h, mul(sh.radius, s)),
		ShapeKind::Ellipse => ellipse(g.x, g.y, g.w, g.h),
		ShapeKind::Vector(k) => outline(
			k,
			g.x,
			g.y,
			g.w,
			g.h,
			&VectorParams {
				sides: sh.sides,
				inner: sh.inner,
				thickness: mul(sh.thickness, s),
			},
		),
	};
	let mut pt = Painter::new(g.cw, g.ch);
	let origin = Point::default();
	let fill_mask = pt.fill(origin, &[&shape_outline.pts]);
	match &sh.gradient {
		Some(gr) => {
			cv.over_gradient(fill_mask, &GradientPaint::new(gr, g.x, g.y, g.w, g.h));
		}
		None => cv.over(fill_mask, sh.fill),
	}
	let strokes = stroke_shapes(
		std::slice::from_ref(&shape_outline),
		if matches!(sh.kind, ShapeKind::Vector(VectorKind::Line)) {
			0.0
		} else {
			mul(sh.stroke_width, s)
		},
	);
	if !strokes.is_empty() {
		let polys: Vec<&[Point]> = strokes.iter().map(Vec::as_slice).collect();
		cv.over(pt.fill(origin, &polys), sh.stroke_color);
	}
	Ok(finish(cv, s, (g.x, g.y, g.x + g.w, g.y + g.h)))
}

/// Builds the bitmap with its metrics at pixel scale 1. `block` is `(x0, y0, x1, y1)` in canvas
/// pixels.
pub(crate) fn finish(cv: Canvas, s: f64, block: (f64, f64, f64, f64)) -> Bitmap {
	Bitmap {
		natural_w: cv.w as f64 / s,
		natural_h: cv.h as f64 / s,
		center_dx: ((block.0 + block.2) / 2.0 - cv.w as f64 / 2.0) / s,
		center_dy: ((block.1 + block.3) / 2.0 - cv.h as f64 / 2.0) / s,
		width: cv.w,
		height: cv.h,
		pix: cv.pix,
		word_boxes: Vec::new(),
	}
}
