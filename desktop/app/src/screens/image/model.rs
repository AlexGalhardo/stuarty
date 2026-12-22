//! The image document as the core describes it, and the pure helpers of the canvas. Changes are server commands.

use serde::Deserialize;

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Style {
	pub size: Option<f64>,
	pub color: Option<String>,
	pub font_family: Option<String>,
	pub font_weight: Option<i64>,
	pub align: Option<String>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Crop {
	pub x: i64,
	pub y: i64,
	pub w: i64,
	pub h: i64,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Adjust {
	pub brightness: i64,
	pub contrast: i64,
	pub saturation: i64,
	pub temperature: i64,
	pub tint: i64,
	pub hue: i64,
	pub exposure: i64,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Filter {
	pub kind: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Layer {
	pub id: String,
	pub kind: String,
	pub name: String,
	pub visible: bool,
	pub locked: bool,
	pub opacity: i64,
	pub x: i64,
	pub y: i64,
	pub w: i64,
	pub h: i64,
	pub rotation: i64,
	pub text: String,
	pub style: Option<Style>,
	pub shape: String,
	pub fill: String,
	pub stroke_color: String,
	pub stroke_width: i64,
	pub radius: i64,
	pub flip_x: bool,
	pub flip_y: bool,
	pub letter_spacing: i64,
	pub crop: Option<Crop>,
	pub adjust: Option<Adjust>,
	pub filters: Vec<Filter>,
	pub blend: String,
	pub children: Vec<Layer>,
}

impl Layer {
	pub fn title(&self) -> String {
		if !self.name.is_empty() {
			self.name.clone()
		} else if !self.text.is_empty() {
			self.text.clone()
		} else {
			self.kind.clone()
		}
	}

	fn contains(&self, x: f64, y: f64) -> bool {
		x >= self.x as f64 && y >= self.y as f64 && x < (self.x + self.w) as f64 && y < (self.y + self.h) as f64
	}
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Document {
	pub revision: i64,
	pub name: String,
	pub width: i64,
	pub height: i64,
	/// Bottom first, as the core keeps them.
	pub layers: Vec<Layer>,
}

/// A layer in the order of the layer list: top first, a group before its children.
pub struct Row<'a> {
	pub layer: &'a Layer,
	pub depth: usize,
	/// Position among its siblings, 0 at the bottom, and how many there are.
	pub index: usize,
	pub siblings: usize,
}

impl Document {
	pub fn rows(&self) -> Vec<Row<'_>> {
		fn walk<'a>(layers: &'a [Layer], depth: usize, rows: &mut Vec<Row<'a>>) {
			for (index, layer) in layers.iter().enumerate().rev() {
				rows.push(Row {
					layer,
					depth,
					index,
					siblings: layers.len(),
				});
				walk(&layer.children, depth + 1, rows);
			}
		}

		let mut rows = Vec::new();
		walk(&self.layers, 0, &mut rows);
		rows
	}

	pub fn find(&self, id: &str) -> Option<&Layer> {
		self.rows()
			.into_iter()
			.map(|row| row.layer)
			.find(|layer| layer.id == id)
	}

	/// The topmost layer a click on the canvas means: visible, unlocked, and not a group.
	pub fn layer_at(&self, x: f64, y: f64) -> Option<&Layer> {
		self.rows()
			.into_iter()
			.map(|row| row.layer)
			.find(|layer| layer.kind != "group" && layer.visible && !layer.locked && layer.contains(x, y))
	}
}

/// The box of a layer on the canvas, in its pixels.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Frame {
	pub x: f64,
	pub y: f64,
	pub w: f64,
	pub h: f64,
}

/// Which corner of the selection is held.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Corner {
	TopLeft,
	TopRight,
	BottomLeft,
	BottomRight,
}

impl Corner {
	pub const ALL: [Self; 4] = [Self::TopLeft, Self::TopRight, Self::BottomLeft, Self::BottomRight];

	pub fn of(self, frame: Frame) -> (f64, f64) {
		match self {
			Self::TopLeft => (frame.x, frame.y),
			Self::TopRight => (frame.x + frame.w, frame.y),
			Self::BottomLeft => (frame.x, frame.y + frame.h),
			Self::BottomRight => (frame.x + frame.w, frame.y + frame.h),
		}
	}

