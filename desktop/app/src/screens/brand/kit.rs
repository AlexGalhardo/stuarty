//! The brand kit as the server keeps it (SDD-005 section 5.11). Saving replaces the whole kit, so every change is
//! made on a copy of what was read.

use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, PartialEq, Deserialize, Serialize)]
pub struct FontFile {
	pub weight: u16,
	pub hash: String,
}

#[derive(Debug, Clone, Default, PartialEq, Deserialize, Serialize)]
#[serde(default)]
pub struct Font {
	pub files: Vec<FontFile>,
}

#[derive(Debug, Clone, Default, PartialEq, Deserialize, Serialize)]
#[serde(default)]
pub struct Kit {
	#[serde(skip_serializing_if = "String::is_empty")]
	pub logo: String,
	// Always sent: an empty map is how the server is told to clear a member.
	pub colors: BTreeMap<String, String>,
	pub fonts: BTreeMap<String, Font>,
}

impl Kit {
	/// Adds the weight of a family, replacing the file that had that weight.
	pub fn add_font(&mut self, family: &str, file: FontFile) {
		let files = &mut self.fonts.entry(family.to_owned()).or_default().files;
		files.retain(|f| f.weight != file.weight);
		files.push(file);
		files.sort_by_key(|f| f.weight);
	}
}

/// The name of a colour token from what a person types: `Primary Indigo` is `primary_indigo`.
pub fn token(label: &str) -> String {
	let mut name = String::new();

	for c in label.trim().chars() {
		if c.is_ascii_alphanumeric() {
			name.push(c.to_ascii_lowercase());
		} else if !name.ends_with('_') && !name.is_empty() {
			name.push('_');
		}
	}

	name.trim_end_matches('_').chars().take(40).collect()
}

/// `primary_indigo` as a heading.
pub fn title(token: &str) -> String {
	token
		.split('_')
		.map(|word| {
			let mut chars = word.chars();

			match chars.next() {
				Some(first) => first.to_uppercase().chain(chars).collect::<String>(),
				None => String::new(),
			}
		})
		.collect::<Vec<_>>()
		.join(" ")
}

/// `0xRRGGBB` of a `#RRGGBB` or `#RRGGBBAA` colour.
pub fn rgb_of(hex: &str) -> Option<u32> {
	let digits = hex.strip_prefix('#')?;

	if !matches!(digits.len(), 6 | 8) {
		return None;
	}

	u32::from_str_radix(digits.get(..6)?, 16).ok()
}

/// Relative luminance of WCAG 2.2.
fn luminance(rgb: u32) -> f64 {
	let channel = |shift: u32| {
		let value = f64::from((rgb >> shift) & 0xFF) / 255.;

		if value <= 0.040_45 {
			value / 12.92
		} else {
			((value + 0.055) / 1.055).powf(2.4)
		}
	};

	0.2126 * channel(16) + 0.7152 * channel(8) + 0.0722 * channel(0)
}

pub fn contrast(a: u32, b: u32) -> f64 {
	let (a, b) = (luminance(a), luminance(b));

	(a.max(b) + 0.05) / (a.min(b) + 0.05)
}

pub const INK: u32 = 0x15161C;
pub const PAPER: u32 = 0xFFFFFF;

/// The better of dark and light text on `rgb`: its ratio, the WCAG level and whether that text is light.
pub fn readability(rgb: u32) -> (f64, &'static str, bool) {
	let (on_ink, on_paper) = (contrast(rgb, INK), contrast(rgb, PAPER));
	let light_text = on_paper >= on_ink;
	let ratio = on_ink.max(on_paper);
	let level = if ratio >= 7. {
		"AAA"
	} else if ratio >= 4.5 {
		"AA"
	} else if ratio >= 3. {
		"AA large"
	} else {
		"Low"
	};

	(ratio, level, light_text)
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn names_tokens_as_the_server_wants() {
		assert_eq!(token("  Primary Indigo! "), "primary_indigo");
		assert_eq!(token("--"), "");
		assert_eq!(title("primary_indigo"), "Primary Indigo");
	}

	#[test]
	fn measures_contrast_as_wcag_does() {
		assert!((contrast(0x000000, 0xFFFFFF) - 21.).abs() < 0.01);
		assert_eq!(rgb_of("#5B5DEA"), Some(0x5B5DEA));
		assert_eq!(rgb_of("#5B5DEA80"), Some(0x5B5DEA));
		assert_eq!(rgb_of("blue"), None);
		let (ratio, level, light_text) = readability(0x5B5DEA);
		assert!(ratio > 4.5 && ratio < 7.);
		assert_eq!((level, light_text), ("AA", true));
	}

	#[test]
	fn keeps_one_file_per_weight_and_sends_empty_members() -> Result<(), serde_json::Error> {
		let mut kit = Kit::default();
		let file = |weight, hash: &str| FontFile {
			weight,
			hash: hash.to_owned(),
		};
		kit.add_font("Brand Sans", file(700, "a"));
		kit.add_font("Brand Sans", file(400, "b"));
		kit.add_font("Brand Sans", file(700, "c"));

		let weights: Vec<_> = kit.fonts.values().flat_map(|f| &f.files).map(|f| f.weight).collect();
		assert_eq!(weights, [400, 700]);
		assert_eq!(serde_json::to_string(&Kit::default())?, r#"{"colors":{},"fonts":{}}"#);

		Ok(())
	}
}
