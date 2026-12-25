//! The image editor: its state, how it loads and sends commands, the keyboard and the layout (design 07).

use std::cell::Cell;
use std::rc::Rc;
use std::time::{Duration, Instant};

use gpui_kit::assets::IconName;
use gpui_kit::component::{h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, Context, FocusHandle, KeyDownEvent, MouseButton, Pixels, Point, SharedString, Window, div, px};
use serde::Deserialize;
use serde_json::{Value, json};

use super::canvas::Drag;
use super::inspector::Inspector;
use super::model::{Document, Layer};
use crate::api::{ApiError, encode};
use crate::load;
use crate::screens::video::shared::files::{notify_error, pick_files};
use crate::screens::video::shared::images::{self, FrameView};
use crate::screens::video::shared::session::{self, Change, Queue};
use crate::screens::video::shared::widgets::{rail, rail_button};
use crate::state::{self, DocumentHeader};
use crate::theme::palette;
use crate::ui::{failure, loading};

const POLL_EVERY: Duration = Duration::from_secs(4);
const IDLE_AFTER: Duration = Duration::from_secs(60);
/// The widest picture asked of the server.
const RENDER_WIDTH: i64 = 1600;

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct HistoryEntry {
	pub revision: i64,
	pub actor: String,
	pub description: String,
	pub kind: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default)]
