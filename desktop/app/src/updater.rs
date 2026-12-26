//! In-app updater for Stuarty Desktop: checks the public GitHub repository's `/releases/latest` on demand
//! (Settings -> Updates), verifies the release's signed `feed.json` offline through the colocated
//! `stuarty update:verify` command (Ed25519 key embedded at build time, SDD-007 T-35 / SDD-009 §10.5),
//! streams the download with `0%..100%` progress, verifies exact size and SHA-256 digest, and applies the
//! update (portable atomic `.old` swap with rollback, or silent Inno Setup upgrade + relaunch).
//!
//! Zero external crates beyond `sha2`, `serde`, and `serde_json`. Zero `unsafe`, zero `unwrap()`.

use std::ffi::OsString;
use std::io::{Read, Write as _};
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use serde::Deserialize;
use sha2::{Digest, Sha256};

pub const GITHUB_REPO: &str = "AlexGalhardo/stuarty";
pub const GITHUB_LATEST_RELEASE_API: &str = "https://api.github.com/repos/AlexGalhardo/stuarty/releases/latest";
pub const GITHUB_LATEST_RELEASE_PAGE: &str = "https://github.com/AlexGalhardo/stuarty/releases/latest";
pub const CURRENT_VERSION: &str = env!("CARGO_PKG_VERSION");

/// Direct in-app install is supported on Windows; macOS & Linux open the release asset / page.
pub const IN_APP_UPDATE_SUPPORTED: bool = cfg!(windows);

const INSTALLED_EXE_NAME: &str = "stuarty-desktop.exe";
/// `AppId` from `desktop/packaging/windows/stuarty-desktop.iss`.
const INSTALLER_APP_ID: &[u8] = b"B4E0A6D2-5F1C-4C37-8A9B-2D7E3F61C0A9";
const MAX_ASSET_BYTES: u64 = 1 << 30;
const TEMP_DIR_PREFIX: &str = "stuarty-update-";
const LAUNCH_GRACE: Duration = Duration::from_millis(1500);
/// The hosts an update may come from: the API, the release pages and the storage their downloads redirect to.
const TRUSTED_HOSTS: [&str; 4] = [
	"api.github.com",
	"github.com",
	"objects.githubusercontent.com",
	"release-assets.githubusercontent.com",
];
const MAX_REDIRECTS: usize = 5;
/// Upper bound of the release JSON and of `checksums.txt`; both are a few dozen kilobytes.
const MAX_TEXT_BYTES: u64 = 4 << 20;
/// Marks the line curl writes after a transfer, apart from its own error messages.
const CURL_REPORT: &str = "stuarty-curl-report ";

static IN_PROGRESS: AtomicBool = AtomicBool::new(false);
static CANCELLED: AtomicBool = AtomicBool::new(false);

/// Parsed `major.minor.patch` semantic version.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
pub struct SemVer {
	pub major: u64,
	pub minor: u64,
	pub patch: u64,
}

impl SemVer {
	#[must_use]
	pub fn parse(raw: &str) -> Option<Self> {
		let trimmed = raw.trim().strip_prefix('v').unwrap_or(raw.trim());
		// Ignore pre-release suffixes when comparing stable releases.
		if trimmed.contains('-') {
			return None;
		}
		let mut parts = trimmed.split('.');
		let major = parts.next()?.parse().ok()?;
		let minor = parts.next()?.parse().ok()?;
		let patch = parts.next()?.parse().ok()?;
		if parts.next().is_some() {
			return None;
		}
		Some(Self { major, minor, patch })
	}

	#[must_use]
	pub fn display(self) -> String {
		format!("{}.{}.{}", self.major, self.minor, self.patch)
	}

	#[must_use]
	pub fn dashed(self) -> String {
		format!("{}-{}-{}", self.major, self.minor, self.patch)
	}
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum InstallKind {
	Portable,
	Installer { all_users: bool },
}

/// Verified plan for a newer GitHub public release.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct UpdatePlan {
	pub tag: String,
	pub version: String,
	pub asset_name: String,
	pub url: String,
	pub html_url: String,
	pub size: u64,
	pub sha256: Option<String>,
	pub checksums_url: Option<String>,
	pub feed_url: Option<String>,
}

/// Shared atomic download progress (`0%..100%`) read smoothly by the GPUI sidebar & Settings.
#[derive(Debug, Default)]
pub struct Progress {
	pub received: AtomicU64,
	pub total: AtomicU64,
}

impl Progress {
	#[must_use]
	pub fn percent(&self) -> u64 {
		let total = self.total.load(Ordering::Relaxed);
		let received = self.received.load(Ordering::Relaxed).min(total);
		(received * 100).checked_div(total).unwrap_or(0)
	}

	#[must_use]
	pub fn fraction(&self) -> f32 {
		let total = self.total.load(Ordering::Relaxed);
		if total == 0 {
			return 0.0;
		}
		let received = self.received.load(Ordering::Relaxed).min(total);
		(received as f32 / total as f32).clamp(0.0, 1.0)
	}

	#[must_use]
	pub fn label(&self, compact: bool) -> String {
		let received = self.received.load(Ordering::Relaxed);
		let total = self.total.load(Ordering::Relaxed);
		progress_label(received, total, compact)
	}
}

/// Formats `0%..100%` progress with MB readout (DoClip pattern).
#[must_use]
pub fn progress_label(received: u64, total: u64, compact: bool) -> String {
	let percent = (received.min(total) * 100).checked_div(total).unwrap_or(0);
	if compact || total == 0 {
		return format!("{percent}%");
	}
	let mb = |bytes: u64| bytes as f64 / (1024.0 * 1024.0);
	format!("{percent}% · {:.1} / {:.1} MB", mb(received), mb(total))
}

/// Downloaded & SHA-256-verified update. Dropping before install removes the temporary file.
#[derive(Debug)]
pub struct StagedUpdate {
	pub version: String,
	kind: InstallKind,
	exe: PathBuf,
	file: PathBuf,
	size: u64,
	sha256: String,
	handed_over: bool,
}

impl Drop for StagedUpdate {
	fn drop(&mut self) {
		if !self.handed_over {
			discard_download(&self.file, self.kind);
		}
	}
}

#[derive(Deserialize)]
struct ReleasePayload {
	tag_name: String,
	#[serde(default)]
	html_url: String,
	#[serde(default)]
	draft: bool,
	#[serde(default)]
	prerelease: bool,
	#[serde(default)]
	assets: Vec<ReleaseAsset>,
}

#[derive(Deserialize)]
struct ReleaseAsset {
	name: String,
	browser_download_url: String,
	#[serde(default)]
	size: u64,
	#[serde(default)]
	digest: Option<String>,
}

fn parse_sha256(digest: &str) -> Option<String> {
	let hex = digest.strip_prefix("sha256:")?;
	(hex.len() == 64 && hex.bytes().all(|b| b.is_ascii_hexdigit())).then(|| hex.to_ascii_lowercase())
}

/// Whether a tag is a single plain segment of a URL.
fn is_plain_tag(tag: &str) -> bool {
	!tag.starts_with('.')
		&& tag
			.bytes()
			.all(|b| b.is_ascii_alphanumeric() || matches!(b, b'.' | b'-' | b'_' | b'+'))
}

/// Strictly pins downloads to `https://github.com/AlexGalhardo/stuarty/releases/download/<tag>/<asset>`.
fn is_release_asset_url(url: &str, tag: &str, asset_name: &str) -> bool {
	is_plain_tag(tag) && url == format!("https://github.com/{GITHUB_REPO}/releases/download/{tag}/{asset_name}")
}

/// The page a person may be sent to: the official page of this release, or the page of the latest one when the answer
/// names anything else. The address reaches the system browser, so nothing else is ever passed on.
fn release_page(html_url: &str, tag: &str) -> String {
	if is_plain_tag(tag) && html_url == format!("https://github.com/{GITHUB_REPO}/releases/tag/{tag}") {
		html_url.to_owned()
	} else {
		GITHUB_LATEST_RELEASE_PAGE.to_owned()
	}
}

/// Parses a `checksums.txt` file (`<64-hex>  <filename>`) for `asset_name`. Blank lines, comments and malformed lines
/// are skipped.
#[must_use]
pub fn parse_checksums_txt(text: &str, asset_name: &str) -> Option<String> {
	for line in text.lines() {
		let mut parts = line.split_whitespace();
		let (Some(hash), Some(name), None) = (parts.next(), parts.next(), parts.next()) else {
			continue;
		};
		let clean_name = name.strip_prefix('*').unwrap_or(name);
		if clean_name == asset_name && hash.len() == 64 && hash.bytes().all(|b| b.is_ascii_hexdigit()) {
			return Some(hash.to_ascii_lowercase());
		}
	}
	None
}

