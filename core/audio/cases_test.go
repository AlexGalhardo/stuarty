package audio

import (
	"slices"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/command"
)

type validCase struct {
	name  string
	op    string
	args  string
	setup func(d *Document) // makes the state the case needs, directly
	check func(t *testing.T, before, after *Document, eff map[string]any)
}

type errorCase struct {
	name  string
	op    string
	args  string
	setup func(d *Document)
	code  string
}

func track(d *Document, id string) *Track {
	t, _ := FindTrack(d, id)

	return t
}

func clipOf(d *Document, id string) *Clip {
	c, _, _ := FindClip(d, id)

	return c
}

var validCases = []validCase{
	{
		name:  "audio.create sets the rate and the name",
		op:    "audio.create",
		args:  `{"name": "Pilot", "sample_rate": 44100}`,
		setup: func(d *Document) { d.Tracks, d.Assets = []Track{}, nil },
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if a.Name != "Pilot" || a.SampleRate != 44100 {
				t.Fatalf("got %q at %d", a.Name, a.SampleRate)
			}
		},
	},
	{
		name: "audio.set renames", op: "audio.set", args: `{"name": "  Final  "}`,
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if a.Name != "Final" {
				t.Fatalf("name %q", a.Name)
			}
		},
	},
	{
		name: "track.add puts a sfx track first",
		op:   "track.add",
		args: `{"kind": "sfx", "index": 0, "gain_db": -3.04}`,
		check: func(t *testing.T, _, a *Document, e map[string]any) {
			t.Helper()
			if len(a.Tracks) != 3 || a.Tracks[0].Kind != TrackSFX || a.Tracks[0].Name != "Sfx 1" ||
				a.Tracks[0].GainDB != -3.0 || a.Tracks[1].ID != trkVoice || a.Tracks[1].Order != 1 {
				t.Fatalf("tracks %+v", a.Tracks)
			}

			if e["track_id"] != a.Tracks[0].ID {
				t.Fatalf("effective %v", e)
			}
		},
	},
	{
		name: "track.update changes name gain pan and lock", op: "track.update",
		args: `{"track_id": "atk_a000000001", "name": "Host", "gain_db": 2.25, "pan": -30, "locked": true}`,
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			tr := track(a, trkVoice)
			if tr.Name != "Host" || tr.GainDB != 2.3 || tr.Pan != -30 || !tr.Locked {
				t.Fatalf("track %+v", tr)
			}
		},
	},
	{
		name: "track.move reorders", op: "track.move", args: `{"track_id": "atk_b000000002", "index": 0}`,
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if a.Tracks[0].ID != trkMusic || a.Tracks[1].ID != trkVoice || a.Tracks[1].Order != 1 {
				t.Fatalf("tracks %+v", a.Tracks)
			}
		},
	},
	{
		name: "track.remove removes its clips with it", op: "track.remove", args: `{"track_id": "atk_a000000001"}`,
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if len(a.Tracks) != 1 || clipOf(a, clipOne) != nil {
				t.Fatalf("tracks %+v", a.Tracks)
			}
		},
	},
	{
		name: "track.solo", op: "track.solo", args: `{"track_id": "atk_a000000001", "solo": true}`,
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if !track(a, trkVoice).Solo {
				t.Fatal("not solo")
			}
		},
	},
	{
		name: "track.mute", op: "track.mute", args: `{"track_id": "atk_b000000002", "mute": true}`,
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if !track(a, trkMusic).Mute {
				t.Fatal("not muted")
			}
		},
	},
	{
		name: "clip.add places a slice of a file",
		op:   "clip.add",
		args: `{"track_id": "atk_a000000001", "asset": "` + hashB + `", "start": 480000, "source_in": 1000, "length": 2000, "gain_db": -6}`,
		check: func(t *testing.T, _, a *Document, e map[string]any) {
			t.Helper()
			c := clipOf(a, e["clip_id"].(string))
			if c == nil || c.Start != 480000 || c.SourceIn != 1000 || c.Length != 2000 || c.GainDB != -6 ||
				c.Speed != 1000 {
				t.Fatalf("clip %+v", c)
			}

			if e["end"] != int64(482000) {
				t.Fatalf("effective %v", e)
			}
		},
	},
	{
		name: "clip.add takes the rest of the file", op: "clip.add",
		args: `{"track_id": "atk_a000000001", "asset": "` + hashA + `", "start": 500000, "source_in": 400000}`,
		check: func(t *testing.T, _, a *Document, e map[string]any) {
			t.Helper()
			if c := clipOf(a, e["clip_id"].(string)); c.Length != 80000 {
				t.Fatalf("length %d", c.Length)
			}
		},
	},
	{
		name:  "clip.move to another track",
		op:    "clip.move",
		args:  `{"clip_id": "acl_c000000001", "start": 960000, "track_id": "atk_b000000002"}`,
		setup: func(d *Document) { track(d, trkMusic).Clips[0].Length = 900000 },
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if len(track(a, trkVoice).Clips) != 0 || clipOf(a, clipOne).Start != 960000 {
				t.Fatalf("tracks %+v", a.Tracks)
			}
		},
	},
	{
		name: "clip.trim end shortens",
		op:   "clip.trim",
		args: `{"clip_id": "acl_c000000001", "edge": "end", "to": 240000}`,
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if c := clipOf(a, clipOne); c.Length != 240000 || c.SourceIn != 0 {
				t.Fatalf("clip %+v", c)
			}
		},
	},
	{
		name: "clip.trim start keeps the sound where it was",
		op:   "clip.trim",
		args: `{"clip_id": "acl_c000000001", "edge": "start", "to": 48000}`,
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if c := clipOf(a, clipOne); c.Start != 48000 || c.SourceIn != 48000 || c.Length != 432000 {
				t.Fatalf("clip %+v", c)
			}
		},
	},
	{
		name: "clip.trim start with ripple closes the gap",
		op:   "clip.trim",
		args: `{"clip_id": "acl_c000000001", "edge": "start", "to": 48000, "ripple": true}`,
		setup: func(d *Document) {
			track(d, trkVoice).Clips = append(track(d, trkVoice).Clips, Clip{
				ID: "acl_c000000003", Asset: hashA, Start: 500000, Length: 1000, Speed: NormalSpeed,
			})
		},
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if c := clipOf(a, clipOne); c.Start != 0 || c.SourceIn != 48000 || c.Length != 432000 {
				t.Fatalf("clip %+v", c)
			}

			if c := clipOf(a, "acl_c000000003"); c.Start != 452000 {
				t.Fatalf("next clip at %d", c.Start)
			}
		},
	},
	{
		name:  "clip.slip moves the sound under the clip",
		op:    "clip.slip",
		args:  `{"clip_id": "acl_c000000001", "by": 100}`,
		setup: func(d *Document) { clipOf(d, clipOne).Length = 400000 },
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if c := clipOf(a, clipOne); c.SourceIn != 100 || c.Start != 0 {
				t.Fatalf("clip %+v", c)
			}
		},
	},
	{
		name:  "clip.split makes two clips that play the same",
		op:    "clip.split",
		args:  `{"clip_id": "acl_c000000001", "at": 120000}`,
		setup: func(d *Document) { clipOf(d, clipOne).FadeIn, clipOf(d, clipOne).FadeOut = 480, 960 },
		check: func(t *testing.T, _, a *Document, e map[string]any) {
			t.Helper()
			first, second := clipOf(a, clipOne), clipOf(a, e["clip_id"].(string))
			splitOK := first.Length == 120000 && second.Start == 120000 && second.SourceIn == 120000 &&
				second.Length == 360000
			fadesOK := first.FadeIn == 480 && first.FadeOut == 0 && second.FadeIn == 0 && second.FadeOut == 960

			if !splitOK || !fadesOK {
				t.Fatalf("first %+v second %+v", first, second)
			}
		},
	},
	{
		name:  "clip.split of a reversed clip keeps the order of the sound",
		op:    "clip.split",
		args:  `{"clip_id": "acl_c000000001", "at": 100000}`,
		setup: func(d *Document) { clipOf(d, clipOne).Reverse = true },
		check: func(t *testing.T, _, a *Document, e map[string]any) {
			t.Helper()
			first, second := clipOf(a, clipOne), clipOf(a, e["clip_id"].(string))
			// The timeline plays the end of the file first: the first clip holds the last 100000 samples.
			if first.SourceIn != 380000 || first.Length != 100000 || second.SourceIn != 0 || second.Length != 380000 {
				t.Fatalf("first %+v second %+v", first, second)
			}
		},
	},
	{
		name: "clip.delete with ripple", op: "clip.delete", args: `{"clip_id": "acl_c000000001", "ripple": true}`,
		setup: func(d *Document) {
			track(d, trkVoice).Clips = append(track(d, trkVoice).Clips, Clip{
				ID: "acl_c000000003", Asset: hashA, Start: 480000, Length: 1000, Speed: NormalSpeed,
			})
		},
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if clipOf(a, clipOne) != nil || clipOf(a, "acl_c000000003").Start != 0 {
				t.Fatalf("tracks %+v", a.Tracks)
			}
		},
	},
	{
		name: "clip.duplicate goes after the original", op: "clip.duplicate", args: `{"clip_id": "acl_c000000001"}`,
		check: func(t *testing.T, _, a *Document, e map[string]any) {
			t.Helper()
			if c := clipOf(a, e["clip_id"].(string)); c.Start != 480000 || c.Asset != hashA || c.Length != 480000 {
				t.Fatalf("copy %+v", c)
			}
		},
	},
	{
		name: "clip.set_gain rounds to a tenth",
		op:   "clip.set_gain",
		args: `{"clip_id": "acl_c000000001", "gain_db": -4.56}`,
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if g := clipOf(a, clipOne).GainDB; g != -4.6 {
				t.Fatalf("gain %v", g)
			}
		},
	},
	{
		name: "clip.set_fade",
		op:   "clip.set_fade",
		args: `{"clip_id": "acl_c000000001", "fade_in": 480, "fade_out": 4800}`,
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if c := clipOf(a, clipOne); c.FadeIn != 480 || c.FadeOut != 4800 {
				t.Fatalf("clip %+v", c)
			}
		},
	},
	{
		name: "clip.crossfade overlaps the next clip",
		op:   "clip.crossfade",
		args: `{"clip_id": "acl_c000000001", "length": 2400}`,
		setup: func(d *Document) {
			track(d, trkVoice).Clips = append(track(d, trkVoice).Clips, Clip{
				ID: "acl_c000000003", Asset: hashA, Start: 480000, Length: 100000, Speed: NormalSpeed,
			})
		},
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			c1, c3 := clipOf(a, clipOne), clipOf(a, "acl_c000000003")
			if c3.Start != 477600 || c1.FadeOut != 2400 || c3.FadeIn != 2400 {
				t.Fatalf("clips %+v %+v", c1, c3)
			}
		},
	},
	{
		name: "clip.reverse toggles", op: "clip.reverse", args: `{"clip_id": "acl_c000000001"}`,
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if !clipOf(a, clipOne).Reverse {
				t.Fatal("not reversed")
			}
		},
	},
	{
		name: "clip.set_speed keeps the part of the file",
		op:   "clip.set_speed",
		args: `{"clip_id": "acl_c000000001", "speed": 2000}`,
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if c := clipOf(a, clipOne); c.Speed != 2000 || c.Length != 240000 || c.SourceSpan() != 480000 {
				t.Fatalf("clip %+v", c)
			}
		},
	},
	{
		name: "clip.remove_silences closes the gap",
		op:   "clip.remove_silences",
		args: `{"clip_id": "acl_c000000001", "min_ms": 400, "keep_ms": 100}`,
		check: func(t *testing.T, _, a *Document, e map[string]any) {
			t.Helper()
			ids := e["clips"].([]string)
			if len(ids) != 2 {
				t.Fatalf("effective %v", e)
			}

			first, second := clipOf(a, ids[0]), clipOf(a, ids[1])
			// The silence 200000..248000 keeps 4800 samples on each side: the cut is 204800..243200.
			if first.Length != 204800 || second.SourceIn != 243200 || second.Start != 204800 ||
				first.Length+second.Length != 480000-38400 || e["removed_samples"] != int64(38400) {
				t.Fatalf("first %+v second %+v effective %v", first, second, e)
			}
		},
	},
	{
		name:  "envelope.set_point adds then replaces",
		op:    "envelope.set_point",
		args:  `{"track_id": "atk_a000000001", "lane": "volume", "at": 96000, "value": -12.34}`,
		setup: func(d *Document) { track(d, trkVoice).Volume = []Point{{At: 0, Value: 0}, {At: 96000, Value: -3}} },
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			v := track(a, trkVoice).Volume
			if len(v) != 2 || v[1].Value != -12.3 {
				t.Fatalf("points %+v", v)
			}
		},
	},
	{
		name:  "envelope.set_point on the pan lane keeps the order",
		op:    "envelope.set_point",
		args:  `{"track_id": "atk_a000000001", "lane": "pan", "at": 100, "value": -50}`,
		setup: func(d *Document) { track(d, trkVoice).PanEnv = []Point{{At: 200, Value: 50}} },
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			p := track(a, trkVoice).PanEnv
			if len(p) != 2 || p[0].At != 100 || p[1].At != 200 {
				t.Fatalf("points %+v", p)
			}
		},
	},
	{
		name:  "envelope.remove_point",
		op:    "envelope.remove_point",
		args:  `{"track_id": "atk_a000000001", "lane": "volume", "at": 0}`,
		setup: func(d *Document) { track(d, trkVoice).Volume = []Point{{At: 0, Value: 0}} },
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if len(track(a, trkVoice).Volume) != 0 {
				t.Fatal("point still there")
			}
		},
	},
	{
		name: "fx.add puts a compressor with its values", op: "fx.add",
		args: `{"target": "atk_a000000001", "kind": "compressor", "params": {"threshold_db": -20, "ratio": 3}}`,
		check: func(t *testing.T, _, a *Document, e map[string]any) {
			t.Helper()
			fx := track(a, trkVoice).Fx
			// ratio 3 is the default and is not stored.
			if len(fx) != 1 || fx[0].ID != e["fx_id"] || fx[0].Params["threshold_db"] != -20 || len(fx[0].Params) != 1 {
				t.Fatalf("fx %+v", fx)
			}
		},
	},
	{
		name: "fx.add reverb on the master",
		op:   "fx.add",
		args: `{"target": "master", "kind": "reverb", "params": {"mix": 0.3}}`,
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if len(a.Master.Fx) != 1 || a.Master.Fx[0].Kind != FxReverb || !a.Master.Fx[0].Enabled {
				t.Fatalf("master %+v", a.Master)
			}
		},
	},
	{
		name: "fx.set merges and switches off",
		op:   "fx.set",
		args: `{"fx_id": "afx_f000000001", "params": {"ratio": 4}, "enabled": false}`,
		setup: func(d *Document) {
			track(d, trkVoice).Fx = []Fx{
				{
					ID:      "afx_f000000001",
					Kind:    FxCompressor,
					Enabled: true,
					Params:  map[string]float64{"threshold_db": -20},
				},
			}
		},
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			f := track(a, trkVoice).Fx[0]
			if f.Enabled || f.Params["threshold_db"] != -20 || f.Params["ratio"] != 4 {
				t.Fatalf("fx %+v", f)
			}
		},
	},
	{
		name: "fx.set back to the default drops the value",
		op:   "fx.set",
		args: `{"fx_id": "afx_f000000001", "params": {"ratio": 3}}`,
		setup: func(d *Document) {
			track(d, trkVoice).Fx = []Fx{
				{ID: "afx_f000000001", Kind: FxCompressor, Enabled: true, Params: map[string]float64{"ratio": 8}},
			}
		},
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if p := track(a, trkVoice).Fx[0].Params; len(p) != 0 {
				t.Fatalf("params %v", p)
			}
		},
	},
	{
		name: "fx.move", op: "fx.move", args: `{"fx_id": "afx_f000000002", "index": 0}`,
		setup: func(d *Document) {
			track(d, trkVoice).Fx = []Fx{
				{
					ID:      "afx_f000000001",
					Kind:    FxEQ,
					Enabled: true,
				},
				{ID: "afx_f000000002", Kind: FxLimiter, Enabled: true},
			}
		},
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if fx := track(a, trkVoice).Fx; fx[0].ID != "afx_f000000002" || fx[1].ID != "afx_f000000001" {
				t.Fatalf("fx %+v", fx)
			}
		},
	},
	{
		name: "fx.remove", op: "fx.remove", args: `{"fx_id": "afx_f000000001"}`,
		setup: func(d *Document) { d.Master.Fx = []Fx{{ID: "afx_f000000001", Kind: FxLimiter, Enabled: true}} },
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if len(a.Master.Fx) != 0 {
				t.Fatal("effect still there")
			}
		},
	},
	{
		name: "fx.apply_preset replaces the chain",
		op:   "fx.apply_preset",
		args: `{"target": "atk_a000000001", "preset": "podcast"}`,
		setup: func(d *Document) {
			track(d, trkVoice).Fx = []Fx{{ID: "afx_f000000001", Kind: FxDelay, Enabled: true}}
		},
		check: func(t *testing.T, _, a *Document, e map[string]any) {
			t.Helper()
			fx := track(a, trkVoice).Fx
			kinds := make([]string, len(fx))

			for i, f := range fx {
				kinds[i] = f.Kind
			}

			want := []string{FxNoiseReduction, FxGate, FxEQ, FxDeEsser, FxCompressor, FxLimiter}
			if !slices.Equal(kinds, want) || len(e["fx_ids"].([]string)) != 6 {
				t.Fatalf("kinds %v", kinds)
			}
		},
	},
	{
		name: "fx.apply_preset warm_room uses the new kinds",
		op:   "fx.apply_preset",
		args: `{"target": "master", "preset": "warm_room"}`,
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if len(a.Master.Fx) != 3 || a.Master.Fx[2].Kind != FxReverb {
				t.Fatalf("master %+v", a.Master.Fx)
			}
		},
	},
	{
		name: "master.set_target_lufs",
		op:   "master.set_target_lufs",
		args: `{"target_lufs": -16, "ceiling_dbtp": -2, "gain_db": 1.5}`,
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if a.Master.TargetLUFS == nil || *a.Master.TargetLUFS != -16 || a.Master.CeilingDB != -2 ||
				a.Master.GainDB != 1.5 {
				t.Fatalf("master %+v", a.Master)
			}
		},
	},
	{
		name: "master.set_target_lufs clear", op: "master.set_target_lufs", args: `{"clear": true}`,
		setup: func(d *Document) { v := -14.0; d.Master.TargetLUFS = &v },
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if a.Master.TargetLUFS != nil {
				t.Fatal("target kept")
			}
		},
	},
	{
		name:  "loudness.normalize with a preset lowers a high ceiling",
		op:    "loudness.normalize",
		args:  `{"preset": "podcast_stereo"}`,
		setup: func(d *Document) { d.Master.CeilingDB = -0.2 },
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if *a.Master.TargetLUFS != -16 || a.Master.CeilingDB != -1 {
				t.Fatalf("master %+v", a.Master)
			}
		},
	},
	{
		name:  "loudness.normalize with a target keeps a lower ceiling",
		op:    "loudness.normalize",
		args:  `{"target_lufs": -14.04}`,
		setup: func(d *Document) { d.Master.CeilingDB = -3 },
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if *a.Master.TargetLUFS != -14 || a.Master.CeilingDB != -3 {
				t.Fatalf("master %+v", a.Master)
			}
		},
	},
	{
		name: "marker.add makes a chapter", op: "marker.add", args: `{"at": 48000, "name": "Intro", "chapter": true}`,
		check: func(t *testing.T, _, a *Document, e map[string]any) {
			t.Helper()
			if len(a.Markers) != 1 || a.Markers[0].ID != e["marker_id"] || !a.Markers[0].Chapter ||
				a.Markers[0].At != 48000 {
				t.Fatalf("markers %+v", a.Markers)
			}
		},
	},
	{
		name: "marker.set moves and renames",
		op:   "marker.set",
		args: `{"marker_id": "amk_m000000001", "at": 10, "name": "Start", "chapter": false}`,
		setup: func(d *Document) {
			d.Markers = []Marker{{ID: "amk_m000000001", At: 5, Name: "Intro", Chapter: true}}
		},
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if m := a.Markers[0]; m.At != 10 || m.Name != "Start" || m.Chapter {
				t.Fatalf("marker %+v", m)
			}
		},
	},
	{
		name: "marker.remove", op: "marker.remove", args: `{"marker_id": "amk_m000000001"}`,
		setup: func(d *Document) { d.Markers = []Marker{{ID: "amk_m000000001", At: 5, Name: "Intro"}} },
		check: func(t *testing.T, _, a *Document, _ map[string]any) {
			t.Helper()
			if len(a.Markers) != 0 {
				t.Fatal("marker still there")
			}
		},
	},
}

