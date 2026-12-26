//! Finds the local server of the workspace, starting it when none runs, and makes it prove that it holds the
//! workspace token before anything is sent to it (SDD-007 section 3.8).

use std::ffi::OsStr;
use std::net::SocketAddr;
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
	mode: String,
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

/// Resolves the current user's home directory from the platform environment (`USERPROFILE` on Windows with `HOME`
/// fallback, `HOME` on Unix).
pub fn home_dir() -> Option<PathBuf> {
	#[cfg(windows)]
	let raw = env::var_os("USERPROFILE").or_else(|| env::var_os("HOME"));
	#[cfg(not(windows))]
	let raw = env::var_os("HOME");

	raw.filter(|value| !value.is_empty()).map(PathBuf::from)
}

fn workspace_dir() -> Result<PathBuf, ApiError> {
	if let Some(path) = env::var_os("STUARTY_HOME").filter(|value| !value.is_empty()) {
		return Ok(PathBuf::from(path));
	}

	home_dir()
		.map(|home| home.join(".stuarty"))
		.ok_or_else(|| ApiError::Offline("the home folder is unknown; set STUARTY_HOME".to_owned()))
}

fn running(home: &Path) -> Result<Server, ApiError> {
	let runtime: Runtime = serde_json::from_slice(&fs::read(home.join("runtime.json"))?)?;
	let addr = local_addr(&runtime)?;
	let token = read_token(&home.join("token"))?;

	verify(addr, &token)?;

	Ok(Server { addr, token })
}

/// The address of a server in local mode, which is always a loopback IP address and a port. A name is refused, not
/// resolved: finding the server asks nothing of the network.
fn local_addr(runtime: &Runtime) -> Result<SocketAddr, ApiError> {
	if runtime.mode != "local" {
		return Err(ApiError::Offline(format!(
			"the server of this workspace runs in {} mode, and this app uses the local mode only",
			runtime.mode
		)));
	}

	runtime
		.addr
		.parse()
		.ok()
		.filter(|addr: &SocketAddr| addr.ip().is_loopback())
		.ok_or_else(|| ApiError::Offline(format!("{} is not a loopback address", runtime.addr)))
}

/// Reads the workspace token under the rules of SDD-007 section 3.2: a regular file, private to its owner, that holds
/// a token and nothing else. The access list of Windows is checked by the server at every start, not here: reading it
/// needs `unsafe` code, which this crate forbids.
fn read_token(path: &Path) -> Result<String, ApiError> {
	// `symlink_metadata` describes a link itself, so a link is not a regular file here.
	let metadata = fs::symlink_metadata(path)?;

	if !metadata.is_file() {
		return Err(ApiError::Offline(format!("{} is not a regular file", path.display())));
	}

	// With no access for the group and the others, only the owner (or root) can go on to read the file.
	#[cfg(unix)]
	if std::os::unix::fs::PermissionsExt::mode(&metadata.permissions()) & 0o077 != 0 {
		return Err(ApiError::Offline(format!(
			"{0} is open to other users; run `chmod 600 {0}`",
			path.display()
		)));
	}

	let text = fs::read_to_string(path)?;
	let token = text.strip_suffix('\n').unwrap_or(&text);

	if !is_local_token(token) {
		return Err(ApiError::Offline(format!(
			"{} does not hold a workspace token; run `stuarty token:rotate`",
			path.display()
		)));
	}

	Ok(token.to_owned())
}