/// Selects the right official Stuarty desktop release asset for the current OS from `/releases/latest` JSON.
///
/// # Errors
/// Returns an error if the JSON is invalid, there is no newer stable release, or the asset URL/size is untrusted.
pub fn plan_update(body: &str, current_version: &str) -> Result<Option<UpdatePlan>, String> {
	let release: ReleasePayload =
		serde_json::from_str(body).map_err(|err| format!("Invalid GitHub release JSON: {err}"))?;
	if release.draft || release.prerelease {
		return Ok(None);
	}
	let Some((remote, current)) = SemVer::parse(&release.tag_name).zip(SemVer::parse(current_version)) else {
		return Ok(None);
	};
	if remote <= current {
		return Ok(None);
	}

	let html_url = release_page(&release.html_url, &release.tag_name);
	let version = remote.display();
	let dashed = remote.dashed();
	let candidates: Vec<String> = if cfg!(target_os = "windows") {
		vec![
			format!("stuarty-desktop-{dashed}.exe"),
			"stuarty-desktop-windows-x64.exe".to_owned(),
		]
	} else if cfg!(target_os = "macos") {
		if cfg!(target_arch = "aarch64") {
			vec![
				format!("stuarty-desktop-{dashed}-arm64.dmg"),
				format!("stuarty-desktop-{dashed}-amd64.dmg"),
			]
		} else {
			vec![
				format!("stuarty-desktop-{dashed}-amd64.dmg"),
				format!("stuarty-desktop-{dashed}-arm64.dmg"),
			]
		}
	} else {
		vec![
			format!("stuarty-desktop-{dashed}.AppImage"),
			format!("stuarty-desktop_{version}_linux_amd64.deb"),
		]
	};

	let checksums_url = release
		.assets
		.iter()
		.find(|a| a.name == "checksums.txt")
		.filter(|a| is_release_asset_url(&a.browser_download_url, &release.tag_name, "checksums.txt"))
		.map(|a| a.browser_download_url.clone());

	let feed_url = release
		.assets
		.iter()
		.find(|a| a.name == "feed.json")
		.filter(|a| is_release_asset_url(&a.browser_download_url, &release.tag_name, "feed.json"))
		.map(|a| a.browser_download_url.clone());

	let asset = candidates
		.iter()
		.find_map(|wanted| release.assets.iter().find(|a| a.name == *wanted));

	let Some(asset) = asset else {
		return Ok(Some(UpdatePlan {
			tag: release.tag_name,
			version,
			asset_name: String::new(),
			url: String::new(),
			html_url,
			size: 0,
			sha256: None,
			checksums_url,
			feed_url,
		}));
	};

	if !is_release_asset_url(&asset.browser_download_url, &release.tag_name, &asset.name) {
		return Err("The release asset URL is not an official Stuarty download.".to_owned());
	}
	if asset.size == 0 || asset.size > MAX_ASSET_BYTES {
		return Err("The release asset has an unusable size.".to_owned());
	}

	let sha256 = asset.digest.as_deref().and_then(parse_sha256);

	Ok(Some(UpdatePlan {
		tag: release.tag_name,
		version,
		asset_name: asset.name.clone(),
		url: asset.browser_download_url.clone(),
		html_url,
		size: asset.size,
		sha256,
		checksums_url,
		feed_url,
	}))
}

/// Fetches `/releases/latest` JSON from GitHub's public API (respects `STUARTY_QA_UPDATE` in debug builds).
///
/// # Errors
/// Returns a readable error if offline, rate-limited, or curl fails.
pub fn fetch_latest_release_json() -> Result<String, String> {
	#[cfg(debug_assertions)]
	if let Ok(version) = std::env::var("STUARTY_QA_UPDATE")
		&& !version.trim().is_empty()
	{
		let dashed = version.trim().replace('.', "-");
		let name = format!("stuarty-desktop-{dashed}.exe");
		let tag = format!("v{}", version.trim());
		return Ok(serde_json::json!({
			"tag_name": tag,
			"html_url": format!("https://github.com/{GITHUB_REPO}/releases/tag/{tag}"),
			"draft": false,
			"prerelease": false,
			"assets": [{
				"name": name,
				"browser_download_url": format!("https://github.com/{GITHUB_REPO}/releases/download/{tag}/{name}"),
				"size": 65 * 1024 * 1024,
				"digest": "sha256:0000000000000000000000000000000000000000000000000000000000000000"
			}]
		})
		.to_string());
	}

	fetch_https_text(GITHUB_LATEST_RELEASE_API)
}

/// Checks for a newer public release on GitHub.
///
/// # Errors
/// Returns an error on network/parse failures.
pub fn check_latest_release() -> Result<Option<UpdatePlan>, String> {
	let body = fetch_latest_release_json()?;
	plan_update(&body, CURRENT_VERSION)
}

/// Detects whether this Windows install is Inno Setup (`Installer`) or a single portable `.exe`.
#[must_use]
pub fn detect_install_kind(exe: &Path) -> InstallKind {
	let Some(dir) = exe.parent() else {
		return InstallKind::Installer { all_users: true };
	};
	let writable = is_writable(dir);
	let installed = exe
		.file_name()
		.is_some_and(|n| n.eq_ignore_ascii_case(INSTALLED_EXE_NAME))
		&& has_installer_log(dir);
	if installed || !writable {
		InstallKind::Installer { all_users: !writable }
	} else {
		InstallKind::Portable
	}
}

/// Downloads and SHA-256-verifies `plan`, streaming `0%..100%` progress into `progress`.
///
/// # Errors
/// Returns an error if another download is active, SHA-256 cannot be determined, transfer fails, or digest mismatches.
pub fn download_update(plan: &UpdatePlan, progress: &Progress) -> Result<StagedUpdate, String> {
	let _guard = OneAtATime::acquire()?;
	CANCELLED.store(false, Ordering::Relaxed);

	if plan.url.is_empty() || plan.asset_name.is_empty() || plan.size == 0 {
		return Err("No downloadable binary is attached to this release for your platform.".to_owned());
	}

	let sha256 = match &plan.sha256 {
		Some(digest) => digest.clone(),
		None => {
			let Some(url) = plan.checksums_url.as_deref() else {
				return Err(
					"This release has no SHA-256 digest or checksums.txt, so it cannot be verified.".to_owned(),
				);
			};
			let checksums = fetch_https_text(url)?;
			parse_checksums_txt(&checksums, &plan.asset_name)
				.ok_or_else(|| format!("checksums.txt does not list a SHA-256 for {}.", plan.asset_name))?
		}
	};

	let exe = std::env::current_exe().map_err(|err| format!("Cannot locate the app executable: {err}"))?;
	// Verify the Ed25519-signed feed.json through the colocated `stuarty update:verify` binary before
	// downloading the installer (SDD-007 T-35, SDD-009 §10.5).
	verify_update_feed(plan, &sha256, &exe, fetch_https_text, verify_with_colocated_stuarty)?;
	let kind = detect_install_kind(&exe);
	// Stuarty's official Windows release asset `stuarty-desktop-X-Y-Z.exe` is an Inno Setup installer.
	let effective_kind = if plan.asset_name.starts_with("stuarty-desktop-")
		&& plan.asset_name.ends_with(".exe")
		&& !plan.asset_name.contains("windows-x64")
	{
		let all_users = match kind {
			InstallKind::Installer { all_users } => all_users,
			InstallKind::Portable => false,
		};
		InstallKind::Installer { all_users }
	} else {
		kind
	};

	let file = match effective_kind {
		InstallKind::Portable => sibling(&exe, &format!(".{}.download", std::process::id())),
		InstallKind::Installer { .. } => create_staging_dir(&std::env::temp_dir())?.join(&plan.asset_name),
	};

	progress.received.store(0, Ordering::Relaxed);
	progress.total.store(plan.size, Ordering::Relaxed);

	let staged = StagedUpdate {
		version: plan.version.clone(),
		kind: effective_kind,
		exe,
		file,
		size: plan.size,
		sha256: sha256.clone(),
		handed_over: false,
	};

	fetch_to_file(plan, &staged.file, &|received| {
		progress.received.store(received, Ordering::Relaxed);
	})?;
	verify_file(&staged.file, plan.size, &sha256)?;
	progress.received.store(plan.size, Ordering::Relaxed);

	Ok(staged)
}

/// Installs a verified update and relaunches Stuarty. Caller should quit on `Ok(())`.
///
/// # Errors
/// Returns an error if swap or installer launch fails; the current installation stays intact.
pub fn install(mut staged: StagedUpdate, args: &[OsString]) -> Result<(), String> {
	match staged.kind {
		InstallKind::Portable => swap_and_launch(&staged.exe, &staged.file, staged.size, &staged.sha256, |exe| {
			launch_and_confirm(exe, args)
		})?,
		InstallKind::Installer { all_users } => {
			let dir = staged.exe.parent().ok_or("The app folder cannot be found.")?;
			verify_file(&staged.file, staged.size, &staged.sha256)?;
			spawn_installer_helper(&InstallerRun {
				wait_pid: std::process::id(),
				setup: &staged.file,
				sha256: &staged.sha256,
				setup_args: &setup_arguments(dir, all_users)?,
				app: &dir.join(INSTALLED_EXE_NAME),
				fallback_app: &staged.exe,
				args,
			})?;
		}
	}
	staged.handed_over = true;
	Ok(())
}

/// Cancels any active download.
pub fn cancel() {
	CANCELLED.store(true, Ordering::Relaxed);
}

/// Cleans leftover `.old` files and stale staging folders in the background on startup.
pub fn cleanup_in_background() {
	if !IN_APP_UPDATE_SUPPORTED {
		return;
	}
	let Ok(exe) = std::env::current_exe() else {
		return;
	};
	std::thread::spawn(move || {
		cleanup_stale_temp_dirs();
		for _ in 0..20 {
			if cleanup_leftovers(&exe) == 0 {
				break;
			}
			std::thread::sleep(Duration::from_secs(1));
		}
	});
}

fn system_tool(relative: &str, name: &str) -> PathBuf {
	if cfg!(windows)
		&& let Some(root) = std::env::var_os("SystemRoot")
	{
		let path = PathBuf::from(root).join("System32").join(relative);
		if path.is_file() {
			return path;
		}
	}
	PathBuf::from(name)
}

fn hidden_command(program: PathBuf) -> Command {
	#[cfg_attr(not(windows), allow(unused_mut))]
	let mut command = Command::new(program);
	#[cfg(windows)]
	{
		use std::os::windows::process::CommandExt as _;
		const CREATE_NO_WINDOW: u32 = 0x0800_0000;
		command.creation_flags(CREATE_NO_WINDOW);
	}
	command
}

/// Whether curl may be given this address: HTTPS, to a host of [`TRUSTED_HOSTS`], with no port and no user name.
fn is_trusted_url(url: &str) -> bool {
	let Some(rest) = url.strip_prefix("https://") else {
		return false;
	};
	let host = rest.split(['/', '?', '#']).next().unwrap_or_default();

	TRUSTED_HOSTS.contains(&host) && url.bytes().all(|b| b.is_ascii_graphic())
}

/// How one request ended.
#[derive(Debug, PartialEq, Eq)]
enum Hop {
	Done,
	Redirect(String),
}

/// Requests `url` and every address it redirects to. Each one is checked before it is requested, which curl cannot do
/// when it follows redirects itself: it limits the protocol of a redirect, not its host.
fn follow_trusted(url: &str, mut request: impl FnMut(&str) -> Result<Hop, String>) -> Result<(), String> {
	let mut url = url.to_owned();

	for _ in 0..=MAX_REDIRECTS {
		if !is_trusted_url(&url) {
			return Err("The request was sent to an address that is not a GitHub download.".to_owned());
		}
		match request(&url)? {
			Hop::Done => return Ok(()),
			Hop::Redirect(next) => url = next,
		}
	}

	Err("GitHub redirected the request too many times.".to_owned())
}

