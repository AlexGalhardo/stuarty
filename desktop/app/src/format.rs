//! Pure text and measure formatting shared across the desktop application: RFC 3339 timestamps, clocks, decimal
//! byte sizes (matching Go's `core/asset/size.go`), currency amounts and server error messages.

use std::time::{SystemTime, UNIX_EPOCH};

use serde_json::Value;

use crate::api::ApiError;

const DAY_SECONDS: i64 = 86_400;
const MICROS_PER_UNIT: i64 = 1_000_000;

const MONTHS: [&str; 12] = [
	"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec",
];

/// Converts a civil Gregorian date to days since 1970-01-01, returning `None` for non-existent dates (e.g. Feb 29
/// in a non-leap year or month 13).
pub fn days_from_civil(year: i64, month: u32, day: u32) -> Option<i64> {
	if !(1..=9999).contains(&year) || !(1..=12).contains(&month) || !(1..=31).contains(&day) {
		return None;
	}

	// Howard Hinnant's civil-date algorithm (round-tripped to reject impossible dates like 2026-02-29).
	let shifted = if month <= 2 { year - 1 } else { year };
	let era = shifted.div_euclid(400);
	let of_era = shifted - era * 400;
	let month_of_year = i64::from((month + 9) % 12);
	let of_year = (153 * month_of_year + 2) / 5 + i64::from(day) - 1;
	let of_cycle = of_era * 365 + of_era / 4 - of_era / 100 + of_year;
	let days = era * 146_097 + of_cycle - 719_468;

	(civil_from_days(days) == (year, month, day)).then_some(days)
}

/// Converts days since 1970-01-01 back to `(year, month, day)`.
pub fn civil_from_days(days: i64) -> (i64, u32, u32) {
	let shifted = days + 719_468;
	let era = shifted.div_euclid(146_097);
	let of_cycle = shifted - era * 146_097;
	let of_era = (of_cycle - of_cycle / 1460 + of_cycle / 36_524 - of_cycle / 146_096) / 365;
	let of_year = of_cycle - (365 * of_era + of_era / 4 - of_era / 100);
	let month_of_year = (5 * of_year + 2) / 153;
	let day = of_year - (153 * month_of_year + 2) / 5 + 1;
	let month = if month_of_year < 10 {
		month_of_year + 3
	} else {
		month_of_year - 9
	};
	let year = of_era + era * 400 + i64::from(month <= 2);

	(year, u32::try_from(month).unwrap_or(1), u32::try_from(day).unwrap_or(1))
}

/// Seconds since 1970-01-01T00:00:00Z of an RFC 3339 timestamp such as `2026-12-22T00:53:04.539Z` or `...-03:00`.
pub fn parse_instant(text: &str) -> Option<i64> {
	let (date, time) = text.trim().split_once(['T', 't'])?;
	let mut date_parts = date.splitn(3, '-');
	let year: i64 = date_parts.next()?.parse().ok()?;
	let month: u32 = date_parts.next()?.parse().ok()?;
	let day: u32 = date_parts.next()?.parse().ok()?;
	let days = days_from_civil(year, month, day)?;

	let zone_at = time.find(['Z', 'z', '+', '-'])?;
	let (clock, zone) = time.split_at(zone_at);
	let mut parts = clock.splitn(3, ':');
	let hour: i64 = parts.next()?.parse().ok()?;
	let minute: i64 = parts.next()?.parse().ok()?;
	let second: i64 = match parts.next() {
		Some(second) => second.split('.').next()?.parse().ok()?,
		None => 0,
	};

	if !(0..=23).contains(&hour) || !(0..=59).contains(&minute) || !(0..=60).contains(&second) {
		return None;
	}

	let offset = if zone.eq_ignore_ascii_case("Z") {
		0
	} else {
		let (hours, minutes) = zone.get(1..)?.split_once(':')?;
		let off_hours: i64 = hours.parse().ok()?;
		let off_minutes: i64 = minutes.parse().ok()?;
		if !(0..=23).contains(&off_hours) || !(0..=59).contains(&off_minutes) {
			return None;
		}
		let seconds = off_hours * 3600 + off_minutes * 60;
		if zone.starts_with('-') { -seconds } else { seconds }
	};

	Some(days * DAY_SECONDS + hour * 3600 + minute * 60 + second - offset)
}

/// Current Unix epoch time in seconds.
pub fn now_seconds() -> i64 {
	SystemTime::now()
		.duration_since(UNIX_EPOCH)
		.ok()
		.and_then(|since| i64::try_from(since.as_secs()).ok())
		.unwrap_or_default()
}

/// `Nov 26` from a timestamp or a `YYYY-MM-DD` date; the text itself when it is neither.
pub fn short_date(timestamp: &str) -> String {
	let month = timestamp.get(5..7).and_then(|m| m.parse::<usize>().ok());
	let day = timestamp.get(8..10).and_then(|d| d.parse::<u32>().ok());

	match (month.and_then(|m| MONTHS.get(m.wrapping_sub(1))), day) {
		(Some(month), Some(day)) => format!("{month} {day}"),
		_ => timestamp.to_owned(),
	}
}