var errorCases = []errorCase{
	{
		name: "audio.create with a rate the product does not make",
		op:   "audio.create",
		args: `{"sample_rate": 46000}`,
		code: command.CodeValidation,
	},
	{
		name: "audio.create changing the rate of a sound with clips",
		op:   "audio.create",
		args: `{"sample_rate": 44100}`,
		code: command.CodeInvalidState,
	},
	{name: "audio.set with a blank name", op: "audio.set", args: `{"name": "   "}`, code: command.CodeValidation},
	{
		name: "track.add with a kind that does not exist",
		op:   "track.add",
		args: `{"kind": "drums"}`,
		code: command.CodeValidation,
	},
	{
		name: "track.add past the limit",
		op:   "track.add",
		args: `{"kind": "sfx"}`,
		code: command.CodeLimit,
		setup: func(d *Document) {
			for len(d.Tracks) < MaxTracks {
				d.Tracks = append(
					d.Tracks,
					Track{ID: counterIDs()("atk"), Name: "t", Kind: TrackSFX, Order: len(d.Tracks), Clips: []Clip{}},
				)
				d.Tracks[len(d.Tracks)-1].ID = "atk_t" + pad(int64(len(d.Tracks)), 9)
			}
		},
	},
	{
		name: "track.add with an id that is taken",
		op:   "track.add",
		args: `{"kind": "sfx", "id": "atk_a000000001"}`,
		code: command.CodeIDExists,
	},
	{
		name: "track.update with nothing to change",
		op:   "track.update",
		args: `{"track_id": "atk_a000000001"}`,
		code: command.CodeValidation,
	},
	{
		name: "track.update of a track that does not exist",
		op:   "track.update",
		args: `{"track_id": "atk_z000000009", "pan": 1}`,
		code: command.CodeNotFound,
	},
	{
		name: "track.move of a track that does not exist",
		op:   "track.move",
		args: `{"track_id": "atk_z000000009", "index": 0}`,
		code: command.CodeNotFound,
	},
	{
		name:  "track.remove of a locked track",
		op:    "track.remove",
		args:  `{"track_id": "atk_a000000001"}`,
		code:  command.CodeInvalidState,
		setup: func(d *Document) { track(d, trkVoice).Locked = true },
	},
	{
		name: "track.solo with a bad id",
		op:   "track.solo",
		args: `{"track_id": "nope", "solo": true}`,
		code: command.CodeValidation,
	},
	{
		name: "track.mute of a track that does not exist",
		op:   "track.mute",
		args: `{"track_id": "atk_z000000009", "mute": true}`,
		code: command.CodeNotFound,
	},
	{
		name: "clip.add of a file that is not an asset",
		op:   "clip.add",
		args: `{"track_id": "atk_a000000001", "asset": "sha256:nope", "start": 0}`,
		code: command.CodeNotFound,
	},
	{
		name: "clip.add on a bus",
		op:   "clip.add",
		args: `{"track_id": "atk_c000000003", "asset": "` + hashA + `", "start": 0}`,
		code: command.CodeInvalidState,
		setup: func(d *Document) {
			d.Tracks = append(
				d.Tracks,
				Track{ID: "atk_c000000003", Name: "Bus", Kind: TrackBus, Order: 2, Clips: []Clip{}},
			)
		},
	},
	{
		name: "clip.add past the end of the file",
		op:   "clip.add",
		args: `{"track_id": "atk_a000000001", "asset": "` + hashA + `", "start": 480000, "length": 480001}`,
		code: command.CodeOutOfSource,
	},
	{
		name: "clip.add over another clip",
		op:   "clip.add",
		args: `{"track_id": "atk_a000000001", "asset": "` + hashA + `", "start": 1000}`,
		code: command.CodeOverlap,
	},
	{
		name:  "clip.add on a locked track",
		op:    "clip.add",
		args:  `{"track_id": "atk_a000000001", "asset": "` + hashA + `", "start": 480000}`,
		code:  command.CodeInvalidState,
		setup: func(d *Document) { track(d, trkVoice).Locked = true },
	},
	{
		name: "clip.move onto another clip",
		op:   "clip.move",
		args: `{"clip_id": "acl_c000000001", "start": 0, "track_id": "atk_b000000002"}`,
		code: command.CodeOverlap,
	},
	{
		name: "clip.move of a clip that does not exist",
		op:   "clip.move",
		args: `{"clip_id": "acl_z000000009", "start": 0}`,
		code: command.CodeNotFound,
	},
	{
		name:  "clip.trim before the start of the file",
		op:    "clip.trim",
		args:  `{"clip_id": "acl_c000000001", "edge": "start", "to": 0}`,
		code:  command.CodeOutOfSource,
		setup: func(d *Document) { c := clipOf(d, clipOne); c.Start, c.SourceIn, c.Length = 100, 0, 1000 },
	},
	{
		name: "clip.trim an end before the start",
		op:   "clip.trim",
		args: `{"clip_id": "acl_c000000001", "edge": "end", "to": 0}`,
		code: command.CodeValidation,
	},
	{
		name: "clip.slip past the end of the file",
		op:   "clip.slip",
		args: `{"clip_id": "acl_c000000001", "by": 1}`,
		code: command.CodeOutOfSource,
	},
	{
		name: "clip.split outside the clip",
		op:   "clip.split",
		args: `{"clip_id": "acl_c000000001", "at": 480000}`,
		code: command.CodeValidation,
	},
	{
		name: "clip.delete of a clip that does not exist",
		op:   "clip.delete",
		args: `{"clip_id": "acl_z000000009"}`,
		code: command.CodeNotFound,
	},
	{
		name: "clip.duplicate onto a clip",
		op:   "clip.duplicate",
		args: `{"clip_id": "acl_c000000001", "start": 100}`,
		code: command.CodeOverlap,
	},
	{
		name: "clip.set_gain out of range",
		op:   "clip.set_gain",
		args: `{"clip_id": "acl_c000000001", "gain_db": 40}`,
		code: command.CodeValidation,
	},
	{
		name: "clip.set_fade longer than the clip",
		op:   "clip.set_fade",
		args: `{"clip_id": "acl_c000000001", "fade_in": 480001}`,
		code: command.CodeValidation,
	},
	{
		name: "clip.set_fade with nothing",
		op:   "clip.set_fade",
		args: `{"clip_id": "acl_c000000001"}`,
		code: command.CodeValidation,
	},
	{
		name: "clip.crossfade of the last clip",
		op:   "clip.crossfade",
		args: `{"clip_id": "acl_c000000001", "length": 100}`,
		code: command.CodeInvalidState,
	},
	{
		name: "clip.reverse of a clip that does not exist",
		op:   "clip.reverse",
		args: `{"clip_id": "acl_z000000009"}`,
		code: command.CodeNotFound,
	},
	{
		name: "clip.set_speed out of range",
		op:   "clip.set_speed",
		args: `{"clip_id": "acl_c000000001", "speed": 100}`,
		code: command.CodeValidation,
	},
	{
		name: "clip.set_speed that would overlap",
		op:   "clip.set_speed",
		args: `{"clip_id": "acl_c000000001", "speed": 500}`,
		code: command.CodeOverlap,
		setup: func(d *Document) {
			track(d, trkVoice).Clips = append(
				track(d, trkVoice).Clips,
				Clip{ID: "acl_c000000003", Asset: hashA, Start: 480000, Length: 1000, Speed: NormalSpeed},
			)
		},
	},
	{
		name:  "clip.remove_silences of a reversed clip",
		op:    "clip.remove_silences",
		args:  `{"clip_id": "acl_c000000001"}`,
		code:  command.CodeInvalidState,
		setup: func(d *Document) { clipOf(d, clipOne).Reverse = true },
	},
	{
		name: "envelope.set_point out of the lane range",
		op:   "envelope.set_point",
		args: `{"track_id": "atk_a000000001", "lane": "volume", "at": 0, "value": 50}`,
		code: command.CodeValidation,
	},
	{
		name:  "envelope.set_point on a locked track",
		op:    "envelope.set_point",
		args:  `{"track_id": "atk_a000000001", "lane": "pan", "at": 0, "value": 5}`,
		code:  command.CodeInvalidState,
		setup: func(d *Document) { track(d, trkVoice).Locked = true },
	},
	{
		name: "envelope.remove_point that is not there",
		op:   "envelope.remove_point",
		args: `{"track_id": "atk_a000000001", "lane": "volume", "at": 7}`,
		code: command.CodeNotFound,
	},
	{
		name: "fx.add of a kind that does not exist",
		op:   "fx.add",
		args: `{"target": "master", "kind": "flanger"}`,
		code: command.CodeValidation,
	},
	{
		name: "fx.add with a value out of range",
		op:   "fx.add",
		args: `{"target": "master", "kind": "compressor", "params": {"ratio": 99}}`,
		code: command.CodeValidation,
	},
	{
		name: "fx.add with a parameter the kind does not have",
		op:   "fx.add",
		args: `{"target": "master", "kind": "gate", "params": {"mix": 1}}`,
		code: command.CodeValidation,
	},
	{
		name: "fx.add on a track that does not exist",
		op:   "fx.add",
		args: `{"target": "atk_z000000009", "kind": "eq"}`,
		code: command.CodeNotFound,
	},
	{
		name: "fx.set with nothing", op: "fx.set", args: `{"fx_id": "afx_f000000001"}`, code: command.CodeValidation,
		setup: func(d *Document) { d.Master.Fx = []Fx{{ID: "afx_f000000001", Kind: FxLimiter, Enabled: true}} },
	},
	{
		name: "fx.set of an effect that does not exist",
		op:   "fx.set",
		args: `{"fx_id": "afx_z000000009", "enabled": false}`,
		code: command.CodeNotFound,
	},
	{
		name: "fx.move of an effect that does not exist",
		op:   "fx.move",
		args: `{"fx_id": "afx_z000000009", "index": 0}`,
		code: command.CodeNotFound,
	},
	{
		name: "fx.remove of an effect that does not exist",
		op:   "fx.remove",
		args: `{"fx_id": "afx_z000000009"}`,
		code: command.CodeNotFound,
	},
	{
		name: "fx.apply_preset on a track that does not exist",
		op:   "fx.apply_preset",
		args: `{"target": "atk_z000000009", "preset": "studio"}`,
		code: command.CodeNotFound,
	},
	{
		name: "master.set_target_lufs with nothing",
		op:   "master.set_target_lufs",
		args: `{}`,
		code: command.CodeValidation,
	},
	{
		name: "master.set_target_lufs with clear and a target",
		op:   "master.set_target_lufs",
		args: `{"clear": true, "target_lufs": -16}`,
		code: command.CodeValidation,
	},
	{
		name: "loudness.normalize with both a target and a preset",
		op:   "loudness.normalize",
		args: `{"target_lufs": -16, "preset": "youtube"}`,
		code: command.CodeValidation,
	},
	{name: "loudness.normalize with neither", op: "loudness.normalize", args: `{}`, code: command.CodeValidation},
	{
		name: "marker.add with a blank name",
		op:   "marker.add",
		args: `{"at": 0, "name": "  "}`,
		code: command.CodeValidation,
	},
	{
		name: "marker.add past the limit",
		op:   "marker.add",
		args: `{"at": 0, "name": "x"}`,
		code: command.CodeLimit,
		setup: func(d *Document) {
			for i := range MaxMarkers {
				d.Markers = append(d.Markers, Marker{ID: "amk_m" + pad(int64(i), 9), At: int64(i), Name: "m"})
			}
		},
	},
	{
		name:  "marker.set with nothing",
		op:    "marker.set",
		args:  `{"marker_id": "amk_m000000001"}`,
		code:  command.CodeValidation,
		setup: func(d *Document) { d.Markers = []Marker{{ID: "amk_m000000001", Name: "a"}} },
	},
	{
		name: "marker.remove of a marker that does not exist",
		op:   "marker.remove",
		args: `{"marker_id": "amk_z000000009"}`,
		code: command.CodeNotFound,
	},
}