/// The arguments of every request. `-q` comes first so that a `.curlrc` changes nothing; the empty proxy overrides the
/// environment (SDD-007 T-35: no proxy); there is no `--location`, because [`follow_trusted`] follows the redirects.
fn curl_arguments<'a>(url: &'a str, options: &[&'a str]) -> Vec<&'a str> {
	let mut args = vec![
		"-q",
		"-fsS",
		"--proto",
		"=https",
		"--proxy",
		"",
		"--globoff",
		"-A",
		"Stuarty-Desktop-Updater",
		"-w",
		"%{stderr}\\nstuarty-curl-report %{http_code} %{redirect_url}\\n",
	];
	args.extend_from_slice(options);
	args.push(url);
	args
}

/// Reads the line of `-w` out of what curl wrote to its error stream.
fn parse_curl_report(stderr: &str) -> Result<Hop, String> {
	let (_, report) = stderr
		.split_once(CURL_REPORT)
		.ok_or("curl did not say how the request ended.")?;
	let report = report.trim();
	let (status, redirect) = report.split_once(' ').unwrap_or((report, ""));

	match status.parse::<u16>() {
		Ok(200..=299) => Ok(Hop::Done),
		Ok(300..=399) if !redirect.is_empty() => Ok(Hop::Redirect(redirect.to_owned())),
		_ => Err(format!("GitHub answered with the HTTP status {status}.")),
	}
}

/// Runs one curl request and hands its body to `consume`.
fn curl(
	url: &str,
	options: &[&str],
	consume: &mut dyn FnMut(&mut dyn Read) -> Result<(), String>,
) -> Result<Hop, String> {
	let mut child: Child = hidden_command(system_tool("curl.exe", "curl"))
		.args(curl_arguments(url, options))
		.stdin(Stdio::null())
		.stdout(Stdio::piped())
		.stderr(Stdio::piped())
		.spawn()
		.map_err(|err| format!("Cannot start curl: {err}"))?;

	let consumed = match child.stdout.take() {
		Some(mut stdout) => consume(&mut stdout),
		None => Err("curl has no output stream.".to_owned()),
	};
	if let Err(err) = consumed {
		let _ = child.kill();
		let _ = child.wait();
		return Err(err);
	}
	let output = child
		.wait_with_output()
		.map_err(|err| format!("The request failed: {err}"))?;
	let stderr = String::from_utf8_lossy(&output.stderr);
	if !output.status.success() {
		let reason = stderr.split(CURL_REPORT).next().unwrap_or_default();
		return Err(format!("The request failed: {}", reason.trim()));
	}

	parse_curl_report(&stderr)
}

fn fetch_https_text(url: &str) -> Result<String, String> {
	let mut body = Vec::new();

	follow_trusted(url, |url| {
		body.clear();
		curl(
			url,
			&["--max-time", "12", "-H", "Accept: application/vnd.github+json"],
			&mut |stdout| {
				stdout
					.take(MAX_TEXT_BYTES + 1)
					.read_to_end(&mut body)
					.map_err(|err| format!("Download interrupted: {err}"))?;
				if body.len() as u64 > MAX_TEXT_BYTES {
					return Err("The answer is larger than expected.".to_owned());
				}
				Ok(())
			},
		)
	})
	.map_err(|reason| format!("Unable to read GitHub Releases: {reason}"))?;

	let text = String::from_utf8_lossy(&body);
	if text.trim().is_empty() {
		return Err("GitHub Releases sent an empty answer.".to_owned());
	}
	Ok(text.into_owned())
}

fn fetch_to_file(plan: &UpdatePlan, dest: &Path, progress: &dyn Fn(u64)) -> Result<(), String> {
	follow_trusted(&plan.url, |url| {
		curl(
			url,
			&["--connect-timeout", "20", "--speed-limit", "1024", "--speed-time", "60"],
			&mut |stdout| stream_to_file(stdout, dest, plan.size, progress),
		)
	})
}

fn create_download_file(path: &Path) -> std::io::Result<std::fs::File> {
	let _ = std::fs::remove_file(path);
	let mut options = std::fs::OpenOptions::new();
	options.write(true).create_new(true);
	#[cfg(windows)]
	{
		use std::os::windows::fs::OpenOptionsExt as _;
		const FILE_SHARE_READ: u32 = 0x1;
		options.share_mode(FILE_SHARE_READ);
	}
	options.open(path)
}

fn stream_to_file(source: &mut dyn Read, dest: &Path, expected: u64, progress: &dyn Fn(u64)) -> Result<(), String> {
	let mut file = create_download_file(dest).map_err(|err| format!("Cannot write update file: {err}"))?;
	let mut buffer = vec![0_u8; 64 * 1024];
	let mut received = 0_u64;
	loop {
		if CANCELLED.load(Ordering::Relaxed) {
			return Err("Update cancelled.".to_owned());
		}
		let read = source
			.read(&mut buffer)
			.map_err(|err| format!("Download interrupted: {err}"))?;
		if read == 0 {
			break;
		}
		received += read as u64;
		if received > expected {
			return Err("Download exceeded announced release asset size.".to_owned());
		}
		file.write_all(&buffer[..read])
			.map_err(|err| format!("Cannot write update file: {err}"))?;
		progress(received);
	}
	file.flush().map_err(|err| format!("Cannot flush update file: {err}"))
}

fn lock_verified(path: &Path, size: u64, sha256: &str) -> Result<std::fs::File, String> {
	let mut options = std::fs::OpenOptions::new();
	options.read(true);
	#[cfg(windows)]
	{
		use std::os::windows::fs::OpenOptionsExt as _;
		const FILE_SHARE_READ: u32 = 0x1;
		options.share_mode(FILE_SHARE_READ);
	}
	let mut file = options
		.open(path)
		.map_err(|err| format!("Cannot read downloaded update: {err}"))?;
	let mut hasher = Sha256::new();
	let mut buffer = vec![0_u8; 64 * 1024];
	let mut length = 0_u64;
	loop {
		let read = file
			.read(&mut buffer)
			.map_err(|err| format!("Cannot read downloaded update: {err}"))?;
		if read == 0 {
			break;
		}
		length += read as u64;
		hasher.update(&buffer[..read]);
	}
	if length != size {
		return Err(format!("Download incomplete ({length} of {size} bytes)."));
	}
	let digest = hex(&hasher.finalize());
	if !digest.eq_ignore_ascii_case(sha256) {
		return Err("Downloaded file does not match the release SHA-256 digest.".to_owned());
	}
	Ok(file)
}

fn verify_file(path: &Path, size: u64, sha256: &str) -> Result<(), String> {
	lock_verified(path, size, sha256).map(drop)
}

/// Temporary `feed.json` written into a fresh staging directory for offline Ed25519 verification; deleted on drop.
struct TempFeedFile {
	path: PathBuf,
}

impl TempFeedFile {
	fn write(contents: &str) -> Result<Self, String> {
		let dir = create_staging_dir(&std::env::temp_dir())?;
		let path = dir.join("feed.json");
		let mut file = create_download_file(&path)
			.map_err(|err| format!("Cannot stage feed.json for signature verification: {err}"))?;
		if let Err(err) = file.write_all(contents.as_bytes()).and_then(|()| file.flush()) {
			let _ = std::fs::remove_file(&path);
			let _ = std::fs::remove_dir(&dir);
			return Err(format!("Cannot write feed.json for signature verification: {err}"));
		}
		Ok(Self { path })
	}

	fn path(&self) -> &Path {
		&self.path
	}
}

impl Drop for TempFeedFile {
	fn drop(&mut self) {
		let _ = std::fs::remove_file(&self.path);
		if let Some(dir) = self.path.parent() {
			let _ = std::fs::remove_dir(dir);
		}
	}
}

#[derive(Deserialize)]
struct VerifyOutput {
	ok: bool,
	version: String,
	sha256: String,
}

/// Locates the colocated `stuarty` binary (`STUARTY_BIN`, or beside `exe`) that holds the build-embedded
/// Ed25519 public key for `stuarty update:verify`. Never searches `PATH`.
fn verifier_binary(exe: &Path) -> Result<PathBuf, String> {
	if let Some(path) = std::env::var_os("STUARTY_BIN").filter(|v| !v.is_empty()) {
		let candidate = PathBuf::from(path);
		if candidate.is_file() {
			return Ok(candidate);
		}
		return Err(format!(
			"Cannot verify update signature: STUARTY_BIN ({}) does not exist.",
			candidate.display()
		));
	}

	let name = format!("stuarty{}", std::env::consts::EXE_SUFFIX);
	exe.parent()
		.map(|dir| dir.join(&name))
		.filter(|path| path.is_file())
		.ok_or_else(|| format!("Cannot verify update signature: colocated {name} binary was not found beside the app."))
}

/// Validates the JSON printed by `stuarty update:verify` against the expected version and SHA-256.
fn parse_verify_output(stdout: &[u8], expected_version: &str, expected_sha256: &str) -> Result<(), String> {
	let parsed: VerifyOutput = serde_json::from_slice(stdout)
		.map_err(|_| "Update signature verifier returned an unreadable response.".to_owned())?;
	if !parsed.ok {
		return Err("Update signature verification did not succeed.".to_owned());
	}
	if parsed.version != expected_version {
		return Err(format!(
			"Signed feed verified version {}, not expected {expected_version}.",
			parsed.version
		));
	}
	if !parsed.sha256.eq_ignore_ascii_case(expected_sha256) {
		return Err("Signed feed SHA-256 does not match the release asset digest.".to_owned());
	}
	Ok(())
}

/// Runs `<verifier> update:verify` offline to validate the feed and artifact Ed25519 signatures.
fn invoke_stuarty_verify(
	verifier: &Path,
	feed_path: &Path,
	version: &str,
	asset_name: &str,
	sha256: &str,
	size: u64,
) -> Result<(), String> {
	let size_arg = size.to_string();
	let output = hidden_command(verifier.to_path_buf())
		.args(["update:verify", "--feed"])
		.arg(feed_path)
		.args([
			"--version",
			version,
			"--sha256",
			sha256,
			"--asset",
			asset_name,
			"--size",
			&size_arg,
		])
		.stdin(Stdio::null())
		.stdout(Stdio::piped())
		.stderr(Stdio::piped())
		.output()
		.map_err(|err| format!("Cannot run update signature verifier ({}): {err}", verifier.display()))?;

	if !output.status.success() {
		let stderr = String::from_utf8_lossy(&output.stderr);
		let reason = stderr.trim();
		if reason.contains("no feed URL and signing key") {
			return Err(
				"This build has no embedded release signing key; download updates manually from GitHub Releases."
					.to_owned(),
			);
		}
		if reason.is_empty() {
			return Err("Ed25519 update signature verification failed.".to_owned());
		}
		return Err(format!("Ed25519 update signature verification failed: {reason}"));
	}

	parse_verify_output(&output.stdout, version, sha256)
}

fn verify_with_colocated_stuarty(
	exe: &Path,
	feed_path: &Path,
	version: &str,
	asset_name: &str,
	sha256: &str,
	size: u64,
) -> Result<(), String> {
	let verifier = verifier_binary(exe)?;
	invoke_stuarty_verify(&verifier, feed_path, version, asset_name, sha256, size)
}

/// Downloads `feed.json` to a temporary file and verifies the Ed25519 feed and artifact signatures.
/// Refuses installation whenever `feed.json` is absent, untrusted, or fails signature verification.
fn verify_update_feed(
	plan: &UpdatePlan,
	sha256: &str,
	exe: &Path,
	fetch_feed: impl FnOnce(&str) -> Result<String, String>,
	run_verifier: impl FnOnce(&Path, &Path, &str, &str, &str, u64) -> Result<(), String>,
) -> Result<(), String> {
	let Some(feed_url) = plan.feed_url.as_deref() else {
		return Err("This release has no signed feed.json, so its Ed25519 signature cannot be verified.".to_owned());
	};
	if !is_release_asset_url(feed_url, &plan.tag, "feed.json") {
		return Err("The release feed.json URL is not an official Stuarty download.".to_owned());
	}
	let feed_json = fetch_feed(feed_url)?;
	if feed_json.trim().is_empty() || feed_json.len() as u64 > MAX_TEXT_BYTES {
		return Err("The release feed.json has an unusable size.".to_owned());
	}
	let staged_feed = TempFeedFile::write(&feed_json)?;
	run_verifier(
		exe,
		staged_feed.path(),
		&plan.version,
		&plan.asset_name,
		sha256,
		plan.size,
	)
}

fn hex(bytes: &[u8]) -> String {
	bytes.iter().map(|b| format!("{b:02x}")).collect()
}

fn has_installer_log(dir: &Path) -> bool {
	let Ok(entries) = std::fs::read_dir(dir) else {
		return false;
	};
	entries.flatten().any(|entry| {
		let name = entry.file_name().to_string_lossy().to_ascii_lowercase();
		if !(name.starts_with("unins") && name.ends_with(".dat")) {
			return false;
		}
		let mut header = Vec::new();
		std::fs::File::open(entry.path())
			.and_then(|file| file.take(512).read_to_end(&mut header))
			.is_ok_and(|_| {
				header
					.windows(INSTALLER_APP_ID.len())
					.any(|w| w.eq_ignore_ascii_case(INSTALLER_APP_ID))
			})
	})
}

fn is_writable(dir: &Path) -> bool {
	let probe = dir.join(format!(".stuarty-write-probe-{}", std::process::id()));
	let created = std::fs::OpenOptions::new()
		.write(true)
		.create_new(true)
		.open(&probe)
		.is_ok();
	if created {
		let _ = std::fs::remove_file(&probe);
	}
	created
}

fn create_staging_dir(parent: &Path) -> Result<PathBuf, String> {
	let nanos = SystemTime::now().duration_since(UNIX_EPOCH).map_or(0, |d| d.as_nanos());
	let tag = hex(&Sha256::digest(format!("{}-{nanos}", std::process::id()).as_bytes()));
	let dir = parent.join(format!("{TEMP_DIR_PREFIX}{}", &tag[..16]));
	std::fs::create_dir(&dir).map_err(|err| format!("Cannot create staging folder: {err}"))?;
	Ok(dir)
}

fn discard_download(file: &Path, kind: InstallKind) {
	let _ = std::fs::remove_file(file);
	if matches!(kind, InstallKind::Installer { .. })
		&& let Some(dir) = file.parent()
	{
		let _ = std::fs::remove_dir(dir);
	}
}

fn sibling(exe: &Path, suffix: &str) -> PathBuf {
	let mut name = exe.file_name().map(OsString::from).unwrap_or_default();
	name.push(suffix);
	exe.with_file_name(name)
}

struct OneAtATime;

impl OneAtATime {
	fn acquire() -> Result<Self, String> {
		if IN_PROGRESS.swap(true, Ordering::SeqCst) {
			return Err("An update is already being downloaded.".to_owned());
		}
		Ok(Self)
	}
}

impl Drop for OneAtATime {
	fn drop(&mut self) {
		IN_PROGRESS.store(false, Ordering::SeqCst);
	}
}

fn swap_and_launch(
	exe: &Path,
	downloaded: &Path,
	size: u64,
	sha256: &str,
	launch: impl FnOnce(&Path) -> Result<(), String>,
) -> Result<(), String> {
	let mut old = sibling(exe, ".old");
	if old.exists() && std::fs::remove_file(&old).is_err() {
		old = sibling(exe, &format!(".{}.old", std::process::id()));
	}
	std::fs::rename(exe, &old).map_err(|err| format!("Cannot move current app aside: {err}"))?;
	let restore = |cause: String| match std::fs::rename(&old, exe) {
		Ok(()) => cause,
		Err(err) => format!("{cause} Previous build kept as .old ({err})."),
	};
	if let Err(err) = std::fs::rename(downloaded, exe) {
		return Err(restore(format!("Cannot install new executable: {err}")));
	}
	let launched = lock_verified(exe, size, sha256).and_then(|_lock| launch(exe));
	if let Err(err) = launched {
		let _ = std::fs::rename(exe, downloaded);
		return Err(restore(err));
	}
	Ok(())
}

fn launch_and_confirm(exe: &Path, args: &[OsString]) -> Result<(), String> {
	let mut child = Command::new(exe)
		.args(args)
		.spawn()
		.map_err(|err| format!("Cannot start new version: {err}"))?;
	let started = Instant::now();
	while started.elapsed() < LAUNCH_GRACE {
		match child.try_wait() {
			Ok(Some(status)) if !status.success() => {
				return Err(format!("New version exited immediately ({status})."));
			}
			Ok(Some(_)) => break,
			_ => std::thread::sleep(Duration::from_millis(50)),
		}
	}
	Ok(())
}

const INSTALL_SCRIPT: &str = "\
	$app = Get-Process -Id $env:STUARTY_UPDATE_PID -ErrorAction SilentlyContinue; \
	if ($app) { $null = $app.WaitForExit(30000) }; \
	$code = 1; $lock = $null; \
	try { \
		$lock = [IO.File]::Open($env:STUARTY_UPDATE_SETUP, 'Open', 'Read', 'Read'); \
		$hash = [Security.Cryptography.SHA256]::Create().ComputeHash($lock); \
		if ([BitConverter]::ToString($hash).Replace('-', '') -eq $env:STUARTY_UPDATE_SHA256) { \
			$setup = Start-Process -FilePath $env:STUARTY_UPDATE_SETUP \
				-ArgumentList $env:STUARTY_UPDATE_SETUP_ARGS -WindowStyle Hidden -PassThru -ErrorAction Stop; \
			$null = $setup.Handle; $setup.WaitForExit(); $code = $setup.ExitCode \
		} \
	} catch {} finally { if ($lock) { $lock.Dispose() } }; \
	$target = $env:STUARTY_UPDATE_APP; \
	if ($code -ne 0 -or -not (Test-Path -LiteralPath $target)) { $target = $env:STUARTY_UPDATE_FALLBACK }; \
	if ($env:STUARTY_UPDATE_APP_ARGS) { \
		Start-Process -FilePath $target -ArgumentList $env:STUARTY_UPDATE_APP_ARGS \
	} else { \
		Start-Process -FilePath $target \
	}; \
	Remove-Item -LiteralPath $env:STUARTY_UPDATE_SETUP -Force -ErrorAction SilentlyContinue; \
	try { [IO.Directory]::Delete((Split-Path -Parent $env:STUARTY_UPDATE_SETUP)) } catch {}";

struct InstallerRun<'a> {
	wait_pid: u32,
	setup: &'a Path,
	sha256: &'a str,
	setup_args: &'a str,
	app: &'a Path,
	fallback_app: &'a Path,
	args: &'a [OsString],
}

