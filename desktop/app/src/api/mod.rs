//! The client of the local Stuarty server. The desktop UI is a thin adapter over the same `service.Service` as the
//! CLI and MCP (AGENTS.md rule 1): it reads what the core says and sends commands, and computes no result itself.
//!
//! Calls block, so views run them through [`crate::load`], never on the UI thread.

mod discovery;
mod error;
mod http;

use std::net::SocketAddr;
use std::sync::{Arc, Mutex, PoisonError};
use std::time::Duration;

use serde::Serialize;
use serde::de::DeserializeOwned;
use serde_json::Value;

pub use discovery::home_dir;
pub use error::{ApiError, Problem};

const BASE: &str = "/api/v1";
/// The server waits for a job inside a call for at most this long (SDD-003 section 5.2).
const TIMEOUT: Duration = Duration::from_secs(120);

/// A signed-in (or about to sign in) connection. Cheap to clone; clones share the session cookie.
#[derive(Clone)]
pub struct Client {
	addr: SocketAddr,
	cookie: Arc<Mutex<Option<String>>>,
}

impl Client {
	/// Finds or starts the server, checks who it is and opens a session with a one-time launch code, as
	/// `stuarty open` does for a browser. That session can read and edit; the operations of a person need
	/// [`Client::login`] (ADR-0052).
	pub fn connect() -> Result<Self, ApiError> {
		let server = discovery::locate_or_start()?;
		let client = Self {
			addr: server.addr,
			cookie: Arc::default(),
		};
		let bearer = format!("Bearer {}", server.token);
		let launch = client.exchange("POST", &format!("{BASE}/system/launch"), Some(b"{}"), Some(&bearer))?;
		let launch: Value = serde_json::from_slice(&launch.body)?;
		let code = launch
			.get("code")
			.and_then(Value::as_str)
			.ok_or_else(|| ApiError::Decode("the launch answer has no code".to_owned()))?;

		client.exchange("GET", &format!("/auth/launch?code={}", encode(code)), None, None)?;

		if client.cookie().is_none() {
			return Err(ApiError::Decode("the server opened no session".to_owned()));
		}

		Ok(client)
	}

	/// The origin of the server, for links that a person opens in a browser.
	pub fn origin(&self) -> String {
		format!("http://{}", self.addr)
	}

	/// `path` is relative to `/api/v1` and starts with `/`; encode its variable parts with [`encode`].
	pub fn get<T: DeserializeOwned>(&self, path: &str) -> Result<T, ApiError> {
		self.json("GET", path, None)
	}

	/// The raw bytes of a route: a rendered frame, a thumbnail, a waveform, a file.
	pub fn get_bytes(&self, path: &str) -> Result<Vec<u8>, ApiError> {
		// Asked for JSON, a picture route answers with its description instead (SDD-003 section 6.5).
		Ok(self.send("*/*", "GET", &format!("{BASE}{path}"), None, None)?.body)
	}

	pub fn post<T: DeserializeOwned>(&self, path: &str, body: &impl Serialize) -> Result<T, ApiError> {
		self.json("POST", path, Some(serde_json::to_vec(body)?))
	}

	pub fn put<T: DeserializeOwned>(&self, path: &str, body: &impl Serialize) -> Result<T, ApiError> {
		self.json("PUT", path, Some(serde_json::to_vec(body)?))
	}

	pub fn patch<T: DeserializeOwned>(&self, path: &str, body: &impl Serialize) -> Result<T, ApiError> {
		self.json("PATCH", path, Some(serde_json::to_vec(body)?))
	}

	pub fn delete<T: DeserializeOwned>(&self, path: &str) -> Result<T, ApiError> {
		self.json("DELETE", path, Some(b"{}".to_vec()))
	}

	/// The routes of the account live under `/auth`, outside `/api/v1`.
	pub fn auth_get<T: DeserializeOwned>(&self, path: &str) -> Result<T, ApiError> {
		let response = self.exchange("GET", &format!("/auth{path}"), None, None)?;

		decode(&response.body)
	}