func TestEveryCommandHasAValidAndAnErrorCase(t *testing.T) {
	seenValid, seenError := map[string]bool{}, map[string]bool{}

	for _, c := range validCases {
		seenValid[c.op] = true
	}

	for _, c := range errorCases {
		seenError[c.op] = true
	}

	for _, name := range Registry().Names() {
		if !seenValid[name] {
			t.Errorf("%s has no valid case", name)
		}

		if !seenError[name] {
			t.Errorf("%s has no error case", name)
		}
	}

	if n := len(Registry().Names()); n != 33 {
		t.Errorf("the catalogue has %d commands, SDD-026 section 3 says 33", n)
	}
}

func TestValidCases(t *testing.T) {
	for _, c := range validCases {
		t.Run(c.name, func(t *testing.T) {
			before := base(t)
			if c.setup != nil {
				c.setup(before)
			}

			if vs := Validate(before); len(vs) > 0 {
				t.Fatalf("the setup is invalid: %v", vs)
			}

			res, err := ApplyBatch(before, []command.Operation{op(c.op, c.args)}, testEnv())
			if err != nil {
				t.Fatalf("%v", err)
			}

			if vs := Validate(res.Doc); len(vs) > 0 {
				t.Fatalf("the result is invalid: %v", vs)
			}

			c.check(t, before, res.Doc, res.Effective[0])

			if res.NoOp() {
				t.Fatal("the batch was a no-op")
			}

			// Undo is exact, and redo is exact too (SDD-026 section 4).
			orig := canon(t, before)

			undone, skipped := ApplyPrimitives(res.Doc, res.Inverse, nil)
			if len(skipped) > 0 {
				t.Fatalf("the undo skipped %+v", skipped)
			}

			if got := canon(t, undone.Doc); got != orig {
				t.Fatalf("undo did not restore the document:\n got %s\nwant %s", got, orig)
			}

			redone, skipped := ApplyPrimitives(undone.Doc, undone.Inverse, nil)
			if len(skipped) > 0 || canon(t, redone.Doc) != canon(t, res.Doc) {
				t.Fatalf("redo did not restore the result (skipped %+v)", skipped)
			}

			// The same document and operations give the same result.
			again, err := ApplyBatch(before, []command.Operation{op(c.op, c.args)}, testEnv())
			if err != nil || canon(t, again.Doc) != canon(t, res.Doc) {
				t.Fatal("the result is not deterministic")
			}
		})
	}
}

