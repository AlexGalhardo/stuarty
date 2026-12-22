use super::*;

fn document() -> Document {
	serde_json::from_value(json!({
		"settings": {"width": 1080, "height": 1920, "fps": {"num": 30, "den": 1}},
		"tracks": {
			"trk_v": {"id": "trk_v", "kind": "visual", "name": "Video", "order": "9"},
			"trk_c": {"id": "trk_c", "kind": "visual", "name": "Captions", "order": "4"},
		},
		"items": {
			"a": {"id": "a", "type": "clip", "track": "trk_v", "start": 0, "duration": 120, "asset": "ast_1"},
			"b": {"id": "b", "type": "caption", "track": "trk_c", "start": 30, "duration": 30,
				"words": [{"text": "hi"}, {"text": "there"}]},
		},
		"assets": {"ast_1": {"name": "take.mp4"}},
	}))
	.unwrap_or_default()
}

#[test]
fn orders_tracks_and_labels_items() {
	let document = document();
	let tracks: Vec<&str> = document
		.ordered_tracks()
		.iter()
		.map(|track| track.name.as_str())
		.collect();

	assert_eq!(tracks, ["Captions", "Video"]);
	assert_eq!(document.length(), 120);
	assert_eq!(document.label(&document.items["a"]), "take.mp4");
	assert_eq!(document.label(&document.items["b"]), "hi there");
}

#[test]
fn finds_what_is_under_the_pointer() {
	let document = document();
	let second_row = RULER_HEIGHT + ROW_HEIGHT + 5.;

	assert_eq!(hit(&document, 10., 4., 1.), Hit::Ruler);
	assert_eq!(hit(&document, 60., second_row, 1.), Hit::Item("a".to_owned()));
	assert_eq!(
		hit(&document, 3., second_row, 1.),
		Hit::Edge("a".to_owned(), Edge::Start)
	);
	assert_eq!(
		hit(&document, 118., second_row, 1.),
		Hit::Edge("a".to_owned(), Edge::End)
	);
	assert_eq!(hit(&document, 200., second_row, 1.), Hit::Lane);
	assert_eq!(hit(&document, 45., RULER_HEIGHT + 5., 1.), Hit::Item("b".to_owned()));
	assert_eq!(hit(&document, 45., RULER_HEIGHT + ROW_HEIGHT * 5., 1.), Hit::Lane);
}

#[test]
fn snaps_either_edge_of_a_dragged_block() {
	assert_eq!(snap(98, &[0, 100], 4), Some(100));
	assert_eq!(snap(90, &[0, 100], 4), None);
	assert_eq!(snap_move(2, 30, &[0, 100], 4), 0);
	assert_eq!(snap_move(68, 30, &[0, 100], 4), 70);
	assert_eq!(snap_move(-20, 30, &[], 4), 0);
}

#[test]
fn splits_the_selected_item_or_the_one_on_top() {
	let document = document();

	assert_eq!(document.split_target(None, 45).map(|item| item.id.as_str()), Some("b"));
	assert_eq!(
		document.split_target(Some("a"), 45).map(|item| item.id.as_str()),
		Some("a")
	);
	assert_eq!(document.split_target(Some("b"), 90).map(|item| item.id.as_str()), None);
	assert_eq!(document.split_target(None, 0).map(|item| item.id.as_str()), None);
}

#[test]
fn turns_a_field_into_a_command() {
	let document = document();
	let clip = &document.items["a"];

	assert_eq!(
		field_op(&document, clip, Field::Start, "00:01.000"),
		Some(("item.move", json!({"item_id": "a", "start": "00:00:01.000"})))
	);
	assert_eq!(
		field_op(&document, clip, Field::Duration, "00:02.000"),
		Some(("item.trim", json!({"item_id": "a", "edge": "end", "to": "60f"})))
	);
	assert_eq!(
		field_op(&document, clip, Field::PositionX, "540 px"),
		Some(("item.set_transform", json!({"item_id": "a", "x": 540.0})))
	);
	assert_eq!(field_op(&document, clip, Field::PositionX, "left"), None);
	assert_eq!(field_op(&document, clip, Field::Start, " "), None);
	assert_eq!(
		field_op(&document, &document.items["b"], Field::Text, "new words").map(|(op, _)| op),
		Some("caption.set_words")
	);
}

#[test]
fn spaces_the_ruler_labels() {
	assert_eq!(ruler_step(100.), 1);
	assert_eq!(ruler_step(25.), 3);
	assert_eq!(ruler_step(1.), 120);
}
