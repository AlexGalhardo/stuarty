//! The left panel of the tool rail: media bin, captions, text, audio, timeline settings and history.

use std::path::PathBuf;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::Input;
use gpui_kit::component::{Disableable, Icon, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, Context, Div, ObjectFit, SharedString, Window, div, img, px};
use serde_json::{Value, json};

use super::data::Media;
use super::editor::{Editor, Panel};
use super::model::{Item, Track};
use super::shared::files::{notify_done, notify_error, pick_files};
use super::shared::format::clock;
use super::shared::jobs::{self, Job};
use super::shared::widgets::{divider, panel};
use crate::load;
use crate::theme::palette;
use crate::ui::Named as _;
use crate::ui::{muted, overline, section_title};

const WIDTH: f32 = 240.;

impl Editor {
	/// Adds an asset at the end of its track, making the track when the timeline has none that takes it.
	fn add_to_timeline(&mut self, media: &Media, window: &mut Window, cx: &mut Context<Self>) {
		let Some(document) = self.document() else { return };
		let audio = media.kind == "audio";
		let kind = if audio { "audio" } else { "visual" };
		let op = if audio { "audio.add" } else { "clip.add" };
		let mut tracks: Vec<&Track> = document
			.ordered_tracks()
			.into_iter()
			.filter(|track| track.kind == kind && !track.locked)
			.collect();
		// The footage goes below the captions and titles: the lowest visual track that has clips.
		tracks.reverse();
		let track = tracks
			.iter()
			.find(|track| {
				document
					.items_of(&track.id)
					.any(|item| item.kind == "clip" || item.kind == "audio")
			})
			.or_else(|| {
				tracks
					.iter()
					.find(|track| document.items_of(&track.id).next().is_none())
			})
			.map(|track| track.id.clone());
		let asset = media.asset_id.clone();

		let operations = match track {
			Some(track) => vec![json!({"op": op, "args": {"track_id": track, "asset_id": asset}})],
			None => {
				let id = new_track_id(&self.id, self.project.as_ref().map_or(0, |project| project.revision));
				let name = if audio { "Audio" } else { "Video" };
				vec![
					json!({"op": "track.add", "args": {"kind": kind, "name": name, "id": id}}),
					json!({"op": op, "args": {"track_id": id, "asset_id": asset}}),
				]
			}
		};

		self.change(super::shared::session::Change::Edit(operations), window, cx);
	}

	fn import(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		pick_files(window, cx, true, |editor, paths, window, cx| {
			editor.import_paths(paths, window, cx)
		});
	}

