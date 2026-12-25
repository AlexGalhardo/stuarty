//! Local sanitized diagnostics and user-controlled GitHub issue reporting (ADR-0032 compliant).
//!
//! Nothing is ever sent automatically. Panics and unexpected server/transport failures are sanitized and written
//! locally to `diagnostics.jsonl` inside the workspace folder. From Settings -> Diagnostics & Reports, the user
//! can copy the sanitized report, open a prefilled GitHub issue in their browser, or explicitly file a
//! fingerprinted issue via `gh` CLI for agents to pick up and resolve.

use std::cell::Cell;
use std::fs;
use std::io;
use std::path::{Path, PathBuf};
use std::process::Command;
use std::sync::{Mutex, PoisonError};
use std::time::{SystemTime, UNIX_EPOCH};

use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};

/// Maximum entries retained in `diagnostics.jsonl` (oldest dropped).
pub const MAX_ENTRIES: usize = 100;
/// Maximum bytes in the issue body before truncation.
pub const MAX_ISSUE_BODY: usize = 6_000;
/// GitHub answers 414 URI Too Long above ~8 KB.
pub const MAX_URL_BYTES: usize = 8_000;
pub const REPOSITORY: &str = "AlexGalhardo/stuarty";
pub const ISSUE_LABELS: &str = "diagnostic,auto-report";

const LOG_FILE: &str = "diagnostics.jsonl";
const MAX_MESSAGE_CHARS: usize = 600;
const APP_NAME: &str = "stuarty-desktop";
const TOKEN_PREFIXES: [&str; 6] = ["github_pat_", "ghp_", "gho_", "ghu_", "ghs_", "ghr_"];
const SECRET_KEYS: [&str; 6] = ["token=", "password=", "secret=", "key=", "sig=", "auth="];

static WRITING: Mutex<()> = Mutex::new(());

thread_local! {
	static RECORDING: Cell<bool> = const { Cell::new(false) };
}

struct RecordingGuard;

impl Drop for RecordingGuard {
	fn drop(&mut self) {
		RECORDING.set(false);
	}
}

/// One locally recorded, already sanitized failure.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Entry {
	pub at: String,
	pub operation: String,
	pub message: String,
	#[serde(default)]
	pub fingerprint: String,
}

/// Resolves the active Stuarty workspace directory (`STUARTY_HOME` or `~/.stuarty`).
#[must_use]
pub fn workspace_dir() -> Option<PathBuf> {
	if let Some(path) = std::env::var_os("STUARTY_HOME").filter(|v| !v.is_empty()) {
		return Some(PathBuf::from(path));
	}

	std::env::var_os(if cfg!(windows) { "USERPROFILE" } else { "HOME" })
		.map(|home| PathBuf::from(home).join(".stuarty"))
}

/// Records a sanitized entry in the active workspace's `diagnostics.jsonl`. Never fails or panics.
pub fn record(operation: &str, message: &str) {
	if let Some(dir) = workspace_dir() {
		record_in(&dir, operation, message);
	}
}

/// Records a sanitized entry in `data_dir/diagnostics.jsonl`. Never fails or panics.
pub fn record_in(data_dir: &Path, operation: &str, message: &str) {
	if RECORDING.replace(true) {
		return;
	}
	let _guard = RecordingGuard;
	let _lock = WRITING.lock().unwrap_or_else(PoisonError::into_inner);

	let op = clean(data_dir, operation);
	let msg = clean(data_dir, message);
	if msg.trim().is_empty() {
		return;
	}
	let fp = fingerprint(&op, &msg);
	let entry = Entry {
		at: utc_timestamp(),
		operation: op,
		message: msg,
		fingerprint: fp,
	};

	let mut all = entries_in(data_dir);
	all.retain(|old| old.operation != entry.operation || old.message != entry.message);
	all.push(entry);
	let start = all.len().saturating_sub(MAX_ENTRIES);
	let _ = write_entries(data_dir, &all[start..]);
}