/// `vvl_` and 64 lower-case hexadecimal characters (SDD-007 section 3.1).
fn is_local_token(token: &str) -> bool {
	token
		.strip_prefix("vvl_")
		.is_some_and(|hex| hex.len() == 64 && hex.bytes().all(|b| matches!(b, b'0'..=b'9' | b'a'..=b'f')))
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
fn server_binary() -> Result<PathBuf, ApiError> {
	if let Some(path) = env::var_os("STUARTY_BIN").filter(|value| !value.is_empty()) {
		return Ok(PathBuf::from(path));
	}

	let name = format!("stuarty{}", env::consts::EXE_SUFFIX);

	env::current_exe()
		.ok()
		.and_then(|exe| exe.parent().map(|dir| dir.join(&name)))
		.filter(|path| path.is_file())
		.or_else(|| find_on_path(&env::var_os("PATH")?, &name))
		.ok_or_else(|| {
			ApiError::Offline(format!(
				"{name} is neither beside this app nor on PATH; set STUARTY_BIN to its full path"
			))
		})
}

/// The first `name` in the folders of `PATH`. An empty or relative entry means the current folder, where anyone could
/// have left a program with this name, so those are skipped.
fn find_on_path(path: &OsStr, name: &str) -> Option<PathBuf> {
	env::split_paths(path)
		.filter(|dir| dir.is_absolute())
		.map(|dir| dir.join(name))
		.find(|program| program.is_file())
}

/// `stuarty open` starts the server detached, creates the application key on first use and returns once `/up` answers.
fn start(home: &Path) -> Result<(), ApiError> {
	let binary = server_binary()?;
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
	use std::io::{self, ErrorKind, Read as _, Write as _};
	use std::net::TcpListener;

	use super::*;

	const TOKEN: &str = "vvl_0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";

	/// A throwaway workspace, removed at the end of the test.
	struct Home(PathBuf);

	impl Home {
		fn new() -> io::Result<Self> {
			let dir = env::temp_dir().join(format!("stuarty-discovery-{}", nonce()));
			fs::create_dir(&dir)?;

			Ok(Self(dir))
		}

		fn announce(&self, addr: &str, mode: &str) -> io::Result<()> {
			let runtime = serde_json::json!({"schema": 1, "pid": 1, "addr": addr, "mode": mode});

			fs::write(self.0.join("runtime.json"), runtime.to_string())
		}

		fn write_token(&self, text: &str) -> io::Result<()> {
			let path = self.0.join("token");
			fs::write(&path, text)?;
			#[cfg(unix)]
			fs::set_permissions(&path, std::os::unix::fs::PermissionsExt::from_mode(0o600))?;

			Ok(())
		}
	}

	impl Drop for Home {
		fn drop(&mut self) {
			// What stays in the temporary folder harms no other test.
			let _ = fs::remove_dir_all(&self.0);
		}
	}

	/// Answers one handshake as a server that holds `token`.
	fn answer_handshake(listener: &TcpListener, token: &str) -> io::Result<()> {
		let (mut stream, _) = listener.accept()?;
		let mut request = Vec::new();
		let mut chunk = [0; 1024];
		while !request.ends_with(b"\r\n\r\n") {
			let read = stream.read(&mut chunk)?;
			if read == 0 {
				return Err(ErrorKind::UnexpectedEof.into());
			}
			request.extend_from_slice(&chunk[..read]);
		}

		let request = String::from_utf8_lossy(&request);
		let nonce = request
			.split_once("nonce=")
			.and_then(|(_, rest)| rest.split(' ').next())
			.unwrap_or_default();
		let proof = hex(&hmac_sha256(
			token.as_bytes(),
			format!("{HANDSHAKE_MESSAGE}{nonce}").as_bytes(),
		));
		let body = serde_json::json!({"proof": proof}).to_string();

		write!(
			stream,
			"HTTP/1.1 200 OK\r\nContent-Length: {}\r\n\r\n{body}",
			body.len()
		)
	}

	#[test]
	fn a_loopback_server_that_proves_itself_is_used() -> Result<(), ApiError> {
		let home = Home::new()?;
		let listener = TcpListener::bind("127.0.0.1:0")?;
		let addr = listener.local_addr()?;
		home.announce(&addr.to_string(), "local")?;
		home.write_token(&format!("{TOKEN}\n"))?;

		let server = std::thread::scope(|scope| {
			scope.spawn(|| answer_handshake(&listener, TOKEN));
			running(&home.0)
		})?;

		assert_eq!((server.addr, server.token.as_str()), (addr, TOKEN));

		Ok(())
	}

	/// SDD-007 T-30: only a loopback IP address is ever dialled, and a name is not resolved.
	#[test]
	fn only_a_loopback_address_of_the_local_mode_is_accepted() {
		let accepted = |addr: &str, mode: &str| {
			local_addr(&Runtime {
				addr: addr.to_owned(),
				mode: mode.to_owned(),
			})
			.is_ok()
		};

		assert!(accepted("127.0.0.1:7878", "local"));
		assert!(accepted("[::1]:7878", "local"));

		for addr in [
			"localhost:7878",
			"owner.example:7878",
			"192.0.2.10:7878",
			"[2001:db8::1]:7878",
			"0.0.0.0:7878",
			"[::ffff:192.0.2.10]:7878",
			"127.0.0.1",
			"",
		] {
			assert!(!accepted(addr, "local"), "{addr}");
		}
		assert!(!accepted("127.0.0.1:7878", "network"));
		assert!(!accepted("127.0.0.1:7878", ""));
	}

	/// SDD-007 section 3.2: a token file that breaks a rule stops the client before it asks the server anything.
	#[test]
	fn a_bad_token_file_reaches_no_server() -> Result<(), ApiError> {
		let home = Home::new()?;
		let listener = TcpListener::bind("127.0.0.1:0")?;
		listener.set_nonblocking(true)?;
		home.announce(&listener.local_addr()?.to_string(), "local")?;

		let hex = &TOKEN[4..];
		for text in [
			String::new(),
			"\n".to_owned(),
			hex.to_owned(),
			format!("vvl_{}", &hex[1..]),
			format!("{TOKEN}0"),
			format!("vvl_{}", hex.to_uppercase()),
			format!("vvl_{}g", &hex[1..]),
			format!(" {TOKEN}"),
			format!("{TOKEN}\n\n"),
			format!("{TOKEN}\r\nX-Injected: 1"),
		] {
			home.write_token(&text)?;
			assert!(running(&home.0).is_err(), "{text:?}");
		}

		fs::remove_file(home.0.join("token"))?;
		assert!(running(&home.0).is_err(), "no file");
		fs::create_dir(home.0.join("token"))?;
		assert!(running(&home.0).is_err(), "a folder");

		let connection = listener.accept().map(drop).map_err(|error| error.kind());
		assert_eq!(connection, Err(ErrorKind::WouldBlock));

		Ok(())
	}

	#[cfg(unix)]
	#[test]
	fn a_token_that_others_can_read_or_that_is_a_link_is_refused() -> Result<(), ApiError> {
		use std::os::unix::fs::{PermissionsExt, symlink};

		let home = Home::new()?;
		home.write_token(TOKEN)?;
		let path = home.0.join("token");
		assert_eq!(read_token(&path)?, TOKEN);

		for mode in [0o644, 0o640, 0o604, 0o620] {
			fs::set_permissions(&path, fs::Permissions::from_mode(mode))?;
			assert!(read_token(&path).is_err(), "{mode:o}");
		}

		fs::set_permissions(&path, fs::Permissions::from_mode(0o600))?;
		let link = home.0.join("link");
		symlink(&path, &link)?;
		assert!(read_token(&link).is_err());

		Ok(())
	}

	/// A program planted in the current folder is never started: only absolute folders of `PATH` are searched.
	#[test]
	fn the_server_program_is_found_in_absolute_folders_only() -> Result<(), ApiError> {
		let home = Home::new()?;
		let program = home.0.join("stuarty-under-test");
		fs::write(&program, "")?;

		let path = |dirs: &[&Path]| env::join_paths(dirs).unwrap_or_default();
		// `Cargo.toml` stands in for a planted program: it is in the current folder of every test of this crate.
		assert!(Path::new("Cargo.toml").is_file());
		assert_eq!(
			find_on_path(&path(&[Path::new(""), Path::new(".")]), "Cargo.toml"),
			None
		);
		assert_eq!(
			find_on_path(&path(&[Path::new("."), &home.0]), "stuarty-under-test"),
			Some(program)
		);
		assert_eq!(find_on_path(&path(&[&home.0]), "missing"), None);

		Ok(())
	}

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
