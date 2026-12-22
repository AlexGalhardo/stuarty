use std::fmt;

/// A failure of a call to the local server, ready to be shown to a person.
#[derive(Debug, Clone, PartialEq)]
pub enum ApiError {
	/// The server could not be reached or started.
	Offline(String),
	/// The server answered with its error envelope (SDD-003 section 1.4).
	Problem(Box<Problem>),
	/// The answer was not what this client understands.
	Decode(String),
	/// Something on this side of the connection: an input that cannot be sent, a file that cannot be written.
	Local(String),
}

#[derive(Debug, Clone, Default, PartialEq, serde::Deserialize)]
#[serde(default)]
pub struct Problem {
	pub status: u16,
	pub code: String,
	pub message: String,
	pub hint: String,
	pub path: String,
	pub details: serde_json::Value,
}

impl ApiError {
	/// The stable error code of SDD-000 section 8, empty when the server was not reached.
	pub fn code(&self) -> &str {
		match self {
			Self::Problem(problem) => &problem.code,
			Self::Offline(_) | Self::Decode(_) | Self::Local(_) => "",
		}
	}

	/// The `details` of the envelope, `Null` when there are none.
	pub fn details(&self) -> &serde_json::Value {
		match self {
			Self::Problem(problem) => &problem.details,
			Self::Offline(_) | Self::Decode(_) | Self::Local(_) => &serde_json::Value::Null,
		}
	}

	pub fn hint(&self) -> Option<&str> {
		match self {
			Self::Problem(problem) if !problem.hint.is_empty() => Some(&problem.hint),
			_ => None,
		}
	}
}

impl fmt::Display for ApiError {
	fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
		match self {
			Self::Offline(reason) => write!(f, "The local Stuarty server is not reachable: {reason}"),
			Self::Problem(problem) => f.write_str(&problem.message),
			Self::Local(reason) => f.write_str(reason),
			Self::Decode(reason) => write!(f, "Unexpected answer from the server: {reason}"),
		}
	}
}

impl std::error::Error for ApiError {}

impl From<std::io::Error> for ApiError {
	fn from(error: std::io::Error) -> Self {
		Self::Offline(error.to_string())
	}
}

impl From<serde_json::Error> for ApiError {
	fn from(error: serde_json::Error) -> Self {
		Self::Decode(error.to_string())
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn a_problem_on_this_side_never_blames_the_server() {
		let error = ApiError::Local("Write the time as HH:MM.".to_owned());

		assert_eq!(error.to_string(), "Write the time as HH:MM.");
		assert_eq!((error.code(), error.hint()), ("", None));
	}
}
