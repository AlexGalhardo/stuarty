//! The sound editor: its state, how it loads and sends commands, the transport bar and the keyboard (design 08).

use std::cell::Cell;
use std::collections::{HashMap, HashSet};
use std::path::PathBuf;
use std::rc::Rc;
use std::time::{Duration, Instant};

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::InputState;
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::{Disableable, Sizable, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, FocusHandle, KeyDownEvent, MouseButton, Pixels, Point, SharedString, Window, div, px};
use serde::Deserialize;
use serde_json::{Value, json};

use super::model::{Clip, Document, Measure, Peaks, Sound, decibels};
use super::rack::Rack;
use super::waves::Drag;
use crate::api::{ApiError, encode};
use crate::app::navigate;
use crate::load;
use crate::route::Route;
use crate::screens::video::shared::files::{notify_done, notify_error, pick_files};
use crate::screens::video::shared::format::clock;
use crate::screens::video::shared::session::{self, Change, Queue};
use crate::state::{self, DocumentHeader};
use crate::theme::palette;
use crate::ui::{Tone, badge, failure, loading, mono};

const POLL_EVERY: Duration = Duration::from_secs(4);
const IDLE_AFTER: Duration = Duration::from_secs(60);
/// Peaks asked per clip; more than the pixels of a track on a wide window.
const BUCKETS: usize = 1600;

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct VideoProject {
	pub project_id: String,
	pub name: String,
	pub timelines: u32,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Projects {
	projects: Vec<VideoProject>,
}

#[derive(Deserialize)]
struct History {
	#[serde(default)]
	revision: i64,
}

/// Properties of a clip and its document that determine the waveform returned by `/waveform?clip_id=...`
/// (see `service/sound_export.go:clipWaveform`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) struct PeakKey {
	sample_rate: i64,
	asset: String,
	source_in: i64,
	length: i64,
	speed: i64,
	reverse: bool,
}

impl PeakKey {
	pub(super) fn of(sample_rate: i64, clip: &Clip) -> Self {
		Self {
			sample_rate,
			asset: clip.asset.clone(),
			source_in: clip.source_in,
			length: clip.length,
			speed: clip.speed,
			reverse: clip.reverse,
		}
	}
}

/// Prunes cached peaks for deleted clips and returns only clips whose waveform inputs changed or are uncached.
fn plan_peak_fetches(peaks: &mut HashMap<String, (PeakKey, Peaks)>, document: &Document) -> Vec<(String, PeakKey)> {
	let active: HashSet<&str> = document
		.tracks
		.iter()
		.flat_map(|track| &track.clips)
		.map(|clip| clip.id.as_str())
		.collect();
	peaks.retain(|id, _| active.contains(id.as_str()));

	let rate = document.sample_rate;
	document
		.tracks
		.iter()
		.flat_map(|track| &track.clips)
		.filter_map(|clip| {
			let key = PeakKey::of(rate, clip);
			let fresh = peaks.get(&clip.id).is_some_and(|(cached, _)| *cached == key);
			(!fresh).then(|| (clip.id.clone(), key))
		})
		.collect()
}

pub struct Editor {
	pub(super) focus: FocusHandle,
	pub(super) id: String,
	pub(super) sound: Option<Sound>,
	error: Option<ApiError>,
	pub(super) queue: Queue,
	/// Where the next cut, marker or take goes, in samples.
	pub(super) cursor: i64,
	pub(super) selected: Option<String>,
	/// The track of the FX rack; `None` is the master.
	pub(super) track: Option<String>,
	/// Peaks by clip id, keyed by the clip waveform inputs they were computed from.
	pub(super) peaks: HashMap<String, (PeakKey, Peaks)>,
	pub(super) measure: Option<(i64, Measure)>,
	pub(super) rack: Rack,
	pub(super) drag: Option<Drag>,
	pub(super) origin: Rc<Cell<Point<Pixels>>>,
	pub(super) width: Rc<Cell<f32>>,
	pub(super) marker_name: gpui_kit::Entity<InputState>,
	projects: Vec<VideoProject>,
	/// The file being prepared for the system player or the video editor.
	preparing: Option<&'static str>,
	last_input: Instant,
}

