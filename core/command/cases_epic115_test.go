package command

import (
	"encoding/json"
	"fmt"

	"github.com/AlexGalhardo/stuarty/core/timeline"
	"github.com/AlexGalhardo/stuarty/core/videoanalysis"
)

// Golden cases of the commands of epic 115 (SDD-002 C.98 to C.104) and of the transition kinds it adds (C.18).

// resolvedOf is the `resolved` member of an operation: the analysis the service would supply.
func resolvedOf(a videoanalysis.Artifact) string {
	b, err := json.Marshal(map[string]any{"track": a})
	if err != nil {
		panic(err)
	}

	return `"resolved": ` + string(b)
}

func artifact(analysis string) videoanalysis.Artifact {
	return videoanalysis.Artifact{
		Version: videoanalysis.Version, Analysis: analysis, Provider: videoanalysis.Provider,
		Source: videoanalysis.Source{Width: 1080, Height: 1920}, EndMS: 3000, Rate: timeline.Rational{Num: 10, Den: 1},
	}
}

// shakyCamera is a slow pan of 30 units a sample with a jitter of +-amp units, on 31 samples (3 seconds).
func shakyCamera(amp int) videoanalysis.Artifact {
	a := artifact(videoanalysis.AnalysisStabilize)
	jitter := []int{0, 1, -1, 1, 0, -1, 1, -1}

	for i := range 31 {
		a.Camera = append(a.Camera, videoanalysis.CameraSample{
			TMS: i * 100, DX: i*30 + jitter[i%len(jitter)]*amp, DY: jitter[(i+3)%len(jitter)] * amp / 2,
		})
	}

	return a
}

// movingBox is a box that crosses the frame from a quarter to three quarters of its width in 3 seconds.
func movingBox() videoanalysis.Artifact {
	a := artifact(videoanalysis.AnalysisTrack)
	a.Box = &videoanalysis.Box{X: 2000, Y: 4000, Width: 1000, Height: 1000}

	for i := range 31 {
		a.Path = append(
			a.Path,
			videoanalysis.PathSample{TMS: i * 100, X: 2500 + i*50, Y: 5000, Scale: 1000 + i*20, Score: 950},
		)
	}

	return a
}

func levelsOf(r, g, b videoanalysis.Levels) videoanalysis.Artifact {
	a := artifact(videoanalysis.AnalysisColor)
	a.Levels = &videoanalysis.ColorLevels{Samples: 1000, R: r, G: g, B: b}

	return a
}

func init() {
	speedRampCases()
	stabilizationCases()
	attachCases()
	audioOffsetCases()
	colorWheelCases()
	autoColorCases()
	snapToBeatsCases()
	creatorTransitionCases()
}

