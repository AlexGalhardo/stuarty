//! Screen & Studio Recorder + Teleprompter (design 05): thin GPUI client over `/api/v1/recording/sources`
//! and `/api/v1/recordings/*`. Only a signed-in person can start, confirm, dismiss, or discard a capture.

mod model;
#[cfg(test)]
mod tests;
mod view;

use std::time::Duration;

use gpui_kit::prelude::*;
use gpui_kit::{Context, ScrollHandle, Task, Window, point, px};
use serde_json::{Value, json};

use self::model::{
	MarkKind, ProjectOption, ProjectsResponse, Recording, RecordingsList, ScriptDetail, ScriptSummary, SourceKind,
	SourcesResult, StartParams, TextsResponse, build_prepared_start_payload, build_start_payload, default_microphone,
	resolve_source,
};
use crate::api::{ApiError, encode};
use crate::load::{self, Load};
use crate::screens::approvals::common::{done, failed};

const POLL_INTERVAL: Duration = Duration::from_millis(750);
const PROMPTER_TICK: Duration = Duration::from_millis(50);
pub(super) const TELEPROMPTER_SPEEDS: [f32; 5] = [0.6, 1.1, 1.7, 2.4, 3.2];

pub struct RecordScreen {
	sources: Load<SourcesResult>,
	recordings: Load<RecordingsList>,
	projects: Vec<ProjectOption>,
	scripts: Vec<ScriptSummary>,
	kind: SourceKind,
	source_id: String,
	fps: u32,
	microphone: Option<String>,
	system_audio: bool,
	camera: Option<String>,
	record_events: bool,
	project_id: Option<String>,
	countdown_secs: u8,
	countdown_remaining: Option<u8>,
	countdown_gen: u64,
	selected_id: Option<String>,
	polling: bool,
	busy: bool,
	selected_script_id: Option<String>,
	script_body: String,
	prompter_scroll: ScrollHandle,
	prompter_speed: usize,
	prompter_playing: bool,
	prompter_gen: u64,
	prompter_task: Option<Task<()>>,
}

impl RecordScreen {
	pub fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
		let screen = Self {
			sources: Load::Loading,
			recordings: Load::Loading,
			projects: Vec::new(),
			scripts: Vec::new(),
			kind: SourceKind::Display,
			source_id: String::new(),
			fps: 30,
			microphone: None,
			system_audio: false,
			camera: None,
			record_events: false,
			project_id: None,
			countdown_secs: 3,
			countdown_remaining: None,
			countdown_gen: 0,
			selected_id: None,
			polling: false,
			busy: false,
			selected_script_id: None,
			script_body: String::new(),
			prompter_scroll: ScrollHandle::new(),
			prompter_speed: 1,
			prompter_playing: false,
			prompter_gen: 0,
			prompter_task: None,
		};