impl Editor {
	pub fn new(id: String, window: &mut Window, cx: &mut Context<Self>) -> Self {
		let marker_name = cx.new(|cx| InputState::new(window, cx).placeholder("Marker name"));
		let mut editor = Self {
			focus: cx.focus_handle(),
			id,
			sound: None,
			error: None,
			queue: Queue::default(),
			cursor: 0,
			selected: None,
			track: None,
			peaks: HashMap::new(),
			measure: None,
			rack: Rack::new(window, cx),
			drag: None,
			origin: Rc::default(),
			width: Rc::default(),
			marker_name,
			projects: Vec::new(),
			preparing: None,
			last_input: Instant::now(),
		};

		cx.defer_in(window, |editor, window, cx| window.focus(&editor.focus, cx));
		editor.reload(window, cx);
		editor.follow(window, cx);
		load::call(
			cx,
			|client| client.get::<Projects>("/projects?limit=50"),
			|editor, result, _| {
				// Without the list the button to the video editor is not drawn.
				editor.projects = result.unwrap_or_default().projects;
				editor.projects.retain(|project| project.timelines > 0);
			},
		);
		editor
	}

	pub(super) fn base(&self) -> String {
		format!("/audio-docs/{}", encode(&self.id))
	}

	pub(super) fn reload(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let path = self.base();

		load::call_in(
			window,
			cx,
			move |client| client.get::<Sound>(&path),
			|editor, result, window, cx| match result {
				Ok(sound) => editor.loaded(sound, window, cx),
				Err(error) => {
					if editor.sound.is_some() {
						notify_error(window, cx, &error);
					}
					editor.error = Some(error);
				}
			},
		);
	}

	fn loaded(&mut self, sound: Sound, window: &mut Window, cx: &mut Context<Self>) {
		let document = &sound.document;
		self.selected = self.selected.take().filter(|id| document.clip(id).is_some());
		self.track = self
			.track
			.take()
			.filter(|id| document.track(id).is_some())
			.or_else(|| document.tracks.first().map(|track| track.id.clone()));
		self.cursor = self.cursor.clamp(0, document.length());
		self.error = None;
		state::set_document(
			cx,
			Some(DocumentHeader {
				title: document.name.clone().into(),
				revision: Some(sound.revision),
			}),
		);
		let next = match document.master.target_lufs {
			_ if document.length() == 0 => "Import a sound".to_owned(),
			Some(target) => format!("Export at {target} LUFS"),
			None => "Choose a loudness target".to_owned(),
		};
		state::set_next_step(cx, Some(SharedString::from(next)));
		self.sound = Some(sound);
		self.fetch_peaks(cx);
		self.fetch_measure(cx);
		self.sync_rack(window, cx);
	}

	fn fetch_peaks(&mut self, cx: &mut Context<Self>) {
		let Some(sound) = &self.sound else { return };
		let base = self.base();
		let wanted = plan_peak_fetches(&mut self.peaks, &sound.document);

		for (id, key) in wanted {
			let path = format!("{base}/waveform?clip_id={}&buckets={BUCKETS}", encode(&id));
			load::call(
				cx,
				move |client| client.get::<Peaks>(&path),
				move |editor, result, _| {
					// A clip without peaks is still drawn as a block; ignore stale responses after edits or deletes.
					if let Ok(peaks) = result
						&& editor.sound.as_ref().is_some_and(|s| {
							s.document
								.clip(&id)
								.is_some_and(|(_, clip)| PeakKey::of(s.document.sample_rate, clip) == key)
						}) {
						editor.peaks.insert(id, (key, peaks));
					}
				},
			);
		}
	}

