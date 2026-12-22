//! Pure text formatting shared by the content screens: times, sizes, money and the errors of the server.

use std::time::{SystemTime, UNIX_EPOCH};

use serde_json::Value;

use crate::api::ApiError;

/// Seconds since the epoch of an RFC 3339 timestamp such as `2026-11-23T22:20:11.520Z`. The server writes UTC;
/// an offset is applied when there is one.
pub fn epoch_seconds(timestamp: &str) -> Option<i64> {
	let number = |from: usize, to: usize| timestamp.get(from..to)?.parse::<i64>().ok();
	let (year, month, day) = (number(0, 4)?, number(5, 7)?, number(8, 10)?);
	let (hour, minute, second) = (number(11, 13)?, number(14, 16)?, number(17, 19)?);

	if !(1..=12).contains(&month) || !(1..=31).contains(&day) {
		return None;
	}

	// Days from the civil date (H. Hinnant, "chrono-compatible low-level date algorithms").
	let year = if month <= 2 { year - 1 } else { year };
	let era = year.div_euclid(400);
	let year_of_era = year - era * 400;
	let day_of_year = (153 * ((month + 9) % 12) + 2) / 5 + day - 1;
	let day_of_era = year_of_era * 365 + year_of_era / 4 - year_of_era / 100 + day_of_year;
	let days = era * 146_097 + day_of_era - 719_468;

	Some(days * 86_400 + hour * 3600 + minute * 60 + second - offset_seconds(timestamp.get(19..)?))
}

fn offset_seconds(rest: &str) -> i64 {
	let Some(at) = rest.find(['+', '-']) else { return 0 };
	let sign = if rest.as_bytes().get(at) == Some(&b'-') { -1 } else { 1 };
	let part = |from: usize| rest.get(at + from..at + from + 2).and_then(|t| t.parse::<i64>().ok());

	sign * (part(1).unwrap_or(0) * 3600 + part(4).unwrap_or(0) * 60)
}

pub fn now_seconds() -> i64 {
	SystemTime::now()
		.duration_since(UNIX_EPOCH)
		.map_or(0, |d| d.as_secs().try_into().unwrap_or(i64::MAX))
}

const MONTHS: [&str; 12] = [
	"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec",
];

/// `Nov 26` from a timestamp or a `YYYY-MM-DD` date; the text itself when it is neither.
pub fn short_date(timestamp: &str) -> String {
	let month = timestamp.get(5..7).and_then(|m| m.parse::<usize>().ok());
	let day = timestamp.get(8..10).and_then(|d| d.parse::<u32>().ok());

	match (month.and_then(|m| MONTHS.get(m.wrapping_sub(1))), day) {
		(Some(month), Some(day)) => format!("{month} {day}"),
		_ => timestamp.to_owned(),
	}
}

/// How long ago, in the words of the design: `12 min ago`, `1 hour ago`, `yesterday`, `2 days ago`.
pub fn ago(timestamp: &str, now: i64) -> String {
	let Some(then) = epoch_seconds(timestamp) else {
		return short_date(timestamp);
	};
	let seconds = (now - then).max(0);

	match seconds {
		0..60 => "just now".to_owned(),
		60..3600 => format!("{} min ago", seconds / 60),
		3600..7200 => "1 hour ago".to_owned(),
		7200..86_400 => format!("{} hours ago", seconds / 3600),
		86_400..172_800 => "yesterday".to_owned(),
		172_800..2_592_000 => format!("{} days ago", seconds / 86_400),
		_ => short_date(timestamp),
	}
}

/// `00:06`, `02:18`, `1:02:05`.
pub fn clock(seconds: f64) -> String {
	let total = seconds.max(0.).round() as u64;
	let (hours, minutes, seconds) = (total / 3600, total / 60 % 60, total % 60);

	if hours > 0 {
		format!("{hours}:{minutes:02}:{seconds:02}")
	} else {
		format!("{minutes:02}:{seconds:02}")
	}
}

