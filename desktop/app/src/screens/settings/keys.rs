//! API keys of the workspace (SDD-003). Only a person creates one, and its secret is shown once.

use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::checkbox::Checkbox;
use gpui_kit::component::input::Input;
use gpui_kit::component::{Disableable, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{ClipboardItem, Context, Div, SharedString, Window, div, px};
use serde::Deserialize;
use serde_json::{Value, json};

use super::SettingsScreen;
use crate::api::{ApiError, encode};
use crate::load::{self, Load};
use crate::screens::approvals::common::{confirm, done, failed, text};
use crate::theme::{MONO, palette};
use crate::ui::{Tone, badge, failure, field, loading, muted, row, section_panel, section_title, tokens, two_col};

const SCOPES: [(&str, &str); 5] = [
	("read", "Read projects and settings"),
	("edit", "Change projects, texts and the library"),
	("media", "Import and manage media"),
	("render", "Render and export"),
	("admin", "Manage the workspace (at most 30 days)"),
];

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Key {
	pub key_id: String,
	pub name: String,
	pub scopes: Vec<String>,
	pub expires_at: Option<String>,
	pub last_used_at: Option<String>,
	pub revoked_at: Option<String>,
}

#[derive(Deserialize)]
struct Listed {
	#[serde(default)]
	keys: Vec<Key>,
}

pub struct Keys {
	pub list: Load<Vec<Key>>,
	pub scopes: Vec<&'static str>,
	/// The secret of the key just made, until the person leaves.
	pub secret: Option<SharedString>,
	pub busy: bool,
}

impl Default for Keys {
	fn default() -> Self {
		Self {
			list: Load::Loading,
			scopes: vec!["read"],
			secret: None,
			busy: false,
		}
	}
}

impl SettingsScreen {
	pub(super) fn reload_keys(&self, cx: &mut Context<Self>) {
		load::call(
			cx,
			|client| client.get::<Listed>("/keys"),
			|screen, result, _| screen.keys.list = Load::from(result.map(|found| found.keys)),
		);
	}

	pub(super) fn create_key(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		#[derive(Deserialize)]
		struct Created {
			secret: String,
		}

		let Ok(days) = text(&self.key_days, cx).parse::<u32>() else {
			failed(window, cx, &ApiError::Local("Write the days as a number.".to_owned()));
			return;
		};
		let body = json!({
			"name": text(&self.key_name, cx),
			"scopes": self.keys.scopes,
			"expires_in_days": days,
		});
		self.keys.busy = true;
		cx.notify();

		load::call_in(
			window,
			cx,
			move |client| client.post::<Created>("/keys", &body),
			|screen, result, window, cx| {
				screen.keys.busy = false;

				match result {
					Ok(created) => {
						screen.keys.secret = Some(created.secret.into());
						screen.key_name.update(cx, |input, cx| input.set_value("", window, cx));
						done(window, cx, "Key created.");
						screen.reload_keys(cx);
					}
					Err(error) => failed(window, cx, &error),
				}
			},
		);
	}

	pub(super) fn revoke_key(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/keys/{}", encode(id));

		load::call_in(
			window,
			cx,
			move |client| client.delete::<Value>(&path),
			|screen, result, window, cx| {
				match result {
					Ok(_) => done(window, cx, "Key revoked."),
					Err(error) => failed(window, cx, &error),
				}

				screen.reload_keys(cx);
			},
		);
	}

	fn secret_banner(secret: SharedString, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);

		v_flex()
			.p(tokens::SPACE_4)
			.gap(tokens::SPACE_2)
			.rounded(tokens::CONTROL_RADIUS)
			.border_1()
			.border_color(p.warning)
			.bg(p.warning_soft)
			.child(div().font_semibold().child("The secret of the new key, shown only now"))
			.child(div().font_family(MONO).text_size(px(12.)).child(secret.clone()))
			.child(
				h_flex()
					.gap_2()
					.child(
						Button::new("key-copy")
							.small()
							.outline()
							.label("Copy")
							.on_click(move |_, window, cx| {
								cx.write_to_clipboard(ClipboardItem::new_string(secret.to_string()));
								done(window, cx, "Secret copied.");
							}),
					)
					.child(
						Button::new("key-hide")
							.small()
							.ghost()
							.label("I kept it")
							.on_click(cx.listener(|screen, _, _, cx| {
								screen.keys.secret = None;
								cx.notify();
							})),
					),
			)
	}

	fn key_row(&self, key: &Key, cx: &mut Context<Self>) -> Div {
		let revoked = key.revoked_at.is_some();
		let mut about = vec![key.scopes.join(", ")];

		if let Some(expires) = &key.expires_at {
			about.push(format!("expires {}", self.clock.when(expires)));
		}

		about.push(key.last_used_at.as_ref().map_or_else(
			|| "never used".to_owned(),
			|at| format!("last used {}", self.clock.when(at)),
		));

		let (id, name) = (key.key_id.clone(), key.name.clone());

		row(cx)
			.child(
				v_flex()
					.flex_1()
					.min_w_0()
					.child(div().font_semibold().child(key.name.clone()))
					.child(muted(about.join(" · "), cx)),
			)
			.child(if revoked {
				badge(Tone::Neutral, "Revoked", cx).into_any_element()
			} else {
				Button::new(SharedString::from(format!("revoke-{}", key.key_id)))
					.xsmall()
					.outline()
					.danger()
					.label("Revoke")
					.on_click(cx.listener(move |_, _, window, cx| {
						let id = id.clone();

						confirm(
							window,
							cx,
							"Revoke this key?",
							format!("Whatever uses {name} stops working at once."),
							"Revoke",
							move |screen, window, cx| screen.revoke_key(&id, window, cx),
						);
					}))
					.into_any_element()
			})
	}

	pub(super) fn keys_section(&self, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let mut scopes = v_flex().gap_2();

		for (scope, what) in SCOPES {
			scopes = scopes.child(
				Checkbox::new(SharedString::from(format!("scope-{scope}")))
					.label(format!("{scope}: {what}"))
					.checked(self.keys.scopes.contains(&scope))
					.on_click(cx.listener(move |screen, checked: &bool, _, cx| {
						screen.keys.scopes.retain(|chosen| *chosen != scope);

						if *checked {
							screen.keys.scopes.push(scope);
						}

						cx.notify();
					})),
			);
		}

		let create_col = section_panel()
			.child(section_title("New key"))
			.child(field("Name", Input::new(&self.key_name).bg(p.background), cx))
			.child(field(
				"Valid for (days)",
				Input::new(&self.key_days).bg(p.background),
				cx,
			))
			.child(field("May", scopes, cx))
			.child(
				h_flex().justify_end().child(
					Button::new("key-create")
						.small()
						.primary()
						.label("Create key")
						.loading(self.keys.busy)
						.disabled(self.keys.busy)
						.on_click(cx.listener(|screen, _, window, cx| screen.create_key(window, cx))),
				),
			);

		let list_head = section_panel().child(section_title("Your keys"));
		let list_col = match &self.keys.list {
			Load::Loading => list_head.child(loading(cx)),
			Load::Failed(error) => list_head.child(failure(
				error,
				cx.listener(|screen, _, _, cx| screen.reload_keys(cx)),
				cx,
			)),
			Load::Ready(keys) if keys.is_empty() => list_head.child(muted("No key yet.", cx)),
			Load::Ready(keys) => keys
				.iter()
				.fold(list_head, |list, key| list.child(self.key_row(key, cx))),
		};

		v_flex()
			.w_full()
			.gap(tokens::SPACE_4)
			.children(self.keys.secret.clone().map(|secret| Self::secret_banner(secret, cx)))
			.child(two_col(create_col, list_col, cx))
	}
}