func TestErrorCases(t *testing.T) {
	for _, c := range errorCases {
		t.Run(c.name, func(t *testing.T) {
			d := base(t)
			if c.setup != nil {
				c.setup(d)
			}

			before := canon(t, d)

			_, err := ApplyBatch(d, []command.Operation{op(c.op, c.args)}, testEnv())
			if got := errCode(err); got != c.code {
				t.Fatalf("code %q (%v), want %s", got, err, c.code)
			}

			if e := command.AsError(err); e.OpIndex == nil || *e.OpIndex != 0 {
				t.Fatalf("op_index %v", e.OpIndex)
			}

			if canon(t, d) != before {
				t.Fatal("a failed batch changed the document")
			}
		})
	}
}

func TestABatchFailsAsAWhole(t *testing.T) {
	d := base(t)
	before := canon(t, d)

	_, err := ApplyBatch(d, []command.Operation{
		op("track.mute", `{"track_id": "atk_a000000001", "mute": true}`),
		op("clip.delete", `{"clip_id": "acl_z000000009"}`),
	}, testEnv())

	e := command.AsError(err)
	if e.Code != command.CodeNotFound || e.OpIndex == nil || *e.OpIndex != 1 {
		t.Fatalf("error %+v", e)
	}

	if canon(t, d) != before {
		t.Fatal("the document changed")
	}
}

func TestNoOpBatchesCommitNothing(t *testing.T) {
	res := mustApply(t, base(t), op("track.mute", `{"track_id": "atk_a000000001", "mute": false}`))
	if !res.NoOp() {
		t.Fatalf("diff %v inverse %v", res.Diff, res.Inverse)
	}
}

func TestEmptyAndOversizedBatches(t *testing.T) {
	if _, err := ApplyBatch(base(t), nil, testEnv()); errCode(err) != command.CodeValidation {
		t.Fatalf("empty: %v", err)
	}

	ops := make([]command.Operation, MaxOps+1)
	for i := range ops {
		ops[i] = op("audio.set", `{"name": "x"}`)
	}

	if _, err := ApplyBatch(base(t), ops, testEnv()); errCode(err) != command.CodeLimit {
		t.Fatalf("oversized: %v", err)
	}
}

func TestAnUnknownOperationNamesTheKnownOnes(t *testing.T) {
	_, err := ApplyBatch(base(t), []command.Operation{op("layer.add_text", `{}`)}, testEnv())
	if errCode(err) != command.CodeUnknownCommand {
		t.Fatalf("got %v", err)
	}
}
