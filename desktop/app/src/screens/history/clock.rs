//! Local time without a date crate of our own: the name of the zone comes from the system, and its offsets from the
//! time zone database that `gpui-component` already carries for its calendar.

#![allow(dead_code, reason = "shared with the screens built after the first one")]

use std::sync::{Arc, OnceLock};
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use gpui_kit::base::CalendarState;
use gpui_kit::{AppContext, Context, Window};

use crate::load;

const DAY: i64 = 86_400;
const MONTHS: [&str; 12] = [
	"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec",
];
const MONTH_NAMES: [&str; 12] = [
	"January",
	"February",
	"March",
	"April",
	"May",
	"June",
	"July",
	"August",
	"September",
	"October",
	"November",
	"December",
];

/// A day of the proleptic Gregorian calendar, kept as days since 1970-01-01.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Default)]
pub struct Day(i64);

impl Day {
	/// `None` for a date that does not exist, such as 2026-02-30.
	pub fn new(year: i64, month: u32, day: u32) -> Option<Self> {
		if !(1..=9999).contains(&year) || !(1..=12).contains(&month) || !(1..=31).contains(&day) {
			return None;
		}

		let shifted = if month <= 2 { year - 1 } else { year };
		let era = shifted.div_euclid(400);
		let of_era = shifted - era * 400;
		let month_of_year = i64::from((month + 9) % 12);
		let of_year = (153 * month_of_year + 2) / 5 + i64::from(day) - 1;
		let of_cycle = of_era * 365 + of_era / 4 - of_era / 100 + of_year;
		let found = Self(era * 146_097 + of_cycle - 719_468);

		(found.parts() == (year, month, day)).then_some(found)
	}

	/// Reads `YYYY-MM-DD`.
	pub fn parse(text: &str) -> Option<Self> {
		let mut parts = text.trim().splitn(3, '-');
		let year = parts.next()?.parse().ok()?;
		let month = parts.next()?.parse().ok()?;
		let day = parts.next()?.parse().ok()?;

		Self::new(year, month, day)
	}

