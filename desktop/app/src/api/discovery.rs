//! Finds the local server of the workspace, starting it when none runs, and makes it prove that it holds the
//! workspace token before anything is sent to it (SDD-007 section 3.8).

use std::net::{SocketAddr, ToSocketAddrs};
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::time::{Duration, SystemTime, UNIX_EPOCH};
use std::{env, fs};

use sha2::{Digest, Sha256};

use super::{ApiError, http};

const HANDSHAKE_MESSAGE: &str = "stuarty-handshake-v1";

pub struct Server {
	pub addr: SocketAddr,
	pub token: String,
}

#[derive(serde::Deserialize)]
struct Runtime {
	addr: String,
}

#[derive(serde::Deserialize)]
struct Proof {
	proof: String,
}

pub fn locate_or_start() -> Result<Server, ApiError> {
	let home = workspace_dir()?;

	if let Ok(server) = running(&home) {
		return Ok(server);
	}

	start(&home)?;
	running(&home)
}

fn workspace_dir() -> Result<PathBuf, ApiError> {
	if let Some(path) = env::var_os("STUARTY_HOME").filter(|value| !value.is_empty()) {
		return Ok(PathBuf::from(path));
	}

	env::var_os(if cfg!(windows) { "USERPROFILE" } else { "HOME" })
		.map(|home| PathBuf::from(home).join(".stuarty"))
		.ok_or_else(|| ApiError::Offline("the home folder is unknown; set STUARTY_HOME".to_owned()))
}

fn running(home: &Path) -> Result<Server, ApiError> {
	let runtime: Runtime = serde_json::from_slice(&fs::read(home.join("runtime.json"))?)?;
	let addr = runtime
		.addr
		.to_socket_addrs()?
		.find(|addr| addr.ip().is_loopback())
		.ok_or_else(|| ApiError::Offline(format!("{} is not a loopback address", runtime.addr)))?;
	let token = fs::read_to_string(home.join("token"))?.trim().to_owned();

	verify(addr, &token)?;

	Ok(Server { addr, token })
}

fn verify(addr: SocketAddr, token: &str) -> Result<(), ApiError> {
	let nonce = nonce();
	let response = http::send(
		addr,
		"GET",
		&format!("/api/v1/handshake?nonce={nonce}"),
		&[("Accept", "application/json")],
		b"",
		Duration::from_secs(5),
	)?;
	let proof: Proof = serde_json::from_slice(&response.body)?;
	let expected = hex(&hmac_sha256(
		token.as_bytes(),
		format!("{HANDSHAKE_MESSAGE}{nonce}").as_bytes(),
	));

	if response.status != 200 || !constant_time_eq(proof.proof.as_bytes(), expected.as_bytes()) {
		return Err(ApiError::Offline(
			"the server did not prove that it knows the workspace token".to_owned(),
		));
	}

	Ok(())
}

/// The program that serves the workspace: `STUARTY_BIN`, the one installed beside this app, or the one on `PATH`.
fn server_binary() -> PathBuf {
	if let Some(path) = env::var_os("STUARTY_BIN").filter(|value| !value.is_empty()) {
		return PathBuf::from(path);
	}

	let name = format!("stuarty{}", env::consts::EXE_SUFFIX);

	env::current_exe()
		.ok()
		.and_then(|exe| exe.parent().map(|dir| dir.join(&name)))
		.filter(|path| path.is_file())
		.unwrap_or_else(|| PathBuf::from(name))
}

/// `stuarty open` starts the server detached, creates the application key on first use and returns once `/up` answers.
fn start(home: &Path) -> Result<(), ApiError> {
	let binary = server_binary();
	let mut command = Command::new(&binary);
	command
		.arg("open")
		.env("STUARTY_NO_BROWSER", "1")
		.stdin(Stdio::null())
		.stdout(Stdio::null())
		.stderr(Stdio::null());

	#[cfg(windows)]
	{
		use std::os::windows::process::CommandExt;
		// CREATE_NO_WINDOW: a console program started by a window app would otherwise flash a console.
		command.creation_flags(0x0800_0000);
	}

	let status = command
		.status()
		.map_err(|error| ApiError::Offline(format!("cannot run {}: {error}", binary.display())))?;

	if !status.success() {
		return Err(ApiError::Offline(format!(
			"`{} open` failed ({status}); see {}",
			binary.display(),
			home.join("logs").join("server.log").display()
		)));
	}

	Ok(())
}

/// A value the server has not seen: it only has to be fresh, so that an old proof cannot be replayed. The secret
/// part of the handshake is the token, never the nonce.
fn nonce() -> String {
	use std::hash::{BuildHasher, Hasher, RandomState};

	let mut hasher = RandomState::new().build_hasher();
	hasher.write_u32(std::process::id());

	let mut digest = Sha256::new();
	digest.update(hasher.finish().to_le_bytes());
	digest.update(
		SystemTime::now()
			.duration_since(UNIX_EPOCH)
			.unwrap_or_default()
			.as_nanos()
			.to_le_bytes(),
	);

	hex(digest
		.finalize()
		.iter()
		.take(16)
		.copied()
		.collect::<Vec<_>>()
		.as_slice())
}

/// HMAC-SHA256 (RFC 2104). The key is the 64-character workspace token or shorter test keys.
fn hmac_sha256(key: &[u8], message: &[u8]) -> Vec<u8> {
	const BLOCK: usize = 64;

	let hashed;
	let key = if key.len() > BLOCK {
		hashed = Sha256::digest(key);
		&hashed[..]
	} else {
		key
	};
	let pad = |byte: u8| -> Vec<u8> { (0..BLOCK).map(|i| key.get(i).copied().unwrap_or(0) ^ byte).collect() };
	let inner = Sha256::new().chain_update(pad(0x36)).chain_update(message).finalize();

	Sha256::new()
		.chain_update(pad(0x5c))
		.chain_update(inner)
		.finalize()
		.to_vec()
}

fn hex(bytes: &[u8]) -> String {
	bytes.iter().map(|byte| format!("{byte:02x}")).collect()
}

fn constant_time_eq(a: &[u8], b: &[u8]) -> bool {
	a.len() == b.len() && a.iter().zip(b).fold(0, |diff, (x, y)| diff | (x ^ y)) == 0
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn hmac_matches_rfc_4231() {
		assert_eq!(
			hex(&hmac_sha256(b"Jefe", b"what do ya want for nothing?")),
			"5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843"
		);
		assert_eq!(
			hex(&hmac_sha256(
				&[0xaa; 131],
				b"Test Using Larger Than Block-Size Key - Hash Key First"
			)),
			"60e431591ee0b67f0d8a26aacbf5b77f8e0bc6213728c5140546040f0ee37f54"
		);
	}

	#[test]
	fn nonce_is_32_hex_characters_and_fresh() {
		let first = nonce();

		assert_eq!(first.len(), 32);
		assert!(first.bytes().all(|b| b.is_ascii_hexdigit() && !b.is_ascii_uppercase()));
		assert_ne!(first, nonce());
	}
}
