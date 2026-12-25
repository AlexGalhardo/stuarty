//! DoClip-style in-app auto-updater for Stuarty Desktop: checks the public GitHub repository's
//! `/releases/latest`, streams the download with `0%..100%` progress, verifies exact size and SHA-256 digest,
//! and applies the update (portable atomic `.old` swap with rollback, or silent Inno Setup upgrade + relaunch).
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

/// Strictly pins downloads to `https://github.com/AlexGalhardo/stuarty/releases/download/<tag>/<asset>`.
fn is_release_asset_url(url: &str, tag: &str, asset_name: &str) -> bool {
	let plain_tag = !tag.starts_with('.')
		&& tag
			.bytes()
			.all(|b| b.is_ascii_alphanumeric() || matches!(b, b'.' | b'-' | b'_' | b'+'));
	plain_tag && url == format!("https://github.com/{GITHUB_REPO}/releases/download/{tag}/{asset_name}")
}

/// Parses a `checksums.txt` file (`<64-hex>  <filename>`) for `asset_name`.
#[must_use]
pub fn parse_checksums_txt(text: &str, asset_name: &str) -> Option<String> {
	for line in text.lines() {
		let mut parts = line.split_whitespace();
		let hash = parts.next()?;
		let name = parts.next()?;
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

	let asset = candidates
		.iter()
		.find_map(|wanted| release.assets.iter().find(|a| a.name == *wanted));

	let Some(asset) = asset else {
		return Ok(Some(UpdatePlan {
			tag: release.tag_name,
			version,
			asset_name: String::new(),
			url: String::new(),
			html_url: if release.html_url.is_empty() {
				GITHUB_LATEST_RELEASE_PAGE.to_owned()
			} else {
				release.html_url
			},
			size: 0,
			sha256: None,
			checksums_url,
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
		html_url: if release.html_url.is_empty() {
			GITHUB_LATEST_RELEASE_PAGE.to_owned()
		} else {
			release.html_url
		},
		size: asset.size,
		sha256,
		checksums_url,
	}))
}

/// Fetches `/releases/latest` JSON from GitHub's public API (respects `STUARTY_QA_UPDATE` in debug builds).
///
/// # Errors
/// Returns a readable error if offline, rate-limited, or curl/PowerShell fails.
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
				setup_args: &setup_arguments(dir, all_users),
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

fn fetch_https_text(url: &str) -> Result<String, String> {
	let out = hidden_command(system_tool("curl.exe", "curl"))
		.args([
			"-fsSL",
			"--proto",
			"=https",
			"--proto-redir",
			"=https",
			"--max-time",
			"12",
			"-H",
			"Accept: application/vnd.github+json",
			"-H",
			"User-Agent: Stuarty-Desktop-Updater",
			url,
		])
		.stdin(Stdio::null())
		.output();

	if let Ok(result) = out
		&& result.status.success()
	{
		let body = String::from_utf8_lossy(&result.stdout).into_owned();
		if !body.trim().is_empty() {
			return Ok(body);
		}
	}

	#[cfg(windows)]
	{
		let ps = hidden_command(system_tool("WindowsPowerShell\\v1.0\\powershell.exe", "powershell"))
			.args([
				"-NoProfile",
				"-NonInteractive",
				"-Command",
				"$ProgressPreference='SilentlyContinue'; \
				 (Invoke-WebRequest -UseBasicParsing -TimeoutSec 12 \
				   -Headers @{'User-Agent'='Stuarty-Desktop-Updater';'Accept'='application/vnd.github+json'} \
				   -Uri $env:STUARTY_UPD_URL).Content",
			])
			.env("STUARTY_UPD_URL", url)
			.stdin(Stdio::null())
			.output()
			.map_err(|err| format!("Failed to reach GitHub Releases: {err}"))?;
		if ps.status.success() {
			let body = String::from_utf8_lossy(&ps.stdout).into_owned();
			if !body.trim().is_empty() {
				return Ok(body);
			}
		}
		Err("Unable to reach GitHub Releases (offline or rate-limited).".to_owned())
	}

	#[cfg(not(windows))]
	{
		Err("Unable to reach GitHub Releases via curl.".to_owned())
	}
}

fn fetch_to_file(plan: &UpdatePlan, dest: &Path, progress: &dyn Fn(u64)) -> Result<(), String> {
	let mut child: Child = hidden_command(system_tool("curl.exe", "curl"))
		.args([
			"-fsSL",
			"--proto",
			"=https",
			"--proto-redir",
			"=https",
			"--connect-timeout",
			"20",
			"--speed-limit",
			"1024",
			"--speed-time",
			"60",
			"-H",
			"User-Agent: Stuarty-Desktop-Updater",
		])
		.arg(&plan.url)
		.stdin(Stdio::null())
		.stdout(Stdio::piped())
		.stderr(Stdio::piped())
		.spawn()
		.map_err(|err| format!("Cannot start curl: {err}"))?;

	let streamed = match child.stdout.take() {
		Some(mut stdout) => stream_to_file(&mut stdout, dest, plan.size, progress),
		None => Err("curl has no output stream.".to_owned()),
	};
	if let Err(err) = streamed {
		let _ = child.kill();
		let _ = child.wait();
		return Err(err);
	}
	let output = child
		.wait_with_output()
		.map_err(|err| format!("Download failed: {err}"))?;
	if !output.status.success() {
		let reason = String::from_utf8_lossy(&output.stderr);
		return Err(format!("Download failed: {}", reason.trim()));
	}
	Ok(())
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
		.env(
			"STUARTY_UPDATE_APP_ARGS",
			run.args
				.iter()
				.map(|a| a.to_string_lossy().into_owned())
				.collect::<Vec<_>>()
				.join(" "),
		)
		.stdin(Stdio::null())
		.stdout(Stdio::null())
		.stderr(Stdio::null())
		.spawn()
		.map_err(|err| format!("Cannot schedule installer: {err}"))
}

fn setup_arguments(dir: &Path, all_users: bool) -> String {
	let scope = if all_users { "/ALLUSERS" } else { "/CURRENTUSER" };
	format!(
		"/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /SP- {scope} /DIR=\"{}\"",
		dir.display()
	)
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
		let body = serde_json::json!({
			"tag_name": "v0.68.0",
			"assets": [{
				"name": asset_name,
				"browser_download_url": url,
				"size": 1024,
				"digest": format!("sha256:{SHA256_ABC}"),
			}]
		})
		.to_string();

		let plan = match plan_update(&body, "0.67.0") {
			Ok(Some(p)) => p,
			other => panic!("expected update plan, got {other:?}"),
		};
		assert_eq!(plan.version, "0.68.0");
		assert_eq!(plan.sha256.as_deref(), Some(SHA256_ABC));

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
}
