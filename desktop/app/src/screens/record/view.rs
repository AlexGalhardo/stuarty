//! Rendering for the Screen & Studio Recorder (design 05): left capture sources pane,
//! center stage preview + live controls + review/recent takes, right teleprompter pane.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::switch::Switch;
use gpui_kit::component::{Disableable, Icon, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, Context, Div, Stateful, Window, div, px, relative};

use super::model::{
	COUNTDOWN_OPTIONS, FPS_OPTIONS, MarkKind, Recording, SourceInfo, SourceKind, capture_reason_message, format_bytes,
	format_clock, level_ratio, resolve_source,
};
use super::{RecordScreen, TELEPROMPTER_SPEEDS};
use crate::app::navigate;
use crate::load::Load;
use crate::route::Route;
use crate::screens::approvals::common::{column, confirm, segmented};
use crate::screens::writing::teleprompter;
use crate::theme::{MONO, palette};
use crate::ui::{Tone, badge, card, empty, failure, loading, mono, muted, overline, row};

const LEFT_WIDTH: f32 = 282.;
const RIGHT_WIDTH: f32 = 274.;

impl RecordScreen {
	pub(super) fn render_screen(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		h_flex()
			.id("record-screen")
			.size_full()
			.overflow_hidden()
			.child(self.left_pane(cx))
			.child(self.center_pane(cx))
			.child(self.right_pane(cx))
	}