/// How long ago, in the words of the design: `just now`, `12 min ago`, `1 hour ago`, `yesterday`, `2 days ago`.
pub fn ago(timestamp: &str, now: i64) -> String {
	let Some(then) = parse_instant(timestamp) else {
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

/// Rounded duration as `MM:SS` or `H:MM:SS` (`00:06`, `02:18`, `1:02:05`).
pub fn clock(seconds: f64) -> String {
	let total = seconds.max(0.).round() as u64;
	let (hours, minutes, seconds) = (total / 3600, total / 60 % 60, total % 60);

	if hours > 0 {
		format!("{hours}:{minutes:02}:{seconds:02}")
	} else {
		format!("{minutes:02}:{seconds:02}")
	}
}

/// Milliseconds formatted as `HH:MM:SS` for transport counters (`00:01:05`, `01:01:01`).
pub fn clock_hms_ms(ms: i64) -> String {
	let total_secs = ms.max(0) / 1000;
	let hours = total_secs / 3600;
	let mins = (total_secs % 3600) / 60;
	let secs = total_secs % 60;

	format!("{hours:02}:{mins:02}:{secs:02}")
}

/// Seconds formatted with millisecond precision (`00:04.120`, `1:00:04.500`).
pub fn clock_millis(seconds: f64) -> String {
	let millis = (seconds.max(0.) * 1000.).round() as u64;
	let (hours, rest) = (millis / 3_600_000, millis % 3_600_000);
	let (minutes, rest) = (rest / 60_000, rest % 60_000);
	let tail = format!("{minutes:02}:{:02}.{:03}", rest / 1000, rest % 1000);

	if hours > 0 { format!("{hours}:{tail}") } else { tail }
}

/// Decimal byte size matching the Go server's unit convention (`1 KB = 1,000 B`, e.g. `900 B`, `14.2 MB`).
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

/// Signed decimal byte size, clamping negative values to `0 B`.
pub fn bytes_signed(size: i64) -> String {
	bytes(u64::try_from(size).unwrap_or(0))
}

/// Millionths of a currency unit, with at least two decimals and as many as small model prices need (`$0.00474`,
/// `$1.20`, `-0.20 EUR`).
pub fn money(micros: i64, currency: &str) -> String {
	let sign = if micros < 0 { "-" } else { "" };
	let value = micros.unsigned_abs();
	let unit = MICROS_PER_UNIT.unsigned_abs();
	let mut fraction = format!("{:06}", value % unit);

	while fraction.len() > 2 && fraction.ends_with('0') {
		fraction.pop();
	}

	let number = format!("{sign}{}.{fraction}", value / unit);

	match currency {
		"" | "USD" => format!("${number}"),
		other => format!("{number} {other}"),
	}
}

/// Formats a count with a simple English plural (`1 doc`, `3 docs`).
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
	fn parses_rfc3339_instants_with_fractions_and_offsets() {
		assert_eq!(parse_instant("1970-01-01T00:00:00Z"), Some(0));
		assert_eq!(parse_instant("1970-01-02T00:00:01.539Z"), Some(86_401));
		assert_eq!(parse_instant("1970-01-01T00:00:00-03:00"), Some(10_800));
		assert_eq!(parse_instant("1970-01-01T03:30:00+03:30"), Some(0));
		assert_eq!(parse_instant("2026-12-22T00:49:46.606Z"), Some(1_797_900_586));
		assert_eq!(
			parse_instant("2026-12-21T21:49:46-03:00"),
			parse_instant("2026-12-22T00:49:46Z")
		);
		assert_eq!(parse_instant("2024-02-29T12:00:00Z"), Some(1_709_208_000));
		assert_eq!(parse_instant("2026-02-29T12:00:00Z"), None);
		assert_eq!(parse_instant("2026-13-01T00:00:00Z"), None);
		assert_eq!(parse_instant("2026-01-01T25:00:00Z"), None);
		assert_eq!(parse_instant("2026-01-01T00:60:00Z"), None);
		assert_eq!(parse_instant("yesterday"), None);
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
		assert_eq!(short_date("2026-11-26"), "Nov 26");
		assert_eq!(short_date("soon"), "soon");
	}

	#[test]
	fn formats_clocks() {
		assert_eq!(clock(-1.0), "00:00");
		assert_eq!(clock(6.0), "00:06");
		assert_eq!(clock(138.2), "02:18");
		assert_eq!(clock(3725.0), "1:02:05");

		assert_eq!(clock_hms_ms(-500), "00:00:00");
		assert_eq!(clock_hms_ms(0), "00:00:00");
		assert_eq!(clock_hms_ms(65_000), "00:01:05");
		assert_eq!(clock_hms_ms(3_661_000), "01:01:01");

		assert_eq!(clock_millis(4.12), "00:04.120");
		assert_eq!(clock_millis(75.0), "01:15.000");
		assert_eq!(clock_millis(3_604.5), "1:00:04.500");
		assert_eq!(clock_millis(-1.0), "00:00.000");
	}

	#[test]
	fn formats_decimal_bytes_and_money() {
		assert_eq!(bytes(0), "0 B");
		assert_eq!(bytes(900), "900 B");
		assert_eq!(bytes(1_000), "1.0 KB");
		assert_eq!(bytes(14_200_000), "14.2 MB");
		assert_eq!(bytes(2_500_000_000), "2.5 GB");
		assert_eq!(bytes_signed(-10), "0 B");
		assert_eq!(bytes_signed(512), "512 B");
		assert_eq!(bytes_signed(5_000_000), "5.0 MB");

		assert_eq!(money(0, "USD"), "$0.00");
		assert_eq!(money(4_740, "USD"), "$0.00474");
		assert_eq!(money(1_200_000, "USD"), "$1.20");
		assert_eq!(money(0, "EUR"), "0.00 EUR");
		assert_eq!(money(-200_000, "EUR"), "-0.20 EUR");

		assert_eq!(plural(1, "doc"), "1 doc");
		assert_eq!(plural(3, "doc"), "3 docs");
	}
}
