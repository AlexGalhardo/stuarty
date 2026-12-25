//! What the sign-in screens and the Account screen share: the username filter, the password checklist and the
//! backup codes. The checks here only show the person where they stand; the server decides (core/account).

use std::fs::OpenOptions;
use std::io::{self, Write};
use std::path::{Path, PathBuf};

use gpui_kit::component::input::{InputEvent, InputState};
use gpui_kit::component::{h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, ClipboardItem, Context, Div, Entity, Subscription, Window, div, px};

use crate::theme::{MONO, palette};

const MAX_USERNAME: usize = 16;

/// A username is 4 to 16 lowercase letters a to z: what is typed is lowercased and anything else is left out.
pub fn clean_username(text: &str) -> String {
	text.chars()
		.map(|c| c.to_ascii_lowercase())
		.filter(char::is_ascii_lowercase)
		.take(MAX_USERNAME)
		.collect()
}

/// Applies [`clean_username`] to the field as the person types.
pub fn keep_username_clean<V: 'static>(
	input: &Entity<InputState>,
	window: &mut Window,
	cx: &mut Context<V>,
) -> Subscription {
	cx.subscribe_in(input, window, |_, input, event: &InputEvent, window, cx| {
		if matches!(event, InputEvent::Change) {
			let typed = input.read(cx).value();
			let cleaned = clean_username(&typed);

			if cleaned != typed.as_ref() {
				input.update(cx, |state, cx| state.replace_all(cleaned, window, cx));
			}
		}
	})
}

/// Redraws the view on every keystroke in `input`, so that the checklist follows the typing.
pub fn redraw_on_change<V: 'static>(
	input: &Entity<InputState>,
	window: &mut Window,
	cx: &mut Context<V>,
) -> Subscription {
	cx.subscribe_in(input, window, |_, _, event: &InputEvent, _, cx| {
		if matches!(event, InputEvent::Change) {
			cx.notify();
		}
	})
}

/// The requirements of a password, in the order they are listed.
fn requirements(password: &str, confirmation: &str) -> [(&'static str, bool); 6] {
	let length = password.chars().count();
	let printable = |c: &char| !c.is_whitespace() && !c.is_control();

	[
		("6 to 32 characters", (6..=32).contains(&length)),
		("1 lowercase letter", password.chars().any(char::is_lowercase)),
		("1 uppercase letter", password.chars().any(char::is_uppercase)),
		("1 number", password.chars().any(|c| c.is_ascii_digit())),
		(
			"1 special character",
			password.chars().filter(printable).any(|c| !c.is_alphanumeric()),
		),
		("Both passwords match", !password.is_empty() && password == confirmation),
	]
}

pub fn password_checklist(password: &str, confirmation: &str, cx: &App) -> Div {
	let p = palette(cx);
	let item = |(label, met): &(&'static str, bool)| {
		let color = if *met { p.success } else { p.muted };

		h_flex()
			.gap(px(7.))
			.text_size(px(13.5))
			.child(div().text_color(color).child(if *met { "✓" } else { "○" }))
			.child(div().text_color(if *met { p.text } else { p.muted }).child(*label))
	};
	let all = requirements(password, confirmation);
	let (left, right) = all.split_at(3);

	v_flex()
		.gap_1()
		.child(
			h_flex()
				.items_start()
				.gap_2()
				.child(v_flex().flex_1().gap(px(6.)).children(left.iter().map(item)))
				.child(v_flex().flex_1().gap(px(6.)).children(right.iter().map(item))),
		)
		.when(password.chars().any(char::is_whitespace), |this| {
			this.child(
				div()
					.text_size(px(13.5))
					.text_color(p.danger)
					.child("A password has no spaces."),
			)
		})
}

pub fn code_list(codes: &[String], cx: &App) -> Div {
	let p = palette(cx);

	v_flex()
		.gap(px(8.))
		.children(codes.iter().enumerate().map(|(index, code)| {
			h_flex()
				.gap(px(10.))
				.px(px(14.))
				.py(px(10.))
				.rounded(px(6.))
				.border_1()
				.border_color(p.border_strong)
				.bg(p.background)
				.font_family(MONO)
				.text_size(px(14.5))
				.child(div().text_color(p.muted).child(format!("{}.", index + 1)))
				.child(code.clone())
		}))
}

pub fn copy_codes(codes: &[String], cx: &mut App) {
	cx.write_to_clipboard(ClipboardItem::new_string(codes.join("\n")));
}

/// Asks where to save the codes and writes them there. `done` gets the path, `None` when the person gave up.
pub fn save_codes<V: 'static>(
	codes: &[String],
	cx: &mut Context<V>,
	done: impl FnOnce(&mut V, Result<Option<PathBuf>, String>, &mut Context<V>) + 'static,
) {
	let home = std::env::var_os(if cfg!(windows) { "USERPROFILE" } else { "HOME" })
		.map(PathBuf::from)
		.unwrap_or_default();
	let text = format!(
		"Stuarty backup codes. Each one sets a new password once.\n\n{}\n",
		codes.join("\n")
	);
	let chosen = cx.prompt_for_new_path(&home, Some("stuarty-backup-codes.txt"));

	cx.spawn(async move |view, cx| {
		let saved = match chosen.await {
			Ok(Ok(Some(path))) => {
				cx.background_spawn(async move {
					write_private(&path, &text)
						.map(|()| Some(path))
						.map_err(|error| error.to_string())
				})
				.await
			}
			Ok(Ok(None)) | Err(_) => Ok(None),
			Ok(Err(error)) => Err(error.to_string()),
		};

		// The view that asked may be gone by the time the dialog closes.
		let _ = view.update(cx, |view, cx| {
			done(view, saved, cx);
			cx.notify();
		});
	})
	.detach();
}