/// Reads recorded entries from the active workspace (oldest first).
#[must_use]
pub fn entries() -> Vec<Entry> {
	workspace_dir().map_or_else(Vec::new, |dir| entries_in(&dir))
}

/// Reads recorded entries from `data_dir` (oldest first).
#[must_use]
pub fn entries_in(data_dir: &Path) -> Vec<Entry> {
	let Ok(raw) = fs::read_to_string(data_dir.join(LOG_FILE)) else {
		return Vec::new();
	};

	raw.lines()
		.filter_map(|line| serde_json::from_str::<Entry>(line).ok())
		.map(|mut entry| {
			if entry.fingerprint.is_empty() {
				entry.fingerprint = fingerprint(&entry.operation, &entry.message);
			}
			entry
		})
		.collect()
}

/// Removes `diagnostics.jsonl` from the active workspace.
///
/// # Errors
/// Returns an error if the file exists and cannot be deleted.
pub fn clear() -> io::Result<()> {
	match workspace_dir() {
		Some(dir) => clear_in(&dir),
		None => Ok(()),
	}
}

/// Removes `diagnostics.jsonl` from `data_dir`.
///
/// # Errors
/// Returns an error if the file exists and cannot be deleted.
pub fn clear_in(data_dir: &Path) -> io::Result<()> {
	match fs::remove_file(data_dir.join(LOG_FILE)) {
		Err(error) if error.kind() != io::ErrorKind::NotFound => Err(error),
		_ => Ok(()),
	}
}

/// Installs a panic hook that logs sanitized panic locations to `diagnostics.jsonl`, then chains the previous hook.
pub fn install_panic_hook() {
	let previous = std::panic::take_hook();
	std::panic::set_hook(Box::new(move |info| {
		let message = info
			.payload()
			.downcast_ref::<&str>()
			.copied()
			.or_else(|| info.payload().downcast_ref::<String>().map(String::as_str))
			.unwrap_or("panic");
		let location = info
			.location()
			.map_or_else(String::new, |at| format!(" ({}:{})", at.file(), at.line()));
		record("unexpected panic", &format!("{}{location}", without_quoted(message)));
		previous(info);
	}));
}

/// Stable 16-hex fingerprint over `desktop|operation|masked_first_line` so recurring bugs map to one issue.
#[must_use]
pub fn fingerprint(operation: &str, message: &str) -> String {
	let first = message.lines().next().unwrap_or("").trim();
	let seed = format!("{APP_NAME}|{operation}|{}", mask_variables(first));
	let digest = Sha256::digest(seed.as_bytes());
	let mut out = String::with_capacity(16);
	for byte in &digest[..8] {
		out.push_str(&format!("{byte:02x}"));
	}
	out
}

/// Removes personal data from `message`: home paths, emails, tokens, secrets, query strings, IPs and long numbers.
#[must_use]
pub fn sanitize(message: &str, home: &str) -> String {
	let mut text = message.to_owned();
	if home.len() > 3 {
		text = text.replace(home, "<home>");
		text = text.replace(&home.replace('\\', "/"), "<home>");
	}
	let mut out = Vec::new();
	let mut secret_next = false;

	for word in text.split_whitespace() {
		let is_bearer = word.eq_ignore_ascii_case("bearer");
		let cleaned = if secret_next {
			"<secret>".to_owned()
		} else {
			sanitize_word(word)
		};
		secret_next = is_bearer;
		out.push(cleaned);
	}

	out.join(" ")
}

