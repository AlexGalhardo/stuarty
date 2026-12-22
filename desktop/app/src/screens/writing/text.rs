//! Markdown helpers of the editor: what a toolbar button changes and what is read aloud.

/// The byte where the line of `cursor` starts.
pub fn line_start(text: &str, cursor: usize) -> usize {
	text.get(..cursor)
		.and_then(|before| before.rfind('\n'))
		.map_or(0, |newline| newline + 1)
}

/// The script as a person reads it: no heading marks, no list or quote marks, no emphasis marks, no on-screen
/// text and no `VO:` label (the cues of SDD-019 section 4).
pub fn spoken(body: &str) -> String {
	let mut lines = Vec::new();
	let mut on_screen = false;

	for line in body.lines().map(str::trim) {
		if line.is_empty() {
			on_screen = false;
			lines.push(String::new());
			continue;
		}

		let upper = line.to_uppercase();

		if ["ON SCREEN:", "ON-SCREEN:", "TEXT:"]
			.iter()
			.any(|cue| upper.starts_with(cue))
		{
			on_screen = true;
		}

		if on_screen || line.starts_with('#') || line == "---" {
			continue;
		}

		let line = ["VO:", "NARRATION:"]
			.iter()
			.find(|cue| upper.starts_with(**cue))
			.and_then(|cue| line.get(cue.len()..))
			.unwrap_or(line);
		let line = line.trim_start_matches(['>', '-', ' ']).replace("**", "");

		lines.push(line);
	}

	lines.join("\n").trim().to_owned()
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn finds_the_start_of_a_line() {
		assert_eq!(line_start("one\ntwo", 5), 4);
		assert_eq!(line_start("one\ntwo", 3), 0);
		assert_eq!(line_start("", 0), 0);
		// A cursor inside a character must not panic.
		assert_eq!(line_start("é", 1), 0);
	}

	#[test]
	fn keeps_only_what_is_spoken() {
		let script = "# Title\n\nVO: **Hello** there.\n\nON SCREEN: Big words\nmore words\n\n- One tip.";

		assert_eq!(spoken(script), "Hello there.\n\n\nOne tip.");
	}
}