/// Writes a file only its owner can read: the codes open the account. On Windows the folder of the person already
/// keeps others out; elsewhere the file would take the default mode, which lets them read it.
fn write_private(path: &Path, text: &str) -> io::Result<()> {
	let mut options = OpenOptions::new();
	options.write(true).create(true).truncate(true);
	#[cfg(unix)]
	{
		use std::os::unix::fs::OpenOptionsExt;
		options.mode(0o600);
	}
	let mut file = options.open(path)?;
	#[cfg(unix)]
	{
		use std::os::unix::fs::PermissionsExt;
		// The mode above applies only to a new file; this one may replace an older one.
		file.set_permissions(std::fs::Permissions::from_mode(0o600))?;
	}
	file.write_all(text.as_bytes())
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn a_username_keeps_only_lowercase_letters() {
		assert_eq!(clean_username("Alex Galhardo_99!é"), "alexgalhardo");
		assert_eq!(clean_username(&"a".repeat(20)), "a".repeat(16));
	}

	#[test]
	fn saved_codes_replace_the_file_and_stay_private() -> io::Result<()> {
		let path = std::env::temp_dir().join(format!("stuarty-codes-{}.txt", std::process::id()));
		std::fs::write(&path, "older and much longer content")?;
		write_private(&path, "codes")?;

		assert_eq!(std::fs::read_to_string(&path)?, "codes");
		#[cfg(unix)]
		{
			use std::os::unix::fs::PermissionsExt;
			assert_eq!(std::fs::metadata(&path)?.permissions().mode() & 0o777, 0o600);
		}

		std::fs::remove_file(&path)
	}

	#[test]
	fn each_requirement_of_a_password_is_told_apart() {
		let met = |password: &str, again: &str| requirements(password, again).map(|(_, met)| met);

		assert_eq!(met("Ab1!xy", "Ab1!xy"), [true; 6]);
		assert_eq!(met("abc", ""), [false, true, false, false, false, false]);
		assert_eq!(met("ABCDE 1", "ABCDE 2"), [true, false, true, true, false, false]);
	}
}