/// Builds a sanitized, agent-ready Markdown report from `entries`.
#[must_use]
pub fn report(entries: &[Entry]) -> String {
	let fp = entries
		.last()
		.map(|e| e.fingerprint.as_str())
		.filter(|s| !s.is_empty())
		.unwrap_or("manual");
	let version = env!("CARGO_PKG_VERSION");
	let platform = format!("{} {}", std::env::consts::OS, std::env::consts::ARCH);

	let mut out = format!(
		"<!-- stuarty-fp:{fp} -->\n## Stuarty Diagnostic Report\n\n- **App:** `{APP_NAME}`\n- **Version:** `{version}`\n- **Platform:** `{platform}`\n\n### Recorded problems ({})\n\n",
		entries.len()
	);

	if entries.is_empty() {
		out.push_str("No problems recorded yet. Describe what happened above this line.\n");
	} else {
		for entry in entries {
			out.push_str(&format!(
				"- `{}` **{}** (`fp:{}`): {}\n",
				entry.at, entry.operation, entry.fingerprint, entry.message
			));
		}
	}

	out.push_str(
		"\n## Task for the agent fixing this\n\n1. Reproduce using the operation and sanitized diagnostics above.\n2. Fix the root cause in Go (`core/`, `service/`, `web/`) or Rust (`desktop/app/`, `capture/`, `renderer/`).\n3. Add a regression test and reference this issue in the commit.\n",
	);
	out
}

/// Prefilled GitHub "new issue" URL, dropping oldest entries until the URL stays under [`MAX_URL_BYTES`].
#[must_use]
pub fn issue_url(entries: &[Entry]) -> String {
	let title = entries.last().map_or_else(
		|| format!("[{APP_NAME}] Diagnostic report"),
		|last| {
			let summary: String = last.message.chars().take(72).collect();
			format!("[auto][desktop][{}] {summary}", last.operation)
		},
	);

	for skip in 0..=entries.len() {
		let md = report(&entries[skip..]);
		if md.len() > MAX_ISSUE_BODY {
			continue;
		}
		let body = format!(
			"<!-- Review this report before submitting: this issue is public. -->\n\n### What happened?\n\n\n{md}"
		);
		let url = format!(
			"https://github.com/{REPOSITORY}/issues/new?labels={}&title={}&body={}",
			percent_encode(ISSUE_LABELS),
			percent_encode(&title),
			percent_encode(&body),
		);
		if url.len() <= MAX_URL_BYTES {
			return url;
		}
	}

	format!(
		"https://github.com/{REPOSITORY}/issues/new?labels={}&title={}",
		percent_encode(ISSUE_LABELS),
		percent_encode(&title),
	)
}

/// Explicitly files (or comments on an existing fingerprinted) GitHub issue via `gh` CLI.
///
/// Never called automatically; invoked only when the user clicks "File via gh CLI".
///
/// # Errors
/// Returns a user-readable error string if `gh` is missing, unauthenticated, or returns an error.
pub fn file_via_gh(entries: &[Entry]) -> Result<String, String> {
	if entries.is_empty() {
		return Err("No diagnostic entries to file.".to_owned());
	}

	let Some(last) = entries.last() else {
		return Err("No diagnostic entries to file.".to_owned());
	};
	let marker = format!("stuarty-fp:{}", last.fingerprint);
	let body = report(entries);
	let summary: String = last.message.chars().take(72).collect();
	let title = format!("[auto][desktop][{}] {summary}", last.operation);

	// Deduplicate against open issues with the same fingerprint.
	let search = Command::new("gh")
		.args([
			"issue",
			"list",
			"--repo",
			REPOSITORY,
			"--state",
			"open",
			"--search",
			&format!("\"{marker}\" in:body"),
			"--json",
			"number,url",
			"--limit",
			"1",
		])
		.output()
		.map_err(|e| format!("Could not run `gh` CLI: {e}"))?;

	if search.status.success()
		&& let Ok(list) = serde_json::from_slice::<Vec<serde_json::Value>>(&search.stdout)
		&& let Some(first) = list.first()
		&& let Some(number) = first.get("number").and_then(serde_json::Value::as_u64)
	{
		let url = first
			.get("url")
			.and_then(serde_json::Value::as_str)
			.unwrap_or_default()
			.to_owned();
		let comment = Command::new("gh")
			.args([
				"issue",
				"comment",
				&number.to_string(),
				"--repo",
				REPOSITORY,
				"--body",
				&format!("Occurred again on `v{}`:\n\n{body}", env!("CARGO_PKG_VERSION")),
			])
			.output()
			.map_err(|e| format!("Could not comment via `gh`: {e}"))?;
		if comment.status.success() {
			return Ok(format!("Updated existing issue #{number}: {url}"));
		}
		return Err(String::from_utf8_lossy(&comment.stderr).trim().to_owned());
	}

	let create = Command::new("gh")
		.args([
			"issue",
			"create",
			"--repo",
			REPOSITORY,
			"--title",
			&title,
			"--body",
			&body,
			"--label",
			"diagnostic",
			"--label",
			"auto-report",
		])
		.output()
		.map_err(|e| format!("Could not create issue via `gh`: {e}"))?;

	if create.status.success() {
		let created_url = String::from_utf8_lossy(&create.stdout).trim().to_owned();
		Ok(format!("Filed issue: {created_url}"))
	} else {
		// Retry without custom labels if labels don't exist yet on the repo.
		let fallback = Command::new("gh")
			.args([
				"issue", "create", "--repo", REPOSITORY, "--title", &title, "--body", &body,
			])
			.output()
			.map_err(|e| format!("Could not create issue via `gh`: {e}"))?;
		if fallback.status.success() {
			let created_url = String::from_utf8_lossy(&fallback.stdout).trim().to_owned();
			Ok(format!("Filed issue: {created_url}"))
		} else {
			Err(String::from_utf8_lossy(&fallback.stderr).trim().to_owned())
		}
	}
}