	fn import_paths(&mut self, paths: Vec<PathBuf>, window: &mut Window, cx: &mut Context<Self>) {
		let files: Vec<Value> = paths
			.iter()
			.map(|path| json!({"path": path.display().to_string()}))
			.collect();
		let path = format!("{}/media", self.base());
		let body = json!({"files": files, "timeline_id": self.timeline_id(), "wait_ms": 1000});
		self.importing = true;
		cx.notify();

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>(&path, &body),
			|editor, result, window, cx| {
				editor.importing = false;
				match result {
					Ok(answer) => {
						let failed = answer.get("assets").and_then(Value::as_array).and_then(|assets| {
							assets
								.iter()
								.find_map(|asset| asset.pointer("/error/message").and_then(Value::as_str))
						});

						if let Some(reason) = failed {
							let reason = SharedString::from(reason.to_owned());
							window_error(window, cx, reason);
						}

						editor.reload(window, cx);
					}
					Err(error) => notify_error(window, cx, &error),
				}
			},
		);
	}

	fn transcribe(&mut self, asset: String, window: &mut Window, cx: &mut Context<Self>) {
		let args = json!({ "asset_id": asset });
		self.start_job("transcribe", args, window, cx, |_, window, cx| {
			notify_done(window, cx, "Transcribed. Now make the captions from the clip.");
		});
	}

	/// The core stabilizes from a motion analysis of the file, so turning it on runs that analysis first.
	pub(super) fn stabilize(
		&mut self,
		item: String,
		asset: String,
		on: bool,
		window: &mut Window,
		cx: &mut Context<Self>,
	) {
		let command = json!({"item_id": item, "enabled": on});

		if !on {
			self.op("clip.set_stabilization", command, window, cx);
			return;
		}

		let args = json!({"asset_id": asset, "analysis": "stabilize"});
		self.start_job("video_analysis", args, window, cx, move |editor, window, cx| {
			editor.op("clip.set_stabilization", command.clone(), window, cx);
		});
	}

	/// Runs one job of the timeline at a time and calls `done` when it succeeded.
	fn start_job(
		&mut self,
		kind: &'static str,
		args: Value,
		window: &mut Window,
		cx: &mut Context<Self>,
		done: impl Fn(&mut Self, &mut Window, &mut Context<Self>) + 'static,
	) {
		if self.job.is_some() {
			return;
		}

		let path = format!("{}/jobs", self.base());
		let body = json!({"kind": kind, "timeline_id": self.timeline_id(), "args": args});

		load::call_in(
			window,
			cx,
			move |client| client.post::<Job>(&path, &body),
			move |editor, result, window, cx| match result {
				Ok(job) => {
					let id = job.job_id.clone();
					editor.job = Some(job);
					jobs::watch(
						window,
						cx,
						id,
						move |editor: &mut Self, result, window, cx| match result {
							Ok(job) => {
								if let Some(problem) = job.problem() {
									window_error(window, cx, problem.into());
								} else if job.succeeded() {
									done(editor, window, cx);
								}

								editor.job = Some(job).filter(Job::is_running);
							}
							Err(error) => {
								editor.job = None;
								notify_error(window, cx, &error);
							}
						},
					);
				}
				Err(error) => notify_error(window, cx, &error),
			},
		);
	}

	pub(super) fn side_panel(&self, cx: &mut Context<Self>) -> Div {
		let body = match self.panel {
			Panel::Media => self.media_panel(cx),
			Panel::Captions => self.captions_panel(cx),
			Panel::Text => self.text_panel(cx),
			Panel::Audio => self.audio_panel(cx),
			Panel::Settings => self.settings_panel(cx),
			Panel::History => self.history_panel(cx),
		};

		panel(WIDTH, cx).border_r_1().child(body)
	}

	fn media_panel(&self, cx: &mut Context<Self>) -> AnyElement {
		let p = palette(cx);
		let filter = self.filter.read(cx).value().to_lowercase();
		let media: Vec<&Media> = self
			.project
			.iter()
			.flat_map(|project| &project.media)
			.filter(|media| !media.trashed && media.name.to_lowercase().contains(&filter))
			.collect();

		let cards = media.iter().enumerate().map(|(index, media)| {
			let item = (*media).clone();
			let add = Button::new(("add", index))
				.ghost()
				.xsmall()
				.icon(IconName::Plus)
				.tooltip("Add to the timeline")
				.disabled(media.state != "ready")
				.on_click(cx.listener(move |editor, _, window, cx| editor.add_to_timeline(&item, window, cx)));
			let meta = describe_media(media);
			let name = div()
				.truncate()
				.text_size(px(12.))
				.font_semibold()
				.child(media.name.clone());
			let card = v_flex()
				.flex_shrink_0()
				.p_2()
				.gap_1()
				.rounded(px(8.))
				.border_1()
				.border_color(p.border)
				.bg(p.raised);

			if media.kind == "audio" {
				card.child(
					h_flex()
						.gap_2()
						.justify_between()
						.child(Icon::new(IconName::AudioLines).text_color(p.success))
						.child(v_flex().flex_1().min_w_0().child(name).child(muted(meta, cx)))
						.child(add),
				)
			} else {
				let thumb = self.thumbs.get(&media.asset_id);

				card.child(
					div()
						.relative()
						.h(px(72.))
						.rounded(px(6.))
						.overflow_hidden()
						.bg(p.sunken)
						.children(thumb.map(|thumb| img(thumb).size_full().object_fit(ObjectFit::Cover)))
						.children(media.duration_seconds.map(|seconds| {
							div()
								.absolute()
								.left_1()
								.bottom_1()
								.px_1()
								.rounded(px(4.))
								.bg(gpui_kit::black().opacity(0.7))
								.text_color(gpui_kit::white())
								.text_size(px(10.))
								.child(clock(seconds))
						})),
				)
				.child(name)
				.child(h_flex().justify_between().child(muted(meta, cx)).child(add))
			}
		});

		v_flex()
			.size_full()
			.p_3()
			.gap_2()
			.child(
				h_flex().justify_between().child(section_title("Media Bin")).child(
					Button::new("import")
						.small()
						.outline()
						.icon(IconName::Plus)
						.label("Import")
						.loading(self.importing)
						.disabled(self.importing)
						.on_click(cx.listener(|editor, _, window, cx| editor.import(window, cx))),
				),
			)
			.child(Input::new(&self.filter).prefix(Icon::new(IconName::Search).size_3()))
			.child(
				v_flex()
					.id("bin")
					.flex_1()
					.min_h_0()
					.overflow_y_scroll()
					.gap_2()
					.when(media.is_empty(), |this| {
						this.child(muted(
							"No media. Import videos, images or sounds from this computer.",
							cx,
						))
					})
					.children(cards),
			)
			.into_any_element()
	}

	/// A list of items of one kind; a row selects its item and moves the playhead to it.
	fn item_list(&self, key: &'static str, keep: impl Fn(&Item) -> bool, cx: &mut Context<Self>) -> Vec<AnyElement> {
		let p = palette(cx);
		let Some(document) = self.document() else {
			return Vec::new();
		};
		let mut items: Vec<&Item> = document.items.values().filter(|item| keep(item)).collect();
		items.sort_by_key(|item| item.start);

		items
			.into_iter()
			.enumerate()
			.map(|(index, item)| {
				let id = item.id.clone();
				let start = item.start;
				let selected = self.selected.as_deref() == Some(id.as_str());

				h_flex()
					.id((key, index))
					.named(document.label(item))
					.flex_shrink_0()
					.cursor_pointer()
					.gap_2()
					.px_2()
					.py_1()
					.rounded(px(6.))
					.border_1()
					.border_color(if selected { p.accent } else { p.border })
					.bg(if selected { p.selected } else { p.raised })
					.child(muted(clock(document.seconds(item.start)), cx))
					.child(div().truncate().text_size(px(12.)).child(document.label(item)))
					.on_click(cx.listener(move |editor, _, window, cx| {
						editor.select(Some(id.clone()), window, cx);
						editor.seek(start, window, cx);
					}))
					.into_any_element()
			})
			.collect()
	}

	fn captions_panel(&self, cx: &mut Context<Self>) -> AnyElement {
		let captions = self.item_list("caption", |item| item.kind == "caption", cx);
		let empty = captions.is_empty();
		let document = self.document();
		let track = document.and_then(|document| {
			document
				.items
				.values()
				.find(|item| item.kind == "caption")
				.map(|item| item.track.clone())
		});
		let spoken = self
			.selected_item()
			.filter(|item| item.kind == "audio" || (item.kind == "clip" && item.asset.is_some()));
		let target = track.clone().or_else(|| {
			document?
				.ordered_tracks()
				.first()
				.filter(|track| track.is_visual())
				.map(|track| track.id.clone())
		});

		v_flex()
			.id("captions-panel")
			.size_full()
			.overflow_y_scroll()
			.p_3()
			.gap_2()
			.child(section_title("Captions"))
			.child(
				Button::new("caption-here")
					.small()
					.outline()
					.icon(IconName::Plus)
					.label("Add at the playhead")
					.on_click(cx.listener(|editor, _, window, cx| editor.add_caption(window, cx))),
			)
			.when_some(spoken, |this, item| {
				let clip = item.id.clone();
				let asset = item.asset.clone().unwrap_or_default();
				let running = self.job.as_ref();

				this.child(
					Button::new("transcribe")
						.small()
						.outline()
						.label(running.map_or_else(
							|| "Transcribe the selected clip".to_owned(),
							|job| format!("Transcribing {:.0}%", job.progress * 100.),
						))
						.disabled(running.is_some())
						.on_click(
							cx.listener(move |editor, _, window, cx| editor.transcribe(asset.clone(), window, cx)),
						),
				)
				.when_some(target, |this, track| {
					this.child(
						Button::new("from-transcript")
							.small()
							.outline()
							.label("Captions from its transcript")
							.on_click(cx.listener(move |editor, _, window, cx| {
								editor.op(
									"caption.from_transcript",
									json!({"clip_item_id": clip, "track_id": track}),
									window,
									cx,
								);
							})),
					)
				})
			})
			.when_some(track.filter(|_| !self.caption_styles.is_empty()), |this, track| {
				this.child(overline("STYLE OF ALL CAPTIONS", cx))
					.child(
						h_flex()
							.flex_wrap()
							.gap_1()
							.children(self.caption_styles.iter().enumerate().map(|(index, (id, name))| {
								let (id, track) = (id.clone(), track.clone());

								Button::new(("style", index))
									.xsmall()
									.outline()
									.label(name.clone())
									.on_click(cx.listener(move |editor, _, window, cx| {
										editor.op(
											"caption.apply_style",
											json!({"track_id": track, "style": id}),
											window,
											cx,
										);
									}))
							})),
					)
			})
			.child(divider(cx))
			.when(empty, |this| this.child(muted("No captions yet.", cx)))
			.children(captions)
			.into_any_element()
	}

	fn add_text(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let typed = self.new_text.read(cx).value().trim().to_owned();
		let text = if typed.is_empty() { "New text".to_owned() } else { typed };
		let start = format!("{}f", self.playhead);

		self.op(
			"text.add",
			json!({"start": start, "duration": "3s", "text": text}),
			window,
			cx,
		);
		self.new_text.update(cx, |input, cx| input.set_value("", window, cx));
	}

	fn text_panel(&self, cx: &mut Context<Self>) -> AnyElement {
		let texts = self.item_list("text", |item| item.kind == "text", cx);
		let empty = texts.is_empty();

		v_flex()
			.id("text-panel")
			.size_full()
			.overflow_y_scroll()
			.p_3()
			.gap_2()
			.child(section_title("Text"))
			.child(Input::new(&self.new_text))
			.child(
				Button::new("add-text")
					.small()
					.outline()
					.icon(IconName::Plus)
					.label("Add at the playhead")
					.on_click(cx.listener(|editor, _, window, cx| editor.add_text(window, cx))),
			)
			.child(divider(cx))
			.when(empty, |this| this.child(muted("No titles yet.", cx)))
			.children(texts)
			.into_any_element()
	}

	fn audio_panel(&self, cx: &mut Context<Self>) -> AnyElement {
		let sounds = self.item_list("sound", |item| item.kind == "audio", cx);
		let empty = sounds.is_empty();
		let music = self
			.selected_item()
			.filter(|item| item.kind == "audio")
			.map(|item| item.id.clone());
		let speech: Vec<String> = self
			.document()
			.iter()
			.flat_map(|document| {
				document.items.values().filter(|item| {
					item.kind == "audio" || item.kind == "clip" && item.asset.is_some() && !item.audio_muted
				})
			})
			.filter(|item| Some(&item.id) != music.as_ref())
			.map(|item| item.id.clone())
			.take(20)
			.collect();

		v_flex()
			.id("audio-panel")
			.size_full()
			.overflow_y_scroll()
			.p_3()
			.gap_2()
			.child(section_title("Audio"))
			.child(muted(
				"Add sounds from the media bin. Select one to set its volume and fades.",
				cx,
			))
			.when_some(music.filter(|_| !speech.is_empty()), |this, music| {
				this.child(
					Button::new("duck")
						.small()
						.outline()
						.label("Duck it under the speech")
						.tooltip("Lowers the selected sound while the other clips are speaking")
						.on_click(cx.listener(move |editor, _, window, cx| {
							editor.op(
								"audio.duck",
								json!({"item_id": music, "speech_item_ids": speech}),
								window,
								cx,
							);
						})),
				)
			})
			.child(divider(cx))
			.when(empty, |this| this.child(muted("No sound on the timeline.", cx)))
			.children(sounds)
			.into_any_element()
	}

	fn settings_panel(&self, cx: &mut Context<Self>) -> AnyElement {
		let p = palette(cx);
		let target = self.document().and_then(|document| document.settings.loudness_target);
		let loudness = [-14., -16., -23.]
			.into_iter()
			.enumerate()
			.map(|(index, value): (usize, f64)| {
				let button = Button::new(("loudness", index))
					.xsmall()
					.label(format!("{value} LUFS"))
					.on_click(cx.listener(move |editor, _, window, cx| {
						editor.op("settings.set", json!({"loudness_target": value}), window, cx);
					}));

				if target == Some(value) {
					button.primary()
				} else {
					button.outline()
				}
			});
		let tracks = [("visual", "Add visual track"), ("audio", "Add audio track")].map(|(kind, label)| {
			Button::new(kind)
				.small()
				.outline()
				.icon(IconName::Plus)
				.label(label)
				.on_click(cx.listener(move |editor, _, window, cx| {
					editor.op("track.add", json!({"kind": kind}), window, cx);
				}))
		});
		let timelines = self.project.as_ref().map_or(0, |project| project.timelines.len());

		v_flex()
			.id("settings-panel")
			.size_full()
			.overflow_y_scroll()
			.p_3()
			.gap_2()
			.child(section_title("Timeline"))
			.child(overline("BACKGROUND (#RRGGBB)", cx))
			.child(
				h_flex()
					.gap_2()
					.child(div().flex_1().child(Input::new(&self.background)))
					.child(
						Button::new("background")
							.small()
							.outline()
							.label("Set")
							.on_click(cx.listener(|editor, _, window, cx| {
								let value = editor.background.read(cx).value().trim().to_owned();
								editor.op("settings.set", json!({"background": value}), window, cx);
							})),
					),
			)
			.child(overline("LOUDNESS OF THE EXPORT", cx))
			.child(h_flex().flex_wrap().gap_1().children(loudness))
			.child(overline("TRACKS", cx))
			.children(tracks)
			.when(timelines > 1, |this| {
				let current = self.timeline_id();

				this.child(overline("TIMELINES OF THE PROJECT", cx)).children(
					self.project
						.iter()
						.flat_map(|project| &project.timelines)
						.enumerate()
						.map(|(index, (id, title))| {
							let id = id.clone();

							div()
								.id(("timeline", index))
								.named(title.clone())
								.cursor_pointer()
								.px_2()
								.py_1()
								.rounded(px(6.))
								.border_1()
								.border_color(if Some(&id) == current.as_ref() {
									p.accent
								} else {
									p.border
								})
								.child(title.clone())
								.on_click(cx.listener(move |editor, _, window, cx| {
									editor.open_timeline(id.clone(), window, cx)
								}))
						}),
				)
			})
			.into_any_element()
	}

	fn open_timeline(&mut self, id: String, window: &mut Window, cx: &mut Context<Self>) {
		if let Some(project) = &mut self.project {
			project.timeline = Some(id);
		}

		self.selected = None;
		self.playhead = 0;
		self.caption_styles.clear();
		self.reload(window, cx);
	}

	fn restore(&mut self, revision: i64, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("{}/revert", self.base());
		let base = self.project.as_ref().map_or(0, |project| project.revision);
		let body = json!({"revision": revision, "base_revision": base, "timeline_id": self.timeline_id()});

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>(&path, &body),
			|editor, result, window, cx| {
				if let Err(error) = result {
					notify_error(window, cx, &error);
				}

				editor.reload(window, cx);
			},
		);
	}

	fn history_panel(&self, cx: &mut Context<Self>) -> AnyElement {
		let p = palette(cx);
		let current = self.history.revision;

		v_flex()
			.id("history-panel")
			.size_full()
			.overflow_y_scroll()
			.p_3()
			.gap_2()
			.child(section_title("History"))
			.children(self.history.entries.iter().enumerate().map(|(index, entry)| {
				let revision = entry.revision;

				v_flex()
					.flex_shrink_0()
					.p_2()
					.gap_1()
					.rounded(px(6.))
					.border_1()
					.border_color(p.border)
					.bg(p.raised)
					.child(
						h_flex()
							.justify_between()
							.child(
								div()
									.font_semibold()
									.text_size(px(12.))
									.child(format!("Revision {revision}")),
							)
							.child(muted(actor_name(&entry.actor), cx)),
					)
					.child(muted(format!("{}: {}", entry.kind, entry.description), cx))
					.when(revision != current, |this| {
						this.child(
							Button::new(("restore", index))
								.xsmall()
								.ghost()
								.label("Go back to this")
								.on_click(
									cx.listener(move |editor, _, window, cx| editor.restore(revision, window, cx)),
								),
						)
					})
			}))
			.into_any_element()
	}
}