func speedRampCases() {
	sr := func(name, args string, b func() *B) {
		gc("clip.set_speed_ramp", name, b, op("clip.set_speed_ramp", args))
	}
	cl := func(mods ...func(*timeline.Item)) func() *B {
		return func() *B { return base().clip(itemA, vidTr, 0, 150, 0, mods...) }
	}
	arg := func(preset string) string { return fmt.Sprintf(`{"item_id": %q, "preset": %q}`, itemA, preset) }

	for _, p := range timeline.SpeedRampPresets {
		if p.Name != "flash_out" {
			sr("ok_"+p.Name, arg(p.Name), cl())
		}
	}

	sr("ok_flash_out_ripple_track", fmt.Sprintf(`{"item_id": %q, "preset": "flash_out", "ripple": "track"}`, itemA),
		func() *B { return base().clip(itemA, vidTr, 0, 150, 0).clip(itemB, vidTr, 150, 60, 0) })
	sr("ok_replaces_constant_speed", arg("hero"),
		cl(func(it *timeline.Item) { it.Speed, it.Duration = timeline.Rational{Num: 2, Den: 1}, 75 }))
	points := func(pts string) string { return fmt.Sprintf(`{"item_id": %q, "points": [%s]}`, itemA, pts) }
	sr("ok_custom_points_with_easing", points(`{"pos_permille": 0, "speed_pct": 100, "easing": "ease_in"}, `+
		`{"pos_permille": 400, "speed_pct": 1600, "easing": "ease_out"}, `+
		`{"pos_permille": 700, "speed_pct": 25, "easing": "ease_in_out"}, {"pos_permille": 1000, "speed_pct": 100}`), cl())
	sr("ok_custom_points_linear_16x", points(`{"pos_permille": 0, "speed_pct": 1600, "easing": "linear"}, `+
		`{"pos_permille": 1000, "speed_pct": 1600}`), cl())
	sr("err_validation_preset_and_points", fmt.Sprintf(
		`{"item_id": %q, "preset": "hero", "points": [{"pos_permille": 0, "speed_pct": 100}, `+
			`{"pos_permille": 1000, "speed_pct": 100}]}`, itemA), cl())
	sr("err_validation_neither", fmt.Sprintf(`{"item_id": %q}`, itemA), cl())
	sr("err_validation_point_out_of_range", points(`{"pos_permille": 0, "speed_pct": 24}, `+
		`{"pos_permille": 1000, "speed_pct": 100}`), cl())
	sr("err_validation_points_not_increasing", points(`{"pos_permille": 0, "speed_pct": 100}, `+
		`{"pos_permille": 500, "speed_pct": 100}, {"pos_permille": 400, "speed_pct": 100}`), cl())
	sr("err_out_of_source_no_frame_fits", points(`{"pos_permille": 0, "speed_pct": 400}, `+
		`{"pos_permille": 1000, "speed_pct": 400}`), func() *B { return base().clip(itemA, vidTr, 0, 1, 899) })
	sr("err_invalid_time_ripple_pushes_item_past_108000",
		fmt.Sprintf(`{"item_id": %q, "preset": "hero", "ripple": "track"}`, itemA), func() *B {
			return base().clip(itemA, vidTr, 100000, 100, 0).text(itemC, vidTr, 107990, 10)
		})
	sr("err_validation_unknown_preset", arg("rocket"), cl())
	sr("err_validation_composition_item", arg("montage"), func() *B {
		b := base()
		compItem(tlB, 30, 90)(b.d)

		return b
	})
	sr(
		"err_overlap",
		arg("hero"),
		func() *B { return base().clip(itemA, vidTr, 0, 100, 0).clip(itemB, vidTr, 100, 60, 0) },
	)
	sr("err_not_found", `{"item_id": "itm_zzzzzzzzzz", "preset": "montage"}`, cl())
	sr("err_type_mismatch_text_item", arg("montage"), func() *B { return base().text(itemA, vidTr, 0, 60) })
}

func stabilizationCases() {
	ss := func(name, args string, b func() *B) {
		gc("clip.set_stabilization", name, b, op("clip.set_stabilization", args))
	}
	cl := func(mods ...func(*timeline.Item)) func() *B {
		return func() *B { return base().clip(itemA, vidTr, 0, 90, 0, mods...) }
	}
	stabilized := func(it *timeline.Item) {
		it.Stabilization = &timeline.Stabilization{
			Smoothness: 20, MaxCropPct: 8, Zoom: 1.02, Rate: timeline.Rational{Num: 10, Den: 1},
			Motion: timeline.EncodeMotion([]timeline.MotionSample{{DX: 5}, {DX: -5}}),
		}
		it.Keyframes = timeline.Keyframes{"x": {kf(0, 540), kf(89, 541)}}
	}
	arg := func(rest string) string { return fmt.Sprintf(`{"item_id": %q, %s}`, itemA, rest) }

	ss("ok_smooths_a_shaky_pan", arg(`"smoothness": 60, `+resolvedOf(shakyCamera(60))), cl())
	ss("ok_zoom_capped_by_max_crop", arg(`"smoothness": 100, "max_crop_pct": 2, `+resolvedOf(shakyCamera(500))), cl())
	ss("ok_zero_smoothness_writes_the_mark", arg(`"smoothness": 0, `+resolvedOf(shakyCamera(60))), cl())
	ss("ok_replaces_a_previous_stabilization", arg(`"smoothness": 80, `+resolvedOf(shakyCamera(60))), cl(stabilized))
	ss("ok_disable_keeps_the_keyframes", arg(`"enabled": false`), cl(stabilized))
	ss("ok_keeps_the_keyframes_of_the_clip", arg(resolvedOf(shakyCamera(60))), cl(func(it *timeline.Item) {
		it.Keyframes = timeline.Keyframes{"x": {kf(0, 500), kf(60, 560)}}
	}))
	ss("ok_speed_ramp", arg(resolvedOf(shakyCamera(60))), cl(func(it *timeline.Item) {
		it.SpeedCurve = timeline.SpeedRampCurve("hero")
		it.Speed = timeline.CurveMean(it.SpeedCurve)
		it.Duration = 120
	}))
	ss("err_validation_resolved_missing", arg(`"smoothness": 50`), cl())
	ss("err_validation_resolved_invalid", arg(resolvedOf(artifact(videoanalysis.AnalysisStabilize))), cl())
	ss("err_validation_option_out_of_range", arg(`"smoothness": 101, `+resolvedOf(shakyCamera(60))), cl())
	ss("err_invalid_state_freeze_frame", arg(resolvedOf(shakyCamera(60))), cl(func(it *timeline.Item) {
		it.Freeze = true
	}))
	ss("err_not_found", `{"item_id": "itm_zzzzzzzzzz"}`, cl())
	ss(
		"err_type_mismatch_not_a_clip",
		arg(resolvedOf(shakyCamera(60))),
		func() *B { return base().text(itemA, vidTr, 0, 90) },
	)
}

