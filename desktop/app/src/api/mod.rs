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
	use super::*;

	#[test]
	fn encodes_reserved_characters() {
		assert_eq!(encode("a b/c?d=1&é"), "a%20b%2Fc%3Fd%3D1%26%C3%A9");
	}

	#[test]
	fn reads_an_empty_answer_as_unit() -> Result<(), ApiError> {
		decode::<()>(b"")
	}
}
