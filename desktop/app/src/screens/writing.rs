//! The writing studio (design 04): the texts of every project, their editor and their revisions.

mod editor;
#[cfg(test)]
mod live;
mod model;
mod new_text;
mod panels;
mod teleprompter;
mod text;

use std::collections::HashMap;
use std::time::Duration;

use gpui_kit::assets::IconName;
use gpui_kit::component::WindowExt;
use gpui_kit::component::input::{InputEvent, InputState, TextareaState};
use gpui_kit::component::notification::Notification;
use gpui_kit::component::{h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, Context, Entity, Global, Subscription, Window};
use serde::Deserialize;
use serde_json::{Value, json};

use self::model::{Doc, Hunk, Issue, Opened};
use super::projects::focus;
use super::projects::format::explain;
use crate::load::{self, Load};
use crate::state::{self, DocumentHeader};
use crate::ui::{empty, failure, loading};

/// `""` is every kind.
const FILTERS: [(&str, &str); 5] = [
	("", "All"),
	("script", "Scripts"),
	("post", "Posts"),
	("caption", "Captions"),
	("copy", "Copy"),
];
/// How long the typing has to rest before the spoken time is asked again.
const SETTLE: Duration = Duration::from_millis(500);

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Mode {
	Write,
	Preview,
	Diff,
}

/// Text typed and not saved, kept while the person looks at something else. In memory only.
#[derive(Debug, Clone, PartialEq)]
struct Unsaved {
	title: String,
	body: String,
	base: i64,
}

#[derive(Default)]
struct Drafts(HashMap<String, Unsaved>);

impl Global for Drafts {}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
struct Estimate {
	duration_ms: i64,
	words: usize,
	words_per_minute: usize,
}

struct Old {
	revision: i64,
	body: String,
}

pub struct WritingScreen {
	docs: Load<Vec<Doc>>,
	filter: usize,
	search: Entity<InputState>,
	/// `(project, item)` of the text on screen.
	selected: Option<(String, String)>,
	open: Option<Load<Opened>>,
	/// What the server holds, which the fields are compared with.
	saved: (String, String),
	title: Entity<InputState>,
	body: Entity<TextareaState>,
	mode: Mode,
	old: Option<Old>,
	diff: Option<Vec<Hunk>>,
	compare_from: i64,
	issues: Vec<Issue>,
	estimate: Option<Estimate>,
	/// Counts edits, so that only the last one of a burst asks for the estimate.
	edits: u64,
	busy: bool,
	error: Option<String>,
	_subscriptions: Vec<Subscription>,
}

impl WritingScreen {
	pub fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
		let search = cx.new(|cx| InputState::new(window, cx).placeholder("Search scripts and posts\u{2026}"));
		let title = cx.new(|cx| InputState::new(window, cx).placeholder("Title"));
		let body = cx.new(|cx| TextareaState::new(window, cx).placeholder("Write in Markdown\u{2026}"));

		let subscriptions = vec![
			cx.subscribe(&search, |_, _, event: &InputEvent, cx| {
				if matches!(event, InputEvent::Change) {
					cx.notify();
				}
			}),
			cx.subscribe(&title, |screen, _, event: &InputEvent, cx| {
				if matches!(event, InputEvent::Change) {
					screen.edited(cx);
				}
			}),
			cx.subscribe(&body, |screen, _, event: &InputEvent, cx| {
				if matches!(event, InputEvent::Change) {
					screen.edited(cx);
				}
			}),
			cx.on_release(|screen, cx| screen.keep_draft(cx)),
		];