func attachCases() {
	at := func(name, args string, b func() *B) { gc("item.attach_track", name, b, op("item.attach_track", args)) }
	scene := func(srcStart, srcDur int, mods ...func(*timeline.Item)) func() *B {
		return func() *B {
			return base().clip(itemA, vidTr, srcStart, srcDur, 0).text(itemB, capTr, 0, 90, mods...)
		}
	}
	attached := func(it *timeline.Item) {
		it.TrackAttach = &timeline.TrackAttach{Source: itemA}
		it.Keyframes = timeline.Keyframes{"x": {kf(0, 300), kf(89, 700)}, "y": {kf(0, 900), kf(89, 900)}}
	}
	arg := func(rest string) string {
		return fmt.Sprintf(`{"item_id": %q, "source_item_id": %q, %s}`, itemB, itemA, rest)
	}

	box := resolvedOf(movingBox())

	at("ok_follows_the_object", arg(box), scene(0, 90))
	at("ok_offset", arg(`"offset_x": 20, "offset_y": -120, `+box), scene(0, 90))
	at("ok_holds_outside_the_source_clip", arg(box), scene(30, 30))
	at("ok_replaces_a_previous_attachment", arg(`"offset_y": 40, `+box), scene(0, 90, attached))
	region := func(it *timeline.Item) {
		it.Blur, it.AudioMuted = 20, true
		it.Mask = &timeline.Mask{Shape: "rect", X: 0.2, Y: 0.4, Width: 0.1, Height: 0.1}
	}
	blurred := func() *B {
		return base().clip(itemA, vidTr, 0, 90, 0, func(it *timeline.Item) { it.Scale = 1.2 }).
			clip(itemB, capTr, 0, 90, 0, func(it *timeline.Item) { it.Scale = 1.2 }, region)
	}

	at("ok_blur_region_moves_its_mask", arg(box), blurred)
	at("ok_blur_region_follows_the_size", arg(`"follow_scale": true, `+box), blurred)
	at("ok_follows_the_size", arg(`"follow_scale": true, `+box), scene(0, 90))
	at("ok_source_with_speed_ramp_and_flip", arg(box), func() *B {
		return base().clip(itemA, vidTr, 0, 90, 0, func(it *timeline.Item) {
			it.SpeedCurve, it.FlipX = timeline.SpeedRampCurve("hero"), true
			it.Speed = timeline.CurveMean(it.SpeedCurve)
		}).text(itemB, capTr, 0, 90)
	})
	at("err_invalid_state_caption_position", arg(box),
		func() *B { return base().clip(itemA, vidTr, 0, 90, 0).caption(itemB, 10, 4) })
	at("ok_detach_removes_keyframes", fmt.Sprintf(`{"item_id": %q, "enabled": false}`, itemB), scene(0, 90, attached))
	at("err_validation_resolved_missing", arg(`"offset_y": 10`), scene(0, 90))
	at("err_validation_resolved_invalid", arg(resolvedOf(artifact(videoanalysis.AnalysisTrack))), scene(0, 90))
	at("err_validation_offset_out_of_range", arg(`"offset_x": 5000, `+box), scene(0, 90))
	at("err_invalid_state_user_keyframes", arg(box), scene(0, 90, func(it *timeline.Item) {
		it.Keyframes = timeline.Keyframes{"x": {kf(0, 100), kf(40, 200)}}
	}))
	at(
		"err_invalid_state_source_is_the_item",
		fmt.Sprintf(`{"item_id": %q, "source_item_id": %q, %s}`, itemA, itemA, box),
		scene(0, 90),
	)
	at(
		"err_not_found",
		fmt.Sprintf(`{"item_id": "itm_zzzzzzzzzz", "source_item_id": %q, %s}`, itemA, box),
		scene(0, 90),
	)
	at(
		"err_not_found_source",
		fmt.Sprintf(`{"item_id": %q, "source_item_id": "itm_zzzzzzzzzz", %s}`, itemB, box),
		scene(0, 90),
	)
	at("err_type_mismatch_audio_item", fmt.Sprintf(`{"item_id": %q, "source_item_id": %q, %s}`, itemC, itemA, box),
		func() *B { return base().clip(itemA, vidTr, 0, 90, 0).audio(itemC, 0, 90, 0) })
	at(
		"err_type_mismatch_source_not_a_clip",
		fmt.Sprintf(`{"item_id": %q, "source_item_id": %q, %s}`, itemA, itemB, box),
		func() *B { return base().clip(itemA, vidTr, 0, 90, 0).text(itemB, capTr, 0, 90) },
	)
}