fn spawn_installer_helper(run: &InstallerRun<'_>) -> Result<Child, String> {
	hidden_command(system_tool("WindowsPowerShell\\v1.0\\powershell.exe", "powershell"))
		.args(["-NoProfile", "-NonInteractive", "-Command", INSTALL_SCRIPT])
		.env("STUARTY_UPDATE_PID", run.wait_pid.to_string())
		.env("STUARTY_UPDATE_SETUP", run.setup)
		.env("STUARTY_UPDATE_SHA256", run.sha256)
		.env("STUARTY_UPDATE_SETUP_ARGS", run.setup_args)
		.env("STUARTY_UPDATE_APP", run.app)
		.env("STUARTY_UPDATE_FALLBACK", run.fallback_app)
		.env("STUARTY_UPDATE_APP_ARGS", relaunch_arguments(run.args))
		.stdin(Stdio::null())
		.stdout(Stdio::null())
		.stderr(Stdio::null())
		.spawn()
		.map_err(|err| format!("Cannot schedule installer: {err}"))
}

/// The command line of the Inno Setup program. A folder that could end its quoted value is refused, because the rest of
/// it would be read as more options.
fn setup_arguments(dir: &Path, all_users: bool) -> Result<String, String> {
	let folder = dir
		.to_str()
		.filter(|folder| !folder.contains(|c: char| c == '"' || c.is_control()))
		.ok_or_else(|| format!("Cannot update the app in the folder {}.", dir.display()))?;
	let scope = if all_users { "/ALLUSERS" } else { "/CURRENTUSER" };

	Ok(format!(
		"/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /SP- {scope} /DIR=\"{folder}\""
	))
}

