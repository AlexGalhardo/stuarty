use super::model::{
	DeviceInfo, Recording, SourceInfo, SourceKind, SourcesResult, StartParams, build_prepared_start_payload,
	build_start_payload, capture_reason_message, default_microphone, format_bytes, format_clock, level_ratio,
	resolve_source,
};

#[test]
fn formats_clock_and_clamps_negative_values() {
	assert_eq!(format_clock(-500), "00:00:00");
	assert_eq!(format_clock(0), "00:00:00");
	assert_eq!(format_clock(65_000), "00:01:05");
	assert_eq!(format_clock(3_661_000), "01:01:01");
}

#[test]
fn formats_bytes_across_units() {
	assert_eq!(format_bytes(-10), "0 B");
	assert_eq!(format_bytes(512), "512 B");
	assert_eq!(format_bytes(2048), "2 KB");
	assert_eq!(format_bytes(5 * 1024 * 1024), "5.0 MB");
	assert_eq!(format_bytes(2 * 1024 * 1024 * 1024), "2.00 GB");
}

#[test]
fn clamps_peak_levels_to_unit_interval() {
	assert_eq!(level_ratio(-100), 0.0);
	assert_eq!(level_ratio(0), 0.0);
	assert!((level_ratio(500) - 0.5).abs() < f32::EPSILON);
	assert_eq!(level_ratio(1500), 1.0);
}

#[test]
fn builds_start_payload_for_standalone_and_project_takes() {
	let standalone = build_start_payload(&StartParams {
		project_id: None,
		kind: SourceKind::Display,
		source_id: "disp_1".to_owned(),
		source_name: "Display 1".to_owned(),
		fps: 60,
		microphone: Some("mic_1".to_owned()),
		system_audio: true,
		camera: None,
		events: true,
	});
	assert!(standalone.get("project_id").is_none());
	assert_eq!(standalone["source"]["kind"], "display");
	assert_eq!(standalone["source"]["id"], "disp_1");
	assert_eq!(standalone["fps"], 60);
	assert_eq!(standalone["microphone"], "mic_1");
	assert_eq!(standalone["system_audio"], true);
	assert!(standalone.get("camera").is_none());
	assert_eq!(standalone["events"], true);

	let prepared = build_prepared_start_payload("rec_0123456789");
	assert_eq!(prepared["recording_id"], "rec_0123456789");
	assert!(prepared.get("source").is_none());
}

#[test]
fn resolves_source_and_default_microphone() {
	let sources = SourcesResult {
		displays: vec![
			SourceInfo {
				id: "d1".to_owned(),
				name: "Primary".to_owned(),
				width: 2560,
				height: 1440,
			},
			SourceInfo {
				id: "d2".to_owned(),
				name: "Side".to_owned(),
				width: 1920,
				height: 1080,
			},
		],
		windows: vec![SourceInfo {
			id: "w1".to_owned(),
			name: "Editor".to_owned(),
			width: 1440,
			height: 900,
		}],
		microphones: vec![
			DeviceInfo {
				id: "m1".to_owned(),
				name: "USB Mic".to_owned(),
				default: false,
			},
			DeviceInfo {
				id: "m2".to_owned(),
				name: "Shure MV7".to_owned(),
				default: true,
			},
		],
		cameras: Vec::new(),
		system_audio: true,
	};

	assert_eq!(
		resolve_source(&sources, SourceKind::Display, "d2").map(|s| s.id.as_str()),
		Some("d2")
	);
	assert_eq!(
		resolve_source(&sources, SourceKind::Display, "missing").map(|s| s.id.as_str()),
		Some("d1")
	);
	assert_eq!(
		resolve_source(&sources, SourceKind::Window, "").map(|s| s.id.as_str()),
		Some("w1")
	);
	assert_eq!(default_microphone(&sources).as_deref(), Some("m2"));
}

#[test]
fn recording_state_predicates_and_reason_messages() {
	let mut rec = Recording {
		recording_id: "rec_1".to_owned(),
		state: "recording".to_owned(),
		..Recording::default()
	};
	assert!(rec.is_live());
	assert!(!rec.needs_review());

	rec.state = "ready".to_owned();
	rec.review = "pending".to_owned();
	assert!(!rec.is_live());
	assert!(rec.needs_review());

	rec.review = "confirmed".to_owned();
	assert!(rec.is_confirmed());
	assert!(capture_reason_message("helper_missing").contains("helper"));
}