		screen.reload(window, cx);
		screen
	}

	pub(super) fn reload(&self, window: &mut Window, cx: &mut Context<Self>) {
		load::call_in(
			window,
			cx,
			|client| client.get::<SourcesResult>("/recording/sources"),
			|screen, result, _, _| {
				if let Ok(ref found) = result {
					if screen.source_id.is_empty()
						&& let Some(src) = resolve_source(found, screen.kind, "")
					{
						screen.source_id = src.id.clone();
					}
					if screen.microphone.is_none() {
						screen.microphone = default_microphone(found);
					}
				}
				screen.sources = Load::from(result);
			},
		);

		load::call_in(
			window,
			cx,
			|client| client.get::<RecordingsList>("/recordings"),
			|screen, result, window, cx| {
				if let Ok(ref list) = result
					&& let Some(live) = list.recordings.iter().find(|r| r.is_live())
				{
					screen.selected_id = Some(live.recording_id.clone());
					screen.ensure_polling(window, cx);
				}
				screen.recordings = Load::from(result);
			},
		);

		load::call(
			cx,
			|client| client.get::<ProjectsResponse>("/projects"),
			|screen, result, _| {
				screen.projects = result.map(|r| r.projects).unwrap_or_default();
			},
		);

		load::call_in(
			window,
			cx,
			|client| client.get::<TextsResponse>("/texts?text_kind=script"),
			|screen, result, window, cx| {
				screen.scripts = result.map(|r| r.texts).unwrap_or_default();
				if screen.selected_script_id.is_none()
					&& let Some(first) = screen.scripts.first().map(|s| s.id.clone())
				{
					screen.load_script(first, window, cx);
				}
			},
		);
	}

	pub(super) fn select_kind(&mut self, kind: SourceKind, cx: &mut Context<Self>) {
		if self.kind == kind {
			return;
		}
		self.kind = kind;
		self.source_id = self
			.sources
			.ready()
			.and_then(|s| resolve_source(s, kind, ""))
			.map(|s| s.id.clone())
			.unwrap_or_default();
		cx.notify();
	}

	pub(super) fn capture_available(&self) -> bool {
		self.recordings.ready().is_some_and(|r| r.capture.available)
	}

	pub(super) fn capture_reason(&self) -> &str {
		self.recordings
			.ready()
			.map(|r| r.capture.reason.as_str())
			.unwrap_or_default()
	}

	pub(super) fn active_recording(&self) -> Option<&Recording> {
		let list = self.recordings.ready()?;
		if let Some(id) = self.selected_id.as_deref()
			&& let Some(found) = list.recordings.iter().find(|r| r.recording_id == id)
		{
			return Some(found);
		}
		list.recordings.iter().find(|r| r.is_live())
	}

	pub(super) fn microphone_label(&self, sources: Option<&SourcesResult>) -> String {
		let Some(id) = self.microphone.as_deref() else {
			return "None".to_owned();
		};
		sources
			.and_then(|s| s.microphones.iter().find(|d| d.id == id))
			.map(|d| d.name.clone())
			.unwrap_or_else(|| "Default microphone".to_owned())
	}

	pub(super) fn camera_label(&self, sources: Option<&SourcesResult>) -> String {
		let Some(id) = self.camera.as_deref() else {
			return "None".to_owned();
		};
		sources
			.and_then(|s| s.cameras.iter().find(|d| d.id == id))
			.map(|d| d.name.clone())
			.unwrap_or_else(|| id.to_owned())
	}

	pub(super) fn trigger_start(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		if self.countdown_secs == 0 {
			self.start_recording(window, cx);
			return;
		}
		self.countdown_gen = self.countdown_gen.wrapping_add(1);
		let generation = self.countdown_gen;
		self.countdown_remaining = Some(self.countdown_secs);
		cx.notify();

		cx.spawn_in(window, async move |view, cx| {
			loop {
				cx.background_executor().timer(Duration::from_secs(1)).await;
				let step = view.update_in(cx, |screen, window, cx| {
					if screen.countdown_gen != generation {
						return false;
					}
					match screen.countdown_remaining {
						Some(rem) if rem > 1 => {
							screen.countdown_remaining = Some(rem - 1);
							cx.notify();
							true
						}
						Some(_) => {
							screen.countdown_remaining = None;
							screen.start_recording(window, cx);
							false
						}
						None => false,
					}
				});
				if !matches!(step, Ok(true)) {
					break;
				}
			}
		})
		.detach();
	}

	pub(super) fn cancel_countdown(&mut self, cx: &mut Context<Self>) {
		self.countdown_gen = self.countdown_gen.wrapping_add(1);
		self.countdown_remaining = None;
		cx.notify();
	}

	fn start_recording(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some(source) = self
			.sources
			.ready()
			.and_then(|s| resolve_source(s, self.kind, &self.source_id))
			.cloned()
		else {
			return;
		};

		let payload = build_start_payload(&StartParams {
			project_id: self.project_id.clone(),
			kind: self.kind,
			source_id: source.id,
			source_name: source.name,
			fps: self.fps,
			microphone: self.microphone.clone(),
			system_audio: self.system_audio,
			camera: self.camera.clone(),
			events: self.record_events,
		});

		self.send_start(payload, window, cx);
	}

	pub(super) fn start_prepared(&mut self, recording_id: &str, window: &mut Window, cx: &mut Context<Self>) {
		self.send_start(build_prepared_start_payload(recording_id), window, cx);
	}

	fn send_start(&mut self, payload: Value, window: &mut Window, cx: &mut Context<Self>) {
		self.busy = true;
		cx.notify();

		load::call_in(
			window,
			cx,
			move |client| client.post::<Recording>("/recordings", &payload),
			|screen, result: Result<Recording, ApiError>, window, cx| {
				screen.busy = false;
				match result {
					Ok(rec) => {
						screen.selected_id = Some(rec.recording_id.clone());
						screen.upsert_recording(rec);
						screen.ensure_polling(window, cx);
						done(window, cx, "Recording started.");
					}
					Err(error) => failed(window, cx, &error),
				}
			},
		);
	}

	pub(super) fn pause_recording(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
		self.recording_action(id, "pause", json!({}), "Recording paused.", window, cx);
	}

	pub(super) fn resume_recording(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
		self.recording_action(id, "resume", json!({}), "Recording resumed.", window, cx);
	}

	pub(super) fn stop_recording(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
		self.recording_action(id, "stop", json!({}), "Recording stopped.", window, cx);
	}

	pub(super) fn cancel_recording(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
		self.recording_action(id, "cancel", json!({}), "Recording discarded.", window, cx);
	}

	pub(super) fn confirm_recording(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
		let body = match self.project_id.as_deref().filter(|p| !p.is_empty()) {
			Some(pid) => json!({ "project_id": pid }),
			None => json!({}),
		};
		self.recording_action(id, "confirm", body, "Recording added to project.", window, cx);
	}

	pub(super) fn dismiss_recording(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
		self.recording_action(id, "dismiss", json!({}), "Recording kept out of project.", window, cx);
	}

	pub(super) fn add_mark(
		&mut self,
		id: &str,
		kind: MarkKind,
		at_ms: i64,
		window: &mut Window,
		cx: &mut Context<Self>,
	) {
		let body = json!({ "kind": kind.as_str(), "at_ms": at_ms });
		self.recording_action(id, "marks", body, "Moment marked.", window, cx);
	}

	pub(super) fn place_recording(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/recordings/{}/place", encode(id));
		self.busy = true;
		cx.notify();

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>(&path, &json!({})),
			|screen, result: Result<Value, ApiError>, window, cx| {
				screen.busy = false;
				match result {
					Ok(_) => {
						done(window, cx, "Recording placed on timeline.");
						screen.reload(window, cx);
					}
					Err(error) => failed(window, cx, &error),
				}
			},
		);
	}

	fn recording_action(
		&mut self,
		id: &str,
		verb: &str,
		body: Value,
		success_msg: &'static str,
		window: &mut Window,
		cx: &mut Context<Self>,
	) {
		let path = format!("/recordings/{}/{verb}", encode(id));
		self.busy = true;
		cx.notify();

		load::call_in(
			window,
			cx,
			move |client| client.post::<Recording>(&path, &body),
			move |screen, result: Result<Recording, ApiError>, window, cx| {
				screen.busy = false;
				match result {
					Ok(rec) => {
						let live = rec.is_live();
						screen.upsert_recording(rec);
						if live {
							screen.ensure_polling(window, cx);
						}
						done(window, cx, success_msg);
					}
					Err(error) => failed(window, cx, &error),
				}
			},
		);
	}

	fn upsert_recording(&mut self, rec: Recording) {
		if let Load::Ready(list) = &mut self.recordings {
			if let Some(existing) = list
				.recordings
				.iter_mut()
				.find(|item| item.recording_id == rec.recording_id)
			{
				*existing = rec;
			} else {
				list.recordings.insert(0, rec);
			}
		}
	}

	fn ensure_polling(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		if self.polling {
			return;
		}
		self.polling = true;

		cx.spawn_in(window, async move |view, cx| {
			loop {
				cx.background_executor().timer(POLL_INTERVAL).await;
				let live_id = view.update(cx, |screen, _| {
					screen
						.active_recording()
						.filter(|r| r.is_live())
						.map(|r| r.recording_id.clone())
				});

				let Ok(Some(id)) = live_id else {
					let _ = view.update(cx, |screen, _| screen.polling = false);
					break;
				};

				let path = format!("/recordings/{}", encode(&id));
				let refreshed = view.update_in(cx, |_, window, cx| {
					load::call_in(
						window,
						cx,
						move |client| client.get::<Recording>(&path),
						|screen, result, _, _| {
							if let Ok(rec) = result {
								screen.upsert_recording(rec);
							}
						},
					);
				});

				if refreshed.is_err() {
					break;
				}
			}
		})
		.detach();
	}

	pub(super) fn load_script(&mut self, id: String, window: &mut Window, cx: &mut Context<Self>) {
		self.selected_script_id = Some(id.clone());
		self.prompter_playing = false;
		self.prompter_gen = self.prompter_gen.wrapping_add(1);
		self.prompter_task = None;
		cx.notify();

		let Some(script) = self.scripts.iter().find(|s| s.id == id) else {
			return;
		};
		let path = format!("/projects/{}/texts/{}", encode(&script.project_id), encode(&id));
		load::call_in(
			window,
			cx,
			move |client| client.get::<ScriptDetail>(&path),
			move |screen, result, _, _| {
				if screen.selected_script_id.as_deref() != Some(id.as_str()) {
					return;
				}
				if let Ok(detail) = result {
					screen.script_body = detail.body;
					screen.prompter_scroll.set_offset(point(px(0.), px(0.)));
				}
			},
		);
	}

	pub(super) fn toggle_prompter(&mut self, cx: &mut Context<Self>) {
		self.prompter_playing = !self.prompter_playing;
		self.prompter_gen = self.prompter_gen.wrapping_add(1);
		cx.notify();

		if !self.prompter_playing {
			self.prompter_task = None;
			return;
		}

		let generation = self.prompter_gen;
		self.prompter_task = Some(cx.spawn(async move |view, cx| {
			loop {
				cx.background_executor().timer(PROMPTER_TICK).await;
				let going = view.update(cx, |screen, cx| {
					if !screen.prompter_playing || screen.prompter_gen != generation {
						return false;
					}
					let offset = screen.prompter_scroll.offset();
					let step = TELEPROMPTER_SPEEDS.get(screen.prompter_speed).copied().unwrap_or(1.);
					let end = -screen.prompter_scroll.max_offset().y;
					let next = (offset.y - px(step)).max(end);
					screen.prompter_scroll.set_offset(point(offset.x, next));
					screen.prompter_playing = next > end;
					cx.notify();
					screen.prompter_playing
				});

				if !matches!(going, Ok(true)) {
					break;
				}
			}
		}));
	}
}

impl Render for RecordScreen {
	fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		self.render_screen(window, cx)
	}
}