/// The command line that starts the new version with the arguments of this one. `Start-Process` puts what it is given on
/// the command line as it is, also the items of an array, so the quoting is done here.
fn relaunch_arguments(args: &[OsString]) -> String {
	args.iter()
		.map(|arg| quote_argument(&arg.to_string_lossy()))
		.collect::<Vec<_>>()
		.join(" ")
}

/// Quotes one argument so that a Windows program reads it back unchanged (the rules of `CommandLineToArgvW`): a quote
/// is escaped, and backslashes are doubled only where they come before a quote.
fn quote_argument(arg: &str) -> String {
	if !arg.is_empty() && !arg.contains(|c: char| c == '"' || c.is_whitespace()) {
		return arg.to_owned();
	}

	let mut quoted = String::from('"');
	let mut backslashes = 0;
	for c in arg.chars() {
		if c == '"' {
			quoted.extend(std::iter::repeat_n('\\', backslashes + 1));
		}
		backslashes = if c == '\\' { backslashes + 1 } else { 0 };
		quoted.push(c);
	}
	quoted.extend(std::iter::repeat_n('\\', backslashes));
	quoted.push('"');
	quoted
}

fn is_leftover(file_name: &str, exe_name: &str) -> bool {
	let Some(rest) = file_name.strip_prefix(exe_name) else {
		return false;
	};
	let numbered = |suffix: &str| {
		rest.strip_prefix('.')
			.and_then(|r| r.strip_suffix(suffix))
			.is_some_and(|n| !n.is_empty() && n.bytes().all(|b| b.is_ascii_digit()))
	};
	rest == ".old" || numbered(".old") || numbered(".download")
}

fn cleanup_leftovers(exe: &Path) -> usize {
	let Some((dir, exe_name)) = exe.parent().zip(exe.file_name().and_then(|n| n.to_str())) else {
		return 0;
	};
	let Ok(entries) = std::fs::read_dir(dir) else {
		return 0;
	};
	entries
		.flatten()
		.filter(|e| e.file_name().to_str().is_some_and(|n| is_leftover(n, exe_name)))
		.filter(|e| std::fs::remove_file(e.path()).is_err())
		.count()
}

