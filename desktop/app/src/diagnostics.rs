//! Local sanitized diagnostics and user-controlled GitHub issue reporting (ADR-0032 compliant).
//!
//! Nothing is ever sent automatically. Panics and unexpected server/transport failures are sanitized and written
//! locally to `diagnostics.jsonl` inside the workspace folder. From Settings -> Diagnostics & Reports, the user
//! can copy the sanitized report, open a prefilled GitHub issue in their browser, or explicitly file a
//! fingerprinted issue via `gh` CLI for agents to pick up and resolve.

use std::cell::Cell;
use std::fs::{self, OpenOptions};
use std::io::{self, Write};
use std::path::{Path, PathBuf};
use std::process::Command;
use std::sync::atomic::{AtomicU64, Ordering};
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
const TOKEN_PREFIXES: [&str; 14] = [
	"github_pat_",
	"ghp_",
	"gho_",
	"ghu_",
	"ghs_",
	"ghr_",
	"vvl_",
	"vvk_",
	"sk-",
	"sk-ant-",
	"AIza",
	"r8_",
	"gsk_",
	"stuarty_session",
];
const SECRET_KEYS: [&str; 6] = ["token=", "password=", "secret=", "key=", "sig=", "auth="];
const SECRET_FIELDS: [&str; 6] = ["password", "token", "secret", "api_key", "authorization", "cookie"];

static WRITING: Mutex<()> = Mutex::new(());
static TMP_COUNTER: AtomicU64 = AtomicU64::new(0);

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
	let text = replace_path(message, home, "<home>");
	let text = redact_secret_fields(&text);
	let mut out = Vec::new();
	let mut secret_next = false;

	for word in text.split_whitespace() {
		let is_auth_scheme = is_auth_scheme_word(word);
		let cleaned = if is_auth_scheme {
			word.to_owned()
		} else if secret_next {
			"<secret>".to_owned()
		} else {
			sanitize_word(word)
		};
		secret_next = is_auth_scheme;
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
	let dir = data_dir.display().to_string();
	let text = replace_path(text, &dir, "<workspace>");
	sanitize(&text, &home).chars().take(MAX_MESSAGE_CHARS).collect()
}

fn replace_path(text: &str, path: &str, replacement: &str) -> String {
	if path.len() <= 3 {
		return text.to_owned();
	}
	let normalized = path.replace('\\', "/");
	let case_insensitive = cfg!(windows) || path.contains('\\') || path.as_bytes().get(1) == Some(&b':');
	if case_insensitive {
		let step = replace_ascii_case_insensitive(text, path, replacement);
		replace_ascii_case_insensitive(&step, &normalized, replacement)
	} else {
		text.replace(path, replacement).replace(&normalized, replacement)
	}
}

fn replace_ascii_case_insensitive(text: &str, needle: &str, replacement: &str) -> String {
	if needle.is_empty() {
		return text.to_owned();
	}
	// ASCII lowercasing preserves byte lengths and UTF-8 character boundaries.
	let lower_text = text.to_ascii_lowercase();
	let lower_needle = needle.to_ascii_lowercase();
	let mut out = String::with_capacity(text.len());
	let mut cursor = 0;
	while let Some(rel) = lower_text[cursor..].find(&lower_needle) {
		let start = cursor + rel;
		out.push_str(&text[cursor..start]);
		out.push_str(replacement);
		cursor = start + lower_needle.len();
	}
	out.push_str(&text[cursor..]);
	out
}

fn is_auth_scheme_word(word: &str) -> bool {
	let trimmed = word.trim_matches(|c: char| matches!(c, '"' | '\'' | ',' | '}' | ']'));
	trimmed.eq_ignore_ascii_case("bearer") || trimmed.eq_ignore_ascii_case("basic")
}

fn has_token_prefix(word: &str) -> bool {
	let bytes = word.as_bytes();
	TOKEN_PREFIXES.iter().any(|prefix| {
		let mut search_from = 0;
		while let Some(rel) = word[search_from..].find(prefix) {
			let idx = search_from + rel;
			let at_boundary = idx == 0 || !bytes[idx - 1].is_ascii_alphanumeric();
			if at_boundary {
				return true;
			}
			search_from = idx + prefix.len();
		}
		false
	})
}

fn redact_secret_fields(text: &str) -> String {
	let lower = text.to_ascii_lowercase();
	let bytes = text.as_bytes();
	let len = bytes.len();
	let mut out = String::with_capacity(len);
	let mut i = 0;

	while i < len {
		if let Some(next_i) = try_redact_json_field(text, &lower, i, &mut out) {
			i = next_i;
			continue;
		}
		if let Some(next_i) = try_redact_colon_field(text, &lower, i, &mut out) {
			i = next_i;
			continue;
		}
		let Some(ch) = text[i..].chars().next() else {
			break;
		};
		out.push(ch);
		i += ch.len_utf8();
	}

	out
}