	fn left_pane(&self, cx: &mut Context<Self>) -> Stateful<Div> {
		let p = palette(cx);
		let live = self.active_recording().is_some_and(Recording::is_live);
		let kind_idx = usize::from(self.kind == SourceKind::Window);
		let fps_idx = FPS_OPTIONS.iter().position(|&f| f == self.fps).unwrap_or(1);
		let kind_view = cx.entity().downgrade();
		let fps_view = cx.entity().downgrade();

		let (sources_ready, current_source) = match &self.sources {
			Load::Ready(sources) => (Some(sources), resolve_source(sources, self.kind, &self.source_id)),
			_ => (None, None),
		};

		let source_label = current_source
			.map(format_source_label)
			.unwrap_or_else(|| "No source available".to_owned());

		let mic_label = self.microphone_label(sources_ready);
		let cam_label = self.camera_label(sources_ready);
		let system_audio_supported = sources_ready.is_some_and(|s| s.system_audio);

		let (mic_level, sys_level) = self
			.active_recording()
			.and_then(|r| r.levels.as_ref())
			.map(|l| (l.microphone, l.system))
			.unwrap_or((0, 0));

		let capture_available = self.capture_available();
		let capture_reason = self.capture_reason();

		let mut col = column("record-left-pane")
			.w(px(LEFT_WIDTH))
			.flex_shrink_0()
			.bg(p.surface)
			.p(px(14.))
			.gap_3()
			.border_r_1()
			.border_color(p.border)
			.child(
				h_flex()
					.justify_between()
					.items_center()
					.child(div().text_size(px(14.5)).font_semibold().child("Capture Sources"))
					.child(
						Button::new("refresh-sources")
							.tooltip("Refresh the sources")
							.ghost()
							.small()
							.icon(IconName::Undo2)
							.disabled(self.busy || live)
							.on_click(cx.listener(|screen, _, window, cx| screen.reload(window, cx))),
					),
			)
			.child(segmented(
				"source-kind",
				["Display", "Window"],
				kind_idx,
				move |idx, _, cx| {
					let next = if idx == 0 {
						SourceKind::Display
					} else {
						SourceKind::Window
					};
					let _ = kind_view.update(cx, |screen, cx| screen.select_kind(next, cx));
				},
				cx,
			));

		// Primary source dropdown
		let sources_list: Vec<SourceInfo> = sources_ready
			.map(|s| match self.kind {
				SourceKind::Display => s.displays.clone(),
				SourceKind::Window => s.windows.clone(),
			})
			.unwrap_or_default();

		col = col.child(
			v_flex()
				.gap_1()
				.child(muted(
					if self.kind == SourceKind::Display {
						"Primary display"
					} else {
						"Application window"
					},
					cx,
				))
				.child(self.source_dropdown("source-picker", source_label, sources_list, live, cx)),
		);

		// Frame rate
		col = col.child(
			h_flex()
				.justify_between()
				.items_center()
				.child(muted("Frame rate", cx))
				.child(segmented(
					"fps-picker",
					["24", "30", "60"],
					fps_idx,
					move |idx, _, cx| {
						if let Some(&fps) = FPS_OPTIONS.get(idx) {
							let _ = fps_view.update(cx, |screen, cx| {
								screen.fps = fps;
								cx.notify();
							});
						}
					},
					cx,
				)),
		);

		// Divider + Audio & Camera inputs
		col = col
			.child(div().h(px(1.)).bg(p.border))
			.child(overline("AUDIO & CAMERA", cx))
			.child(
				v_flex()
					.gap_1()
					.child(muted("Microphone", cx))
					.child(self.device_dropdown(
						"mic-picker",
						mic_label,
						sources_ready.map(|s| s.microphones.clone()).unwrap_or_default(),
						true,
						live,
						cx,
					)),
			)
			.child(
				v_flex()
					.gap_1()
					.child(muted("Camera PiP", cx))
					.child(self.device_dropdown(
						"cam-picker",
						cam_label,
						sources_ready.map(|s| s.cameras.clone()).unwrap_or_default(),
						false,
						live,
						cx,
					)),
			)
			.child(
				h_flex()
					.justify_between()
					.items_center()
					.child(muted("System audio", cx))
					.child(
						Switch::new("system-audio-toggle")
							.accessibility_label("System audio")
							.checked(self.system_audio && system_audio_supported)
							.disabled(!system_audio_supported || live)
							.on_click(cx.listener(|screen, checked: &bool, _, cx| {
								screen.system_audio = *checked;
								cx.notify();
							})),
					),
			)
			.child(
				h_flex()
					.justify_between()
					.items_center()
					.child(muted("Pointer clicks (never keys)", cx))
					.child(
						Switch::new("pointer-events-toggle")
							.accessibility_label("Record pointer events")
							.checked(self.record_events)
							.disabled(live)
							.on_click(cx.listener(|screen, checked: &bool, _, cx| {
								screen.record_events = *checked;
								cx.notify();
							})),
					),
			);

		// Audio meters
		col = col
			.child(meter_bar("Mic Input", mic_level, p.success, cx))
			.child(meter_bar("System Loopback", sys_level, p.accent, cx));

		// Native capture status card
		let (tone, heading) = if capture_available {
			(Tone::Success, "Native Capture Ready")
		} else {
			(Tone::Warning, "Capture Helper Unavailable")
		};
		let (fg, bg) = tone.colors(&p);

		col.child(
			v_flex()
				.bg(bg)
				.border_1()
				.border_color(fg.opacity(0.45))
				.rounded(px(8.))
				.p(px(11.))
				.gap_1()
				.child(
					h_flex()
						.gap_2()
						.items_center()
						.child(Icon::new(IconName::Check).size(px(14.)).text_color(fg))
						.child(div().text_size(px(12.)).font_semibold().text_color(fg).child(heading)),
				)
				.child(muted(capture_reason_message(capture_reason), cx)),
		)
	}