func audioOffsetCases() {
	ao := func(name, args string, b func() *B) {
		gc("item.set_audio_offset", name, b, op("item.set_audio_offset", args))
	}
	cl := func(start, srcIn int, mods ...func(*timeline.Item)) func() *B {
		return func() *B { return base().clip(itemA, vidTr, start, 90, srcIn, mods...) }
	}
	arg := func(rest string) string { return fmt.Sprintf(`{"item_id": %q, %s}`, itemA, rest) }
	offsets := func(lead, tail int) func(*timeline.Item) {
		return func(it *timeline.Item) { it.AudioLead, it.AudioTail = lead, tail }
	}

	ao("ok_j_cut", arg(`"lead": "1s"`), cl(60, 60))
	ao("ok_l_cut", arg(`"tail": "1s"`), cl(60, 60))
	ao("ok_both", arg(`"lead": "0.5s", "tail": "0.5s"`), cl(60, 60))
	ao("ok_zero_removes", arg(`"lead": "0s"`), cl(60, 60, offsets(30, 0)))
	ao("ok_keeps_the_other_one", arg(`"lead": "10f"`), cl(60, 60, offsets(30, 20)))
	ao("err_validation_neither_given", fmt.Sprintf(`{"item_id": %q}`, itemA), cl(60, 60))
	ao("err_invalid_time_malformed", arg(`"lead": "soon"`), cl(60, 60))
	ao("err_out_of_source_lead", arg(`"lead": "1s"`), cl(100, 10))
	ao("err_out_of_source_tail", arg(`"tail": "1s"`), cl(60, 800))
	ao("err_invalid_state_lead_before_timeline_start", arg(`"lead": "1s"`), cl(10, 100))
	ao("err_invalid_state_speed_curve", arg(`"lead": "5f"`), cl(60, 60, func(it *timeline.Item) {
		it.SpeedCurve = timeline.SpeedRampCurve("hero")
		it.Speed = timeline.CurveMean(it.SpeedCurve)
	}))
	ao("err_not_found", `{"item_id": "itm_zzzzzzzzzz", "lead": "5f"}`, cl(60, 60))
	ao(
		"err_type_mismatch_clip_without_audio",
		arg(`"lead": "5f"`),
		cl(60, 60, func(it *timeline.Item) { it.Asset = imgAsset }),
	)
	ao("err_type_mismatch_text_item", arg(`"lead": "5f"`), func() *B { return base().text(itemA, vidTr, 60, 90) })
}