	pub fn auth_post<T: DeserializeOwned>(&self, path: &str, body: &impl Serialize) -> Result<T, ApiError> {
		self.auth_send("POST", path, body)
	}

	pub fn auth_put<T: DeserializeOwned>(&self, path: &str, body: &impl Serialize) -> Result<T, ApiError> {
		self.auth_send("PUT", path, body)
	}

	fn auth_send<T: DeserializeOwned>(&self, method: &str, path: &str, body: &impl Serialize) -> Result<T, ApiError> {
		let body = serde_json::to_vec(body)?;
		let response = self.exchange(method, &format!("/auth{path}"), Some(&body), None)?;

		decode(&response.body)
	}

	fn json<T: DeserializeOwned>(&self, method: &str, path: &str, body: Option<Vec<u8>>) -> Result<T, ApiError> {
		let response = self.exchange(method, &format!("{BASE}{path}"), body.as_deref(), None)?;

		decode(&response.body)
	}

	fn exchange(
		&self,
		method: &str,
		target: &str,
		body: Option<&[u8]>,
		bearer: Option<&str>,
	) -> Result<http::Response, ApiError> {
		self.send("application/json", method, target, body, bearer)
	}

	fn send(
		&self,
		accept: &str,
		method: &str,
		target: &str,
		body: Option<&[u8]>,
		bearer: Option<&str>,
	) -> Result<http::Response, ApiError> {
		let origin = self.origin();
		let cookie = self.cookie();
		let mut headers = vec![("Accept", accept), ("Origin", origin.as_str())];

		if body.is_some() {
			headers.push(("Content-Type", "application/json"));
		}

		// The server reads a bearer before the cookie and never falls back, so only one of them is sent.
		match (bearer, cookie.as_deref()) {
			(Some(bearer), _) => headers.push(("Authorization", bearer)),
			(None, Some(cookie)) => headers.push(("Cookie", cookie)),
			(None, None) => {}
		}

		let response = match http::send(self.addr, method, target, &headers, body.unwrap_or_default(), TIMEOUT) {
			Ok(response) => response,
			Err(error) => {
				crate::diagnostics::record(&format!("http {method} {target}"), &error.to_string());
				return Err(error.into());
			}
		};

		if let Some(cookie) = response.header("set-cookie").and_then(|value| value.split(';').next()) {
			*self.cookie.lock().unwrap_or_else(PoisonError::into_inner) =
				Some(cookie.to_owned()).filter(|c| !c.ends_with('='));
		}

		if response.status >= 400 {
			let mut problem: Problem = serde_json::from_slice(&response.body).unwrap_or_default();
			problem.status = response.status;

			if problem.message.is_empty() {
				problem.message = format!("the server answered {}", response.status);
			}

			if response.status >= 500 {
				crate::diagnostics::record(
					&format!("{method} {target}"),
					&format!("HTTP {} {}: {}", response.status, problem.code, problem.message),
				);
			}

			return Err(ApiError::Problem(Box::new(problem)));
		}

		Ok(response)
	}

	fn cookie(&self) -> Option<String> {
		self.cookie.lock().unwrap_or_else(PoisonError::into_inner).clone()
	}
}

/// An answer with no content (204) reads as `null`, so `()` and `Option` work as result types.
fn decode<T: DeserializeOwned>(body: &[u8]) -> Result<T, ApiError> {
	let body = if body.is_empty() { b"null" } else { body };

	Ok(serde_json::from_slice(body)?)
}

/// Percent-encodes one path segment or query value.
pub fn encode(value: &str) -> String {
	value
		.bytes()
		.map(|byte| match byte {
			b'A'..=b'Z' | b'a'..=b'z' | b'0'..=b'9' | b'-' | b'_' | b'.' | b'~' => char::from(byte).to_string(),
			_ => format!("%{byte:02X}"),
		})
		.collect()
}

#[cfg(test)]
mod tests {
	use std::io::{self, Read as _, Write as _};
	use std::net::TcpListener;

	use super::*;

