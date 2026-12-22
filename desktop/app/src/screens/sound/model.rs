//! The sound document as the core describes it, the measures of its mix and the pure helpers of the drawing.
//! Positions are samples at the rate of the document. Changes are server commands.

use std::collections::{BTreeMap, HashMap};

use serde::Deserialize;

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Clip {
	pub id: String,
	pub asset: String,
	pub start: i64,
	pub source_in: i64,
	pub length: i64,
	pub gain_db: f64,
	pub fade_in: i64,
	pub fade_out: i64,
	pub reverse: bool,
	/// Thousandths: 1000 is the speed of the file.
	pub speed: i64,
}

impl Clip {
	pub fn end(&self) -> i64 {
		self.start + self.length
	}
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Fx {
	pub id: String,
	pub kind: String,
	pub enabled: bool,
	/// Only the values that differ from their default.
	pub params: HashMap<String, f64>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Track {
	pub id: String,
	pub name: String,
	pub kind: String,
	pub order: i64,
	pub gain_db: f64,
	pub pan: i64,
	pub mute: bool,
	pub solo: bool,
	pub locked: bool,
	pub fx: Vec<Fx>,
	pub clips: Vec<Clip>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Master {
	pub fx: Vec<Fx>,
	pub target_lufs: Option<f64>,
	pub ceiling_dbtp: f64,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Marker {
	pub id: String,
	pub at: i64,
	pub name: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct AssetRef {
	pub name: String,
	pub channels: u32,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Document {
	pub name: String,
	pub sample_rate: i64,
	pub tracks: Vec<Track>,
	pub master: Master,
	pub markers: Vec<Marker>,
	pub assets: BTreeMap<String, AssetRef>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Sound {
	pub revision: i64,
	pub document: Document,
}

impl Document {
	pub fn rate(&self) -> f64 {
		if self.sample_rate > 0 {
			self.sample_rate as f64
		} else {
			48_000.
		}
	}

	pub fn seconds(&self, samples: i64) -> f64 {
		samples as f64 / self.rate()
	}

	pub fn length(&self) -> i64 {
		self.tracks
			.iter()
			.flat_map(|track| &track.clips)
			.map(Clip::end)
			.max()
			.unwrap_or(0)
	}

	pub fn clip(&self, id: &str) -> Option<(&Track, &Clip)> {
		self.tracks
			.iter()
			.find_map(|track| track.clips.iter().find(|clip| clip.id == id).map(|clip| (track, clip)))
	}

	pub fn track(&self, id: &str) -> Option<&Track> {
		self.tracks.iter().find(|track| track.id == id)
	}

	/// The effects of a track, or of the master for `None`.
	pub fn chain(&self, track: Option<&str>) -> &[Fx] {
		match track {
			Some(id) => self.track(id).map_or(&[], |track| &track.fx),
			None => &self.master.fx,
		}
	}

	/// The clip a split at `at` cuts: the selected one, else the first under the position.
	pub fn split_target(&self, selected: Option<&str>, at: i64) -> Option<&Clip> {
		let inside = |clip: &&Clip| clip.start < at && at < clip.end();

		if let Some((_, clip)) = selected.and_then(|id| self.clip(id)) {
			return Some(clip).filter(inside);
		}

		self.tracks.iter().flat_map(|track| &track.clips).find(inside)
	}
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Loudness {
	pub integrated_lufs: Option<f64>,
	pub true_peak_dbtp: Option<f64>,
	pub noise_floor_dbfs: f64,
	pub lra: f64,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Point {
	pub short_term: Option<f64>,
	/// Decibels of 64 bands, low to high.
	pub spectrum: Vec<f64>,
}

/// One point every 100 ms.
#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Measure {
	pub loudness: Loudness,
	pub series: Vec<Point>,
}

impl Measure {
	pub fn at(&self, seconds: f64) -> Option<&Point> {
		let index = (seconds.max(0.) * 10.) as usize;

		self.series.get(index).or(self.series.last())
	}
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Peaks {
	pub min: Vec<i32>,
	pub max: Vec<i32>,
}

impl Peaks {
	/// The bars of a waveform, each the height 0 to 1 of the loudest of its share of the buckets.
	pub fn bars(&self, count: usize) -> Vec<f32> {
		let length = self.min.len().min(self.max.len());

		if length == 0 || count == 0 {
			return Vec::new();
		}

		(0..count)
			.map(|bar| {
				let from = bar * length / count;
				let until = ((bar + 1) * length / count).max(from + 1).min(length);
				let loudest = self
					.min
					.iter()
					.zip(&self.max)
					.skip(from)
					.take(until - from)
					.map(|(low, high)| low.abs().max(high.abs()))
					.max()
					.unwrap_or(0);

				(loudest as f32 / 127.).min(1.)
			})
			.collect()
	}
}

/// `-14.1 LUFS`, or a dash when the mix is too short or silent to measure.
pub fn decibels(value: Option<f64>, unit: &str) -> String {
	value.map_or_else(|| format!("— {unit}"), |value| format!("{value:.1} {unit}"))
}

#[cfg(test)]
mod tests {
	use super::*;

	fn document() -> Document {
		let clip = |id: &str, start, length| Clip {
			id: id.to_owned(),
			start,
			length,
			..Clip::default()
		};

		Document {
			sample_rate: 48_000,
			tracks: vec![
				Track {
					id: "a".to_owned(),
					clips: vec![clip("one", 0, 48_000)],
					..Track::default()
				},
				Track {
					id: "b".to_owned(),
					clips: vec![clip("two", 24_000, 96_000)],
					..Track::default()
				},
			],
			..Document::default()
		}
	}

	#[test]
	fn measures_the_mix_and_finds_clips() {
		let document = document();

		assert_eq!(document.length(), 120_000);
		assert!((document.seconds(120_000) - 2.5).abs() < 1e-9);
		assert_eq!(document.split_target(None, 30_000).map(|c| c.id.as_str()), Some("one"));
		assert_eq!(
			document.split_target(Some("two"), 30_000).map(|c| c.id.as_str()),
			Some("two")
		);
		assert_eq!(document.split_target(Some("one"), 90_000).map(|c| c.id.as_str()), None);
	}

	#[test]
	fn makes_bars_from_peaks() {
		let peaks = Peaks {
			min: vec![-127, 0, -10, -20],
			max: vec![10, 0, 64, 5],
		};

		assert_eq!(peaks.bars(2), [1., 64. / 127.]);
		assert_eq!(peaks.bars(0), Vec::<f32>::new());
		assert_eq!(Peaks::default().bars(4), Vec::<f32>::new());
	}

	#[test]
	fn reads_the_series_at_a_time() {
		let measure = Measure {
			series: vec![
				Point::default(),
				Point {
					short_term: Some(-10.),
					..Point::default()
				},
			],
			..Measure::default()
		};

		assert_eq!(measure.at(0.15).and_then(|p| p.short_term), Some(-10.));
		assert_eq!(measure.at(99.).and_then(|p| p.short_term), Some(-10.));
		assert_eq!(decibels(None, "LUFS"), "— LUFS");
		assert_eq!(decibels(Some(-14.04), "LUFS"), "-14.0 LUFS");
	}
}