func colorWheelCases() {
	cw := func(name, args string, b func() *B) {
		gc("clip.set_color_wheels", name, b, op("clip.set_color_wheels", args))
	}
	cl := func(mods ...func(*timeline.Item)) func() *B {
		return func() *B { return base().clip(itemA, vidTr, 0, 90, 0, mods...) }
	}
	arg := func(rest string) string { return fmt.Sprintf(`{"item_id": %q, %s}`, itemA, rest) }
	graded := func(it *timeline.Item) {
		it.LGG = &timeline.LiftGammaGain{Lift: &timeline.RGB{B: 6}, Gain: &timeline.RGB{R: 10, G: 4}}
	}

	cw("ok_lift", arg(`"lift": {"b": 8}`), cl())
	cw(
		"ok_all_three_groups",
		arg(`"lift": {"r": -4, "g": 2, "b": 8}, "gamma": {"g": 12}, "gain": {"r": 10, "g": 4, "b": -6}`),
		cl(),
	)
	cw("ok_partial_channels", arg(`"gamma": {"g": -20}`), cl())
	cw("ok_zero_group_clears_one_group", arg(`"lift": {}`), cl(graded))
	cw("ok_all_zero_removes_lgg", arg(`"lift": {}, "gain": {}`), cl(graded))
	cw("ok_keeps_the_other_groups", arg(`"gamma": {"r": 5}`), cl(graded))
	cw("err_validation_out_of_range", arg(`"lift": {"r": 101}`), cl())
	cw("err_validation_none_given", fmt.Sprintf(`{"item_id": %q}`, itemA), cl())
	cw("err_validation_unknown_member", arg(`"lift": {"x": 1}`), cl())
	cw("err_not_found", `{"item_id": "itm_zzzzzzzzzz", "lift": {"r": 1}}`, cl())
	cw("err_type_mismatch_audio_item", fmt.Sprintf(`{"item_id": %q, "lift": {"r": 1}}`, itemB),
		func() *B { return base().audio(itemB, 0, 60, 0) })
}

func autoColorCases() {
	ac := func(name, args string, b func() *B) { gc("clip.auto_color", name, b, op("clip.auto_color", args)) }
	cl := func() *B { return base().clip(itemA, vidTr, 0, 90, 0) }
	arg := func(rest string) string { return fmt.Sprintf(`{"item_id": %q, %s}`, itemA, rest) }
	lv := func(a, b, c int) videoanalysis.Levels { return videoanalysis.Levels{P1: a, P50: b, P99: c} }
	cool := levelsOf(lv(10, 100, 200), lv(16, 128, 235), lv(30, 160, 250))

	ac("ok_cool_cast", arg(resolvedOf(cool)), cl)
	ac("ok_strength_half", arg(`"strength": 50, `+resolvedOf(cool)), cl)
	ac(
		"ok_neutral_picture_changes_nothing",
		arg(resolvedOf(levelsOf(lv(16, 128, 240), lv(16, 128, 240), lv(16, 128, 240)))),
		cl,
	)
	ac("err_validation_resolved_missing", arg(`"strength": 50`), cl)
	ac("err_validation_resolved_wrong_analysis", arg(resolvedOf(shakyCamera(60))), cl)
	ac("err_validation_strength_out_of_range", arg(`"strength": 101, `+resolvedOf(cool)), cl)
	ac("err_not_found", `{"item_id": "itm_zzzzzzzzzz"}`, cl)
	ac("err_type_mismatch_not_a_clip", arg(resolvedOf(cool)), func() *B { return base().text(itemA, vidTr, 0, 90) })
}