fn window_error(window: &mut Window, cx: &mut Context<Editor>, text: SharedString) {
	use gpui_kit::component::WindowExt;

	window.push_notification(
		gpui_kit::component::notification::Notification::error(text).title("Not done"),
		cx,
	);
}

/// `local:ui` is the person here; anything else is named as the server names it.
pub fn actor_name(actor: &str) -> String {
	match actor {
		"local:ui" => "You".to_owned(),
		other => other.to_owned(),
	}
}

fn describe_media(media: &Media) -> String {
	let size = match (media.width, media.height) {
		(Some(width), Some(height)) if width > 0 => format!("{width}×{height}"),
		_ => media.duration_seconds.map_or_else(|| media.kind.clone(), clock),
	};
	let state = match media.state.as_str() {
		"ready" => "Ready",
		other => other,
	};

	format!("{size} · {state}")
}

/// An id in the form of SDD-000 for a track that the same batch of commands then fills.
fn new_track_id(project: &str, revision: i64) -> String {
	use std::hash::{BuildHasher, RandomState};

	const ALPHABET: &[u8] = b"0123456789abcdefghjkmnpqrstvwxyz";
	let mut value = RandomState::new().hash_one((project, revision));
	let tail: String = (0..10)
		.map(|_| {
			let letter = ALPHABET.get((value % 32) as usize).copied().unwrap_or(b'0');
			value /= 32;
			char::from(letter)
		})
		.collect();

	format!("trk_{tail}")
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn makes_ids_the_server_accepts() {
		let id = new_track_id("prj", 3);

		assert!(id.starts_with("trk_"));
		assert_eq!(id.len(), 14);
		assert!(
			id.chars()
				.skip(4)
				.all(|c| c.is_ascii_alphanumeric() && !"ilou".contains(c))
		);
	}

	#[test]
	fn names_the_person_you() {
		assert_eq!(actor_name("local:ui"), "You");
		assert_eq!(actor_name("agent:claude"), "agent:claude");
	}

	#[test]
	fn describes_a_video_and_a_sound() {
		let video = Media {
			width: Some(1080),
			height: Some(1920),
			state: "ready".to_owned(),
			..Media::default()
		};
		let sound = Media {
			duration_seconds: Some(14.8),
			state: "processing".to_owned(),
			..Media::default()
		};

		assert_eq!(describe_media(&video), "1080×1920 · Ready");
		assert_eq!(describe_media(&sound), "00:14.800 · processing");
	}
}