		let mut screen = Self {
			docs: Load::Loading,
			filter: 0,
			search,
			selected: focus::take_text(cx),
			open: None,
			saved: Default::default(),
			title,
			body,
			mode: Mode::Write,
			old: None,
			diff: None,
			compare_from: 0,
			issues: Vec::new(),
			estimate: None,
			edits: 0,
			busy: false,
			error: None,
			_subscriptions: subscriptions,
		};
		screen.reload(window, cx);
		screen
	}

	/// Reads the list and opens the chosen text, or the first one.
	fn reload(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		load::call_in(window, cx, model::list, |screen, result, window, cx| {
			screen.docs = result.into();

			let first = match &screen.docs {
				Load::Ready(docs) => docs.first().map(|d| (d.project_id.clone(), d.id.clone())),
				Load::Loading | Load::Failed(_) => None,
			};

			if let Some((project, item)) = screen.selected.take().or(first) {
				screen.select(&project, &item, window, cx);
			}
		});
	}

	fn shows(&self, item: &str) -> bool {
		self.selected.as_ref().is_some_and(|(_, shown)| shown == item)
	}

	fn reload_list(&mut self, cx: &mut Context<Self>) {
		load::call(cx, model::list, |screen, result, _| screen.docs = result.into());
	}

	fn dirty(&self, cx: &App) -> bool {
		matches!(&self.open, Some(Load::Ready(_)))
			&& (self.title.read(cx).value() != self.saved.0.as_str()
				|| self.body.read(cx).value() != self.saved.1.as_str())
	}

	fn keep_draft(&mut self, cx: &mut App) {
		let Some(Load::Ready(open)) = &self.open else { return };
		let item = open.doc.id.clone();
		let base = open.doc.revision;

		if self.dirty(cx) {
			let unsaved = Unsaved {
				title: self.title.read(cx).value().to_string(),
				body: self.body.read(cx).value().to_string(),
				base,
			};
			cx.default_global::<Drafts>().0.insert(item, unsaved);
		} else {
			cx.default_global::<Drafts>().0.remove(&item);
		}
	}

	fn select(&mut self, project: &str, item: &str, window: &mut Window, cx: &mut Context<Self>) {
		self.keep_draft(cx);
		self.selected = Some((project.to_owned(), item.to_owned()));
		self.open = Some(Load::Loading);
		self.old = None;
		self.diff = None;
		self.issues.clear();
		self.estimate = None;
		self.error = None;
		self.busy = false;
		cx.notify();

		let (project, item) = (project.to_owned(), item.to_owned());
		let wanted = item.clone();

		load::call_in(
			window,
			cx,
			move |client| model::open(client, &project, &item),
			move |screen, result, window, cx| {
				// Another text may have been chosen meanwhile.
				if screen.selected.as_ref().is_none_or(|(_, item)| *item != wanted) {
					return;
				}

				match result {
					Ok(open) => screen.fill(open, window, cx),
					Err(error) => screen.open = Some(Load::Failed(error)),
				}
			},
		);
	}

	/// Puts a text read from the server in the fields, with what was typed before and not saved.
	fn fill(&mut self, open: Opened, window: &mut Window, cx: &mut Context<Self>) {
		let unsaved = cx.default_global::<Drafts>().0.get(&open.doc.id).cloned();
		self.saved = (open.doc.title.clone(), open.body.clone());

		let (title, body) = match &unsaved {
			Some(unsaved) => (unsaved.title.clone(), unsaved.body.clone()),
			None => self.saved.clone(),
		};

		if unsaved.as_ref().is_some_and(|u| u.base != open.doc.revision) {
			self.error = Some(format!(
				"These unsaved changes start from an older revision than {}.",
				open.doc.revision
			));
		}

		self.title.update(cx, |state, cx| state.set_value(title, window, cx));
		self.body.update(cx, |state, cx| state.set_value(body, window, cx));
		state::set_document(
			cx,
			Some(DocumentHeader {
				title: open.doc.title.clone().into(),
				revision: Some(open.doc.revision),
			}),
		);
		self.compare_from = (open.doc.revision - 1).max(1);
		let kind = open.doc.text_kind.clone();
		self.open = Some(Load::Ready(open));
		self.ask_estimate(cx);

		if kind == "post" {
			self.ask_issues(cx);
		}

		self.show(self.mode, cx);
		self.next_step(cx);
	}

	fn next_step(&self, cx: &mut Context<Self>) {
		let next = self.dirty(cx).then_some("Save the revision");
		state::set_next_step(cx, next.map(Into::into));
	}

	fn edited(&mut self, cx: &mut Context<Self>) {
		self.edits = self.edits.wrapping_add(1);
		let edit = self.edits;
		self.next_step(cx);
		cx.notify();

		cx.spawn(async move |screen, cx| {
			cx.background_executor().timer(SETTLE).await;
			// The studio may be gone.
			let _ = screen.update(cx, |screen, cx| {
				if screen.edits == edit {
					screen.ask_estimate(cx);
				}
			});
		})
		.detach();
	}

	fn ask_estimate(&mut self, cx: &mut Context<Self>) {
		let text = self.body.read(cx).value().to_string();
		let asked = self.edits;
		let item = self.selected.as_ref().map(|(_, item)| item.clone());

		load::call(
			cx,
			move |client| client.post::<Estimate>("/scripts/estimate", &json!({"text": text})),
			// The measure is extra: without it the panel shows the reading time of the last save.
			move |screen, result, _| {
				// Only the answer about the text as it is now.
				if screen.edits == asked && screen.selected.as_ref().map(|(_, item)| item) == item.as_ref() {
					screen.estimate = result.ok();
				}
			},
		);
	}

	fn ask_issues(&mut self, cx: &mut Context<Self>) {
		let Some((project, item)) = self.selected.clone() else {
			return;
		};

		load::call(
			cx,
			{
				let item = item.clone();
				move |client| model::post_issues(client, &project, &item)
			},
			move |screen, result, _| {
				if screen.shows(&item) {
					screen.issues = result.unwrap_or_default();
				}
			},
		);
	}

	fn show(&mut self, mode: Mode, cx: &mut Context<Self>) {
		self.mode = mode;
		self.old = None;
		cx.notify();

		if mode != Mode::Diff || self.diff.is_some() {
			return;
		}

		let (Some((project, item)), Some(Load::Ready(open))) = (self.selected.clone(), &self.open) else {
			return;
		};
		let (from, to) = (self.compare_from, open.doc.revision);

		if from >= to {
			return;
		}

		load::call(
			cx,
			{
				let item = item.clone();
				move |client| model::diff(client, &project, &item, from, to)
			},
			move |screen, result, _| match result {
				_ if !screen.shows(&item) => {}
				Ok(hunks) => screen.diff = Some(hunks),
				Err(error) => screen.error = Some(explain(&error)),
			},
		);
	}

	/// Reads an older revision; the current one, or `0`, goes back to the editor.
	fn look_at(&mut self, revision: i64, cx: &mut Context<Self>) {
		let (Some((project, item)), Some(Load::Ready(open))) = (self.selected.clone(), &self.open) else {
			return;
		};

		if revision == 0 || revision == open.doc.revision {
			self.old = None;
			cx.notify();
			return;
		}

		load::call(
			cx,
			{
				let item = item.clone();
				move |client| model::revision_body(client, &project, &item, revision)
			},
			move |screen, result, _| match result {
				_ if !screen.shows(&item) => {}
				Ok(body) => screen.old = Some(Old { revision, body }),
				Err(error) => screen.error = Some(explain(&error)),
			},
		);
	}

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

	fn save(&mut self, window: &mut Window, cx: &mut Context<Self>) {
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

	fn revert(&mut self, revision: i64, window: &mut Window, cx: &mut Context<Self>) {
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
	fn discard(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some((project, item)) = self.selected.clone() else {
			return;
		};

		cx.default_global::<Drafts>().0.remove(&item);
		self.open = None;
		self.select(&project, &item, window, cx);
	}
}

impl Render for WritingScreen {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let documents = self.documents(cx);
		let middle = h_flex().size_full().items_stretch().child(documents);

		match &self.open {
			Some(Load::Ready(open)) => {
				let editor = self.editor(open, cx);
				let details = self.details(open, cx);
				middle.child(editor).child(details)
			}
			Some(Load::Loading) => middle.child(v_flex().flex_1().child(loading(cx))),
			Some(Load::Failed(error)) => middle.child(v_flex().flex_1().p_4().child(failure(
				error,
				cx.listener(|screen, _, window, cx| screen.discard(window, cx)),
				cx,
			))),
			None => middle.child(v_flex().flex_1().justify_center().child(empty(
				IconName::PenLine,
				"No text open",
				"Choose a document, or press New to write one.",
				cx,
			))),
		}
	}
}

#[cfg(test)]
mod tests {
	use super::panels::matches;
	use super::*;

	#[test]
	fn filters_the_documents() {
		let doc = Doc {
			title: "Script 5".to_owned(),
			project_name: "Reels".to_owned(),
			text_kind: "script".to_owned(),
			..Doc::default()
		};

		assert!(matches(&doc, "", "reel"));
		assert!(matches(&doc, "script", "script"));
		assert!(!matches(&doc, "post", ""));
	}
}