	/// The box after this corner moved by `(dx, dy)`; the opposite corner stays.
	pub fn resize(self, frame: Frame, dx: f64, dy: f64) -> Frame {
		let left = matches!(self, Self::TopLeft | Self::BottomLeft);
		let top = matches!(self, Self::TopLeft | Self::TopRight);
		let w = (frame.w + if left { -dx } else { dx }).max(1.);
		let h = (frame.h + if top { -dy } else { dy }).max(1.);

		Frame {
			x: if left { frame.x + frame.w - w } else { frame.x },
			y: if top { frame.y + frame.h - h } else { frame.y },
			w,
			h,
		}
	}
}

/// Pulls a dragged box to the edges and centre of the canvas. Returns the box and the guide lines it caught.
pub fn guide(frame: Frame, canvas: (f64, f64), reach: f64) -> (Frame, Option<f64>, Option<f64>) {
	fn axis(start: f64, size: f64, length: f64, reach: f64) -> Option<(f64, f64)> {
		[(0., 0.), (length / 2., size / 2.), (length, size)]
			.into_iter()
			.map(|(line, offset)| (line - offset, line))
			.filter(|(snapped, _)| (snapped - start).abs() <= reach)
			.min_by(|a, b| (a.0 - start).abs().total_cmp(&(b.0 - start).abs()))
	}

	let x = axis(frame.x, frame.w, canvas.0, reach);
	let y = axis(frame.y, frame.h, canvas.1, reach);

	(
		Frame {
			x: x.map_or(frame.x, |x| x.0),
			y: y.map_or(frame.y, |y| y.0),
			..frame
		},
		x.map(|x| x.1),
		y.map(|y| y.1),
	)
}

#[cfg(test)]
mod tests {
	use super::*;

	fn layer(id: &str, x: i64, w: i64) -> Layer {
		Layer {
			id: id.to_owned(),
			visible: true,
			x,
			w,
			h: 10,
			..Layer::default()
		}
	}

	fn document() -> Document {
		let group = Layer {
			kind: "group".to_owned(),
			children: vec![layer("child", 0, 5)],
			..layer("group", 0, 100)
		};

		Document {
			layers: vec![layer("bottom", 0, 100), group],
			..Document::default()
		}
	}

	#[test]
	fn lists_the_top_layer_first() {
		let document = document();
		let rows: Vec<(&str, usize)> = document
			.rows()
			.iter()
			.map(|row| (row.layer.id.as_str(), row.depth))
			.collect();

		assert_eq!(rows, [("group", 0), ("child", 1), ("bottom", 0)]);
	}

	#[test]
	fn picks_the_top_visible_layer_under_the_pointer() {
		let mut document = document();

		assert_eq!(document.layer_at(2., 2.).map(|l| l.id.as_str()), Some("child"));
		assert_eq!(document.layer_at(50., 2.).map(|l| l.id.as_str()), Some("bottom"));
		assert_eq!(document.layer_at(200., 2.).map(|l| l.id.as_str()), None);

		document.layers.iter_mut().for_each(|l| l.locked = true);
		assert_eq!(document.layer_at(50., 2.).map(|l| l.id.as_str()), None);
	}

	#[test]
	fn resizes_from_a_corner_keeping_the_opposite_one() {
		let frame = Frame {
			x: 10.,
			y: 10.,
			w: 20.,
			h: 20.,
		};

		assert_eq!(
			Corner::TopLeft.resize(frame, 5., -5.),
			Frame {
				x: 15.,
				y: 5.,
				w: 15.,
				h: 25.
			}
		);
		assert_eq!(
			Corner::BottomRight.resize(frame, -100., 0.),
			Frame {
				x: 10.,
				y: 10.,
				w: 1.,
				h: 20.
			}
		);
	}

	#[test]
	fn snaps_to_the_centre_of_the_canvas() {
		let frame = Frame {
			x: 43.,
			y: 30.,
			w: 20.,
			h: 10.,
		};
		let (snapped, x, y) = guide(frame, (100., 100.), 4.);

		assert_eq!((snapped.x, snapped.y), (40., 30.));
		assert_eq!((x, y), (Some(50.), None));
	}
}