fn try_redact_json_field(text: &str, lower: &str, start: usize, out: &mut String) -> Option<usize> {
	let bytes = text.as_bytes();
	if bytes.get(start) != Some(&b'"') {
		return None;
	}
	let field = SECRET_FIELDS
		.iter()
		.copied()
		.find(|f| lower[start + 1..].starts_with(f) && bytes.get(start + 1 + f.len()) == Some(&b'"'))?;

	let mut cursor = skip_hspaces(bytes, start + 1 + field.len() + 1);
	if bytes.get(cursor) != Some(&b':') {
		return None;
	}
	cursor = skip_hspaces(bytes, cursor + 1);
	out.push_str(&text[start..cursor]);

	if bytes.get(cursor) == Some(&b'"') {
		let end = scan_quoted(bytes, cursor, b'"');
		out.push_str("\"<secret>\"");
		return Some(end);
	}

	if cursor < bytes.len() {
		let rest = &lower[cursor..];
		let is_structural = rest.starts_with("null")
			|| rest.starts_with("true")
			|| rest.starts_with("false")
			|| matches!(bytes[cursor], b'{' | b'[');
		if !is_structural {
			let end = scan_bare_value(bytes, cursor);
			if end > cursor {
				out.push_str("<secret>");
				return Some(end);
			}
		}
	}

	Some(cursor)
}

fn try_redact_colon_field(text: &str, lower: &str, start: usize, out: &mut String) -> Option<usize> {
	let bytes = text.as_bytes();
	let at_boundary = start == 0 || (!bytes[start - 1].is_ascii_alphanumeric() && bytes[start - 1] != b'_');
	if !at_boundary {
		return None;
	}
	let field = SECRET_FIELDS
		.iter()
		.copied()
		.find(|f| lower[start..].starts_with(f) && bytes.get(start + f.len()) == Some(&b':'))?;

	let val_start = skip_hspaces(bytes, start + field.len() + 1);
	out.push_str(&text[start..val_start]);

	if val_start >= bytes.len() {
		return Some(val_start);
	}

	if field == "authorization" {
		for scheme in ["bearer", "basic"] {
			let after_scheme = val_start + scheme.len();
			if lower[val_start..].starts_with(scheme) && matches!(bytes.get(after_scheme), Some(b' ' | b'\t')) {
				let tok_start = skip_hspaces(bytes, after_scheme);
				out.push_str(&text[val_start..tok_start]);
				let end = scan_bare_value(bytes, tok_start);
				if end > tok_start {
					out.push_str("<secret>");
				}
				return Some(end);
			}
		}
	}

	if field == "cookie" {
		let end = scan_cookie_header_value(bytes, val_start);
		if end > val_start {
			out.push_str("<secret>");
		}
		return Some(end);
	}

	if matches!(bytes[val_start], b'"' | b'\'') {
		let quote = bytes[val_start];
		let end = scan_quoted(bytes, val_start, quote);
		out.push(char::from(quote));
		out.push_str("<secret>");
		out.push(char::from(quote));
		return Some(end);
	}

	let end = scan_bare_value(bytes, val_start);
	if end > val_start {
		out.push_str("<secret>");
	}
	Some(end)
}

fn skip_hspaces(bytes: &[u8], mut idx: usize) -> usize {
	while idx < bytes.len() && matches!(bytes[idx], b' ' | b'\t') {
		idx += 1;
	}
	idx
}

fn scan_quoted(bytes: &[u8], start: usize, quote: u8) -> usize {
	let mut j = start + 1;
	let mut escaped = false;
	while j < bytes.len() {
		if escaped {
			escaped = false;
		} else if bytes[j] == b'\\' {
			escaped = true;
		} else if bytes[j] == quote {
			return j + 1;
		}
		j += 1;
	}
	j
}

fn scan_bare_value(bytes: &[u8], start: usize) -> usize {
	let mut j = start;
	while j < bytes.len()
		&& !bytes[j].is_ascii_whitespace()
		&& !matches!(bytes[j], b',' | b';' | b'}' | b']' | b')' | b'"' | b'\'')
	{
		j += 1;
	}
	j
}

fn scan_cookie_header_value(bytes: &[u8], start: usize) -> usize {
	let mut j = start;
	loop {
		let tok_start = j;
		while j < bytes.len() && !bytes[j].is_ascii_whitespace() {
			j += 1;
		}
		if j == tok_start {
			break;
		}
		if bytes[j - 1] != b';' {
			break;
		}
		let next = skip_hspaces(bytes, j);
		let mut probe = next;
		while probe < bytes.len() && !bytes[probe].is_ascii_whitespace() {
			probe += 1;
		}
		if probe > next && bytes[next..probe].contains(&b'=') {
			j = next;
		} else {
			break;
		}
	}
	j
}

