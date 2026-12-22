//! A small HTTP/1.1 client for the loopback server: one request per connection, no TLS, no proxy. The desktop app
//! never talks to any other host, so a general client would only add dependencies.

use std::io::{self, Read, Write};
use std::net::{SocketAddr, TcpStream};
use std::time::Duration;

const CONNECT_TIMEOUT: Duration = Duration::from_secs(3);
/// Upper bound of an answer. The largest ones are rendered frames and media thumbnails.
const MAX_RESPONSE: u64 = 256 * 1024 * 1024;

#[derive(Debug)]
pub struct Response {
	pub status: u16,
	headers: Vec<(String, String)>,
	pub body: Vec<u8>,
}

impl Response {
	pub fn header(&self, name: &str) -> Option<&str> {
		self.headers
			.iter()
			.find(|(key, _)| key.eq_ignore_ascii_case(name))
			.map(|(_, value)| value.as_str())
	}
}

pub fn send(
	addr: SocketAddr,
	method: &str,
	target: &str,
	headers: &[(&str, &str)],
	body: &[u8],
	timeout: Duration,
) -> io::Result<Response> {
	// A CR or LF in the target or in a header value would let data become a second request.
	let injected = |text: &str| text.contains(['\r', '\n']);

	if injected(method) || injected(target) || target.contains(' ') || headers.iter().any(|(_, value)| injected(value))
	{
		return Err(invalid("a request line or header holds a line break"));
	}

	let mut head = format!("{method} {target} HTTP/1.1\r\nHost: {addr}\r\nConnection: close\r\n");

	for (name, value) in headers {
		head.push_str(&format!("{name}: {value}\r\n"));
	}

	head.push_str(&format!("Content-Length: {}\r\n\r\n", body.len()));

	let mut stream = TcpStream::connect_timeout(&addr, CONNECT_TIMEOUT)?;
	stream.set_read_timeout(Some(timeout))?;
	stream.set_write_timeout(Some(timeout))?;
	stream.write_all(head.as_bytes())?;
	stream.write_all(body)?;

	let mut raw = Vec::new();
	stream.take(MAX_RESPONSE).read_to_end(&mut raw)?;

	parse(&raw)
}

fn parse(raw: &[u8]) -> io::Result<Response> {
	let split = find(raw, b"\r\n\r\n").ok_or_else(|| invalid("the answer has no header block"))?;
	let (head, rest) = raw.split_at(split);
	let body = rest.get(4..).unwrap_or_default();
	let head = std::str::from_utf8(head).map_err(|_| invalid("the headers are not UTF-8"))?;
	let mut lines = head.split("\r\n");

	let status = lines
		.next()
		.and_then(|line| line.split(' ').nth(1))
		.and_then(|code| code.parse().ok())
		.ok_or_else(|| invalid("the status line is malformed"))?;

	let headers: Vec<(String, String)> = lines
		.filter_map(|line| line.split_once(':'))
		.map(|(name, value)| (name.trim().to_owned(), value.trim().to_owned()))
		.collect();

	let mut response = Response {
		status,
		headers,
		body: Vec::new(),
	};

	response.body = if response
		.header("transfer-encoding")
		.is_some_and(|value| value.eq_ignore_ascii_case("chunked"))
	{
		dechunk(body)?
	} else if let Some(length) = response
		.header("content-length")
		.and_then(|value| value.parse::<usize>().ok())
	{
		body.get(..length)
			.ok_or_else(|| invalid("the answer was cut short"))?
			.to_vec()
	} else {
		body.to_vec()
	};

	Ok(response)
}

fn dechunk(mut body: &[u8]) -> io::Result<Vec<u8>> {
	let mut out = Vec::new();

	loop {
		let line = find(body, b"\r\n").ok_or_else(|| invalid("a chunk has no size line"))?;
		let size = body
			.get(..line)
			.and_then(|bytes| std::str::from_utf8(bytes).ok())
			.and_then(|text| usize::from_str_radix(text.split(';').next().unwrap_or_default().trim(), 16).ok())
			.ok_or_else(|| invalid("a chunk size is malformed"))?;

		if size == 0 {
			return Ok(out);
		}

		let start = line + 2;
		let end = start
			.checked_add(size)
			.ok_or_else(|| invalid("a chunk size overflows"))?;
		out.extend_from_slice(body.get(start..end).ok_or_else(|| invalid("a chunk was cut short"))?);
		body = body.get(end + 2..).ok_or_else(|| invalid("a chunk has no end"))?;
	}
}

fn find(haystack: &[u8], needle: &[u8]) -> Option<usize> {
	haystack.windows(needle.len()).position(|window| window == needle)
}

fn invalid(reason: &str) -> io::Error {
	io::Error::new(io::ErrorKind::InvalidData, reason.to_owned())
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn reads_a_sized_body() -> io::Result<()> {
		let response = parse(b"HTTP/1.1 201 Created\r\nContent-Length: 2\r\nSet-Cookie: a=b\r\n\r\nokEXTRA")?;

		assert_eq!(response.status, 201);
		assert_eq!(response.header("set-cookie"), Some("a=b"));
		assert_eq!(response.body, b"ok");

		Ok(())
	}

	#[test]
	fn joins_chunks() -> io::Result<()> {
		let response = parse(b"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n3\r\nabc\r\n2\r\nde\r\n0\r\n\r\n")?;

		assert_eq!(response.body, b"abcde");

		Ok(())
	}

	#[test]
	fn refuses_a_cut_answer() {
		assert!(parse(b"HTTP/1.1 200 OK\r\nContent-Length: 9\r\n\r\nabc").is_err());
		assert!(parse(b"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\nff\r\nabc").is_err());
		assert!(parse(b"garbage").is_err());
	}

	#[test]
	fn refuses_header_injection() {
		let addr = SocketAddr::from(([127, 0, 0, 1], 1));
		let result = send(addr, "GET", "/a\r\nX: y", &[], b"", Duration::from_secs(1));

		assert_eq!(
			result.map(|r| r.status).map_err(|e| e.kind()),
			Err(io::ErrorKind::InvalidData)
		);
	}
}