	fn fetch_measure(&mut self, cx: &mut Context<Self>) {
		let Some(sound) = &self.sound else { return };
		let revision = sound.revision;

		if sound.document.length() == 0 {
			self.measure = None;
			return;
		}

		let path = format!("{}/loudness?series=true", self.base());
		load::call(
			cx,
			move |client| client.get::<Measure>(&path),
			move |editor, result, _| {
				// Without a measure the monitor says it has none.
				if let Ok(measure) = result
					&& editor.measure.as_ref().is_none_or(|(at, _)| *at <= revision)
				{
					editor.measure = Some((revision, measure));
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
							let current = editor.sound.as_ref().map(|sound| sound.revision);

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
		if self.sound.is_none() {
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

	fn send(&mut self, change: Change, window: &mut Window, cx: &mut Context<Self>) {
		let base = self.base();
		let revision = self.sound.as_ref().map_or(0, |sound| sound.revision);

		load::call_in(
			window,
			cx,
			move |client| session::send(client, &base, revision, None, &change),
			|editor, result, window, cx| match result {
				Ok(applied) => {
					if let Some(sound) = &mut editor.sound {
						sound.revision = applied.revision;
					}

					match editor.queue.finish() {
						Some(next) => editor.send(next, window, cx),
						None => editor.reload(window, cx),
					}
				}
				Err(error) => {
					editor.queue.clear();
					notify_error(window, cx, &error);
					editor.rack.forget();
					editor.reload(window, cx);
				}
			},
		);
	}

	/// Keeps a file of this computer in the workspace and places it at the cursor of the track (or of a new one).
	pub(super) fn import(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		pick_files(window, cx, false, |editor, paths, window, cx| {
			if let Some(path) = paths.first() {
				editor.import_path(path.clone(), window, cx);
			}
		});
	}

	fn import_path(&mut self, path: PathBuf, window: &mut Window, cx: &mut Context<Self>) {
		let body = json!({"paths": [path.display().to_string()], "wait_ms": 20000});

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>("/assets/import", &body),
			|editor, result, window, cx| match result {
				Ok(answer) => {
					let Some(hash) = answer.pointer("/assets/0/hash").and_then(Value::as_str) else {
						let reason = answer.pointer("/assets/0/error/message").and_then(Value::as_str);
						let reason = reason.unwrap_or("the file was not imported").to_owned();
						notify_error(window, cx, &ApiError::Decode(reason));
						return;
					};
					let target = editor.track.clone().filter(|_| editor.selected.is_none());

					match target {
						// At the end of the track, so that nothing is overlapped.
						Some(track) => {
							let start = editor.track_end(&track);
							editor.op(
								"clip.add",
								json!({"track_id": track, "asset": hash, "start": start}),
								window,
								cx,
							);
						}
						None => editor.add_track_with(hash, window, cx),
					}
				}
				Err(error) => notify_error(window, cx, &error),
			},
		);
	}

	fn track_end(&self, track: &str) -> i64 {
		self.sound
			.as_ref()
			.and_then(|sound| sound.document.track(track))
			.and_then(|track| track.clips.iter().map(super::model::Clip::end).max())
			.unwrap_or(0)
	}

	fn add_track_with(&mut self, hash: &str, window: &mut Window, cx: &mut Context<Self>) {
		let id = new_id("atk", self.sound.as_ref().map_or(0, |sound| sound.revision));
		let operations = vec![
			json!({"op": "track.add", "args": {"kind": "music", "name": "Imported", "id": id}}),
			json!({"op": "clip.add", "args": {"track_id": id, "asset": hash, "start": self.cursor}}),
		];

		self.change(Change::Edit(operations), window, cx);
	}

	/// The mix as a WAV file, then `then` with what the server answered about it.
	fn export_mix(
		&mut self,
		what: &'static str,
		window: &mut Window,
		cx: &mut Context<Self>,
		then: impl FnOnce(&mut Self, &Value, &mut Window, &mut Context<Self>) + 'static,
	) {
		if self.preparing.is_some() {
			return;
		}

		self.preparing = Some(what);
		cx.notify();
		let path = format!("{}/export", self.base());
		let body = json!({"format": "wav", "to_library": what == "send"});

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>(&path, &body),
			move |editor, result, window, cx| {
				editor.preparing = None;
				match result {
					Ok(answer) => then(editor, &answer, window, cx),
					Err(error) => notify_error(window, cx, &error),
				}
			},
		);
	}

	/// The toolkit has no sound output: the mix is rendered to a file and opened in the player of the system.
	fn play(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		self.export_mix("play", window, cx, |_, answer, _, cx| {
			if let Some(path) = answer.get("path").and_then(Value::as_str) {
				cx.open_with_system(&PathBuf::from(path));
			}
		});
	}

	fn send_to_video(&mut self, project: String, window: &mut Window, cx: &mut Context<Self>) {
		self.export_mix("send", window, cx, move |_, answer, window, cx| {
			// A project takes a file of the library by its hash; it refuses a path inside the workspace.
			let Some(hash) = answer.get("asset").and_then(Value::as_str) else {
				let reason = "the export kept no file in the library".to_owned();
				notify_error(window, cx, &ApiError::Decode(reason));
				return;
			};
			let path = format!("/projects/{}/media", encode(&project));
			let body = json!({"files": [{"hash": hash}], "wait_ms": 10000});

			load::call_in(
				window,
				cx,
				move |client| client.post::<Value>(&path, &body),
				move |_, result, window, cx| match result {
					Ok(_) => {
						notify_done(window, cx, "The mix is in the media bin of the video.");
						navigate(Route::Video(Some(project)), window, cx);
					}
					Err(error) => notify_error(window, cx, &error),
				},
			);
		});
	}

	pub(super) fn split(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(id) = self.split_target() else { return };
		let at = self.cursor;
		self.op("clip.split", json!({"clip_id": id, "at": at}), window, cx);
	}

	pub(super) fn split_target(&self) -> Option<String> {
		self.sound
			.as_ref()?
			.document
			.split_target(self.selected.as_deref(), self.cursor)
			.map(|clip| clip.id.clone())
	}

	/// A command about the selected clip.
	pub(super) fn clip_op(&mut self, name: &str, mut args: Value, window: &mut Window, cx: &mut Context<Self>) {
		let (Some(id), Some(map)) = (self.selected.clone(), args.as_object_mut()) else {
			return;
		};
		map.insert("clip_id".to_owned(), id.into());
		self.op(name, args, window, cx);
	}

	fn key(&mut self, event: &KeyDownEvent, window: &mut Window, cx: &mut Context<Self>) {
		if !self.focus.is_focused(window) {
			return;
		}

		let modifiers = event.keystroke.modifiers;
		let command = modifiers.control || modifiers.platform;
		let second = self.sound.as_ref().map_or(48_000, |sound| sound.document.sample_rate);
		let step = if modifiers.shift { second } else { second / 10 };
		let end = self.sound.as_ref().map_or(0, |sound| sound.document.length());

		match (event.keystroke.key.as_str(), command) {
			("z", true) if modifiers.shift => self.change(Change::Redo, window, cx),
			("z", true) => self.change(Change::Undo, window, cx),
			("y", true) => self.change(Change::Redo, window, cx),
			("space", false) => self.play(window, cx),
			("s", false) => self.split(window, cx),
			("delete" | "backspace", false) => {
				self.clip_op("clip.delete", json!({"ripple": modifiers.shift}), window, cx);
			}
			("left", false) => self.cursor = (self.cursor - step).max(0),
			("right", false) => self.cursor = (self.cursor + step).min(end),
			("home", false) => self.cursor = 0,
			("end", false) => self.cursor = end,
			("escape", false) => self.selected = None,
			_ => return,
		}

		cx.stop_propagation();
		self.sync_rack(window, cx);
		cx.notify();
	}

	fn transport(&self, cx: &mut Context<Self>) -> impl IntoElement + use<> {
		let p = palette(cx);
		let Some(sound) = &self.sound else { return h_flex() };
		let document = &sound.document;
		let empty = document.length() == 0;
		let loudness = self
			.measure
			.as_ref()
			.map(|(_, measure)| measure.loudness.clone())
			.unwrap_or_default();
		let entity = cx.entity();
		let projects = self.projects.clone();
		let send = Button::new("send")
			.small()
			.outline()
			.icon(IconName::ArrowRight)
			.label(if self.preparing == Some("send") {
				"Sending…"
			} else {
				"Send to Video Editor"
			})
			.disabled(empty || self.preparing.is_some())
			.dropdown_menu(move |mut menu, _, _| {
				for project in &projects {
					let (entity, id) = (entity.clone(), project.project_id.clone());
					menu = menu.item(PopupMenuItem::new(project.name.clone()).on_click(move |_, window, cx| {
						entity.update(cx, |editor, cx| editor.send_to_video(id.clone(), window, cx));
					}));
				}

				menu
			});

		h_flex()
			.w_full()
			.flex_shrink_0()
			.h(px(48.))
			.px_3()
			.gap_3()
			.justify_between()
			.border_b_1()
			.border_color(p.border)
			.bg(p.surface)
			.child(
				h_flex()
					.gap_3()
					.child(
						Button::new("play")
							.primary()
							.rounded(px(999.))
							.icon(IconName::Play)
							.loading(self.preparing == Some("play"))
							.disabled(empty || self.preparing.is_some())
							.tooltip("Render the mix and open it in the system player (Space)")
							.on_click(cx.listener(|editor, _, window, cx| editor.play(window, cx))),
					)
					.child(mono(clock(document.seconds(self.cursor))).text_size(px(14.)))
					.child(div().text_color(p.muted).child("/"))
					.child(mono(clock(document.seconds(document.length()))).text_size(px(14.)))
					.child(badge(Tone::Neutral, format!("{:.1} kHz", document.rate() / 1000.), cx))
					.child(if self.queue.is_busy() {
						badge(Tone::Warning, "Saving…", cx)
					} else {
						badge(Tone::Success, "Saved", cx)
					}),
			)
			.child(
				h_flex()
					.gap_2()
					.child(badge(Tone::Success, decibels(loudness.integrated_lufs, "LUFS"), cx))
					.child(badge(
						Tone::Agent,
						format!("True peak {}", decibels(loudness.true_peak_dbtp, "dBTP")),
						cx,
					))
					.child(
						Button::new("normalize")
							.small()
							.outline()
							.label("Normalize -14 LUFS")
							.disabled(empty)
							.on_click(cx.listener(|editor, _, window, cx| {
								editor.op("loudness.normalize", json!({"target_lufs": -14.0}), window, cx);
							})),
					)
					.when(!self.projects.is_empty(), |this| this.child(send))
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
							.label("Export")
							.disabled(empty)
							.on_click(cx.listener(|editor, _, window, cx| editor.open_export(window, cx))),
					),
			)
	}
}

/// An id in the form of SDD-000 for a track that the same batch of commands then fills.
pub(super) fn new_id(prefix: &str, seed: i64) -> String {
	use std::hash::{BuildHasher, RandomState};

	const ALPHABET: &[u8] = b"0123456789abcdefghjkmnpqrstvwxyz";
	let mut value = RandomState::new().hash_one(seed);
	let tail: String = (0..10)
		.map(|_| {
			let letter = ALPHABET.get((value % 32) as usize).copied().unwrap_or(b'0');
			value /= 32;
			char::from(letter)
		})
		.collect();

	format!("{prefix}_{tail}")
}

impl Render for Editor {
	fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let p = palette(cx);

		if self.sound.is_none() {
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
			.id("sound-editor")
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
			.child(self.transport(cx))
			.child(
				h_flex()
					.flex_1()
					.min_h_0()
					.w_full()
					.items_stretch()
					.child(
						v_flex()
							.flex_1()
							.min_w_0()
							.h_full()
							.bg(p.sunken)
							.child(self.tracks_area(cx))
							.child(self.monitor(cx)),
					)
					.child(self.rack_panel(cx)),
			)
			.into_any_element()
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn makes_ids_the_server_accepts() {
		let id = new_id("atk", 1);

		assert_eq!(id.len(), 14);
		assert!(id.starts_with("atk_"));
		assert!(
			id.chars()
				.skip(4)
				.all(|c| c.is_ascii_alphanumeric() && !"ilou".contains(c))
		);
	}

	#[test]
	fn waveform_cache_survives_unrelated_edits_and_prunes_deleted_clips() {
		use super::super::model::Track;

		let clip = |id: &str, asset: &str, source_in, length| Clip {
			id: id.to_owned(),
			asset: asset.to_owned(),
			start: 0,
			source_in,
			length,
			speed: 1000,
			..Clip::default()
		};
		let mut doc = Document {
			sample_rate: 48_000,
			tracks: vec![Track {
				id: "t1".to_owned(),
				clips: vec![clip("c1", "a1", 0, 48_000), clip("c2", "a2", 1_000, 24_000)],
				..Track::default()
			}],
			..Document::default()
		};

		let mut peaks = HashMap::new();
		let initial = plan_peak_fetches(&mut peaks, &doc);
		assert_eq!(initial.len(), 2);
		for (id, key) in initial {
			peaks.insert(id, (key, Peaks::default()));
		}

		// Unrelated edits (master target LUFS, track gain, clip start move) do not invalidate any waveform.
		doc.master.target_lufs = Some(-14.0);
		doc.tracks[0].gain_db = -3.0;
		doc.tracks[0].clips[0].start = 12_000;
		assert!(plan_peak_fetches(&mut peaks, &doc).is_empty());

		// Changing waveform-affecting fields invalidates only the affected clips.
		doc.tracks[0].clips[0].length = 36_000;
		let refetch = plan_peak_fetches(&mut peaks, &doc);
		assert_eq!(refetch.len(), 1);
		assert_eq!(refetch[0].0, "c1");
		peaks.insert(refetch[0].0.clone(), (refetch[0].1.clone(), Peaks::default()));

		// Deleting a clip prunes its cached entry.
		doc.tracks[0].clips.retain(|c| c.id != "c2");
		assert!(plan_peak_fetches(&mut peaks, &doc).is_empty());
		assert!(peaks.contains_key("c1"));
		assert!(!peaks.contains_key("c2"));
	}
}
