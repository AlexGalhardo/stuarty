//! Embeds the Stuarty Windows application icon (resource ID 1, read by GPUI's `LoadImageW`)
//! and file version metadata into `stuarty-desktop.exe` without adding external build crates.

use std::env;
use std::fs;
use std::path::{Path, PathBuf};
use std::process::Command;

fn main() {
	let icon = PathBuf::from("../../.config/installers/assets/stuarty.ico");
	println!("cargo:rerun-if-changed=build.rs");
	println!("cargo:rerun-if-changed={}", icon.display());
	println!("cargo:rerun-if-env-changed=RC_TOOLKIT_PATH");

	if env::var("CARGO_CFG_TARGET_OS").as_deref() != Ok("windows") {
		return;
	}

	let Ok(icon_abs) = fs::canonicalize(&icon) else {
		println!(
			"cargo:warning=stuarty.ico not found at {}; Windows taskbar icon will not be embedded",
			icon.display()
		);
		return;
	};
	let icon_rc_path = strip_verbatim_prefix(&icon_abs).replace('\\', "/");

	let out_dir = match env::var_os("OUT_DIR") {
		Some(dir) => PathBuf::from(dir),
		None => return,
	};

	let version = env::var("CARGO_PKG_VERSION").unwrap_or_else(|_| "0.67.0".to_owned());
	let (major, minor, patch) = parse_version(&version);

	let rc_path = out_dir.join("stuarty-desktop.rc");
	let rc_content = format!(
		"1 ICON \"{icon_rc_path}\"\n\
		 1 VERSIONINFO\n\
		 FILEVERSION {major},{minor},{patch},0\n\
		 PRODUCTVERSION {major},{minor},{patch},0\n\
		 FILEFLAGSMASK 0x3fL\n\
		 FILEFLAGS 0x0L\n\
		 FILEOS 0x40004L\n\
		 FILETYPE 0x1L\n\
		 FILESUBTYPE 0x0L\n\
		 BEGIN\n\
		   BLOCK \"StringFileInfo\"\n\
		   BEGIN\n\
		     BLOCK \"040904b0\"\n\
		     BEGIN\n\
		       VALUE \"CompanyName\", \"Stuarty\"\n\
		       VALUE \"FileDescription\", \"Stuarty Desktop Studio\"\n\
		       VALUE \"FileVersion\", \"{version}\"\n\
		       VALUE \"InternalName\", \"stuarty-desktop\"\n\
		       VALUE \"OriginalFilename\", \"stuarty-desktop.exe\"\n\
		       VALUE \"ProductName\", \"Stuarty\"\n\
		       VALUE \"ProductVersion\", \"{version}\"\n\
		     END\n\
		   END\n\
		   BLOCK \"VarFileInfo\"\n\
		   BEGIN\n\
		     VALUE \"Translation\", 0x0409, 1200\n\
		   END\n\
		 END\n"
	);

	if let Err(err) = fs::write(&rc_path, rc_content) {
		println!("cargo:warning=failed to write Windows resource script: {err}");
		return;
	}

	let target_env = env::var("CARGO_CFG_TARGET_ENV").unwrap_or_default();
	if target_env == "msvc" {
		let res_path = out_dir.join("stuarty-desktop.res");
		if let Some(rc_exe) = find_rc_exe() {
			let status = Command::new(&rc_exe)
				.args(["/nologo", "/fo"])
				.arg(&res_path)
				.arg(&rc_path)
				.status();
			if matches!(status, Ok(s) if s.success()) {
				println!("cargo:rustc-link-arg-bin=stuarty-desktop={}", res_path.display());
				return;
			}
		}
		if let Some(windres) = find_in_path("windres.exe") {
			let status = Command::new(&windres)
				.args(["-O", "coff", "-i"])
				.arg(&rc_path)
				.args(["-o"])
				.arg(&res_path)
				.status();
			if matches!(status, Ok(s) if s.success()) {
				println!("cargo:rustc-link-arg-bin=stuarty-desktop={}", res_path.display());
				return;
			}
		}
		println!("cargo:warning=neither rc.exe nor windres.exe compiled stuarty-desktop.rc; icon not embedded");
	} else if let Some(windres) = find_in_path("windres.exe").or_else(|| find_in_path("x86_64-w64-mingw32-windres")) {
		let obj_path = out_dir.join("stuarty-desktop-res.o");
		let status = Command::new(&windres)
			.args(["-O", "coff", "-i"])
			.arg(&rc_path)
			.args(["-o"])
			.arg(&obj_path)
			.status();
		if matches!(status, Ok(s) if s.success()) {
			println!("cargo:rustc-link-arg-bin=stuarty-desktop={}", obj_path.display());
		}
	}
}

fn strip_verbatim_prefix(path: &Path) -> String {
	let s = path.to_string_lossy();
	s.strip_prefix(r"\\?\").unwrap_or(&s).to_owned()
}

fn parse_version(version: &str) -> (u16, u16, u16) {
	let core = version.split('-').next().unwrap_or(version);
	let mut parts = core.split('.').map(|p| p.parse::<u16>().unwrap_or(0));
	(
		parts.next().unwrap_or(0),
		parts.next().unwrap_or(0),
		parts.next().unwrap_or(0),
	)
}

fn find_in_path(name: &str) -> Option<PathBuf> {
	let path_var = env::var_os("PATH")?;
	for dir in env::split_paths(&path_var) {
		let candidate = dir.join(name);
		if candidate.is_file() {
			return Some(candidate);
		}
	}
	None
}

fn find_rc_exe() -> Option<PathBuf> {
	if let Ok(toolkit) = env::var("RC_TOOLKIT_PATH") {
		let candidate = PathBuf::from(toolkit.trim()).join("rc.exe");
		if candidate.is_file() {
			return Some(candidate);
		}
	}
	if let Some(found) = find_in_path("rc.exe") {
		return Some(found);
	}

	let arch = match env::var("CARGO_CFG_TARGET_ARCH").as_deref() {
		Ok("aarch64") => "arm64",
		Ok("x86") => "x86",
		_ => "x64",
	};
	let kits_root = PathBuf::from(r"C:\Program Files (x86)\Windows Kits\10\bin");
	let mut versions: Vec<PathBuf> = fs::read_dir(&kits_root)
		.ok()?
		.filter_map(Result::ok)
		.map(|e| e.path())
		.filter(|p| p.is_dir())
		.collect();
	versions.sort();
	for dir in versions.into_iter().rev() {
		let candidate = dir.join(arch).join("rc.exe");
		if candidate.is_file() {
			return Some(candidate);
		}
	}
	None
}