/// Decimal units, as the server writes them (`14.2 MB`).
pub fn bytes(size: u64) -> String {
	const UNITS: [&str; 4] = ["B", "KB", "MB", "GB"];
	let mut value = size as f64;
	let mut unit = 0;

	while value >= 1000. && unit < UNITS.len() - 1 {
		value /= 1000.;
		unit += 1;
	}

	let name = UNITS.get(unit).copied().unwrap_or("B");

	if unit == 0 {
		format!("{size} {name}")
	} else {
		format!("{value:.1} {name}")
	}
}

/// Millionths of a currency unit, with the digits a small model price needs: `$0.00474`, `$1.20`.
pub fn money(micros: i64, currency: &str) -> String {
	let mut text = format!("{:.5}", micros as f64 / 1e6);

	while text.ends_with('0') && text.len() - text.find('.').unwrap_or(0) > 3 {
		text.pop();
	}

	match currency {
		"USD" | "" => format!("${text}"),
		other => format!("{text} {other}"),
	}
}

pub fn plural(count: usize, one: &str) -> String {
	if count == 1 {
		format!("1 {one}")
	} else {
		format!("{count} {one}s")
	}
}

/// The fields a `E_VALIDATION` answer says are wrong: `(path, message)`.
pub fn field_errors(error: &ApiError) -> Vec<(String, String)> {
	error
		.details()
		.get("fields")
		.and_then(Value::as_array)
		.map(|fields| {
			fields
				.iter()
				.filter_map(|field| {
					let path = field.get("path").or_else(|| field.get("field"))?.as_str()?;
					let message = field.get("message").or_else(|| field.get("reason"))?.as_str()?;

					Some((path.to_owned(), message.to_owned()))
				})
				.collect()
		})
		.unwrap_or_default()
}

/// The message of the server with its hint, for a notification.
pub fn explain(error: &ApiError) -> String {
	match error.hint() {
		Some(hint) => format!("{error} {hint}"),
		None => error.to_string(),
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn reads_timestamps_with_and_without_offsets() {
		assert_eq!(epoch_seconds("1970-01-01T00:00:00Z"), Some(0));
		assert_eq!(epoch_seconds("2026-12-22T00:49:46.606Z"), Some(1_797_900_586));
		assert_eq!(
			epoch_seconds("2026-12-21T21:49:46-03:00"),
			epoch_seconds("2026-12-22T00:49:46Z")
		);
		assert_eq!(epoch_seconds("2026-13-01T00:00:00Z"), None);
		assert_eq!(epoch_seconds("soon"), None);
	}

	#[test]
	fn says_how_long_ago() {
		let now = 1_797_900_586;

		assert_eq!(ago("2026-12-22T00:49:40Z", now), "just now");
		assert_eq!(ago("2026-12-22T00:37:46Z", now), "12 min ago");
		assert_eq!(ago("2026-12-21T23:30:00Z", now), "1 hour ago");
		assert_eq!(ago("2026-12-20T23:00:00Z", now), "yesterday");
		assert_eq!(ago("2026-12-19T00:00:00Z", now), "3 days ago");
		assert_eq!(ago("2026-09-01T00:00:00Z", now), "Sep 1");
	}

	#[test]
	fn formats_measures() {
		assert_eq!(clock(6.0), "00:06");
		assert_eq!(clock(138.2), "02:18");
		assert_eq!(clock(3725.0), "1:02:05");
		assert_eq!(bytes(900), "900 B");
		assert_eq!(bytes(14_200_000), "14.2 MB");
		assert_eq!(money(4_740, "USD"), "$0.00474");
		assert_eq!(money(1_200_000, "USD"), "$1.20");
		assert_eq!(money(0, "EUR"), "0.00 EUR");
		assert_eq!(plural(1, "doc"), "1 doc");
		assert_eq!(plural(3, "doc"), "3 docs");
	}
}
