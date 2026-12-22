//! Times as the editors show and type them.

/// `00:04.120`, with an hour in front only when there is one.
pub fn clock(seconds: f64) -> String {
	let millis = (seconds.max(0.) * 1000.).round() as u64;
	let (hours, rest) = (millis / 3_600_000, millis % 3_600_000);
	let (minutes, rest) = (rest / 60_000, rest % 60_000);
	let tail = format!("{minutes:02}:{:02}.{:03}", rest / 1000, rest % 1000);

	if hours > 0 { format!("{hours}:{tail}") } else { tail }
}

/// What the person typed, in a form the server reads (SDD-000 time values). `mm:ss.mmm` gains the hours the
/// server asks for; anything else is sent as typed, so the server explains what is wrong with it.
pub fn server_time(typed: &str) -> String {
	let typed = typed.trim();

	match typed.split(':').count() {
		2 => format!("00:{typed}"),
		_ => typed.to_owned(),
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn formats_a_clock() {
		assert_eq!(clock(4.12), "00:04.120");
		assert_eq!(clock(75.0), "01:15.000");
		assert_eq!(clock(3_604.5), "1:00:04.500");
		assert_eq!(clock(-1.), "00:00.000");
	}

	#[test]
	fn completes_a_short_timecode() {
		assert_eq!(server_time(" 00:04.120 "), "00:00:04.120");
		assert_eq!(server_time("12.5s"), "12.5s");
		assert_eq!(server_time("375f"), "375f");
		assert_eq!(server_time("00:00:01.000"), "00:00:01.000");
	}
}
