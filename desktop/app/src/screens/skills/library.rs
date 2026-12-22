//! What the server says about the library (SDD-015 and SDD-018): skills, prompts and memory notes.

use serde::Deserialize;

use crate::api::{ApiError, Client};
use crate::ui::Tone;

/// One row of any of the three lists.
#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Entry {
	pub name: String,
	pub description: String,
	pub origin: String,
	pub state: String,
	pub reviewed: bool,
	pub kept: bool,
	pub lint_errors: usize,
	pub lint_warnings: usize,
	pub tags: Vec<String>,
	pub updated_at: String,
	pub actor: String,
	pub actor_name: String,
	pub project_name: String,
	pub scope: String,
	pub warning: String,
	pub error: String,
}

impl Entry {
	/// The one thing to know about a skill at a glance.
	pub fn verdict(&self) -> (Tone, String) {
		if !self.error.is_empty() || self.lint_errors > 0 {
			(Tone::Danger, "Errors".to_owned())
		} else if !self.reviewed {
			(Tone::Warning, "Unread".to_owned())
		} else if self.lint_warnings > 0 {
			(Tone::Warning, format!("{} warning(s)", self.lint_warnings))
		} else {
			(Tone::Success, "OK".to_owned())
		}
	}

	pub fn matches(&self, query: &str) -> bool {
		let query = query.to_lowercase();

		query.is_empty()
			|| [&self.name, &self.description, &self.project_name]
				.into_iter()
				.chain(self.tags.iter())
				.any(|part| part.to_lowercase().contains(&query))
	}
}

#[derive(Deserialize)]
struct Listed {
	#[serde(default)]
	entries: Vec<Entry>,
}

/// `kind` is `skills`, `prompts` or `memory`. What no person has read yet is listed too, for the person to read it.
pub fn list(client: &Client, kind: &str) -> Result<Vec<Entry>, ApiError> {
	let query = if kind == "prompts" {
		""
	} else {
		"?include_unreviewed=true"
	};

	Ok(client.get::<Listed>(&format!("/library/{kind}{query}"))?.entries)
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Finding {
	pub severity: String,
	pub message: String,
	pub path: String,
	pub line: usize,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct SkillFile {
	pub path: String,
	pub bytes: usize,
	pub script: bool,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Skill {
	pub entry: Entry,
	pub body: String,
	pub allowed_tools: String,
	pub license: String,
	pub compatibility: String,
	pub source: String,
	pub content_hash: String,
	pub files: Vec<SkillFile>,
	pub findings: Vec<Finding>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Prompt {
	pub entry: Entry,
	pub body: String,
	pub variables: Vec<String>,
	pub defaults: std::collections::BTreeMap<String, String>,
}

/// The `{{name}}` placeholders of a text, in the order they first appear.
pub fn placeholders(body: &str) -> Vec<String> {
	let mut found: Vec<String> = Vec::new();

	for part in body.split("{{").skip(1) {
		let Some((name, _)) = part.split_once("}}") else {
			continue;
		};
		let name = name.trim();
		let plain = !name.is_empty() && name.chars().all(|c| c.is_alphanumeric() || c == '_' || c == '-');

		if plain && !found.iter().any(|seen| seen == name) {
			found.push(name.to_owned());
		}
	}

	found
}

/// Reads `variable=value` lines into the defaults of a prompt.
pub fn defaults(text: &str) -> Result<std::collections::BTreeMap<String, String>, String> {
	text.lines()
		.map(str::trim)
		.filter(|line| !line.is_empty())
		.map(|line| {
			line.split_once('=')
				.map(|(name, value)| (name.trim().to_owned(), value.trim().to_owned()))
				.filter(|(name, _)| !name.is_empty())
				.ok_or_else(|| format!("Write each default as name=value, not \"{line}\"."))
		})
		.collect()
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn finds_each_placeholder_once() {
		assert_eq!(
			placeholders("{{topic}} and {{ tone }} and {{topic}}, {{not closed"),
			["topic", "tone"]
		);
		assert_eq!(placeholders("{{a b}} {{}}"), Vec::<String>::new());
	}

	#[test]
	fn reads_defaults_line_by_line() {
		let read = defaults("tone=direct\n\n length = 30 s ");
		assert_eq!(
			read.map(|map| map.into_iter().collect::<Vec<_>>()),
			Ok(vec![
				("length".to_owned(), "30 s".to_owned()),
				("tone".to_owned(), "direct".to_owned())
			])
		);
		assert!(defaults("tone").is_err());
	}

	#[test]
	fn an_unread_entry_with_errors_says_errors_first() {
		let entry = Entry {
			lint_errors: 1,
			..Entry::default()
		};
		assert_eq!(entry.verdict().1, "Errors");
		assert_eq!(Entry::default().verdict().1, "Unread");
		assert!(
			Entry {
				tags: vec!["Reels".to_owned()],
				..Entry::default()
			}
			.matches("reel")
		);
	}
}