	/// Year, month (1 to 12) and day of the month.
	pub fn parts(self) -> (i64, u32, u32) {
		let shifted = self.0 + 719_468;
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

	pub fn add(self, days: i64) -> Self {
		Self(self.0 + days)
	}

	/// Days from Monday: 0 for Monday, 6 for Sunday.
	pub fn weekday(self) -> i64 {
		(self.0 + 3).rem_euclid(7)
	}

	pub fn monday(self) -> Self {
		self.add(-self.weekday())
	}

	pub fn first_of_month(self) -> Self {
		let (_, _, day) = self.parts();

		self.add(1 - i64::from(day))
	}

	/// The first day of the month `months` away.
	pub fn add_months(self, months: i64) -> Self {
		let (year, month, _) = self.parts();
		let index = year * 12 + i64::from(month) - 1 + months;

		u32::try_from(index.rem_euclid(12) + 1)
			.ok()
			.and_then(|month| Self::new(index.div_euclid(12), month, 1))
			.unwrap_or(self)
	}

	/// `November 2026`.
	pub fn month_label(self) -> String {
		let (year, month, _) = self.parts();

		format!("{} {year}", name_of(&MONTH_NAMES, month))
	}

	/// `Nov 26`.
	pub fn label(self) -> String {
		let (_, month, day) = self.parts();

		format!("{} {day}", name_of(&MONTHS, month))
	}

	/// `2026-11-26`, the form the server reads.
	pub fn iso(self) -> String {
		let (year, month, day) = self.parts();

		format!("{year:04}-{month:02}-{day:02}")
	}
}

fn name_of(names: &[&'static str; 12], month: u32) -> &'static str {
	month
		.checked_sub(1)
		.and_then(|index| names.get(usize::try_from(index).ok()?))
		.copied()
		.unwrap_or_default()
}

/// Seconds since 1970 of an RFC 3339 instant such as `2026-12-22T00:53:04.539Z` or `...-03:00`.
pub fn parse_instant(text: &str) -> Option<i64> {
	let (date, time) = text.split_once('T')?;
	let day = Day::parse(date)?;
	let zone_at = time.find(['Z', '+', '-'])?;
	let (clock, zone) = time.split_at(zone_at);
	let mut parts = clock.splitn(3, ':');
	let hour: i64 = parts.next()?.parse().ok()?;
	let minute: i64 = parts.next()?.parse().ok()?;
	let second: i64 = match parts.next() {
		Some(second) => second.split('.').next()?.parse().ok()?,
		None => 0,
	};

	let offset = if zone == "Z" {
		0
	} else {
		let (hours, minutes) = zone.get(1..)?.split_once(':')?;
		let seconds = hours.parse::<i64>().ok()? * 3600 + minutes.parse::<i64>().ok()? * 60;

		if zone.starts_with('-') { -seconds } else { seconds }
	};

	Some(day.0 * DAY + hour * 3600 + minute * 60 + second - offset)
}

pub fn now() -> i64 {
	SystemTime::now()
		.duration_since(UNIX_EPOCH)
		.ok()
		.and_then(|since| i64::try_from(since.as_secs()).ok())
		.unwrap_or_default()
}

/// An instant as the wall clock of a zone shows it.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Wall {
	pub day: Day,
	pub minute_of_day: i64,
}

impl Wall {
	/// `14:05`.
	pub fn time(self) -> String {
		format!("{:02}:{:02}", self.minute_of_day / 60, self.minute_of_day % 60)
	}
}

type Offset = Arc<dyn Fn(i64) -> i64 + Send + Sync>;

/// The zone of the person.
#[derive(Clone)]
pub struct Clock {
	/// The IANA name, which the server also reads.
	pub zone: String,
	offset: Offset,
}

impl Default for Clock {
	fn default() -> Self {
		Self {
			zone: "UTC".to_owned(),
			offset: Arc::new(|_| 0),
		}
	}
}

impl Clock {
	/// Asks the system for its zone in the background and hands the view a clock of it. Until then, and when the
	/// system does not say, times are UTC and labelled so.
	pub fn load<V: 'static>(
		window: &mut Window,
		cx: &mut Context<V>,
		apply: impl FnOnce(&mut V, Self, &mut Window, &mut Context<V>) + 'static,
	) {
		load::call_in(
			window,
			cx,
			|_| Ok(local_zone().to_owned()),
			|view, zone, window, cx| {
				let clock = zone.ok().and_then(|zone| Self::of_zone(zone, window, cx));
				apply(view, clock.unwrap_or_default(), window, cx);
			},
		);
	}

	/// `None` when the database does not know the zone.
	pub fn of_zone<V: 'static>(zone: String, window: &mut Window, cx: &mut Context<V>) -> Option<Self> {
		// The calendar state is the public source of a date value of the time zone library.
		let today = cx.new(|cx| CalendarState::new(window, cx)).read(cx).today();
		let start = today.in_tz(&zone).ok()?;
		let origin = start.timestamp().as_second();
		let offset = move |instant: i64| {
			let delta = instant.saturating_sub(origin);
			let step = Duration::from_secs(delta.unsigned_abs());
			let at = if delta >= 0 {
				start.checked_add(step)
			} else {
				start.checked_sub(step)
			};

			at.map_or(0, |at| i64::from(at.offset().seconds()))
		};

		Some(Self {
			zone,
			offset: Arc::new(offset),
		})
	}

	pub fn wall(&self, instant: i64) -> Wall {
		let local = instant + (self.offset)(instant);

		Wall {
			day: Day(local.div_euclid(DAY)),
			minute_of_day: local.rem_euclid(DAY) / 60,
		}
	}

	pub fn today(&self) -> Day {
		self.wall(now()).day
	}

	/// An instant of the server as a person reads it: `Today, 09:24`, `Yesterday, 18:00`, `Nov 26, 12:00`.
	pub fn when(&self, text: &str) -> String {
		match parse_instant(text) {
			Some(instant) => describe(self.wall(instant), self.today()),
			None => text.to_owned(),
		}
	}
}

fn describe(wall: Wall, today: Day) -> String {
	let day = if wall.day == today {
		"Today".to_owned()
	} else if wall.day == today.add(-1) {
		"Yesterday".to_owned()
	} else if wall.day == today.add(1) {
		"Tomorrow".to_owned()
	} else if wall.day.parts().0 == today.parts().0 {
		wall.day.label()
	} else {
		format!("{}, {}", wall.day.label(), wall.day.parts().0)
	};

	format!("{day}, {}", wall.time())
}

/// The IANA name of the zone of this computer, or `UTC` when the system does not say. Blocks on the first call.
pub fn local_zone() -> &'static str {
	static ZONE: OnceLock<String> = OnceLock::new();

	ZONE.get_or_init(|| system_zone().unwrap_or_else(|| "UTC".to_owned()))
}

#[cfg(windows)]
fn system_zone() -> Option<String> {
	use std::os::windows::process::CommandExt;
	use std::process::Command;

	// Windows names its zones in its own way; its globalization API answers the IANA name of the current one.
	const SCRIPT: &str = "[Windows.Globalization.Calendar,Windows.Globalization,ContentType=WindowsRuntime] | \
	                      Out-Null; (New-Object Windows.Globalization.Calendar).GetTimeZone()";
	// CREATE_NO_WINDOW: a console program started by a window app would otherwise flash a console.
	const NO_WINDOW: u32 = 0x0800_0000;

	let answer = Command::new("powershell")
		.args(["-NoProfile", "-NonInteractive", "-Command", SCRIPT])
		.creation_flags(NO_WINDOW)
		.output()
		.ok()?;

	zone_name(&String::from_utf8_lossy(&answer.stdout))
}