fn sanitize_word(word: &str) -> String {
	let trimmed = word.trim_matches(|c: char| matches!(c, '"' | '\'' | ',' | '}' | ']' | ')' | '(' | '[' | '{'));
	if trimmed.len() > 20 && trimmed.starts_with("eyJ") {
		return "<secret>".to_owned();
	}
	if has_token_prefix(word) {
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
	if let Some((path, rest)) = word.split_once('?')
		&& rest.contains('=')
	{
		if path.is_empty() {
			return "?<secret>".to_owned();
		}
		return redact_chunks(path);
	}

	redact_chunks(word)
}

fn redact_chunks(word: &str) -> String {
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
	let seq = TMP_COUNTER.fetch_add(1, Ordering::Relaxed);
	let tmp = data_dir.join(format!("diagnostics.{}.{seq}.tmp", std::process::id()));

	let write_result = (|| -> io::Result<()> {
		let mut options = OpenOptions::new();
		options.write(true).create_new(true);
		#[cfg(unix)]
		{
			use std::os::unix::fs::OpenOptionsExt;
			options.mode(0o600);
		}
		let mut file = options.open(&tmp)?;
		#[cfg(unix)]
		{
			use std::os::unix::fs::PermissionsExt;
			file.set_permissions(fs::Permissions::from_mode(0o600))?;
		}
		file.write_all(buf.as_bytes())
	})();

	if let Err(err) = write_result {
		let _ = fs::remove_file(&tmp);
		return Err(err);
	}

	if let Err(err) = fs::rename(&tmp, &path) {
		let _ = fs::remove_file(&tmp);
		return Err(err);
	}

	Ok(())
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

	static TEST_DIR_SEQ: AtomicU64 = AtomicU64::new(0);

	struct TempDirGuard(PathBuf);

	impl TempDirGuard {
		fn new(label: &str) -> Self {
			let seq = TEST_DIR_SEQ.fetch_add(1, Ordering::Relaxed);
			let dir = std::env::temp_dir().join(format!("stuarty-diag-{label}-{}-{seq}", std::process::id()));
			let _ = fs::remove_dir_all(&dir);
			Self(dir)
		}

		fn path(&self) -> &Path {
			&self.0
		}
	}

	impl Drop for TempDirGuard {
		fn drop(&mut self) {
			let _ = fs::remove_dir_all(&self.0);
		}
	}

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
	fn redacts_all_secret_vectors_and_windows_home_variants() {
		let home = "C:\\Users\\Maria";
		let cases = [
			(
				"stuarty local token",
				"failed with vvl_0123456789abcdef0123456789abcdef",
				&["vvl_", "0123456789abcdef"][..],
				&["<secret>"][..],
			),
			(
				"stuarty api key",
				"rejected vvk_fedcba9876543210fedcba9876543210",
				&["vvk_", "fedcba9876543210"][..],
				&["<secret>"][..],
			),
			(
				"openai sk- prefix",
				"provider error sk-proj-dummy0123456789",
				&["sk-proj", "dummy0123456789"][..],
				&["<secret>"][..],
			),
			(
				"anthropic sk-ant- prefix",
				"provider error sk-ant-api03-dummy0123456789",
				&["sk-ant-", "dummy0123456789"][..],
				&["<secret>"][..],
			),
			(
				"google AIza prefix",
				"gemini error AIzaSyDummyKey0123456789",
				&["AIza", "DummyKey"][..],
				&["<secret>"][..],
			),
			(
				"replicate r8_ and groq gsk_ prefixes",
				"keys r8_dummyToken012345 and gsk_dummyGroq012345",
				&["r8_", "gsk_", "dummyToken", "dummyGroq"][..],
				&["<secret>"][..],
			),
			(
				"authorization basic header",
				"Authorization: Basic dXNlcjpwYXNz failed",
				&["dXNlcjpwYXNz"][..],
				&["Authorization: Basic <secret>", "failed"][..],
			),
			(
				"standalone basic auth",
				"Basic dXNlcjpwYXNz",
				&["dXNlcjpwYXNz"][..],
				&["Basic <secret>"][..],
			),
			(
				"cookie header with stuarty_session",
				"Cookie: stuarty_session_7878=deadbeef0123456789; theme=dark failed",
				&["stuarty_session", "deadbeef"][..],
				&["Cookie: <secret>", "failed"][..],
			),
			(
				"bare stuarty_session cookie",
				"sent stuarty_session_7878=deadbeef0123456789",
				&["stuarty_session", "deadbeef"][..],
				&["<secret>"][..],
			),
			(
				"json secret fields",
				r#"{"api_key": "abc-def.123", "password": "My Secret Pass", "token": "tok-1", "secret": "s-1", "authorization": "Bearer xyz.9", "cookie": "sid=abc", "status": "ok"}"#,
				&["abc-def", "My Secret Pass", "tok-1", "s-1", "xyz.9", "sid=abc"][..],
				&[
					r#""api_key": "<secret>""#,
					r#""password": "<secret>""#,
					r#""status": "ok""#,
				][..],
			),
			(
				"compact json api_key",
				r#"{"api_key":"compact-val.123","ok":true}"#,
				&["compact-val"][..],
				&[r#""api_key":"<secret>""#, r#""ok":true"#][..],
			),
			(
				"colon secret field",
				"password: hunter2 api_key:foo-bar.baz",
				&["hunter2", "foo-bar.baz"][..],
				&["password: <secret>", "api_key:<secret>"][..],
			),
			(
				"query string code parameter",
				"GET http://127.0.0.1:7878/auth/launch?code=launchsecret012345&state=xyz and ?code=baresecret",
				&["launchsecret", "baresecret", "state=xyz"][..],
				&["http://127.0.0.1:<number>/auth/launch", "?<secret>"][..],
			),
			(
				"mixed-case windows home paths",
				"open c:\\users\\maria\\stuarty\\db.sqlite and C:/USERS/MARIA/export.mp4",
				&["maria", "MARIA", "Maria"][..],
				&["<home>\\stuarty\\db.sqlite", "<home>/export.mp4"][..],
			),
			(
				"non-secret words containing sk- mid-word stay readable",
				"disk-full on task-item",
				&["<secret>"][..],
				&["disk-full", "task-item"][..],
			),
		];

		for (name, input, forbidden, required) in cases {
			let cleaned = sanitize(input, home);
			for secret in forbidden {
				assert!(
					!cleaned.contains(secret),
					"case {name:?}: sanitized output leaked {secret:?}: {cleaned:?}"
				);
			}
			for expected in required {
				assert!(
					cleaned.contains(expected),
					"case {name:?}: sanitized output missing {expected:?}: {cleaned:?}"
				);
			}
		}
	}

	#[test]
	fn records_dedups_and_bounds_issue_url() {
		let dir = TempDirGuard::new("dedup-url");
		for i in 0..40 {
			record_in(dir.path(), "api/export", &format!("failure-{i} {}", "x".repeat(120)));
		}
		record_in(dir.path(), "api/export", &format!("failure-10 {}", "x".repeat(120)));
		let list = entries_in(dir.path());
		assert_eq!(list.len(), 40);
		assert!(list.last().is_some_and(|e| e.message.starts_with("failure-10")));

		let url = issue_url(list.as_slice());
		assert!(url.len() <= MAX_URL_BYTES);
		assert!(url.starts_with("https://github.com/AlexGalhardo/stuarty/issues/new?"));
		assert!(url.contains("failure-10"));

		let _ = clear_in(dir.path());
		assert!(entries_in(dir.path()).is_empty());
	}

	#[test]
	fn enforces_max_entries_cap_and_tolerates_corrupt_jsonl_lines() -> io::Result<()> {
		let dir = TempDirGuard::new("cap-corrupt");
		let total = MAX_ENTRIES + 25;
		for i in 0..total {
			record_in(dir.path(), "api/sync", &format!("event-{i}"));
		}

		let list = entries_in(dir.path());
		assert_eq!(list.len(), MAX_ENTRIES);
		assert_eq!(list.first().map(|e| e.message.as_str()), Some("event-25"));
		assert_eq!(
			list.last().map(|e| e.message.as_str()),
			Some(format!("event-{}", total - 1).as_str())
		);

		#[cfg(unix)]
		{
			use std::os::unix::fs::PermissionsExt;
			let mode = fs::metadata(dir.path().join(LOG_FILE))?.permissions().mode() & 0o777;
			assert_eq!(mode, 0o600);
		}

		let valid_line = serde_json::to_string(&Entry {
			at: "2026-12-25 12:00:00Z".to_owned(),
			operation: "api/load".to_owned(),
			message: "valid line".to_owned(),
			fingerprint: String::new(),
		})
		.map_err(io::Error::other)?;
		fs::write(
			dir.path().join(LOG_FILE),
			format!("not json at all\n{{\"broken\":\n{valid_line}\n\n"),
		)?;

		let parsed = entries_in(dir.path());
		assert_eq!(parsed.len(), 1);
		assert_eq!(parsed[0].message, "valid line");
		assert!(!parsed[0].fingerprint.is_empty());
		Ok(())
	}

	#[test]
	fn quotes_are_stripped_from_panic_messages() {
		assert_eq!(
			without_quoted("index error on `My Secret Project` and \"token123\""),
			"index error on `…` and \"…\""
		);
	}
}