func snapToBeatsCases() {
	sb := func(name, args string, b func() *B) {
		gc("timeline.snap_to_beats", name, b, op("timeline.snap_to_beats", args))
	}
	beats := func(frames ...int) func(*timeline.Item) {
		return func(it *timeline.Item) {
			for _, f := range frames {
				it.Markers = append(it.Markers, timeline.Marker{Frame: f, Label: "beat"})
			}
		}
	}
	grid := func(n int) []int {
		out := make([]int, n)
		for i := range out {
			out[i] = i * 15
		}

		return out
	}
	two := func(clipMods ...func(*timeline.Item)) func() *B {
		return func() *B {
			return base().audio(itemE, 0, 300, 0, beats(grid(9)...)).
				clip(itemA, vidTr, 0, 100, 0, clipMods...).clip(itemB, vidTr, 200, 100, 100)
		}
	}
	arg := func(rest string) string {
		return fmt.Sprintf(`{"reference_id": %q, "item_ids": [%q, %q]%s}`, itemE, itemA, itemB, rest)
	}

	sb("ok_every_beat", arg(""), two())
	sb("ok_every_second_beat", arg(`, "every": 2`), two())
	sb("ok_every_fourth_beat", arg(`, "every": 4`), two())
	sb("ok_with_transition", arg(`, "transition": {"kind": "glitch", "duration": "6f"}`), two())
	sb("ok_trims_long_clips", arg(`, "every": 2`), two(func(it *timeline.Item) {
		it.FadeIn, it.FadeOut = 20, 60
		it.Keyframes = timeline.Keyframes{"scale": {kf(0, 1), kf(80, 1.3)}}
	}))
	sb("ok_short_clip_leaves_a_gap", arg(`, "every": 2`), func() *B {
		return base().audio(itemE, 0, 300, 0, beats(grid(9)...)).
			clip(itemA, vidTr, 0, 10, 0).
			clip(itemB, vidTr, 200, 100, 100)
	})
	sb(
		"ok_more_clips_than_beats",
		fmt.Sprintf(`{"reference_id": %q, "item_ids": [%q, %q, %q]}`, itemE, itemA, itemB, itemC),
		func() *B {
			return base().audio(itemE, 0, 300, 0, beats(0, 15, 30)).clip(itemA, vidTr, 0, 100, 0).
				clip(itemB, vidTr, 200, 100, 100).clip(itemC, vidTr, 400, 100, 200)
		},
	)
	sb("err_invalid_time_transition_duration", arg(`, "transition": {"kind": "glitch", "duration": "soon"}`), two())
	sb("err_validation_every_not_allowed", arg(`, "every": 3`), two())
	sb("err_validation_no_items", fmt.Sprintf(`{"reference_id": %q, "item_ids": []}`, itemE), two())
	sb("err_invalid_state_no_beat_markers", arg(""), func() *B {
		return base().audio(itemE, 0, 300, 0).clip(itemA, vidTr, 0, 100, 0).clip(itemB, vidTr, 200, 100, 100)
	})
	sb("err_invalid_state_linked_item", arg(""), two(func(it *timeline.Item) { it.Link = "lnk_a1b2c3d4e5" }))
	sb("err_not_found_reference", fmt.Sprintf(`{"reference_id": "itm_zzzzzzzzzz", "item_ids": [%q]}`, itemA), two())
	sb("err_not_found_item", fmt.Sprintf(`{"reference_id": %q, "item_ids": ["itm_zzzzzzzzzz"]}`, itemE), two())
	sb(
		"err_type_mismatch_reference_not_audio",
		fmt.Sprintf(`{"reference_id": %q, "item_ids": [%q]}`, itemA, itemB),
		two(),
	)
	sb(
		"err_type_mismatch_item_not_a_clip",
		fmt.Sprintf(`{"reference_id": %q, "item_ids": [%q]}`, itemE, itemD),
		func() *B {
			return base().audio(itemE, 0, 300, 0, beats(grid(9)...)).text(itemD, capTr, 0, 60)
		},
	)
	sb("err_overlap", fmt.Sprintf(`{"reference_id": %q, "item_ids": [%q]}`, itemE, itemA), func() *B {
		return base().audio(itemE, 0, 300, 0, beats(grid(9)...)).
			clip(itemA, vidTr, 100, 30, 0).
			clip(itemB, vidTr, 0, 60, 100)
	})
}

func creatorTransitionCases() {
	st := func(name, args string) {
		gc(
			"item.set_transition",
			name,
			func() *B { return base().clip(itemA, vidTr, 0, 150, 0) },
			op("item.set_transition", args),
		)
	}
	arg := func(rest string) string { return fmt.Sprintf(`{"item_id": %q, %s}`, itemA, rest) }

	st("ok_creator_kinds", arg(`"edge": "in", "kind": "whip_pan", "direction": "right", "duration": "12f"`))
	st("ok_slide_push_direction", arg(`"edge": "out", "kind": "slide_push", "direction": "up", "duration": "15f"`))
	st("err_validation_direction_on_zoom_in", arg(`"edge": "in", "kind": "zoom_in", "direction": "left"`))
}