#[cfg(not(windows))]
fn system_zone() -> Option<String> {
	std::env::var("TZ")
		.ok()
		.and_then(|zone| zone_name(zone.trim_start_matches(':')))
		.or_else(|| {
			let target = std::fs::read_link("/etc/localtime").ok()?;
			let target = target.to_str()?;

			zone_name(target.split_once("zoneinfo/")?.1)
		})
}

fn zone_name(text: &str) -> Option<String> {
	let name = text.trim();
	let plain = !name.is_empty()
		&& name.len() <= 64
		&& name
			.bytes()
			.all(|byte| byte.is_ascii_alphanumeric() || b"/_+-".contains(&byte));

	plain.then(|| name.to_owned())
}

#[cfg(test)]
mod tests {
	use super::*;
	use gpui_kit::{Empty, IntoElement, Render, TestAppContext};

	#[test]
	fn days_round_trip_across_month_and_year_ends() {
		for (year, month, day) in [(1970, 1, 1), (2000, 2, 29), (2026, 12, 31), (2027, 3, 1)] {
			let found = Day::new(year, month, day);
			assert_eq!(found.map(Day::parts), Some((year, month, day)));
		}

		assert_eq!(Day::new(2026, 2, 29), None);
		assert_eq!(Day::parse("2026-13-01"), None);
		assert_eq!(Day::parse("2026-11-26").map(Day::weekday), Some(3));
		assert_eq!(
			Day::parse("2026-11-26").map(|day| day.monday().iso()),
			Some("2026-11-23".to_owned())
		);
		assert_eq!(
			Day::parse("2026-11-26").map(|day| day.add_months(2).iso()),
			Some("2027-01-01".to_owned())
		);
		assert_eq!(
			Day::parse("2026-01-31").map(|day| day.add_months(-1).month_label()),
			Some("December 2025".to_owned())
		);
	}

	#[test]
	fn reads_instants_with_fractions_and_offsets() {
		assert_eq!(parse_instant("1970-01-01T00:00:00Z"), Some(0));
		assert_eq!(parse_instant("1970-01-02T00:00:01.539Z"), Some(86_401));
		assert_eq!(parse_instant("1970-01-01T00:00:00-03:00"), Some(10_800));
		assert_eq!(parse_instant("1970-01-01T03:30:00+03:30"), Some(0));
		assert_eq!(parse_instant("yesterday"), None);
	}

	#[test]
	fn names_the_days_around_today() {
		let today = Day::parse("2026-12-22").unwrap_or_default();
		let at = |day: Day| Wall {
			day,
			minute_of_day: 9 * 60 + 5,
		};

		assert_eq!(describe(at(today), today), "Today, 09:05");
		assert_eq!(describe(at(today.add(-1)), today), "Yesterday, 09:05");
		assert_eq!(describe(at(today.add(9)), today), "Dec 31, 09:05");
		assert_eq!(describe(at(today.add(10)), today), "Jan 1, 2027, 09:05");
	}

	#[test]
	fn refuses_what_is_not_a_zone_name() {
		assert_eq!(zone_name("America/Sao_Paulo\r\n"), Some("America/Sao_Paulo".to_owned()));
		assert_eq!(zone_name("Exception calling GetTimeZone"), None);
		assert_eq!(zone_name(""), None);
	}

	struct Nothing;

	impl Render for Nothing {
		fn render(&mut self, _: &mut Window, _: &mut Context<Self>) -> impl IntoElement {
			Empty
		}
	}

	#[gpui_kit::test]
	fn follows_the_daylight_saving_of_a_zone(cx: &mut TestAppContext) {
		let (view, cx) = cx.add_window_view(|_, _| Nothing);

		view.update_in(cx, |_, window, cx| {
			let clock = Clock::of_zone("Europe/Lisbon".to_owned(), window, cx).unwrap_or_default();
			let summer = parse_instant("2026-07-01T12:00:00Z").unwrap_or_default();
			let winter = parse_instant("2026-12-01T12:00:00Z").unwrap_or_default();

			assert_eq!(clock.zone, "Europe/Lisbon");
			assert_eq!(clock.wall(summer).time(), "13:00");
			assert_eq!(clock.wall(winter).time(), "12:00");
			assert!(Clock::of_zone("Nowhere/None".to_owned(), window, cx).is_none());
		});
	}
}
