//! Sending a new revision to the server, without losing what is typed meanwhile.

use gpui_kit::component::WindowExt;
use gpui_kit::component::notification::Notification;
use gpui_kit::{Context, Window};
use serde_json::{Value, json};

use super::{Drafts, Unsaved, WritingScreen, model};
use crate::load::{self, Load};
use crate::screens::projects::format::explain;

impl WritingScreen {
	/// Sends a new revision, then reads the text again.
	fn write(
		&mut self,
		path: String,
		body: Value,
		method: fn(&crate::api::Client, &str, &Value) -> Result<Value, crate::api::ApiError>,
		sent: (String, String),
		window: &mut Window,
		cx: &mut Context<Self>,
	) {
		let Some((project, item)) = self.selected.clone() else {
			return;
		};

		self.busy = true;
		self.error = None;
		cx.notify();

		load::call_in(
			window,
			cx,
			move |client| method(client, &path, &body),
			move |screen, result, window, cx| {
				let here = screen.selected.as_ref().is_some_and(|(_, shown)| *shown == item);

				match result {
					Ok(answer) => {
						let revision = answer.pointer("/item/revision").and_then(Value::as_i64);
						screen.saved_as(&item, &sent, revision.unwrap_or_default(), here, cx);

						if here {
							screen.open = None;
							screen.select(&project, &item, window, cx);
						}

						screen.reload_list(cx);
						window.push_notification(Notification::success("Revision saved."), cx);
					}
					Err(error) if here => {
						screen.busy = false;
						screen.error = Some(explain(&error));
					}
					Err(error) => window.push_notification(Notification::error(explain(&error)), cx),
				}
			},
		);
	}

	/// What was typed after `sent` left stays as an unsaved change on top of the new revision.
	fn saved_as(&mut self, item: &str, sent: &(String, String), revision: i64, here: bool, cx: &mut Context<Self>) {
		let typed = if here {
			Some((
				self.title.read(cx).value().to_string(),
				self.body.read(cx).value().to_string(),
			))
		} else {
			cx.default_global::<Drafts>()
				.0
				.get(item)
				.map(|unsaved| (unsaved.title.clone(), unsaved.body.clone()))
		};
		let drafts = &mut cx.default_global::<Drafts>().0;

		match typed.filter(|typed| typed != sent) {
			Some((title, body)) => {
				let unsaved = Unsaved {
					title,
					body,
					base: revision,
				};
				drafts.insert(item.to_owned(), unsaved);
			}
			None => {
				drafts.remove(item);
			}
		}
	}

	pub(super) fn save(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		if self.busy || !self.dirty(cx) {
			return;
		}

		let Some(Load::Ready(open)) = &self.open else { return };
		let path = model::text_path(&open.doc.project_id, &open.doc.id);
		let sent = (
			self.title.read(cx).value().to_string(),
			self.body.read(cx).value().to_string(),
		);
		let body = json!({"base_revision": open.doc.revision, "title": sent.0, "text": sent.1});

		self.write(
			path,
			body,
			|client, path, body| client.put(path, body),
			sent,
			window,
			cx,
		);
	}

	pub(super) fn revert(&mut self, revision: i64, window: &mut Window, cx: &mut Context<Self>) {
		let Some(Load::Ready(open)) = &self.open else { return };
		let path = format!("{}/revert", model::text_path(&open.doc.project_id, &open.doc.id));

		// The button is off while something is unsaved, so the fields hold what the server does.
		let shown = self.saved.clone();

		self.write(
			path,
			json!({"revision": revision}),
			|client, path, body| client.post(path, body),
			shown,
			window,
			cx,
		);
	}

	/// Drops what was typed and reads the text of the server again.
	pub(super) fn discard(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some((project, item)) = self.selected.clone() else {
			return;
		};

		cx.default_global::<Drafts>().0.remove(&item);
		self.open = None;
		self.select(&project, &item, window, cx);
	}
}
