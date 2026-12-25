//! The video editor: its state, how it loads and sends commands, the keyboard and the layout (design 06).

use std::cell::Cell;
use std::collections::BTreeSet;
use std::rc::Rc;
use std::time::{Duration, Instant};

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::InputState;
use gpui_kit::component::slider::{SliderEvent, SliderState};
use gpui_kit::component::{Disableable, Sizable, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{
	App, Context, Entity, FocusHandle, KeyDownEvent, MouseButton, Pixels, Point, ScrollHandle, SharedString, Task,
	Window, div, px,
};
use serde_json::json;

use super::data::{self, History, Project};
use super::inspector::{Inspector, Tab};
use super::model::{Document, Item};
use super::player::Player;
use super::shared::files::notify_error;
use super::shared::images::Thumbs;
use super::shared::jobs::Job;
use super::shared::session::{self, Change, Queue};
use super::shared::widgets::{rail, rail_button};
use super::timeline::{Drag, Tool};
use crate::api::{ApiError, encode};
use crate::load;
use crate::state::{self, DocumentHeader};
use crate::theme::palette;
use crate::ui::{empty, failure, loading};

const POLL_EVERY: Duration = Duration::from_secs(4);
/// Matches the chrome: a person who is away is not kept signed in by this screen.
const IDLE_AFTER: Duration = Duration::from_secs(60);

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Panel {
	Media,
	Captions,
	Text,
	Audio,
	Settings,
	History,
}

pub struct Editor {
	pub(super) focus: FocusHandle,
	pub(super) id: String,
	pub(super) project: Option<Project>,
	pub(super) error: Option<ApiError>,
	pub(super) queue: Queue,
	pub(super) playhead: i64,
	pub(super) selected: Option<String>,
	pub(super) tool: Tool,
	pub(super) snapping: bool,
	pub(super) drag: Option<Drag>,
	pub(super) origin: Rc<Cell<Point<Pixels>>>,
	pub(super) scroll: ScrollHandle,
	pub(super) preview_space: Rc<Cell<(f32, f32)>>,
	pub(super) player: Player,
	pub(super) thumbs: Thumbs,
	pub(super) panel: Panel,
	pub(super) filter: Entity<InputState>,
	pub(super) new_text: Entity<InputState>,
	pub(super) background: Entity<InputState>,
	/// Pixels of the timeline for one second.
	pub(super) zoom: Entity<SliderState>,
	pub(super) inspector: Inspector,
	pub(super) history: History,
	pub(super) caption_styles: Vec<(String, String)>,
	pub(super) job: Option<Job>,
	pub(super) importing: bool,
	processing_poll: Option<Task<()>>,
	last_input: Instant,
}

impl Editor {
	pub fn new(id: String, window: &mut Window, cx: &mut Context<Self>) -> Self {
		let input = |window: &mut Window, cx: &mut Context<Self>, hint: &'static str| {
			cx.new(|cx| InputState::new(window, cx).placeholder(hint))
		};
		let filter = input(window, cx, "Filter clips…");
		let new_text = input(window, cx, "Text to add");
		let background = input(window, cx, "#000000");
		let zoom = cx.new(|_| SliderState::new().min(4.).max(200.).step(1.).default_value(48.));

		cx.observe(&filter, |_, _, cx| cx.notify()).detach();
		cx.subscribe(&zoom, |_, _, _: &SliderEvent, cx| cx.notify()).detach();

		let focus = cx.focus_handle();
		let mut editor = Self {
			focus,
			id,
			project: None,
			error: None,
			queue: Queue::default(),
			playhead: 0,
			selected: None,
			tool: Tool::Select,
			snapping: true,
			drag: None,
			origin: Rc::default(),
			scroll: ScrollHandle::new(),
			preview_space: Rc::default(),
			player: Player::default(),
			thumbs: Thumbs::default(),
			panel: Panel::Media,
			filter,
			new_text,
			background,
			zoom,
			inspector: Inspector::new(window, cx),
			history: History::default(),
			caption_styles: Vec::new(),
			job: None,
			importing: false,
			processing_poll: None,
			last_input: Instant::now(),
		};

		// The window focuses the chrome after building the screen: take the keyboard after that.
		cx.defer_in(window, |editor, window, cx| window.focus(&editor.focus, cx));
		editor.reload(window, cx);
		editor.follow(window, cx);
		editor
	}

	pub fn release_resources(&mut self, window: &mut Window, cx: &mut App) {
		self.player.stop_play();
		self.player.view.clear(window, cx);
		self.thumbs.clear(window, cx);
		self.processing_poll = None;
	}

	pub(super) fn document(&self) -> Option<&Document> {
		self.project
			.as_ref()
			.filter(|project| project.timeline.is_some())
			.map(|project| &project.document)
	}

	pub(super) fn selected_item(&self) -> Option<&Item> {
		self.document()?.items.get(self.selected.as_deref()?)
	}

	pub(super) fn timeline_id(&self) -> Option<String> {
		self.project.as_ref().and_then(|project| project.timeline.clone())
	}

	pub(super) fn base(&self) -> String {
		format!("/projects/{}", encode(&self.id))
	}

	pub(super) fn reload(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let (id, timeline) = (self.id.clone(), self.timeline_id());

		load::call_in(
			window,
			cx,
			move |client| data::fetch(client, &id, timeline.as_deref()),
			|editor, result, window, cx| match result {
				Ok(project) => editor.loaded(project, window, cx),
				Err(error) => {
					if editor.project.is_some() {
						notify_error(window, cx, &error);
					}
					editor.error = Some(error);
				}
			},
		);
	}

	fn loaded(&mut self, project: Project, window: &mut Window, cx: &mut Context<Self>) {
		let length = project.document.length();
		self.playhead = self.playhead.clamp(0, (length - 1).max(0));
		self.selected = self
			.selected
			.take()
			.filter(|id| project.document.items.contains_key(id));
		self.error = None;

		let next = if project.timeline.is_none() {
			"Add a video timeline"
		} else if project.media.is_empty() {
			"Import your footage"
		} else if length == 0 {
			"Add media to the timeline"
		} else {
			"Space plays, B is the blade, S splits"
		};
		state::set_next_step(cx, Some(SharedString::from(next)));
		state::set_document(
			cx,
			Some(DocumentHeader {
				title: project.name.clone().into(),
				revision: Some(project.revision),
			}),
		);

		let processing = project
			.media
			.iter()
			.any(|media| media.state == "processing" || media.state == "queued");
		let revision = project.revision;
		let timeline = project.timeline.clone();
		let background = project.document.settings.background.clone();
		self.project = Some(project);

		self.background
			.update(cx, |input, cx| input.set_value(background, window, cx));
		self.fetch_thumbs(cx);
		self.fetch_history(cx);
		self.sync_inspector(window, cx);
		self.player.invalidate();
		self.pump(window, cx);

		if let Some(timeline) = timeline.filter(|_| self.caption_styles.is_empty()) {
			let id = self.id.clone();
			load::call(
				cx,
				move |client| data::caption_styles(client, &id, revision, &timeline),
				// Without the styles the chips are not drawn; everything else works.
				|editor, result, _| editor.caption_styles = result.unwrap_or_default(),
			);
		}

		if processing {
			if self.processing_poll.is_none() {
				self.processing_poll = Some(cx.spawn_in(window, async move |editor, cx| {
					cx.background_executor().timer(Duration::from_secs(1)).await;
					let _ = editor.update_in(cx, |editor, window, cx| {
						editor.processing_poll = None;
						editor.reload(window, cx);
					});
				}));
			}
		} else {
			self.processing_poll = None;
		}
	}

	fn fetch_thumbs(&mut self, cx: &mut Context<Self>) {
		let Some(project) = &self.project else { return };
		let base = self.base();

		for media in project
			.media
			.iter()
			.filter(|media| media.kind != "audio" && media.state == "ready")
		{
			if !self.thumbs.want(&media.asset_id) {
				continue;
			}

			let path = format!("{base}/media/{}/thumbnail?width=320", encode(&media.asset_id));
			let key = media.asset_id.clone();
			load::call(
				cx,
				move |client| client.get_bytes(&path),
				move |editor, result, _| {
					// A card without a picture still names its file.
					if let Ok(bytes) = result {
						editor.thumbs.put(key, bytes);
					}
				},
			);
		}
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
					if editor.project.is_none() || editor.queue.is_busy() || editor.last_input.elapsed() > IDLE_AFTER {
						return;
					}

					let path = format!("{}/history?limit=1", editor.base());
					load::call_in(
						window,
						cx,
						move |client| client.get::<History>(&path),
						|editor, result, window, cx| {
							let current = editor.project.as_ref().map(|project| project.revision);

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
		if self.timeline_id().is_none() {
			return;
		}

		if let Some(change) = self.queue.push(change) {
			self.send(change, window, cx);
		}

		cx.notify();
	}

	pub(super) fn op(&mut self, name: &str, args: serde_json::Value, window: &mut Window, cx: &mut Context<Self>) {
		self.change(Change::op(name, args), window, cx);
	}

	fn send(&mut self, change: Change, window: &mut Window, cx: &mut Context<Self>) {
		let base = self.base();
		let timeline = self.timeline_id();
		let revision = self.project.as_ref().map_or(0, |project| project.revision);

		load::call_in(
			window,
			cx,
			move |client| session::send(client, &base, revision, timeline.as_deref(), &change),
			|editor, result, window, cx| {
				match result {
					Ok(applied) => {
						// The next command in the queue names this revision, before the reload lands.
						if let Some(project) = &mut editor.project {
							project.revision = applied.revision;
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
				}
			},
		);
	}

	pub(super) fn split(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(id) = self.split_target() else { return };
		let at = format!("{}f", self.playhead);
		self.op("item.split", json!({"item_id": id, "at": at}), window, cx);
	}

	pub(super) fn split_target(&self) -> Option<String> {
		self.document()?
			.split_target(self.selected.as_deref(), self.playhead)
			.map(|item| item.id.clone())
	}

	pub(super) fn delete_selected(&mut self, ripple: bool, window: &mut Window, cx: &mut Context<Self>) {
		let Some(id) = self.selected.take() else { return };
		let ripple = if ripple { "track" } else { "none" };
		self.op("item.delete", json!({"item_ids": [id], "ripple": ripple}), window, cx);
	}

	pub(super) fn add_caption(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let start = format!("{}f", self.playhead);
		let mut args = json!({"start": start, "text": "New caption", "duration": "2s"});

		// The captions go on the track that already has them; otherwise the server picks one.
		let track = self.document().and_then(|document| {
			document
				.items
				.values()
				.find(|item| item.kind == "caption")
				.map(|item| item.track.clone())
		});

		if let (Some(track), Some(args)) = (track, args.as_object_mut()) {
			args.insert("track_id".to_owned(), track.into());
		}

		self.op("caption.add", args, window, cx);
	}

	pub(super) fn select(&mut self, id: Option<String>, window: &mut Window, cx: &mut Context<Self>) {
		if self.selected != id {
			self.selected = id;
			self.sync_inspector(window, cx);
			cx.notify();
		}
	}

	fn key(&mut self, event: &KeyDownEvent, window: &mut Window, cx: &mut Context<Self>) {
		// Typing in a field of the editor is not a shortcut.
		if !self.focus.is_focused(window) {
			return;
		}

		let modifiers = event.keystroke.modifiers;
		let command = modifiers.control || modifiers.platform;
		let second = self.document().map_or(30, |document| document.frames(1.));
		let step = if modifiers.shift { second } else { 1 };

		match (event.keystroke.key.as_str(), command) {
			("z", true) if modifiers.shift => self.change(Change::Redo, window, cx),
			("z", true) => self.change(Change::Undo, window, cx),
			("y", true) => self.change(Change::Redo, window, cx),
			("space", false) => self.toggle_play(window, cx),
			("b", false) => {
				self.tool = if self.tool == Tool::Blade {
					Tool::Select
				} else {
					Tool::Blade
				};
			}
			("v", false) => self.tool = Tool::Select,
			("s", false) => self.split(window, cx),
			("delete" | "backspace", false) => self.delete_selected(modifiers.shift, window, cx),
			("left", false) => self.seek(self.playhead - step, window, cx),
			("right", false) => self.seek(self.playhead + step, window, cx),
			("home", false) => self.seek(0, window, cx),
			("end", false) => self.seek(i64::MAX, window, cx),
			("escape", false) => {
				self.tool = Tool::Select;
				self.select(None, window, cx);
			}
			_ => return,
		}

		cx.stop_propagation();
		cx.notify();
	}

	/// Creates the first timeline of a project that has only text.
	fn add_timeline(&mut self, preset: &'static str, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("{}/items", self.base());
		let body = json!({"kind": "timeline", "title": "Video", "preset": preset});

		load::call_in(
			window,
			cx,
			move |client| client.post::<serde_json::Value>(&path, &body),
			|editor, result, window, cx| match result {
				Ok(_) => editor.reload(window, cx),
				Err(error) => notify_error(window, cx, &error),
			},
		);
	}

	fn no_timeline(&self, cx: &mut Context<Self>) -> impl IntoElement {
		let presets = h_flex().justify_center().gap_2().children(
			[
				("9:16", "Vertical 9:16"),
				("16:9", "Landscape 16:9"),
				("1:1", "Square 1:1"),
				("4:5", "Portrait 4:5"),
			]
			.into_iter()
			.map(|(preset, label)| {
				Button::new(preset)
					.outline()
					.label(label)
					.on_click(cx.listener(move |editor, _, window, cx| editor.add_timeline(preset, window, cx)))
			}),
		);

		v_flex()
			.size_full()
			.justify_center()
			.child(empty(
				IconName::Clapperboard,
				"This project has no video timeline",
				"It can stay a text project. Add a timeline when you want to make a video of it.",
				cx,
			))
			.child(presets)
	}

	fn rail(&self, cx: &mut Context<Self>) -> impl IntoElement {
		let panels = [
			(Panel::Media, IconName::Film, "Media"),
			(Panel::Captions, IconName::Captions, "Captions"),
			(Panel::Text, IconName::Type, "Text"),
			(Panel::Audio, IconName::AudioLines, "Audio"),
		];
		let button = |panel: Panel, icon: IconName, tooltip: &'static str, cx: &mut Context<Self>| {
			rail_button(tooltip, icon, tooltip, self.panel == panel).on_click(cx.listener(move |editor, _, _, cx| {
				editor.panel = panel;
				cx.notify();
			}))
		};
		let mut column = rail(cx);

		for (panel, icon, tooltip) in panels {
			column = column.child(button(panel, icon, tooltip, cx));
		}

		column
			.child(
				rail_button(
					"effects",
					IconName::Sparkles,
					"Effects and transitions",
					self.inspector.tab == Tab::Fx,
				)
				.on_click(cx.listener(|editor, _, _, cx| {
					editor.inspector.tab = Tab::Fx;
					cx.notify();
				})),
			)
			.child(button(
				Panel::Settings,
				IconName::SlidersHorizontal,
				"Timeline settings",
				cx,
			))
			.child(button(Panel::History, IconName::RotateCcwClock, "History", cx))
	}

	/// The document actions, at the top right of the preview (the title bar has no room for them).
	pub(super) fn actions(&self, cx: &mut Context<Self>) -> impl IntoElement + use<> {
		let empty = self.document().is_none_or(|document| document.length() == 0);

		h_flex()
			.gap_2()
			.child(
				Button::new("undo")
					.small()
					.outline()
					.icon(IconName::Undo2)
					.tooltip("Undo (Ctrl+Z)")
					.on_click(cx.listener(|editor, _, window, cx| editor.change(Change::Undo, window, cx))),
			)
			.child(
				Button::new("redo")
					.small()
					.outline()
					.icon(IconName::Redo2)
					.tooltip("Redo (Ctrl+Shift+Z)")
					.on_click(cx.listener(|editor, _, window, cx| editor.change(Change::Redo, window, cx))),
			)
			.child(
				Button::new("export")
					.small()
					.primary()
					.icon(IconName::Download)
					.label("Export MP4")
					.disabled(empty)
					.on_click(cx.listener(|editor, _, window, cx| editor.open_export(window, cx))),
			)
	}
}

impl Render for Editor {
	fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let p = palette(cx);

		if self.project.is_none() {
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

		if self.timeline_id().is_none() {
			return self.no_timeline(cx).into_any_element();
		}

		let mut kinds = BTreeSet::new();
		if let Some(item) = self.selected_item() {
			kinds.insert(item.kind.clone());
		}

		v_flex()
			.id("video-editor")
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
					.flex_1()
					.min_h_0()
					.w_full()
					.items_stretch()
					.child(self.rail(cx))
					.child(self.side_panel(cx))
					.child(
						div()
							.flex_1()
							.min_w_0()
							.h_full()
							.bg(p.sunken)
							.child(self.preview(window, cx)),
					)
					.child(self.inspector_panel(cx)),
			)
			.child(self.timeline_panel(cx))
			.into_any_element()
	}
}
