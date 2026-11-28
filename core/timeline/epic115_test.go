package timeline

import (
	"slices"
	"testing"
)

func TestValidateEpic115Fields(t *testing.T) {
	cases := []invalidCase{
		{"lgg channel above 100", func(d *Document) {
			editItem(d, clipID, func(i *Item) { i.LGG = &LiftGammaGain{Lift: &RGB{R: 101}} })
		}, VShape},
		{"lgg group of zeros", func(d *Document) {
			editItem(d, clipID, func(i *Item) { i.LGG = &LiftGammaGain{Gain: &RGB{}} })
		}, VShape},
		{"lgg with no group", func(d *Document) {
			editItem(d, clipID, func(i *Item) { i.LGG = &LiftGammaGain{} })
		}, VShape},
		{"lgg on a caption", func(d *Document) {
			editItem(d, capItemID, func(i *Item) { i.LGG = &LiftGammaGain{Gain: &RGB{R: 5}} })
		}, VShape},
		{"audio lead on a caption", func(d *Document) {
			editItem(d, capItemID, func(i *Item) { i.AudioLead = 3 })
		}, VShape},
		{"audio lead before the timeline", func(d *Document) {
			editItem(d, clipID, func(i *Item) { i.AudioLead = 5 }) // the clip starts at frame 0
		}, VShape},
		{"audio lead before the source", func(d *Document) {
			editItem(d, clipID, func(i *Item) { i.Start, i.AudioLead, i.SourceIn = 100, 61, 60 })
		}, VSourceRange},
		{"audio tail past the source", func(d *Document) {
			editItem(d, clipID, func(i *Item) { i.AudioTail = 700 }) // 60 + 150 + 700 > 900
		}, VSourceRange},
		{"audio tail on a reversed clip", func(d *Document) {
			editItem(d, clipID, func(i *Item) { i.AudioTail, i.Reverse = 5, true })
		}, VShape},
		{"audio tail on a clip without sound", func(d *Document) {
			editAsset(d, func(a *Asset) { a.HasAudio = false })
			editItem(d, clipID, func(i *Item) { i.AudioTail = 5 })
		}, VShape},
		{"stabilization zoom above 1.25", func(d *Document) {
			editItem(
				d,
				clipID,
				func(i *Item) { i.Stabilization = &Stabilization{Smoothness: 50, MaxCropPct: 8, Zoom: 1.3} },
			)
		}, VShape},
		{"stabilization on a caption", func(d *Document) {
			editItem(
				d,
				capItemID,
				func(i *Item) { i.Stabilization = &Stabilization{Smoothness: 50, MaxCropPct: 8, Zoom: 1} },
			)
		}, VShape},
		{"unknown transition kind", func(d *Document) {
			editItem(d, clipID, func(i *Item) { i.TransitionIn = &Transition{Kind: "page_curl", Duration: 5} })
		}, VShape},
		{"direction on a glitch", func(d *Document) {
			editItem(
				d,
				clipID,
				func(i *Item) { i.TransitionIn = &Transition{Kind: "glitch", Duration: 5, Direction: "up"} },
			)
		}, VShape},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := base(t)
			c.edit(d)

			if got := codesOf(Validate(d)); !slices.Contains(got, c.want) {
				t.Errorf("codes %v, want %s\n%v", got, c.want, Validate(d))
			}
		})
	}

	d := base(t)
	editItem(d, clipID, func(i *Item) {
		i.Start, i.AudioLead, i.AudioTail = 60, 30, 20
		i.LGG = &LiftGammaGain{Lift: &RGB{B: 8}, Gamma: &RGB{G: -10}, Gain: &RGB{R: 100, G: -100}}
		i.Stabilization = &Stabilization{Smoothness: 50, MaxCropPct: 8, Zoom: 1.08}
		i.TransitionIn = &Transition{Kind: "slide_push", Duration: 5, Direction: "up"}
		i.TransitionOut = &Transition{Kind: "light_leak", Duration: 5}
	})
	editItem(d, capItemID, func(i *Item) { i.TrackAttach = &TrackAttach{Source: clipID} })

	if vs := Validate(d); len(vs) != 0 {
		t.Fatalf("a document with the new fields is valid, got %v", vs)
	}

	// The new fields survive the canonical encoding and a copy.
	back := mustDecode(t, Canonical(d))
	got := back.Items[clipID]

	if got.LGG == nil || got.LGG.Gain.R != 100 || got.AudioLead != 30 || got.Stabilization.Zoom != 1.08 ||
		back.Items[capItemID].TrackAttach.Source != clipID {
		t.Fatalf("round trip lost a field: %+v", got)
	}

	if cp := CloneItem(got); cp.LGG == got.LGG || cp.LGG.Lift == got.LGG.Lift {
		t.Fatal("CloneItem shares the wheels")
	}
}

func TestSpeedRampPresetsAreValidCurves(t *testing.T) {
	if len(SpeedRampPresets) != 6 {
		t.Fatalf("%d presets, want 6", len(SpeedRampPresets))
	}

	for _, p := range SpeedRampPresets {
		curve := SpeedRampCurve(p.Name)
		if msg := CurveError(curve); msg != "" {
			t.Errorf("%s: %s", p.Name, msg)
		}
	}

	if SpeedRampCurve("rocket") != nil {
		t.Error("an unknown preset has no curve")
	}

	// The mean of the montage ramp, by hand: 0.15 + 0.525 + 0.525 + 0.15 = 1.35 = 27/20.
	if m := CurveMean(SpeedRampCurve("montage")); m != (Rational{Num: 27, Den: 20}) {
		t.Errorf("montage mean %v, want 27/20", m)
	}
}