pub struct History {
	pub revision: i64,
	pub entries: Vec<HistoryEntry>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Font {
	pub family: String,
	pub weights: Vec<i64>,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Fonts {
	fonts: Vec<Font>,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct BrandKit {
	colors: std::collections::BTreeMap<String, String>,
}

pub struct Editor {
	pub(super) focus: FocusHandle,
	pub(super) id: String,
	pub(super) document: Option<Document>,
	error: Option<ApiError>,
	pub(super) queue: Queue,
	pub(super) selected: Option<String>,
	pub(super) view: FrameView,
	/// The revision the picture on screen belongs to.
	rendered: Option<i64>,
	/// `None` fits the canvas to the space, otherwise a percentage.
	pub(super) zoom: Option<u32>,
	pub(super) guides: bool,
	pub(super) drag: Option<Drag>,
	pub(super) origin: Rc<Cell<Point<Pixels>>>,
	pub(super) space: Rc<Cell<(f32, f32)>>,
	pub(super) inspector: Inspector,
	pub(super) history: History,
	pub(super) fonts: Vec<Font>,
	pub(super) brand_colors: Vec<(String, String)>,
	last_input: Instant,
}

impl Editor {
	pub fn new(id: String, window: &mut Window, cx: &mut Context<Self>) -> Self {
		let mut editor = Self {
			focus: cx.focus_handle(),
			id,
			document: None,
			error: None,
			queue: Queue::default(),
			selected: None,
			view: FrameView::default(),
			rendered: None,
			zoom: None,
			guides: true,
			drag: None,
			origin: Rc::default(),
			space: Rc::default(),
			inspector: Inspector::new(window, cx),
			history: History::default(),
			fonts: Vec::new(),
			brand_colors: Vec::new(),
			last_input: Instant::now(),
		};

		cx.defer_in(window, |editor, window, cx| window.focus(&editor.focus, cx));
		editor.reload(window, cx);
		editor.follow(window, cx);
		// Without the fonts or the brand kit the inspector only offers less.
		load::call(
			cx,
			|client| client.get::<Fonts>("/fonts"),
			|editor, result, _| editor.fonts = result.unwrap_or_default().fonts,
		);
		load::call(
			cx,
			|client| client.get::<BrandKit>("/brand-kit"),
			|editor, result, _| editor.brand_colors = result.unwrap_or_default().colors.into_iter().collect(),
		);
		editor
	}

	pub fn release_resources(&mut self, window: &mut Window, cx: &mut App) {
		self.view.clear(window, cx);
	}

	pub(super) fn base(&self) -> String {
		format!("/images/{}", encode(&self.id))
	}

	pub(super) fn selected_layer(&self) -> Option<&Layer> {
		self.document.as_ref()?.find(self.selected.as_deref()?)
	}

	pub(super) fn reload(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let path = self.base();

		load::call_in(
			window,
			cx,
			move |client| client.get::<Document>(&path),
			|editor, result, window, cx| match result {
				Ok(document) => editor.loaded(document, window, cx),
				Err(error) => {
					if editor.document.is_some() {
						notify_error(window, cx, &error);
					}
					editor.error = Some(error);
				}
			},
		);
	}

	fn loaded(&mut self, document: Document, window: &mut Window, cx: &mut Context<Self>) {
		self.selected = self.selected.take().filter(|id| document.find(id).is_some());
		self.error = None;
		state::set_document(
			cx,
			Some(DocumentHeader {
				title: document.name.clone().into(),
				revision: Some(document.revision),
			}),
		);
		let next = if document.layers.is_empty() {
			"Add an image or a text"
		} else {
			"Export when it looks right"
		};
		state::set_next_step(cx, Some(SharedString::from(next)));
		self.document = Some(document);
		self.sync_inspector(window, cx);
		self.render_picture(window, cx);
		self.fetch_history(cx);
	}

	fn render_picture(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(document) = &self.document else { return };
		let revision = document.revision;

		if self.rendered == Some(revision) {
			return;
		}

		let width = (document.width.min(RENDER_WIDTH) / 2 * 2).max(16);
		let path = format!("{}/frame?width={width}", self.base());

		load::call_in(
			window,
			cx,
			move |client| client.get_bytes(&path),
			move |editor, result, window, cx| match result.map(images::decode) {
				Ok(Some(image)) => {
					// A slower answer for an older revision never replaces a newer picture.
					if editor.rendered.is_none_or(|shown| shown < revision) {
						editor.view.show(image, window, cx);
						editor.rendered = Some(revision);
					}
				}
				Ok(None) => notify_error(window, cx, &ApiError::Decode("the canvas is not a picture".to_owned())),
				Err(error) => notify_error(window, cx, &error),
			},
		);
	}

	fn fetch_history(&mut self, cx: &mut Context<Self>) {
		let path = format!("{}/history?limit=30", self.base());

		load::call(
			cx,
			move |client| client.get::<History>(&path),
			|editor, result, _| {
				if let Ok(history) = result {
					editor.history = history;
				}
			},
		);
	}

	/// Notices edits made elsewhere (the agent in the chat, the CLI) while the person is here.
	fn follow(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		cx.spawn_in(window, async move |editor, cx| {
			loop {
				cx.background_executor().timer(POLL_EVERY).await;

				let alive = editor.update_in(cx, |editor, window, cx| {
					if editor.queue.is_busy() || editor.last_input.elapsed() > IDLE_AFTER {
						return;
					}

					let path = format!("{}/history?limit=1", editor.base());
					load::call_in(
						window,
						cx,
						move |client| client.get::<History>(&path),
						|editor, result, window, cx| {
							let current = editor.document.as_ref().map(|document| document.revision);

							if let Ok(history) = result
								&& !editor.queue.is_busy()
								&& current.is_some_and(|current| history.revision > current)
							{
								editor.reload(window, cx);
							}
						},
					);
				});

				if alive.is_err() {
					break;
				}
			}
		})
		.detach();
	}

	pub(super) fn change(&mut self, change: Change, window: &mut Window, cx: &mut Context<Self>) {
		if self.document.is_none() {
			return;
		}

		if let Some(change) = self.queue.push(change) {
			self.send(change, window, cx);
		}

		cx.notify();
	}

	pub(super) fn op(&mut self, name: &str, args: Value, window: &mut Window, cx: &mut Context<Self>) {
		self.change(Change::op(name, args), window, cx);
	}

	/// A command about the selected layer: its id is added to the arguments.
	pub(super) fn layer_op(&mut self, name: &str, mut args: Value, window: &mut Window, cx: &mut Context<Self>) {
		let (Some(id), Some(map)) = (self.selected.clone(), args.as_object_mut()) else {
			return;
		};
		map.insert("layer_id".to_owned(), id.into());
		self.op(name, args, window, cx);
	}

	fn send(&mut self, change: Change, window: &mut Window, cx: &mut Context<Self>) {
		let base = self.base();
		let revision = self.document.as_ref().map_or(0, |document| document.revision);

		load::call_in(
			window,
			cx,
			move |client| session::send(client, &base, revision, None, &change),
			|editor, result, window, cx| match result {
				Ok(applied) => {
					if let Some(document) = &mut editor.document {
						document.revision = applied.revision;
					}

					// What was just added becomes the selection.
					if let Some(id) = applied.created.iter().find(|id| id.starts_with("lyr_")) {
						editor.selected = Some(id.clone());
					}

					match editor.queue.finish() {
						Some(next) => editor.send(next, window, cx),
						None => editor.reload(window, cx),
					}
				}
				Err(error) => {
					editor.queue.clear();
					notify_error(window, cx, &error);
					editor.inspector.forget();
					editor.reload(window, cx);
				}
			},
		);
	}

	pub(super) fn select(&mut self, id: Option<String>, window: &mut Window, cx: &mut Context<Self>) {
		if self.selected != id {
			self.selected = id;
			self.sync_inspector(window, cx);
			cx.notify();
		}
	}

	pub(super) fn add_text(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(document) = &self.document else { return };
		let size = (document.height / 10).max(12);
		let args = json!({
			"text": "New text",
			"x": document.width / 10,
			"y": document.height / 2 - size,
			"w": document.width * 8 / 10,
			"style": {"size": size, "font_weight": 700, "color": "#FFFFFF", "align": "center"},
		});

		self.op("layer.add_text", args, window, cx);
	}

	pub(super) fn add_shape(&mut self, shape: &'static str, window: &mut Window, cx: &mut Context<Self>) {
		let Some(document) = &self.document else { return };
		let (w, h) = ((document.width / 3).max(1), (document.height / 4).max(1));
		let args = json!({
			"shape": shape,
			"w": w,
			"h": h,
			"x": (document.width - w) / 2,
			"y": (document.height - h) / 2,
			"fill": "#4339CC",
		});

		self.op("layer.add_shape", args, window, cx);
	}

	pub(super) fn add_fill(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		self.op("layer.add_fill", json!({"color": "#22242D"}), window, cx);
	}

	/// Keeps a picture of this computer in the workspace, then places it (or swaps it into the selected layer).
	pub(super) fn add_picture(&mut self, replace: bool, window: &mut Window, cx: &mut Context<Self>) {
		pick_files(window, cx, false, move |_, paths, window, cx| {
			let Some(path) = paths.first() else { return };
			let body = json!({"paths": [path.display().to_string()], "wait_ms": 20000});

			load::call_in(
				window,
				cx,
				move |client| client.post::<Value>("/assets/import", &body),
				move |editor, result, window, cx| match result {
					Ok(answer) => match answer.pointer("/assets/0/hash").and_then(Value::as_str) {
						Some(hash) if replace => {
							editor.layer_op("layer.replace_source", json!({"asset": hash}), window, cx);
						}
						Some(hash) => editor.op("layer.add_image", json!({"asset": hash}), window, cx),
						None => {
							let reason = answer
								.pointer("/assets/0/error/message")
								.and_then(Value::as_str)
								.unwrap_or("the file was not imported")
								.to_owned();
							notify_error(window, cx, &ApiError::Decode(reason));
						}
					},
					Err(error) => notify_error(window, cx, &error),
				},
			);
		});
	}

	fn key(&mut self, event: &KeyDownEvent, window: &mut Window, cx: &mut Context<Self>) {
		if !self.focus.is_focused(window) {
			return;
		}

		let modifiers = event.keystroke.modifiers;
		let command = modifiers.control || modifiers.platform;
		let step = if modifiers.shift { 10 } else { 1 };
		let nudge = |editor: &mut Self, dx: i64, dy: i64, window: &mut Window, cx: &mut Context<Self>| {
			if let Some((x, y)) = editor
				.selected_layer()
				.filter(|l| !l.locked)
				.map(|l| (l.x + dx, l.y + dy))
			{
				editor.layer_op("layer.transform", json!({"x": x, "y": y}), window, cx);
			}
		};

		match (event.keystroke.key.as_str(), command) {
			("z", true) if modifiers.shift => self.change(Change::Redo, window, cx),
			("z", true) => self.change(Change::Undo, window, cx),
			("y", true) => self.change(Change::Redo, window, cx),
			("d", true) => self.layer_op("layer.duplicate", json!({}), window, cx),
			("delete" | "backspace", false) => self.layer_op("layer.remove", json!({}), window, cx),
			("left", false) => nudge(self, -step, 0, window, cx),
			("right", false) => nudge(self, step, 0, window, cx),
			("up", false) => nudge(self, 0, -step, window, cx),
			("down", false) => nudge(self, 0, step, window, cx),
			("t", false) => self.add_text(window, cx),
			("escape", false) => self.select(None, window, cx),
			_ => return,
		}

		cx.stop_propagation();
	}

	fn rail(&self, cx: &mut Context<Self>) -> impl IntoElement {
		rail(cx)
			.child(
				rail_button(
					"select",
					IconName::MousePointer2,
					"Select nothing",
					self.selected.is_none(),
				)
				.on_click(cx.listener(|editor, _, window, cx| editor.select(None, window, cx))),
			)
			.child(
				rail_button("text", IconName::Type, "Add text (T)", false)
					.on_click(cx.listener(|editor, _, window, cx| editor.add_text(window, cx))),
			)
			.child(
				rail_button("shape", IconName::Square, "Add a rectangle", false)
					.on_click(cx.listener(|editor, _, window, cx| editor.add_shape("rect", window, cx))),
			)
			.child(
				rail_button("circle", IconName::Circle, "Add an ellipse", false)
					.on_click(cx.listener(|editor, _, window, cx| editor.add_shape("ellipse", window, cx))),
			)
			.child(
				rail_button("image", IconName::Image, "Add a picture from this computer", false)
					.on_click(cx.listener(|editor, _, window, cx| editor.add_picture(false, window, cx))),
			)
			.child(
				rail_button("fill", IconName::PaintBucket, "Add a colour fill", false)
					.on_click(cx.listener(|editor, _, window, cx| editor.add_fill(window, cx))),
			)
	}
}

impl Render for Editor {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let p = palette(cx);

		if self.document.is_none() {
			return match &self.error {
				Some(error) => div()
					.p_8()
					.child(failure(
						error,
						cx.listener(|editor, _, window, cx| editor.reload(window, cx)),
						cx,
					))
					.into_any_element(),
				None => loading(cx).into_any_element(),
			};
		}

		v_flex()
			.id("image-editor")
			.track_focus(&self.focus)
			.size_full()
			.text_size(px(13.))
			.on_key_down(cx.listener(Self::key))
			.capture_any_mouse_down(cx.listener(|editor, _, _, _| editor.last_input = Instant::now()))
			.on_mouse_move(cx.listener(|editor, event, window, cx| {
				editor.last_input = Instant::now();
				editor.drag_to(event, window, cx);
			}))
			.on_mouse_up(
				MouseButton::Left,
				cx.listener(|editor, _, window, cx| editor.drop_drag(window, cx)),
			)
			.on_mouse_up_out(
				MouseButton::Left,
				cx.listener(|editor, _, window, cx| editor.drop_drag(window, cx)),
			)
			.child(
				h_flex()
					.size_full()
					.items_stretch()
					.child(self.rail(cx))
					.child(self.layers_panel(cx))
					.child(
						div()
							.flex_1()
							.min_w_0()
							.h_full()
							.bg(p.sunken)
							.child(self.canvas_panel(cx)),
					)
					.child(self.inspector_panel(cx)),
			)
			.into_any_element()
	}
}