	fn read_http_request(stream: &mut std::net::TcpStream) -> io::Result<String> {
		let mut buf = Vec::new();
		let mut chunk = [0_u8; 1024];
		let header_end = loop {
			let n = stream.read(&mut chunk)?;
			if n == 0 {
				return Err(io::Error::from(io::ErrorKind::UnexpectedEof));
			}
			buf.extend_from_slice(&chunk[..n]);
			if let Some(pos) = buf.windows(4).position(|w| w == b"\r\n\r\n") {
				break pos + 4;
			}
		};

		let head = String::from_utf8_lossy(&buf[..header_end]).into_owned();
		let content_length: usize = head
			.lines()
			.find_map(|line| {
				let (name, value) = line.split_once(':')?;
				name.eq_ignore_ascii_case("content-length")
					.then(|| value.trim().parse().ok())
					.flatten()
			})
			.unwrap_or(0);

		while buf.len() < header_end + content_length {
			let n = stream.read(&mut chunk)?;
			if n == 0 {
				break;
			}
			buf.extend_from_slice(&chunk[..n]);
		}

		Ok(head)
	}

	fn serve_scripted(
		responses: &[&str],
	) -> io::Result<(SocketAddr, std::thread::JoinHandle<io::Result<Vec<String>>>)> {
		let listener = TcpListener::bind("127.0.0.1:0")?;
		let addr = listener.local_addr()?;
		let scripted: Vec<String> = responses.iter().map(|r| (*r).to_owned()).collect();
		let handle = std::thread::spawn(move || -> io::Result<Vec<String>> {
			let mut captured = Vec::with_capacity(scripted.len());
			for response in scripted {
				let (mut stream, _) = listener.accept()?;
				captured.push(read_http_request(&mut stream)?);
				stream.write_all(response.as_bytes())?;
				stream.flush()?;
			}
			Ok(captured)
		});
		Ok((addr, handle))
	}