fn clean(data_dir: &Path, text: &str) -> String {
	let home = std::env::var("USERPROFILE")
		.or_else(|_| std::env::var("HOME"))
		.unwrap_or_default();
	let mut text = text.to_owned();
	let dir = data_dir.display().to_string();
	if dir.len() > 3 {
		text = text.replace(&dir, "<workspace>");
		text = text.replace(&dir.replace('\\', "/"), "<workspace>");
	}
	sanitize(&text, &home).chars().take(MAX_MESSAGE_CHARS).collect()
}

fn sanitize_word(word: &str) -> String {
	if word.len() > 20 && word.starts_with("eyJ") {
		return "<secret>".to_owned();
	}
	if TOKEN_PREFIXES.iter().any(|prefix| word.contains(prefix)) {
		return "<secret>".to_owned();
	}
	if let Some(at) = word.find('@')
		&& at > 0
		&& word[at..].contains('.')
	{
		return "<email>".to_owned();
	}
	let lower = word.to_ascii_lowercase();
	if let Some(end) = SECRET_KEYS
		.iter()
		.filter_map(|key| lower.find(key).map(|idx| idx + key.len()))
		.min()
	{
		return format!("{}<secret>", &word[..end]);
	}
	let word = word
		.split_once('?')
		.map_or(word, |(path, rest)| if rest.contains('=') { path } else { word });

	let mut out = String::new();
	let mut chunk = String::new();
	let flush = |chunk: &mut String, out: &mut String| {
		if !chunk.is_empty() {
			out.push_str(&redact_chunk(chunk));
			chunk.clear();
		}
	};
	for c in word.chars() {
		if c.is_ascii_alphanumeric() || c == '_' {
			chunk.push(c);
		} else {
			flush(&mut chunk, &mut out);
			out.push(c);
		}
	}
	flush(&mut chunk, &mut out);
	out
}

fn redact_chunk(chunk: &str) -> String {
	let digits = chunk.chars().filter(char::is_ascii_digit).count();
	let letters = chunk.chars().filter(char::is_ascii_alphabetic).count();
	if chunk.len() >= 20 && digits >= 4 && letters >= 4 {
		return "<secret>".to_owned();
	}
	if digits >= 4 && letters == 0 {
		return "<number>".to_owned();
	}
	chunk.to_owned()
}

fn mask_variables(line: &str) -> String {
	let mut out = String::with_capacity(line.len());
	for c in line.to_ascii_lowercase().chars() {
		if c.is_ascii_digit() {
			if !out.ends_with('#') {
				out.push('#');
			}
		} else {
			out.push(c);
		}
	}
	out
}

fn without_quoted(message: &str) -> String {
	let mut out = String::new();
	let mut closing = None;
	for c in message.chars() {
		match closing {
			Some(end) if c == end => {
				closing = None;
				out.push(c);
			}
			Some(_) => {}
			None => {
				out.push(c);
				if matches!(c, '`' | '"') {
					closing = Some(c);
					out.push('…');
				}
			}
		}
	}
	out
}

