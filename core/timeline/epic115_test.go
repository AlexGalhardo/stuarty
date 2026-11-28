package timeline

import (
	"math"
	"slices"
	"testing"
)

func steady() *Stabilization {
	return &Stabilization{
		Smoothness: 50, MaxCropPct: 8, Zoom: 1.08, StartMS: 500, First: 30, Rate: Rational{Num: 30, Den: 1},
		Motion: EncodeMotion([]MotionSample{{}, {DX: 100, DY: -40, Rot: 1000}, {DX: 200, DY: 0, Rot: -500}}),
	}
}

func TestDecodeMotionRefusesWhatIsNotAMotion(t *testing.T) {
	many := make([]MotionSample, MaxMotionSamples+1)

	for name, text := range map[string]string{
		"empty": "", "not base64": "!!", "cut": EncodeMotion([]MotionSample{{DX: 1}})[:2], "long": EncodeMotion(many),
		"too far": EncodeMotion([]MotionSample{{DX: MaxMotionMove + 1}}),
		"turned":  EncodeMotion([]MotionSample{{Rot: -MaxMotionTurn - 1}}),
	} {
		if out, err := DecodeMotion(text); err == nil {
			t.Errorf("%s: %d samples, want an error", name, len(out))
		}
	}
}

func TestMotionAtReadsTheSampleOfThePicture(t *testing.T) {
	s := steady()

	samples, err := DecodeMotion(s.Motion)
	if err != nil {
		t.Fatal(err)
	}

	// Sample 0 is the sample 30 of an analysis that starts at 0.5 s: the picture at 1.5 s.
	for us, want := range map[int64]float64{
		0: 0, 1_500_000: 0, 1_516_667: 50, 1_533_000: 100, 1_533_900: 100, 1_566_667: 200, 9_000_000: 200,
	} {
		if dx, _, _ := s.motionAt(samples, us); math.Abs(dx-want) > 0.01 {
			t.Errorf("at %d us: dx %v, want %v", us, dx, want)
		}
	}
}

func TestSteadyFollowsTheFlipTheRotationAndTheCrop(t *testing.T) {
	s := steady()
	samples, _ := DecodeMotion(s.Motion)
	at := int64(1_533_333) // dx 100, dy -40, one degree

	for name, c := range map[string]struct {
		p            Picture
		dx, dy, turn float64
	}{
		"plain":   {Picture{Px: 2000}, 20, -8, 1},
		"flipped": {Picture{Px: 2000, FlipX: true}, -20, -8, -1},
		"both":    {Picture{Px: 2000, FlipX: true, FlipY: true}, -20, 8, 1},
		"turned":  {Picture{Px: 2000, Rot: 90}, 8, 20, 1},
		// The middle of the crop is 300 px right of the middle of the source: one degree takes it 5.236 px down.
		"cropped": {Picture{Px: 2000, OffX: 300}, 20 - 0.0457, -8 + 5.2357, 1},
	} {
		dx, dy, turn := s.Steady(samples, at, c.p)
		if math.Abs(dx-c.dx) > 0.001 || math.Abs(dy-c.dy) > 0.001 || turn != c.turn {
			t.Errorf("%s: (%v, %v) turned %v, want (%v, %v) turned %v", name, dx, dy, turn, c.dx, c.dy, c.turn)
		}
	}
}

// TestShownAtIsTheStartOfTheSourcePicture: a clip of 24 fps in a project of 30 shows a picture for more than one
// frame, and a correction must be the one of that picture.
func TestShownAtIsTheStartOfTheSourcePicture(t *testing.T) {
	it := &Item{Speed: Rational{Num: 1, Den: 1}, Duration: 30}
	a := &Asset{FrameRate: Rational{Num: 24, Den: 1}, FrameCount: 20}
	fps := Rational{Num: 30, Den: 1}

	for r, want := range map[int]int64{0: 0, 1: 0, 2: 41_666, 4: 125_000, 29: 791_666} {
		if got := it.ShownAt(a, fps, r); got != want {
			t.Errorf("frame %d: %d us, want %d", r, got, want)
		}
	}

	if got := it.ShownAt(&Asset{}, fps, 3); got != 100_000 {
		t.Errorf("with no rate: %d us, want 100000", got)
	}
}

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
				func(i *Item) { i.Stabilization = steady(); i.Stabilization.Zoom = 1.3 },
			)
		}, VShape},
		{"stabilization motion that is not one", func(d *Document) {
			editItem(d, clipID, func(i *Item) { i.Stabilization = steady(); i.Stabilization.Motion = "a" })
		}, VShape},
		{"stabilization rate above 30", func(d *Document) {
			editItem(d, clipID, func(i *Item) { i.Stabilization = steady(); i.Stabilization.Rate.Num = 31 })
		}, VShape},
		{"stabilization on a caption", func(d *Document) {
			editItem(d, capItemID, func(i *Item) { i.Stabilization = steady() })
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
		i.Stabilization = steady()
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