fn cleanup_stale_temp_dirs() {
	let Ok(entries) = std::fs::read_dir(std::env::temp_dir()) else {
		return;
	};
	for entry in entries.flatten() {
		let stale = entry.file_name().to_string_lossy().starts_with(TEMP_DIR_PREFIX)
			&& entry
				.metadata()
				.and_then(|m| m.modified())
				.ok()
				.and_then(|m| m.elapsed().ok())
				.is_some_and(|age| age > Duration::from_secs(24 * 3600));
		if stale {
			let _ = std::fs::remove_dir_all(entry.path());
		}
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	const SHA256_ABC: &str = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad";

	#[test]
	fn parses_semver_and_rejects_prerelease() {
		let v1 = SemVer::parse("v0.67.0");
		let v2 = SemVer::parse("0.68.0");
		assert!(v2 > v1);
		assert!(SemVer::parse("v0.68.0-rc.1").is_none());
	}

	#[test]
	fn plans_official_release_and_rejects_untrusted_urls() {
		let asset_name = if cfg!(target_os = "windows") {
			"stuarty-desktop-0-68-0.exe"
		} else if cfg!(target_os = "macos") {
			"stuarty-desktop-0-68-0-arm64.dmg"
		} else {
			"stuarty-desktop-0-68-0.AppImage"
		};
		let url = format!("https://github.com/AlexGalhardo/stuarty/releases/download/v0.68.0/{asset_name}");
		let feed_url = "https://github.com/AlexGalhardo/stuarty/releases/download/v0.68.0/feed.json";
		let body = serde_json::json!({
			"tag_name": "v0.68.0",
			"assets": [{
				"name": asset_name,
				"browser_download_url": url,
				"size": 1024,
				"digest": format!("sha256:{SHA256_ABC}"),
			}, {
				"name": "feed.json",
				"browser_download_url": feed_url,
				"size": 512,
			}]
		})
		.to_string();

		let plan = match plan_update(&body, "0.67.0") {
			Ok(Some(p)) => p,
			other => panic!("expected update plan, got {other:?}"),
		};
		assert_eq!(plan.version, "0.68.0");
		assert_eq!(plan.sha256.as_deref(), Some(SHA256_ABC));
		assert_eq!(plan.feed_url.as_deref(), Some(feed_url));

		let hostile_feed = serde_json::json!({
			"tag_name": "v0.68.0",
			"assets": [{
				"name": asset_name,
				"browser_download_url": url,
				"size": 1024,
				"digest": format!("sha256:{SHA256_ABC}"),
			}, {
				"name": "feed.json",
				"browser_download_url": "https://evil.example/feed.json",
				"size": 512,
			}]
		})
		.to_string();
		let plan_without_feed = match plan_update(&hostile_feed, "0.67.0") {
			Ok(Some(p)) => p,
			other => panic!("expected update plan with filtered feed_url, got {other:?}"),
		};
		assert_eq!(plan_without_feed.feed_url, None);

		let evil = serde_json::json!({
			"tag_name": "v0.68.0",
			"assets": [{
				"name": asset_name,
				"browser_download_url": format!("https://evil.example/{asset_name}"),
				"size": 1024,
				"digest": format!("sha256:{SHA256_ABC}"),
			}]
		})
		.to_string();
		assert!(plan_update(&evil, "0.67.0").is_err());
	}

	#[test]
	fn parses_checksums_txt_and_formats_progress() {
		let txt = format!("{SHA256_ABC}  stuarty-desktop-0-68-0.exe\n");
		assert_eq!(
			parse_checksums_txt(&txt, "stuarty-desktop-0-68-0.exe").as_deref(),
			Some(SHA256_ABC)
		);
		let total = 65 * 1024 * 1024;
		assert_eq!(progress_label(total / 2, total, false), "50% · 32.5 / 65.0 MB");
		assert_eq!(progress_label(total, total, true), "100%");
		assert_eq!(progress_label(0, 0, false), "0%");
	}

	/// SDD-007 T-35: a header, a comment or a broken line of `checksums.txt` does not hide the digest below it.
	#[test]
	fn checksums_txt_skips_what_is_not_an_entry() {
		let other = "0".repeat(64);
		let txt = format!(
			"\n# SHA-256 of the release\n\t\nbroken\n{other}  other.exe\nshort  app.exe\n{SHA256_ABC}  app.exe extra\n{}  *app.exe\n",
			SHA256_ABC.to_ascii_uppercase()
		);

		assert_eq!(parse_checksums_txt(&txt, "app.exe").as_deref(), Some(SHA256_ABC));
		assert_eq!(parse_checksums_txt(&txt, "missing.exe"), None);
		assert_eq!(parse_checksums_txt("", "app.exe"), None);
		assert_eq!(parse_checksums_txt(&format!("#{SHA256_ABC}  app.exe"), "app.exe"), None);
	}

	/// The page of a release opens in the system browser, so an address of the answer is used only when it is the page
	/// of this very release.
	#[test]
	fn the_release_page_is_the_official_one_or_the_latest() {
		let page = |html_url: &str| {
			let body = serde_json::json!({"tag_name": "v0.68.0", "html_url": html_url}).to_string();
			match plan_update(&body, "0.67.0") {
				Ok(Some(plan)) => plan.html_url,
				other => panic!("expected a plan for {html_url:?}, got {other:?}"),
			}
		};
		let official = "https://github.com/AlexGalhardo/stuarty/releases/tag/v0.68.0";

		assert_eq!(page(official), official);
		for hostile in [
			"",
			"file:///C:/Windows/System32/calc.exe",
			"javascript:alert(1)",
			"http://github.com/AlexGalhardo/stuarty/releases/tag/v0.68.0",
			"https://evil.example/AlexGalhardo/stuarty/releases/tag/v0.68.0",
			"https://github.com.evil.example/AlexGalhardo/stuarty/releases/tag/v0.68.0",
			"https://github.com/evil/stuarty/releases/tag/v0.68.0",
			"https://github.com/AlexGalhardo/stuarty/releases/tag/v0.68.1",
			"https://github.com/AlexGalhardo/stuarty/releases/tag/v0.68.0?next=//evil.example",
		] {
			assert_eq!(page(hostile), GITHUB_LATEST_RELEASE_PAGE, "{hostile}");
		}
	}

	#[test]
	fn only_https_addresses_of_github_are_requested() {
		for url in [
			GITHUB_LATEST_RELEASE_API,
			"https://github.com/AlexGalhardo/stuarty/releases/download/v0.68.0/checksums.txt",
			"https://objects.githubusercontent.com/a?sig=b%2Fc&x=1",
			"https://release-assets.githubusercontent.com/a?sig=b",
		] {
			assert!(is_trusted_url(url), "{url}");
		}
		for url in [
			"",
			"http://github.com/a",
			"file:///etc/passwd",
			"https://evil.example/a",
			"https://github.com.evil.example/a",
			"https://evil.example/github.com",
			"https://github.com@evil.example/a",
			"https://github.com\\@evil.example/a",
			"https://github.com:444/a",
			"https://raw.githubusercontent.com/evil/repo/main/a",
			"https://github.com/a b",
			"https://github.com/a\nb",
		] {
			assert!(!is_trusted_url(url), "{url:?}");
		}
	}

	/// SDD-007 T-35: a redirect to another host is refused before anything is sent there.
	#[test]
	fn a_redirect_leaves_no_trusted_host() {
		let storage = "https://release-assets.githubusercontent.com/file?sig=1";
		let mut requested = Vec::new();
		let followed = follow_trusted("https://github.com/file", |url| {
			requested.push(url.to_owned());
			Ok(if url == storage {
				Hop::Done
			} else {
				Hop::Redirect(storage.to_owned())
			})
		});
		assert_eq!(followed, Ok(()));
		assert_eq!(requested, ["https://github.com/file", storage]);

		for hostile in ["https://evil.example/file", "http://github.com/file", "/relative"] {
			let mut requests = 0;
			let refused = follow_trusted("https://github.com/file", |_| {
				requests += 1;
				Ok(Hop::Redirect(hostile.to_owned()))
			});
			assert!(refused.is_err(), "{hostile}");
			assert_eq!(requests, 1, "{hostile}");
		}
	}

	#[test]
	fn a_redirect_loop_ends() {
		let mut requests = 0;
		let looped = follow_trusted("https://github.com/file", |url| {
			requests += 1;
			Ok(Hop::Redirect(url.to_owned()))
		});

		assert!(looped.is_err());
		assert_eq!(requests, MAX_REDIRECTS + 1);
	}

	/// The options that keep a request on HTTPS, away from a proxy and from the redirects curl would follow by itself.
	#[test]
	fn curl_ignores_the_configuration_of_the_machine() {
		let args = curl_arguments("https://github.com/file", &["--max-time", "12"]);
		let value_of = |name: &str| args.iter().skip_while(|arg| **arg != name).nth(1).copied();

		assert_eq!(
			args.first(),
			Some(&"-q"),
			"curl reads .curlrc unless -q is the first argument"
		);
		assert_eq!(value_of("--proto"), Some("=https"));
		assert_eq!(value_of("--proxy"), Some(""));
		assert_eq!(value_of("--max-time"), Some("12"));
		assert_eq!(args.last(), Some(&"https://github.com/file"));
		assert!(value_of("-w").is_some_and(|format| format.contains(CURL_REPORT)));
		assert!(
			!args.iter().any(
				|arg| *arg == "--location" || (arg.starts_with('-') && !arg.starts_with("--") && arg.contains('L'))
			),
			"{args:?}"
		);
	}

	#[test]
	fn reads_how_a_request_ended() {
		assert_eq!(parse_curl_report("\nstuarty-curl-report 200 \n"), Ok(Hop::Done));
		assert_eq!(
			parse_curl_report("\nstuarty-curl-report 302 https://github.com/a?b=1\n"),
			Ok(Hop::Redirect("https://github.com/a?b=1".to_owned()))
		);
		for report in [
			"",
			"\nstuarty-curl-report 304 \n",
			"\nstuarty-curl-report 000 \n",
			"\nstuarty-curl-report",
		] {
			assert!(parse_curl_report(report).is_err(), "{report:?}");
		}
	}

	#[test]
	fn setup_arguments_refuse_a_folder_that_adds_options() {
		assert_eq!(
			setup_arguments(Path::new(r"C:\Program Files\Stuarty"), true).as_deref(),
			Ok(r#"/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /SP- /ALLUSERS /DIR="C:\Program Files\Stuarty""#)
		);
		for folder in ["C:\\a\" /LOG=\"C:\\b", "C:\\a\nb", "C:\\a\rb", "C:\\a\0b"] {
			assert!(setup_arguments(Path::new(folder), false).is_err(), "{folder:?}");
		}
	}

	#[test]
	fn relaunch_arguments_survive_the_command_line() {
		let args = [
			"--route",
			"project:a b",
			"",
			r"C:\dir with space\",
			r#"say "hi""#,
			r"plain\path",
		]
		.map(OsString::from);

		assert_eq!(
			relaunch_arguments(&args),
			r#"--route "project:a b" "" "C:\dir with space\\" "say \"hi\"" plain\path"#
		);
		assert_eq!(relaunch_arguments(&[]), "");
	}

	/// SDD-007 T-35 (Plan 013): an artifact whose SHA-256 matches on disk is still refused when `feed.json` is
	/// missing from the release.
	#[test]
	fn refuses_artifact_with_valid_sha256_when_feed_is_missing() -> Result<(), String> {
		let dir = create_staging_dir(&std::env::temp_dir())?;
		let artifact = dir.join("stuarty-desktop-0-68-0.exe");
		std::fs::write(&artifact, b"abc").map_err(|err| err.to_string())?;
		// Proves the artifact's SHA-256 itself is valid ("abc" -> SHA256_ABC).
		let sha_ok = verify_file(&artifact, 3, SHA256_ABC);
		discard_download(&artifact, InstallKind::Installer { all_users: false });
		sha_ok?;

		let plan = UpdatePlan {
			tag: "v0.68.0".to_owned(),
			version: "0.68.0".to_owned(),
			asset_name: "stuarty-desktop-0-68-0.exe".to_owned(),
			url: "https://github.com/AlexGalhardo/stuarty/releases/download/v0.68.0/stuarty-desktop-0-68-0.exe"
				.to_owned(),
			html_url: GITHUB_LATEST_RELEASE_PAGE.to_owned(),
			size: 3,
			sha256: Some(SHA256_ABC.to_owned()),
			checksums_url: None,
			feed_url: None,
		};

		let mut verifier_called = false;
		let Err(err) = verify_update_feed(
			&plan,
			SHA256_ABC,
			Path::new("stuarty-desktop.exe"),
			|_| unreachable!("must not fetch when feed_url is missing"),
			|_, _, _, _, _, _| {
				verifier_called = true;
				Ok(())
			},
		) else {
			panic!("missing feed.json must be refused even with a valid SHA-256");
		};

		assert!(!verifier_called);
		assert!(err.contains("feed.json"), "unexpected error: {err}");
		Ok(())
	}

	/// SDD-007 T-35 (Plan 013): an artifact with a right SHA-256 and a wrong or missing Ed25519 signature is refused,
	/// and the temporary `feed.json` is cleaned up.
	#[test]
	fn refuses_artifact_with_valid_sha256_when_ed25519_signature_fails_or_is_missing() -> Result<(), String> {
		let dir = create_staging_dir(&std::env::temp_dir())?;
		let artifact = dir.join("stuarty-desktop-0-68-0.exe");
		std::fs::write(&artifact, b"abc").map_err(|err| err.to_string())?;
		let sha_ok = verify_file(&artifact, 3, SHA256_ABC);
		discard_download(&artifact, InstallKind::Installer { all_users: false });
		sha_ok?;

		let plan = UpdatePlan {
			tag: "v0.68.0".to_owned(),
			version: "0.68.0".to_owned(),
			asset_name: "stuarty-desktop-0-68-0.exe".to_owned(),
			url: "https://github.com/AlexGalhardo/stuarty/releases/download/v0.68.0/stuarty-desktop-0-68-0.exe"
				.to_owned(),
			html_url: GITHUB_LATEST_RELEASE_PAGE.to_owned(),
			size: 3,
			sha256: Some(SHA256_ABC.to_owned()),
			checksums_url: None,
			feed_url: Some("https://github.com/AlexGalhardo/stuarty/releases/download/v0.68.0/feed.json".to_owned()),
		};

		for (label, verifier_err) in [
			(
				"wrong signature",
				"Ed25519 update signature verification failed: update: artifact signature is not valid",
			),
			(
				"missing signature",
				"Ed25519 update signature verification failed: update: the feed is malformed",
			),
		] {
			let mut seen_feed_path = None;
			let Err(err) = verify_update_feed(
				&plan,
				SHA256_ABC,
				Path::new("stuarty-desktop.exe"),
				|_| Ok(r#"{"payload":"e30=","signature":"bad"}"#.to_owned()),
				|_, feed_path, version, asset, sha256, size| {
					assert!(
						feed_path.is_file(),
						"{label}: staged feed file must exist during verify"
					);
					assert_eq!(version, "0.68.0");
					assert_eq!(asset, "stuarty-desktop-0-68-0.exe");
					assert_eq!(sha256, SHA256_ABC);
					assert_eq!(size, 3);
					seen_feed_path = Some(feed_path.to_path_buf());
					Err(verifier_err.to_owned())
				},
			) else {
				panic!("wrong or missing Ed25519 signature must be refused");
			};

			assert!(err.contains("signature") || err.contains("malformed"), "{label}: {err}");
			let Some(staged) = seen_feed_path else {
				panic!("verifier must be invoked with staged feed.json");
			};
			assert!(!staged.exists(), "{label}: staged feed.json must be removed on Drop");
		}

		Ok(())
	}

	/// SDD-007 T-35: a valid signed `feed.json` passes the verifier and cleans up its temporary file.
	#[test]
	fn accepts_artifact_when_feed_and_ed25519_signature_verify() {
		let plan = UpdatePlan {
			tag: "v0.68.0".to_owned(),
			version: "0.68.0".to_owned(),
			asset_name: "stuarty-desktop-0-68-0.exe".to_owned(),
			url: "https://github.com/AlexGalhardo/stuarty/releases/download/v0.68.0/stuarty-desktop-0-68-0.exe"
				.to_owned(),
			html_url: GITHUB_LATEST_RELEASE_PAGE.to_owned(),
			size: 3,
			sha256: Some(SHA256_ABC.to_owned()),
			checksums_url: None,
			feed_url: Some("https://github.com/AlexGalhardo/stuarty/releases/download/v0.68.0/feed.json".to_owned()),
		};

		let mut seen_feed_path = None;
		let verified = verify_update_feed(
			&plan,
			SHA256_ABC,
			Path::new("stuarty-desktop.exe"),
			|_| Ok(r#"{"payload":"e30=","signature":"good"}"#.to_owned()),
			|_, feed_path, _, _, _, _| {
				let raw = std::fs::read_to_string(feed_path).map_err(|err| err.to_string())?;
				assert_eq!(raw, r#"{"payload":"e30=","signature":"good"}"#);
				seen_feed_path = Some(feed_path.to_path_buf());
				Ok(())
			},
		);

		assert_eq!(verified, Ok(()));
		let Some(staged) = seen_feed_path else {
			panic!("verifier must receive staged feed.json");
		};
		assert!(!staged.exists(), "staged feed.json must be removed after verify");
	}

	#[test]
	fn refuses_untrusted_feed_url_even_on_manual_plan() {
		let plan = UpdatePlan {
			tag: "v0.68.0".to_owned(),
			version: "0.68.0".to_owned(),
			asset_name: "stuarty-desktop-0-68-0.exe".to_owned(),
			url: "https://github.com/AlexGalhardo/stuarty/releases/download/v0.68.0/stuarty-desktop-0-68-0.exe"
				.to_owned(),
			html_url: GITHUB_LATEST_RELEASE_PAGE.to_owned(),
			size: 3,
			sha256: Some(SHA256_ABC.to_owned()),
			checksums_url: None,
			feed_url: Some("https://evil.example/feed.json".to_owned()),
		};

		assert!(
			verify_update_feed(
				&plan,
				SHA256_ABC,
				Path::new("stuarty-desktop.exe"),
				|_| unreachable!("untrusted feed URL must never be fetched"),
				|_, _, _, _, _, _| unreachable!("untrusted feed URL must never reach verifier"),
			)
			.is_err()
		);
	}

	#[test]
	fn parse_verify_output_checks_ok_version_and_sha256() {
		let good = format!(r#"{{"ok":true,"version":"0.68.0","platform":"windows-amd64","sha256":"{SHA256_ABC}"}}"#);
		assert_eq!(parse_verify_output(good.as_bytes(), "0.68.0", SHA256_ABC), Ok(()));

		let not_ok = format!(r#"{{"ok":false,"version":"0.68.0","sha256":"{SHA256_ABC}"}}"#);
		assert!(parse_verify_output(not_ok.as_bytes(), "0.68.0", SHA256_ABC).is_err());

		let wrong_version = format!(r#"{{"ok":true,"version":"0.67.0","sha256":"{SHA256_ABC}"}}"#);
		assert!(parse_verify_output(wrong_version.as_bytes(), "0.68.0", SHA256_ABC).is_err());

		let wrong_sha = format!(r#"{{"ok":true,"version":"0.68.0","sha256":"{}"}}"#, "0".repeat(64));
		assert!(parse_verify_output(wrong_sha.as_bytes(), "0.68.0", SHA256_ABC).is_err());

		assert!(parse_verify_output(b"not-json", "0.68.0", SHA256_ABC).is_err());
	}

	static TEST_DIR_SEQ: AtomicU64 = AtomicU64::new(0);
	static CANCEL_LOCK: std::sync::Mutex<()> = std::sync::Mutex::new(());

	struct TestDir(PathBuf);

	impl TestDir {
		fn new(label: &str) -> Result<Self, String> {
			let seq = TEST_DIR_SEQ.fetch_add(1, Ordering::Relaxed);
			let nanos = SystemTime::now().duration_since(UNIX_EPOCH).map_or(0, |d| d.as_nanos());
			let path = std::env::temp_dir().join(format!(
				"stuarty-updater-test-{label}-{}-{seq}-{nanos}",
				std::process::id()
			));
			std::fs::create_dir_all(&path).map_err(|err| format!("create test dir: {err}"))?;
			Ok(Self(path))
		}

		fn join(&self, name: &str) -> PathBuf {
			self.0.join(name)
		}
	}

	impl Drop for TestDir {
		fn drop(&mut self) {
			let _ = std::fs::remove_dir_all(&self.0);
		}
	}

	struct ResetCancel;

	impl Drop for ResetCancel {
		fn drop(&mut self) {
			CANCELLED.store(false, Ordering::SeqCst);
		}
	}

	/// A reader that yields fixed chunks and invokes an optional hook after the first chunk.
	struct ChunkedReader<'a, F: FnMut()> {
		chunks: &'a [&'a [u8]],
		index: usize,
		after_first: Option<F>,
	}

	impl<F: FnMut()> Read for ChunkedReader<'_, F> {
		fn read(&mut self, buf: &mut [u8]) -> std::io::Result<usize> {
			let Some(chunk) = self.chunks.get(self.index) else {
				return Ok(0);
			};
			self.index += 1;
			let count = chunk.len().min(buf.len());
			buf[..count].copy_from_slice(&chunk[..count]);
			if self.index == 1
				&& let Some(hook) = self.after_first.as_mut()
			{
				hook();
			}
			Ok(count)
		}
	}

	#[test]
	fn stream_to_file_handles_exact_size_overflow_and_cancellation() -> Result<(), String> {
		let _serial = match CANCEL_LOCK.lock() {
			Ok(guard) => guard,
			Err(err) => panic!("cancel lock poisoned: {err}"),
		};
		let _reset = ResetCancel;
		CANCELLED.store(false, Ordering::SeqCst);

		let dir = TestDir::new("stream")?;
		let exact = dir.join("exact.bin");
		let reported = std::cell::RefCell::new(Vec::new());
		let mut reader = ChunkedReader::<fn()> {
			chunks: &[b"ab", b"c"],
			index: 0,
			after_first: None,
		};
		stream_to_file(&mut reader, &exact, 3, &|received| {
			reported.borrow_mut().push(received);
		})?;
		assert_eq!(*reported.borrow(), [2, 3]);
		assert_eq!(std::fs::read(&exact).map_err(|err| err.to_string())?, b"abc");

		let overflow = dir.join("overflow.bin");
		let mut oversized = std::io::Cursor::new(b"abcd");
		let Err(err) = stream_to_file(&mut oversized, &overflow, 3, &|_| {}) else {
			panic!("stream_to_file must reject streams larger than expected");
		};
		assert!(err.contains("exceeded"), "unexpected overflow error: {err}");

		let cancelled = dir.join("cancelled.bin");
		let mut cancelling = ChunkedReader {
			chunks: &[b"ab", b"c"],
			index: 0,
			after_first: Some(cancel),
		};
		let Err(err) = stream_to_file(&mut cancelling, &cancelled, 3, &|_| {}) else {
			panic!("stream_to_file must stop on mid-stream cancellation");
		};
		assert!(err.contains("cancelled"), "unexpected cancel error: {err}");
		assert_eq!(cancelling.index, 1, "must not read further chunks after cancel");

		Ok(())
	}

	#[test]
	fn lock_verified_detects_truncation_and_sha256_mismatch() -> Result<(), String> {
		let dir = TestDir::new("lock-verified")?;
		let valid = dir.join("valid.bin");
		std::fs::write(&valid, b"abc").map_err(|err| err.to_string())?;
		let _guard = lock_verified(&valid, 3, &SHA256_ABC.to_ascii_uppercase())?;
		drop(_guard);

		let wrong = dir.join("wrong.bin");
		std::fs::write(&wrong, b"abd").map_err(|err| err.to_string())?;
		let Err(err) = lock_verified(&wrong, 3, SHA256_ABC) else {
			panic!("lock_verified must reject a SHA-256 mismatch");
		};
		assert!(err.contains("SHA-256"), "unexpected mismatch error: {err}");

		let truncated = dir.join("truncated.bin");
		std::fs::write(&truncated, b"ab").map_err(|err| err.to_string())?;
		let Err(err) = lock_verified(&truncated, 3, SHA256_ABC) else {
			panic!("lock_verified must reject a truncated file");
		};
		assert!(err.contains("incomplete"), "unexpected truncation error: {err}");

		let missing = dir.join("missing.bin");
		assert!(lock_verified(&missing, 3, SHA256_ABC).is_err());

		Ok(())
	}

	#[test]
	fn swap_and_launch_succeeds_rolls_back_and_falls_back_on_locked_old() -> Result<(), String> {
		let dir = TestDir::new("swap")?;

		// Success path: exe becomes new bytes, previous exe moves to .old.
		let exe = dir.join("app-ok.exe");
		let dl = dir.join("app-ok.exe.download");
		std::fs::write(&exe, b"old-build").map_err(|err| err.to_string())?;
		std::fs::write(&dl, b"abc").map_err(|err| err.to_string())?;
		let mut launched_path = None;
		swap_and_launch(&exe, &dl, 3, SHA256_ABC, |path| {
			launched_path = Some(path.to_path_buf());
			Ok(())
		})?;
		assert_eq!(launched_path.as_deref(), Some(exe.as_path()));
		assert_eq!(std::fs::read(&exe).map_err(|err| err.to_string())?, b"abc");
		assert_eq!(
			std::fs::read(sibling(&exe, ".old")).map_err(|err| err.to_string())?,
			b"old-build"
		);
		assert!(!dl.exists());

		// Launch-failure rollback: exe restored to old bytes, download returned.
		let exe_rb = dir.join("app-rb.exe");
		let dl_rb = dir.join("app-rb.exe.download");
		std::fs::write(&exe_rb, b"old-build").map_err(|err| err.to_string())?;
		std::fs::write(&dl_rb, b"abc").map_err(|err| err.to_string())?;
		let Err(err) = swap_and_launch(&exe_rb, &dl_rb, 3, SHA256_ABC, |_| Err("boom".to_owned())) else {
			panic!("launch failure must return Err");
		};
		assert_eq!(err, "boom");
		assert_eq!(std::fs::read(&exe_rb).map_err(|err| err.to_string())?, b"old-build");
		assert_eq!(std::fs::read(&dl_rb).map_err(|err| err.to_string())?, b"abc");
		assert!(!sibling(&exe_rb, ".old").exists());

		// Existing locked/unremovable .old falls back to .<pid>.old.
		let exe_lock = dir.join("app-lock.exe");
		let dl_lock = dir.join("app-lock.exe.download");
		let stuck_old = sibling(&exe_lock, ".old");
		std::fs::write(&exe_lock, b"old-build").map_err(|err| err.to_string())?;
		std::fs::write(&dl_lock, b"abc").map_err(|err| err.to_string())?;
		#[cfg(windows)]
		let _held_old = {
			use std::os::windows::fs::OpenOptionsExt as _;
			std::fs::write(&stuck_old, b"previous-old").map_err(|err| err.to_string())?;
			std::fs::OpenOptions::new()
				.read(true)
				.share_mode(0)
				.open(&stuck_old)
				.map_err(|err| err.to_string())?
		};
		#[cfg(not(windows))]
		std::fs::create_dir(&stuck_old).map_err(|err| err.to_string())?;

		swap_and_launch(&exe_lock, &dl_lock, 3, SHA256_ABC, |_| Ok(()))?;
		let pid_old = sibling(&exe_lock, &format!(".{}.old", std::process::id()));
		assert_eq!(std::fs::read(&exe_lock).map_err(|err| err.to_string())?, b"abc");
		assert_eq!(std::fs::read(&pid_old).map_err(|err| err.to_string())?, b"old-build");

		Ok(())
	}

	#[test]
	fn staged_update_drop_discards_only_when_not_handed_over() -> Result<(), String> {
		let dir = TestDir::new("staged-drop")?;

		// Portable + not handed over -> removes file, keeps parent directory.
		let portable_file = dir.join("stuarty-desktop.exe.1.download");
		std::fs::write(&portable_file, b"abc").map_err(|err| err.to_string())?;
		{
			let _staged = StagedUpdate {
				version: "0.68.0".to_owned(),
				kind: InstallKind::Portable,
				exe: dir.join("stuarty-desktop.exe"),
				file: portable_file.clone(),
				size: 3,
				sha256: SHA256_ABC.to_owned(),
				handed_over: false,
			};
		}
		assert!(!portable_file.exists());
		assert!(dir.0.exists());

		// Installer + not handed over -> removes file and empty staging subfolder.
		let staging = dir.join("staging");
		std::fs::create_dir(&staging).map_err(|err| err.to_string())?;
		let installer_file = staging.join("setup.exe");
		std::fs::write(&installer_file, b"abc").map_err(|err| err.to_string())?;
		{
			let _staged = StagedUpdate {
				version: "0.68.0".to_owned(),
				kind: InstallKind::Installer { all_users: false },
				exe: dir.join("stuarty-desktop.exe"),
				file: installer_file.clone(),
				size: 3,
				sha256: SHA256_ABC.to_owned(),
				handed_over: false,
			};
		}
		assert!(!installer_file.exists());
		assert!(!staging.exists());

		// Handed over -> keeps file on disk.
		let kept = dir.join("kept.exe");
		std::fs::write(&kept, b"abc").map_err(|err| err.to_string())?;
		{
			let _staged = StagedUpdate {
				version: "0.68.0".to_owned(),
				kind: InstallKind::Portable,
				exe: dir.join("stuarty-desktop.exe"),
				file: kept.clone(),
				size: 3,
				sha256: SHA256_ABC.to_owned(),
				handed_over: true,
			};
		}
		assert!(kept.exists());

		Ok(())
	}

	#[test]
	fn one_at_a_time_blocks_concurrent_acquisition_until_dropped() -> Result<(), String> {
		let first = OneAtATime::acquire()?;
		let Err(err) = OneAtATime::acquire() else {
			panic!("second concurrent acquisition must fail");
		};
		assert!(err.contains("already being downloaded"), "unexpected error: {err}");
		drop(first);

		let _second = OneAtATime::acquire()?;
		Ok(())
	}

	#[test]
	fn detect_install_kind_distinguishes_portable_and_inno_setup() -> Result<(), String> {
		let dir = TestDir::new("install-kind")?;
		let exe = dir.join(INSTALLED_EXE_NAME);
		std::fs::write(&exe, b"exe").map_err(|err| err.to_string())?;

		// Writable dir without unins*.dat -> Portable.
		assert_eq!(detect_install_kind(&exe), InstallKind::Portable);

		// Unrelated unins*.dat -> still Portable.
		let unins = dir.join("unins000.dat");
		std::fs::write(&unins, b"some other app id").map_err(|err| err.to_string())?;
		assert_eq!(detect_install_kind(&exe), InstallKind::Portable);

		// Matching INSTALLER_APP_ID in unins*.dat -> Installer (current user because dir is writable).
		let mut header = b"Inno Setup Uninstall Log ".to_vec();
		header.extend_from_slice(INSTALLER_APP_ID);
		std::fs::write(&unins, header).map_err(|err| err.to_string())?;
		assert_eq!(detect_install_kind(&exe), InstallKind::Installer { all_users: false });

		// Different executable name even beside unins*.dat -> Portable.
		let custom_exe = dir.join("custom-name.exe");
		std::fs::write(&custom_exe, b"exe").map_err(|err| err.to_string())?;
		assert_eq!(detect_install_kind(&custom_exe), InstallKind::Portable);

		// Path without parent falls back to Installer { all_users: true }.
		assert_eq!(
			detect_install_kind(Path::new("")),
			InstallKind::Installer { all_users: true }
		);

		Ok(())
	}

	#[test]
	fn plan_update_handles_checksums_fallback_draft_prerelease_and_oversized() -> Result<(), String> {
		let asset_name = if cfg!(target_os = "windows") {
			"stuarty-desktop-0-68-0.exe"
		} else if cfg!(target_os = "macos") {
			"stuarty-desktop-0-68-0-arm64.dmg"
		} else {
			"stuarty-desktop-0-68-0.AppImage"
		};
		let url = format!("https://github.com/{GITHUB_REPO}/releases/download/v0.68.0/{asset_name}");
		let checksums_url = format!("https://github.com/{GITHUB_REPO}/releases/download/v0.68.0/checksums.txt");

		// Draft and prerelease releases are ignored.
		for flag in ["draft", "prerelease"] {
			let body = serde_json::json!({
				"tag_name": "v0.68.0",
				flag: true,
				"assets": [{ "name": asset_name, "browser_download_url": url, "size": 1024 }]
			})
			.to_string();
			assert_eq!(plan_update(&body, "0.67.0")?, None, "{flag} must be skipped");
		}

		// Oversized and zero-sized assets are refused.
		for bad_size in [0_u64, MAX_ASSET_BYTES + 1] {
			let body = serde_json::json!({
				"tag_name": "v0.68.0",
				"assets": [{ "name": asset_name, "browser_download_url": url, "size": bad_size }]
			})
			.to_string();
			assert!(plan_update(&body, "0.67.0").is_err(), "size {bad_size} must fail");
		}

		// Asset without inline digest falls back to official checksums.txt URL.
		let fallback_body = serde_json::json!({
			"tag_name": "v0.68.0",
			"assets": [
				{ "name": asset_name, "browser_download_url": url, "size": 2048 },
				{ "name": "checksums.txt", "browser_download_url": checksums_url, "size": 128 }
			]
		})
		.to_string();
		let Some(plan) = plan_update(&fallback_body, "0.67.0")? else {
			panic!("expected update plan with checksums.txt fallback");
		};
		assert_eq!(plan.sha256, None);
		assert_eq!(plan.checksums_url.as_deref(), Some(checksums_url.as_str()));

		// Hostile checksums.txt URL is dropped.
		let hostile_checksums = serde_json::json!({
			"tag_name": "v0.68.0",
			"assets": [
				{ "name": asset_name, "browser_download_url": url, "size": 2048 },
				{ "name": "checksums.txt", "browser_download_url": "https://evil.example/checksums.txt", "size": 128 }
			]
		})
		.to_string();
		let Some(plan) = plan_update(&hostile_checksums, "0.67.0")? else {
			panic!("expected update plan");
		};
		assert_eq!(plan.checksums_url, None);

		// Same or older version returns None.
		assert_eq!(plan_update(&fallback_body, "0.68.0")?, None);
		assert_eq!(plan_update(&fallback_body, "0.69.0")?, None);

		Ok(())
	}

	#[test]
	fn is_leftover_and_cleanup_leftovers_remove_only_updater_artifacts() -> Result<(), String> {
		let exe_name = "stuarty-desktop.exe";
		for matched in [
			"stuarty-desktop.exe.old",
			"stuarty-desktop.exe.1234.old",
			"stuarty-desktop.exe.99.download",
		] {
			assert!(is_leftover(matched, exe_name), "{matched} should be a leftover");
		}
		for kept in [
			"stuarty-desktop.exe",
			"stuarty-desktop.exe.old.bak",
			"stuarty-desktop.exe..old",
			"stuarty-desktop.exe.abc.old",
			"stuarty-desktop.exe.download",
			"other.exe.old",
		] {
			assert!(!is_leftover(kept, exe_name), "{kept} must not be a leftover");
		}

		let dir = TestDir::new("leftovers")?;
		let exe = dir.join(exe_name);
		let keep = dir.join("keep.txt");
		let old = dir.join("stuarty-desktop.exe.old");
		let pid_old = dir.join("stuarty-desktop.exe.42.old");
		let download = dir.join("stuarty-desktop.exe.42.download");
		for file in [&exe, &keep, &old, &pid_old, &download] {
			std::fs::write(file, b"x").map_err(|err| err.to_string())?;
		}

		assert_eq!(cleanup_leftovers(&exe), 0);
		assert!(exe.exists());
		assert!(keep.exists());
		assert!(!old.exists());
		assert!(!pid_old.exists());
		assert!(!download.exists());

		// An unremovable leftover (directory) is counted in the remaining return value.
		let stuck = dir.join("stuarty-desktop.exe.77.old");
		std::fs::create_dir(&stuck).map_err(|err| err.to_string())?;
		assert_eq!(cleanup_leftovers(&exe), 1);

		Ok(())
	}

	/// The whole request path against the public releases: the API, then a download that redirects to the storage host.
	#[test]
	#[ignore = "reaches GitHub"]
	fn reads_a_published_release_through_its_redirect() -> Result<(), String> {
		let release = fetch_https_text(GITHUB_LATEST_RELEASE_API)?;
		assert!(plan_update(&release, "0.0.1")?.is_some());

		let base = format!("https://github.com/{GITHUB_REPO}/releases/download/v0.66.0");
		let checksums = fetch_https_text(&format!("{base}/checksums.txt"))?;
		assert!(parse_checksums_txt(&checksums, "stuarty_0.66.0_linux_amd64.deb").is_some());

		let missing = fetch_https_text(&format!("{base}/no-such-file"));
		assert!(missing.is_err_and(|reason| reason.contains("404")));

		let plan = UpdatePlan {
			tag: "v0.66.0".to_owned(),
			version: "0.66.0".to_owned(),
			asset_name: "checksums.txt".to_owned(),
			url: format!("{base}/checksums.txt"),
			html_url: String::new(),
			size: checksums.len() as u64,
			sha256: None,
			checksums_url: None,
			feed_url: None,
		};
		let dir = create_staging_dir(&std::env::temp_dir())?;
		let file = dir.join("checksums.txt");
		let downloaded = fetch_to_file(&plan, &file, &|_| {})
			.and_then(|()| verify_file(&file, plan.size, &hex(&Sha256::digest(checksums.as_bytes()))));
		discard_download(&file, InstallKind::Installer { all_users: false });

		downloaded
	}
}