fn write_entries(data_dir: &Path, entries: &[Entry]) -> io::Result<()> {
	fs::create_dir_all(data_dir)?;
	let mut buf = String::new();
	for entry in entries {
		if let Ok(line) = serde_json::to_string(entry) {
			buf.push_str(&line);
			buf.push('\n');
		}
	}
	let path = data_dir.join(LOG_FILE);
	let tmp = path.with_extension("jsonl.tmp");
	fs::write(&tmp, buf)?;
	fs::rename(&tmp, path)
}

fn percent_encode(text: &str) -> String {
	text.bytes()
		.map(|b| {
			if b.is_ascii_alphanumeric() || b"-._~".contains(&b) {
				char::from(b).to_string()
			} else {
				format!("%{b:02X}")
			}
		})
		.collect()
}

fn utc_timestamp() -> String {
	let secs = SystemTime::now().duration_since(UNIX_EPOCH).map_or(0, |d| d.as_secs());
	let days = secs / 86_400;
	let rem = secs % 86_400;
	let hour = rem / 3_600;
	let min = (rem % 3_600) / 60;
	let sec = rem % 60;
	let (year, month, day) = civil_from_days(days as i64);
	format!("{year:04}-{month:02}-{day:02} {hour:02}:{min:02}:{sec:02}Z")
}

/// Howard Hinnant's civil-from-days algorithm (UTC calendar date without external crates).
fn civil_from_days(days_since_epoch: i64) -> (i64, u32, u32) {
	let z = days_since_epoch + 719_468;
	let era = z.div_euclid(146_097);
	let doe = (z - era * 146_097) as u64;
	let yoe = (doe - doe / 1_460 + doe / 36_524 - doe / 146_096) / 365;
	let y = yoe as i64 + era * 400;
	let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
	let mp = (5 * doy + 2) / 153;
	let d = doy - (153 * mp + 2) / 5 + 1;
	let m = if mp < 10 { mp + 3 } else { mp - 9 };
	let year = y + i64::from(m <= 2);
	(year, m as u32, d as u32)
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn strips_personal_data_and_secrets() {
		let clean = sanitize(
			"open C:\\Users\\Maria\\stuarty\\db.sqlite failed for maria@example.com Bearer abc.def token=xyz ghp_1234567890abcdef1234567890",
			"C:\\Users\\Maria",
		);
		assert!(clean.contains("<home>"));
		assert!(clean.contains("<email>"));
		assert!(clean.contains("Bearer <secret>"));
		assert!(clean.contains("token=<secret>"));
		assert!(!clean.contains("Maria"));
		assert!(!clean.contains("ghp_"));
	}

	#[test]
	fn records_dedups_and_bounds_issue_url() {
		let dir = std::env::temp_dir().join(format!("stuarty-diag-test-{}", std::process::id()));
		let _ = fs::remove_dir_all(&dir);
		for i in 0..40 {
			record_in(&dir, "api/export", &format!("failure-{i} {}", "x".repeat(120)));
		}
		record_in(&dir, "api/export", &format!("failure-10 {}", "x".repeat(120)));
		let list = entries_in(&dir);
		assert_eq!(list.len(), 40);
		assert!(list.last().is_some_and(|e| e.message.starts_with("failure-10")));

		let url = issue_url(&list);
		assert!(url.len() <= MAX_URL_BYTES);
		assert!(url.starts_with("https://github.com/AlexGalhardo/stuarty/issues/new?"));
		assert!(url.contains("failure-10"));

		let _ = clear_in(&dir);
		assert!(entries_in(&dir).is_empty());
		let _ = fs::remove_dir_all(&dir);
	}

	#[test]
	fn quotes_are_stripped_from_panic_messages() {
		assert_eq!(
			without_quoted("index error on `My Secret Project` and \"token123\""),
			"index error on `…` and \"…\""
		);
	}
}