	fn center_pane(&self, cx: &mut Context<Self>) -> Stateful<Div> {
		let p = palette(cx);
		let active = self.active_recording();
		let is_live = active.is_some_and(Recording::is_live);
		let countdown_idx = usize::from(self.countdown_secs > 0);
		let clock_ms = active.map_or(0, |r| r.duration_ms);
		let cd_view = cx.entity().downgrade();

		let project_label = self
			.project_id
			.as_deref()
			.and_then(|id| self.projects.iter().find(|pr| pr.id == id))
			.map(|pr| format!("Attach: {}", pr.name))
			.unwrap_or_else(|| "Standalone session".to_owned());

		let mut center = v_flex()
			.id("record-center")
			.flex_1()
			.min_w_0()
			.h_full()
			.overflow_y_scroll()
			.p(px(20.))
			.gap(px(14.))
			.child(
				h_flex()
					.justify_between()
					.items_center()
					.gap_3()
					.child(
						v_flex()
							.gap_1()
							.min_w_0()
							.child(div().text_size(px(20.)).font_bold().child("Screen & Studio Recorder"))
							.child(muted(
								"Only you can start a capture — agents may prepare the scene, never press record.",
								cx,
							)),
					)
					.child(self.project_dropdown("dest-project", project_label, is_live, cx)),
			);

		if let Load::Failed(err) = &self.sources {
			center = center.child(failure(
				err,
				cx.listener(|screen, _, window, cx| screen.reload(window, cx)),
				cx,
			));
		}

		// Main Stage Card
		center = center.child(self.stage_card(active, cx));

		// Transport bar
		let can_start = self.capture_available()
			&& !self.busy
			&& !is_live
			&& self.countdown_remaining.is_none()
			&& matches!(&self.sources, Load::Ready(s) if resolve_source(s, self.kind, &self.source_id).is_some());

		let transport_action: AnyElement = if let Some(rem) = self.countdown_remaining {
			h_flex()
				.gap_2()
				.items_center()
				.child(badge(Tone::Warning, format!("Starting in {rem}s…"), cx))
				.child(
					Button::new("cancel-countdown")
						.outline()
						.small()
						.label("Cancel")
						.on_click(cx.listener(|screen, _, _, cx| screen.cancel_countdown(cx))),
				)
				.into_any_element()
		} else if let Some(rec) = active.filter(|r| r.is_live()) {
			let rec_id = rec.recording_id.clone();
			let stop_id = rec_id.clone();
			let paused = rec.is_paused();
			h_flex()
				.gap_2()
				.items_center()
				.child(
					Button::new("pause-resume-rec")
						.outline()
						.small()
						.icon(if paused { IconName::Play } else { IconName::Pause })
						.label(if paused { "Resume" } else { "Pause" })
						.disabled(self.busy)
						.on_click(cx.listener(move |screen, _, window, cx| {
							if paused {
								screen.resume_recording(&rec_id, window, cx);
							} else {
								screen.pause_recording(&rec_id, window, cx);
							}
						})),
				)
				.child(
					Button::new("stop-rec")
						.danger()
						.small()
						.icon(IconName::Square)
						.label("Stop & Keep")
						.disabled(self.busy)
						.on_click(cx.listener(move |screen, _, window, cx| {
							screen.stop_recording(&stop_id, window, cx);
						})),
				)
				.into_any_element()
		} else {
			Button::new("start-rec")
				.danger()
				.small()
				.icon(IconName::Circle)
				.label("Start Recording")
				.disabled(!can_start)
				.on_click(cx.listener(|screen, _, window, cx| screen.trigger_start(window, cx)))
				.into_any_element()
		};

		center = center.child(
			card(cx).p(px(12.)).child(
				h_flex()
					.justify_between()
					.items_center()
					.gap_3()
					.child(
						h_flex()
							.gap_2()
							.items_center()
							.child(muted("Countdown", cx))
							.child(segmented(
								"countdown-picker",
								["Off", "3s"],
								countdown_idx,
								move |idx, _, cx| {
									if let Some(&secs) = COUNTDOWN_OPTIONS.get(idx) {
										let _ = cd_view.update(cx, |screen, cx| {
											screen.countdown_secs = secs;
											cx.notify();
										});
									}
								},
								cx,
							)),
					)
					.child(
						h_flex()
							.gap_3()
							.items_center()
							.child(
								div()
									.font_family(MONO)
									.text_size(px(16.))
									.font_bold()
									.text_color(if is_live { p.danger } else { p.text })
									.child(format_clock(clock_ms)),
							)
							.child(transport_action),
					),
			),
		);

		// Prepared plans + recent recordings
		center = center.child(self.recordings_section(cx));
		center
	}

	fn stage_card(&self, active: Option<&Recording>, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);

		if let Some(rec) = active.filter(|r| r.is_live()) {
			return self.live_stage_card(rec, cx);
		}