	fn header_value<'a>(raw_request: &'a str, name: &str) -> Option<&'a str> {
		raw_request.lines().skip(1).find_map(|line| {
			let (k, v) = line.split_once(':')?;
			k.eq_ignore_ascii_case(name).then(|| v.trim())
		})
	}

	#[test]
	fn encodes_reserved_characters() {
		assert_eq!(encode("a b/c?d=1&é"), "a%20b%2Fc%3Fd%3D1%26%C3%A9");
	}

	#[test]
	fn reads_an_empty_answer_as_unit() -> Result<(), ApiError> {
		decode::<()>(b"")
	}

	#[test]
	fn client_send_persists_shares_and_clears_session_cookie() -> Result<(), ApiError> {
		let (addr, server) = serve_scripted(&[
			"HTTP/1.1 200 OK\r\nSet-Cookie: stuarty_session=tok123; Path=/; HttpOnly\r\nContent-Length: 2\r\n\r\n{}",
			"HTTP/1.1 200 OK\r\nSet-Cookie: stuarty_session=; Max-Age=0; Path=/\r\nContent-Length: 2\r\n\r\n{}",
			"HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\n{}",
		])?;

		let client = Client {
			addr,
			cookie: Arc::default(),
		};
		let clone = client.clone();

		client.exchange("GET", "/auth/launch?code=abc", None, None)?;
		assert_eq!(client.cookie().as_deref(), Some("stuarty_session=tok123"));
		assert_eq!(clone.cookie().as_deref(), Some("stuarty_session=tok123"));

		// Second call sends persisted cookie and clears it upon empty Set-Cookie value.
		clone.exchange("POST", "/auth/account/logout", Some(b"{}"), None)?;
		assert_eq!(client.cookie(), None);

		// Third call sends neither Cookie nor Authorization.
		client.exchange("GET", "/auth/account", None, None)?;

		let requests = match server.join() {
			Ok(Ok(reqs)) => reqs,
			other => panic!("mock server failed: {other:?}"),
		};
		assert_eq!(header_value(&requests[0], "cookie"), None);
		assert_eq!(header_value(&requests[1], "cookie"), Some("stuarty_session=tok123"));
		assert_eq!(header_value(&requests[1], "authorization"), None);
		assert_eq!(header_value(&requests[2], "cookie"), None);
		assert_eq!(header_value(&requests[2], "authorization"), None);

		Ok(())
	}

	#[test]
	fn client_send_enforces_bearer_vs_cookie_exclusivity() -> Result<(), ApiError> {
		let (addr, server) = serve_scripted(&[
			"HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\n{}",
			"HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\n{}",
		])?;

		let client = Client {
			addr,
			cookie: Arc::new(Mutex::new(Some("stuarty_session=live".to_owned()))),
		};

		// When a bearer is given, Authorization is sent and Cookie is omitted.
		client.exchange("POST", "/api/v1/system/launch", Some(b"{}"), Some("Bearer vvl_abc"))?;
		// Without a bearer, Cookie is sent and Authorization is omitted.
		client.exchange("GET", "/api/v1/projects", None, None)?;

		let requests = match server.join() {
			Ok(Ok(reqs)) => reqs,
			other => panic!("mock server failed: {other:?}"),
		};
		assert_eq!(header_value(&requests[0], "authorization"), Some("Bearer vvl_abc"));
		assert_eq!(header_value(&requests[0], "cookie"), None);
		assert_eq!(header_value(&requests[0], "content-type"), Some("application/json"));
		assert_eq!(header_value(&requests[1], "authorization"), None);
		assert_eq!(header_value(&requests[1], "cookie"), Some("stuarty_session=live"));

		Ok(())
	}

	#[test]
	fn client_send_decodes_problem_envelopes_and_5xx_fallbacks() -> Result<(), ApiError> {
		let body_422 = r#"{"code":"E_VALIDATION","message":"Invalid input","hint":"Check fields","path":"/api/v1/projects","details":{"fields":[{"field":"name","reason":"too_short"}]}}"#;
		let body_500 = r#"{"code":"E_INTERNAL","message":"database busy"}"#;
		let resp_422 = format!(
			"HTTP/1.1 422 Unprocessable Entity\r\nContent-Length: {}\r\n\r\n{body_422}",
			body_422.len()
		);
		let resp_500 = format!(
			"HTTP/1.1 500 Internal Server Error\r\nContent-Length: {}\r\n\r\n{body_500}",
			body_500.len()
		);
		let resp_503 = "HTTP/1.1 503 Service Unavailable\r\nContent-Length: 11\r\n\r\nunavailable".to_owned();

		let (addr, server) = serve_scripted(&[&resp_422, &resp_500, &resp_503])?;
		let client = Client {
			addr,
			cookie: Arc::default(),
		};

		let Err(ApiError::Problem(problem)) = client.exchange("POST", "/api/v1/projects", Some(b"{}"), None) else {
			panic!("expected 422 Problem error");
		};
		assert_eq!(problem.status, 422);
		assert_eq!(problem.code, "E_VALIDATION");
		assert_eq!(problem.message, "Invalid input");
		assert_eq!(problem.hint, "Check fields");
		assert_eq!(problem.path, "/api/v1/projects");
		assert_eq!(problem.details["fields"][0]["field"], "name");

		let Err(ApiError::Problem(problem)) = client.exchange("GET", "/api/v1/system", None, None) else {
			panic!("expected 500 Problem error");
		};
		assert_eq!(problem.status, 500);
		assert_eq!(problem.code, "E_INTERNAL");
		assert_eq!(problem.message, "database busy");

		let Err(ApiError::Problem(problem)) = client.exchange("GET", "/api/v1/system", None, None) else {
			panic!("expected 503 Problem error");
		};
		assert_eq!(problem.status, 503);
		assert_eq!(problem.code, "");
		assert_eq!(problem.message, "the server answered 503");

		match server.join() {
			Ok(Ok(reqs)) => assert_eq!(reqs.len(), 3),
			other => panic!("mock server failed: {other:?}"),
		}

		Ok(())
	}
}