		if let Some(rec) = active.filter(|r| r.needs_review() || r.is_confirmed()) {
			return self.review_stage_card(rec, cx);
		}

		// Standby preview card matching design 05
		let selected = self
			.sources
			.ready()
			.and_then(|s| resolve_source(s, self.kind, &self.source_id));

		let standby_line = selected
			.map(|s| format!("STANDBY · {}×{} · {} FPS", s.width, s.height, self.fps))
			.unwrap_or_else(|| format!("STANDBY · {} FPS", self.fps));

		let title = selected
			.map(|s| s.name.clone())
			.unwrap_or_else(|| "Select a display or window to capture".to_owned());

		let mut tracks = Vec::new();
		tracks.push(self.kind.label().to_owned());
		if self.microphone.is_some() {
			tracks.push("Microphone".to_owned());
		}
		if self.system_audio {
			tracks.push("System audio".to_owned());
		}
		if self.camera.is_some() {
			tracks.push("Camera PiP".to_owned());
		}
		if self.record_events {
			tracks.push("Clicks".to_owned());
		}

		v_flex()
			.bg(p.sunken)
			.border_1()
			.border_color(p.border)
			.rounded(px(12.))
			.p(px(24.))
			.min_h(px(290.))
			.justify_between()
			.gap_4()
			.child(
				h_flex()
					.justify_between()
					.items_center()
					.child(badge(Tone::Neutral, standby_line, cx))
					.child(badge(Tone::Accent, tracks.join(" · "), cx)),
			)
			.child(
				v_flex()
					.items_center()
					.justify_center()
					.gap_3()
					.py(px(24.))
					.child(
						div()
							.flex()
							.items_center()
							.justify_center()
							.size(px(56.))
							.rounded_full()
							.bg(p.accent_soft)
							.border_1()
							.border_color(p.accent_text.opacity(0.45))
							.child(Icon::new(IconName::Video).size(px(26.)).text_color(p.accent_text)),
					)
					.child(div().text_size(px(16.)).font_semibold().child(title))
					.child(muted(
						"Captured natively through Stuarty's local helper. Files stay in your workspace.",
						cx,
					)),
			)
			.child(
				h_flex()
					.justify_between()
					.items_center()
					.child(muted("Encoder: Hardware H.264 / LGPL FFmpeg", cx))
					.child(badge(
						if self.capture_available() {
							Tone::Success
						} else {
							Tone::Warning
						},
						if self.capture_available() {
							"Ready to record"
						} else {
							"Helper missing"
						},
						cx,
					)),
			)
	}

	fn live_stage_card(&self, rec: &Recording, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let paused = rec.is_paused();
		let rec_id = rec.recording_id.clone();
		let cancel_id = rec_id.clone();
		let at_ms = rec.duration_ms;

		let mark_btn = |kind: MarkKind| {
			let id = rec_id.clone();
			Button::new(format!("mark-{}", kind.as_str()))
				.outline()
				.small()
				.label(kind.label())
				.disabled(self.busy)
				.on_click(cx.listener(move |screen, _, window, cx| {
					screen.add_mark(&id, kind, at_ms, window, cx);
				}))
		};

		let free_label = rec
			.limits
			.as_ref()
			.and_then(|l| l.free_bytes)
			.map(|b| format!("Free disk: {}", format_bytes(b)))
			.unwrap_or_default();

		v_flex()
			.bg(p.sunken)
			.border_1()
			.border_color(if paused { p.warning } else { p.danger })
			.rounded(px(12.))
			.p(px(20.))
			.min_h(px(290.))
			.justify_between()
			.gap_4()
			.child(
				h_flex()
					.justify_between()
					.items_center()
					.child(badge(
						if paused { Tone::Warning } else { Tone::Danger },
						if paused { "PAUSED" } else { "RECORDING LIVE" },
						cx,
					))
					.child(mono(format!(
						"{}×{} · {} fps · {} frames ({} dropped)",
						rec.width, rec.height, rec.fps, rec.frames, rec.dropped
					))),
			)
			.child(
				v_flex()
					.items_center()
					.gap_2()
					.py(px(16.))
					.child(
						div()
							.font_family(MONO)
							.text_size(px(36.))
							.font_bold()
							.child(format_clock(rec.duration_ms)),
					)
					.child(muted(
						format!(
							"{} · {} written{}",
							rec.display_source(),
							format_bytes(rec.bytes),
							if free_label.is_empty() {
								String::new()
							} else {
								format!(" · {free_label}")
							}
						),
						cx,
					)),
			)
			.child(
				h_flex()
					.justify_between()
					.items_center()
					.gap_2()
					.child(
						h_flex()
							.gap_2()
							.items_center()
							.child(muted("Mark moment:", cx))
							.child(mark_btn(MarkKind::Good))
							.child(mark_btn(MarkKind::Bad))
							.child(mark_btn(MarkKind::Mistake))
							.child(badge(Tone::Neutral, format!("{} marks", rec.marks.len()), cx)),
					)
					.child(
						Button::new("discard-live-rec")
							.ghost()
							.small()
							.label("Discard take")
							.disabled(self.busy)
							.on_click(cx.listener(move |_, _, window, cx| {
								let id = cancel_id.clone();
								confirm(
									window,
									cx,
									"Discard this recording?",
									"Stops capture and deletes what was recorded so far.",
									"Discard",
									move |screen: &mut RecordScreen, window, cx| {
										screen.cancel_recording(&id, window, cx);
									},
								);
							})),
					),
			)
	}

	fn review_stage_card(&self, rec: &Recording, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let id = rec.recording_id.clone();
		let confirm_id = id.clone();
		let dismiss_id = id.clone();
		let place_id = id.clone();
		let timeline_id = rec.timeline_id.clone();
		let confirmed = rec.is_confirmed();

		card(cx)
			.border_color(if confirmed { p.success } else { p.warning })
			.p(px(18.))
			.gap_3()
			.child(
				h_flex()
					.justify_between()
					.items_center()
					.child(
						h_flex()
							.gap_2()
							.items_center()
							.child(badge(
								if confirmed { Tone::Success } else { Tone::Warning },
								if confirmed {
									"Confirmed in project"
								} else {
									"Review take before agents see it"
								},
								cx,
							))
							.child(mono(format_clock(rec.duration_ms))),
					)
					.child(
						Button::new("new-take")
							.ghost()
							.small()
							.label("New take")
							.on_click(cx.listener(|screen, _, _, cx| {
								screen.selected_id = None;
								cx.notify();
							})),
					),
			)
			.child(div().text_size(px(16.)).font_semibold().child(rec.display_source()))
			.child(muted(
				format!(
					"{}×{} · {} fps · {} · {} track(s) · {} mark(s)",
					rec.width,
					rec.height,
					rec.fps,
					format_bytes(rec.bytes),
					rec.tracks.len().max(1),
					rec.marks.len()
				),
				cx,
			))
			.child(
				h_flex()
					.gap_2()
					.flex_wrap()
					.when(!confirmed, |bar| {
						bar.child(
							Button::new("confirm-take")
								.primary()
								.small()
								.icon(IconName::Check)
								.label("Confirm & Add to Project")
								.disabled(self.busy)
								.on_click(cx.listener(move |screen, _, window, cx| {
									screen.confirm_recording(&confirm_id, window, cx);
								})),
						)
						.child(
							Button::new("dismiss-take")
								.outline()
								.small()
								.label("Not now")
								.disabled(self.busy)
								.on_click(cx.listener(move |screen, _, window, cx| {
									screen.dismiss_recording(&dismiss_id, window, cx);
								})),
						)
					})
					.when(confirmed, |bar| {
						bar.child(
							Button::new("place-take")
								.primary()
								.small()
								.icon(IconName::Film)
								.label("Place on Timeline")
								.disabled(self.busy)
								.on_click(cx.listener(move |screen, _, window, cx| {
									screen.place_recording(&place_id, window, cx);
								})),
						)
						.when(!timeline_id.is_empty(), |bar| {
							let tl = timeline_id.clone();
							bar.child(
								Button::new("open-timeline")
									.outline()
									.small()
									.label("Open Video Editor")
									.on_click(move |_, window, cx| {
										navigate(Route::Video(Some(tl.clone())), window, cx);
									}),
							)
						})
					}),
			)
	}

	fn recordings_section(&self, cx: &mut Context<Self>) -> Div {
		let mut box_ = card(cx).gap_2();

		box_ = box_.child(
			h_flex()
				.justify_between()
				.items_center()
				.child(
					div()
						.text_size(px(14.))
						.font_semibold()
						.child("Prepared & Recent Takes"),
				)
				.child(badge(
					Tone::Neutral,
					format!("{} total", self.recordings.ready().map_or(0, |r| r.recordings.len())),
					cx,
				)),
		);

		match &self.recordings {
			Load::Loading => box_.child(loading(cx)),
			Load::Failed(err) => box_.child(failure(
				err,
				cx.listener(|screen, _, window, cx| screen.reload(window, cx)),
				cx,
			)),
			Load::Ready(list) if list.recordings.is_empty() => box_.child(empty(
				IconName::Video,
				"No recordings yet",
				"Pick a display or window on the left and press Start Recording.",
				cx,
			)),
			Load::Ready(list) => {
				for rec in list.recordings.iter().take(6) {
					let rec_id = rec.recording_id.clone();
					let start_id = rec_id.clone();
					let select_id = rec_id.clone();
					let tone = if rec.is_live() {
						Tone::Danger
					} else if rec.is_prepared() {
						Tone::Agent
					} else if rec.needs_review() {
						Tone::Warning
					} else if rec.is_confirmed() {
						Tone::Success
					} else {
						Tone::Neutral
					};
					let status_text = if rec.is_prepared() {
						"Prepared".to_owned()
					} else if rec.needs_review() {
						"Needs review".to_owned()
					} else {
						rec.state.clone()
					};

					let mut item = row(cx).justify_between().items_center().child(
						v_flex()
							.gap_1()
							.min_w_0()
							.child(
								h_flex()
									.gap_2()
									.items_center()
									.child(div().text_size(px(12.5)).font_semibold().child(rec.display_source()))
									.child(badge(tone, status_text, cx)),
							)
							.child(muted(
								format!(
									"{} · {} · {} fps",
									format_clock(rec.duration_ms),
									format_bytes(rec.bytes),
									rec.fps
								),
								cx,
							)),
					);

					if rec.is_prepared() {
						item = item.child(
							Button::new(format!("start-prep-{rec_id}"))
								.primary()
								.small()
								.icon(IconName::Play)
								.label("Start take")
								.disabled(self.busy || !self.capture_available())
								.on_click(cx.listener(move |screen, _, window, cx| {
									screen.start_prepared(&start_id, window, cx);
								})),
						);
					} else {
						item = item.child(
							Button::new(format!("open-rec-{rec_id}"))
								.outline()
								.small()
								.label("Inspect")
								.on_click(cx.listener(move |screen, _, _, cx| {
									screen.selected_id = Some(select_id.clone());
									cx.notify();
								})),
						);
					}

					box_ = box_.child(item);
				}
				box_
			}
		}
	}

	fn right_pane(&self, cx: &mut Context<Self>) -> Stateful<Div> {
		let p = palette(cx);
		let script_title = self
			.selected_script_id
			.as_deref()
			.and_then(|id| self.scripts.iter().find(|s| s.id == id))
			.map(|s| format!("Script: {}", s.title))
			.unwrap_or_else(|| "Script: Select a script…".to_owned());

		let body_text = if self.script_body.trim().is_empty() {
			"Choose a project script above or write one in the Writing studio to read aloud while recording."
		} else {
			self.script_body.as_str()
		};
		let popout_body = self.script_body.clone();

		column("record-right-pane")
			.w(px(RIGHT_WIDTH))
			.flex_shrink_0()
			.bg(p.surface)
			.p(px(14.))
			.gap_3()
			.border_l_1()
			.border_color(p.border)
			.child(
				h_flex()
					.justify_between()
					.items_center()
					.child(div().text_size(px(14.)).font_semibold().child("Teleprompter"))
					.child(badge(
						if self.prompter_playing {
							Tone::Agent
						} else {
							Tone::Neutral
						},
						if self.prompter_playing { "Scrolling" } else { "Ready" },
						cx,
					)),
			)
			.child(self.script_dropdown("script-picker", script_title, cx))
			.child(
				v_flex()
					.id("record-prompter-viewport")
					.flex_1()
					.min_h(px(240.))
					.overflow_y_scroll()
					.track_scroll(&self.prompter_scroll)
					.bg(p.sunken)
					.border_1()
					.border_color(p.border)
					.rounded(px(8.))
					.p(px(14.))
					.child(
						div()
							.pb(px(180.))
							.text_size(px(16.))
							.line_height(px(26.))
							.text_color(if self.script_body.trim().is_empty() {
								p.muted
							} else {
								p.text
							})
							.child(body_text.to_owned()),
					),
			)
			.child(
				h_flex()
					.justify_between()
					.items_center()
					.child(
						h_flex()
							.gap_1()
							.items_center()
							.child(
								Button::new("prompter-slower")
									.tooltip("Slower")
									.outline()
									.small()
									.icon(IconName::Minus)
									.on_click(cx.listener(|screen, _, _, cx| {
										screen.prompter_speed = screen.prompter_speed.saturating_sub(1);
										cx.notify();
									})),
							)
							.child(
								Button::new("prompter-faster")
									.tooltip("Faster")
									.outline()
									.small()
									.icon(IconName::Plus)
									.on_click(cx.listener(|screen, _, _, cx| {
										screen.prompter_speed =
											(screen.prompter_speed + 1).min(TELEPROMPTER_SPEEDS.len() - 1);
										cx.notify();
									})),
							)
							.child(muted(
								format!("Speed {}/{}", self.prompter_speed + 1, TELEPROMPTER_SPEEDS.len()),
								cx,
							)),
					)
					.child(
						Button::new("prompter-play")
							.primary()
							.small()
							.icon(if self.prompter_playing {
								IconName::Pause
							} else {
								IconName::Play
							})
							.label(if self.prompter_playing { "Pause" } else { "Scroll" })
							.disabled(self.script_body.trim().is_empty())
							.on_click(cx.listener(|screen, _, _, cx| screen.toggle_prompter(cx))),
					),
			)
			.child(
				Button::new("prompter-popout")
					.outline()
					.small()
					.w_full()
					.label("Pop out teleprompter")
					.disabled(self.script_body.trim().is_empty())
					.on_click(move |_, window, cx| teleprompter::open(&popout_body, window, cx)),
			)
	}

	fn source_dropdown(
		&self,
		id: &'static str,
		label: String,
		items: Vec<SourceInfo>,
		disabled: bool,
		cx: &mut Context<Self>,
	) -> impl IntoElement + use<> {
		let view = cx.entity().downgrade();
		let selected = self.source_id.clone();

		Button::new(id)
			.outline()
			.small()
			.w_full()
			.label(label)
			.disabled(disabled || items.is_empty())
			.dropdown_menu(move |mut menu, _, _| {
				for src in &items {
					let src_id = src.id.clone();
					let is_sel = src_id == selected;
					let view = view.clone();
					menu = menu.item(PopupMenuItem::new(format_source_label(src)).checked(is_sel).on_click(
						move |_, _, cx| {
							let _ = view.update(cx, |screen, cx| {
								screen.source_id = src_id.clone();
								cx.notify();
							});
						},
					));
				}
				menu
			})
	}

	fn device_dropdown(
		&self,
		id: &'static str,
		label: String,
		items: Vec<super::model::DeviceInfo>,
		is_mic: bool,
		disabled: bool,
		cx: &mut Context<Self>,
	) -> impl IntoElement + use<> {
		let view = cx.entity().downgrade();
		let selected = if is_mic {
			self.microphone.clone()
		} else {
			self.camera.clone()
		};

		Button::new(id)
			.outline()
			.small()
			.w_full()
			.label(label)
			.disabled(disabled)
			.dropdown_menu(move |mut menu, _, _| {
				let view_none = view.clone();
				menu = menu.item(
					PopupMenuItem::new("None")
						.checked(selected.is_none())
						.on_click(move |_, _, cx| {
							let _ = view_none.update(cx, |screen, cx| {
								if is_mic {
									screen.microphone = None;
								} else {
									screen.camera = None;
								}
								cx.notify();
							});
						}),
				);

				for dev in &items {
					let dev_id = dev.id.clone();
					let is_sel = selected.as_deref() == Some(dev_id.as_str());
					let view = view.clone();
					menu = menu.item(
						PopupMenuItem::new(dev.name.clone())
							.checked(is_sel)
							.on_click(move |_, _, cx| {
								let _ = view.update(cx, |screen, cx| {
									if is_mic {
										screen.microphone = Some(dev_id.clone());
									} else {
										screen.camera = Some(dev_id.clone());
									}
									cx.notify();
								});
							}),
					);
				}
				menu
			})
	}

	fn project_dropdown(
		&self,
		id: &'static str,
		label: String,
		disabled: bool,
		cx: &mut Context<Self>,
	) -> impl IntoElement + use<> {
		let view = cx.entity().downgrade();
		let projects = self.projects.clone();
		let selected = self.project_id.clone();

		Button::new(id)
			.outline()
			.small()
			.label(label)
			.disabled(disabled)
			.dropdown_menu(move |mut menu, _, _| {
				let view_none = view.clone();
				menu = menu.item(
					PopupMenuItem::new("Standalone session")
						.checked(selected.is_none())
						.on_click(move |_, _, cx| {
							let _ = view_none.update(cx, |screen, cx| {
								screen.project_id = None;
								cx.notify();
							});
						}),
				);

				for pr in &projects {
					let pid = pr.id.clone();
					let is_sel = selected.as_deref() == Some(pid.as_str());
					let view = view.clone();
					menu = menu.item(
						PopupMenuItem::new(pr.name.clone())
							.checked(is_sel)
							.on_click(move |_, _, cx| {
								let _ = view.update(cx, |screen, cx| {
									screen.project_id = Some(pid.clone());
									cx.notify();
								});
							}),
					);
				}
				menu
			})
	}

	fn script_dropdown(&self, id: &'static str, label: String, cx: &mut Context<Self>) -> impl IntoElement + use<> {
		let view = cx.entity().downgrade();
		let scripts = self.scripts.clone();
		let selected = self.selected_script_id.clone();

		Button::new(id)
			.outline()
			.small()
			.w_full()
			.label(label)
			.disabled(scripts.is_empty())
			.dropdown_menu(move |mut menu, _, _| {
				for s in &scripts {
					let sid = s.id.clone();
					let is_sel = selected.as_deref() == Some(sid.as_str());
					let view = view.clone();
					menu = menu.item(PopupMenuItem::new(s.title.clone()).checked(is_sel).on_click(
						move |_, window, cx| {
							let _ = view.update(cx, |screen, cx| {
								screen.load_script(sid.clone(), window, cx);
							});
						},
					));
				}
				menu
			})
	}
}

fn format_source_label(src: &SourceInfo) -> String {
	if src.width > 0 && src.height > 0 {
		format!("{} ({}×{})", src.name, src.width, src.height)
	} else {
		src.name.clone()
	}
}

fn meter_bar(label: &str, level: i32, color: gpui_kit::Hsla, cx: &gpui_kit::App) -> Div {
	let p = palette(cx);
	let pct = level_ratio(level);
	let db_label = if level <= 0 {
		"-∞ dB".to_owned()
	} else {
		format!("{}%", (pct * 100.0).round() as i32)
	};

	v_flex()
		.gap_1()
		.child(
			h_flex()
				.justify_between()
				.child(muted(label.to_owned(), cx))
				.child(mono(db_label)),
		)
		.child(
			div()
				.h(px(7.))
				.w_full()
				.rounded_full()
				.bg(p.sunken)
				.border_1()
				.border_color(p.border)
				.overflow_hidden()
				.child(div().h_full().w(relative(pct)).bg(color).rounded_full()),
		)
}
