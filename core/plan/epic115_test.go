package plan

import (
	"math"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/timeline"
)

// TestCreatorTransitionFactors pins the values of the creator transitions (SDD-004 §3.17) at progress 1/10 (frame 0
// of a transition of 9 frames) and 1/10 of the way out.
func TestCreatorTransitionFactors(t *testing.T) {
	t.Parallel()

	const p = 0.1

	s := 1 - (1-p)*(1-p)*(1-p)
	sm := p * p * (3 - 2*p)
	s5 := 1 - math.Pow(1-p, 5)

	for _, tc := range []struct {
		kind, dir          string
		scale, opacity, cx float64
		cy                 float64
	}{
		{"zoom_in", "", 1 + 1.5*(1-s), p, 540, 960},
		{"zoom_out", "", 0.25 + 0.75*s, p, 540, 960},
		{"slide_push", "", 1, 1, 540 - (1-sm)*1080, 960},
		{"slide_push", "down", 1, 1, 540, 960 + (1-sm)*1920},
		{"whip_pan", "right", 1, p, 540 + (1-s5)*1080, 960},
		{"light_leak", "", 1, p, 540, 960},
		{"glitch", "", 1, 1, 540, 960},
	} {
		d := newDoc()
		c := clip("itm_v", trkBottom, 0, 30)
		c.TransitionIn = &timeline.Transition{Kind: tc.kind, Duration: 9, Direction: tc.dir}
		put(d, c)

		l := Frame(d, 0).Layers[0]
		near := func(x, y float64) bool { return math.Abs(x-y) <= 0.0015 }
		if !near(l.Scale, tc.scale) || !near(l.Opacity, tc.opacity) || !near(l.CX, tc.cx) || !near(l.CY, tc.cy) {
			t.Errorf("%s %s: scale %v opacity %v at (%v, %v), want %v %v at (%v, %v)", tc.kind, tc.dir,
				l.Scale, l.Opacity, l.CX, l.CY, round3(tc.scale), round3(tc.opacity), round3(tc.cx), round3(tc.cy))
		}
	}
}

func TestCreatorTransitionsThatDrawPixels(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		kind, want, dir string
	}{
		{"glitch", "glitch", ""},
		{"light_leak", "light_leak", ""},
		{"whip_pan", "whip", "up"},
		{"whip_pan", "whip", ""},
	} {
		d := newDoc()
		c := clip("itm_v", trkBottom, 0, 30)
		c.TransitionOut = &timeline.Transition{Kind: tc.kind, Duration: 9, Direction: tc.dir}
		put(d, c)

		tr := Frame(d, 29).Layers[0].Transition
		if tr == nil || tr.Kind != tc.want || tr.Edge != "out" || tr.P != 6554 {
			t.Fatalf("%s: transition %+v, want kind %s edge out p 6554", tc.kind, tr, tc.want)
		}

		if tc.want == "whip" && tr.Direction == "" {
			t.Errorf("%s: a whip carries its direction, left when absent", tc.kind)
		}

		if tc.want != "whip" && tr.Direction != "" {
			t.Errorf("%s: no direction expected, got %q", tc.kind, tr.Direction)
		}
	}

	for _, kind := range []string{"zoom_in", "zoom_out", "slide_push"} {
		d := newDoc()
		c := clip("itm_v", trkBottom, 0, 30)
		c.TransitionIn = &timeline.Transition{Kind: kind, Duration: 9}
		put(d, c)

		if tr := Frame(d, 0).Layers[0].Transition; tr != nil {
			t.Errorf("%s changes values only, got %+v", kind, tr)
		}
	}
}

func TestLiftGammaGainReachesTheGrade(t *testing.T) {
	t.Parallel()

	d := newDoc()
	c := clip("itm_v", trkBottom, 0, 30)
	c.LGG = &timeline.LiftGammaGain{Lift: &timeline.RGB{B: 8}}
	put(d, c)

	g := Frame(d, 0).Layers[0].Grade
	if g == nil || g.LGG == nil || g.LGG.Lift == nil || g.LGG.Lift.B != 8 {
		t.Fatalf("grade %+v", g)
	}
}

// TestSpeedMappingIsExactAtEveryFrameRate compares the source frame of every frame of a ramp with the integral of
// its speed, computed step by step, for the presets and for a ramp with every easing up to 16x, at three frame
// rates of the project and two of the video. The window the preview reads has the same frames.
func TestSpeedMappingIsExactAtEveryFrameRate(t *testing.T) {
	t.Parallel()

	one := func(n, d int) timeline.Rational { return timeline.Rational{Num: n, Den: d} }
	curves := map[string][]timeline.SpeedPoint{"eased": {
		{T: 0, Speed: one(1, 1), Easing: "ease_in"},
		{T: 0.3, Speed: one(16, 1), Easing: "ease_out"},
		{T: 0.6, Speed: one(1, 4), Easing: "ease_in_out"},
		{T: 1, Speed: one(3, 1)},
	}}

	for _, p := range timeline.SpeedRampPresets {
		curves[p.Name] = timeline.SpeedRampCurve(p.Name)
	}

	for name, curve := range curves {
		for _, fps := range []int{24, 30, 60} {
			for _, source := range []timeline.Rational{one(fps, 1), one(30000, 1001)} {
				const duration, steps = 97, 400

				d := newDoc()
				d.Settings.FPS = one(fps, 1)
				it := timeline.NewItem("itm_av", timeline.ItemClip, trkBottom, 0, duration)
				it.Asset, it.SourceIn = "ast_v", 7
				it.SpeedCurve, it.Speed = curve, timeline.CurveMean(curve)
				d.Assets["ast_v"] = timeline.Asset{
					ID:         "ast_v",
					Kind:       timeline.AssetVideo,
					FrameRate:  source,
					FrameCount: 100000,
					Width:      1080,
					Height:     1920,
				}
				put(d, it)

				planner, window := NewPlanner(d, Options{}), Window(d, 0, duration)
				read := 0.0

				for r := range duration {
					// The exact mapping is a floor, so a rounding of the sum may only matter next to a whole number.
					pos := 7 + math.Floor(read+1e-4)
					got := planner.Frame(r).Layers[0].SourceFrame

					if math.Abs(read-math.Round(read)) > 1e-3 {
						ratio := float64(source.Num) / float64(source.Den*fps)
						if want := int(math.Floor(pos*ratio + 1e-9)); got != want {
							t.Fatalf("%s at %d fps of %v: frame %d shows %d, want %d", name, fps, source, r, got, want)
						}
					}

					if s := window.Layers[0].SourceSeconds[r]; math.Abs(
						s*float64(source.Num)/float64(source.Den)-float64(got),
					) > 0.6 {
						t.Fatalf(
							"%s at %d fps: the window shows %v s at frame %d, the plan source frame %d",
							name,
							fps,
							s,
							r,
							got,
						)
					}

					for k := range steps {
						read += speedAt(curve, (float64(r)+(float64(k)+0.5)/steps)/duration) / steps
					}
				}

				if mean := float64(it.Speed.Num) / float64(it.Speed.Den); math.Abs(read/duration-mean) > 1e-4 {
					t.Errorf("%s: the mean speed is %v, the integral says %v", name, mean, read/duration)
				}
			}
		}
	}
}

// speedAt is the speed of a curve at the fraction u of the item, in floating point.
func speedAt(curve []timeline.SpeedPoint, u float64) float64 {
	i := 0
	for i+2 < len(curve) && u > curve[i+1].T {
		i++
	}

	a, b := curve[i], curve[i+1]
	from, to := float64(a.Speed.Num)/float64(a.Speed.Den), float64(b.Speed.Num)/float64(b.Speed.Den)

	return from + (to-from)*timeline.Ease(a.Easing, (u-a.T)/(b.T-a.T))
}

// TestStabilizationMovesEveryFrame is a clip of 40 seconds with another correction at every picture: each frame of
// the plan, and of the window the preview reads, has the one of the picture it shows, over the keyframes of the
// clip, after a trim and at another speed.
func TestStabilizationMovesEveryFrame(t *testing.T) {
	t.Parallel()

	samples := make([]timeline.MotionSample, 1200)
	for i := range samples {
		samples[i] = timeline.MotionSample{DX: (i%7 - 3) * 20, DY: (i%5 - 2) * 10, Rot: (i%3 - 1) * 500}
	}

	for name, edit := range map[string]func(it *timeline.Item){
		"plain": func(*timeline.Item) {},
		"keyframes": func(it *timeline.Item) {
			it.Keyframes = timeline.Keyframes{"x": {timeline.NewKeyframe(0, 500), timeline.NewKeyframe(900, 600)}}
		},
		"trimmed": func(it *timeline.Item) { it.SourceIn, it.Duration = 200, 700 },
		"ramp": func(it *timeline.Item) {
			it.SpeedCurve, it.Duration = timeline.SpeedRampCurve("montage"), 600
			it.Speed = timeline.CurveMean(it.SpeedCurve)
		},
		"reverse": func(it *timeline.Item) { it.Reverse = true },
	} {
		d := newDoc()
		it := timeline.NewItem("itm_av", timeline.ItemClip, trkBottom, 0, 900)
		it.Asset = audioClip(d).Asset
		a := d.Assets["ast_v"]
		a.FrameCount = 1200
		d.Assets["ast_v"] = a

		edit(&it)
		put(d, it)
		plain := NewPlanner(d, Options{})

		steady := it
		steady.Stabilization = &timeline.Stabilization{
			Zoom: 1.1, Rate: timeline.Rational{Num: 30, Den: 1}, Motion: timeline.EncodeMotion(samples),
		}
		after := newDoc()
		after.Assets = d.Assets
		put(after, steady)
		planned, window := NewPlanner(after, Options{}), Window(after, 300, 330)

		for r := range it.Duration {
			was, now := plain.Frame(r).Layers[0], planned.Frame(r).Layers[0]
			s := samples[was.SourceFrame]
			dx, dy := float64(s.DX)*was.W/timeline.MotionUnit, float64(s.DY)*was.W/timeline.MotionUnit

			if math.Abs(now.CX-was.CX-dx) > 0.002 || math.Abs(now.CY-was.CY-dy) > 0.002 ||
				now.Rotation != float64(s.Rot)/1000 || math.Abs(now.W-was.W*1.1) > 0.002 ||
				math.Abs(now.H-was.H*1.1) > 0.002 {
				t.Fatalf("%s, frame %d (source %d): %+v, was %+v", name, r, was.SourceFrame, now, was)
			}

			if r >= 300 && r < 330 {
				if l := window.Layers[0]; l.CX[r-300] != now.CX || l.CY[r-300] != now.CY ||
					l.Rotation[r-300] != now.Rotation {
					t.Fatalf("%s: the window differs from the plan at frame %d", name, r)
				}
			}
		}
	}
}

func TestLGGTable(t *testing.T) {
	t.Parallel()

	id := timeline.LGGTable(0, 0, 0)
	for x := range id {
		if int(id[x]) != x {
			t.Fatalf("the identity table moves %d to %d", x, id[x])
		}
	}

	// The entries 0, 15, ..., 255 that web/resources/js/editor/preview/grade.test.ts pins for the preview.
	for _, c := range []struct {
		wheels [3]int
		want   [18]uint8
	}{
		{[3]int{40, -30, 60}, [18]uint8{19, 32, 47, 62, 78, 94, 112, 130, 148, 168, 188, 209, 231, 253, 255, 255, 255, 255}},
		{[3]int{-55, 80, -45}, [18]uint8{0, 0, 0, 8, 31, 53, 74, 93, 112, 129, 145, 161, 175, 188, 200, 210, 220, 229}},
	} {
		table := timeline.LGGTable(c.wheels[0], c.wheels[1], c.wheels[2])
		for i, want := range c.want {
			if table[i*15] != want {
				t.Errorf("%v: %d -> %d, want %d", c.wheels, i*15, table[i*15], want)
			}
		}
	}

	if up := timeline.LGGTable(0, 0, 100); up[100] <= 100 || up[255] != 255 {
		t.Errorf("gain 100: 100 -> %d, 255 -> %d", up[100], up[255])
	}

	if down := timeline.LGGTable(0, 0, -100); down[200] >= 120 {
		t.Errorf("gain -100 halves the picture: 200 -> %d", down[200])
	}

	if lift := timeline.LGGTable(100, 0, 0); lift[0] <= 0 || lift[255] != 255 {
		t.Errorf("lift 100: 0 -> %d, 255 -> %d", lift[0], lift[255])
	}

	if gamma := timeline.LGGTable(0, 100, 0); gamma[128] <= 128 || gamma[0] != 0 || gamma[255] != 255 {
		t.Errorf("gamma 100: 128 -> %d", gamma[128])
	}

	if gamma := timeline.LGGTable(0, -100, 0); gamma[128] >= 128 {
		t.Errorf("gamma -100: 128 -> %d", gamma[128])
	}
}

// audioClip is a clip with sound that starts at frame 60 and reads source frame 60 on.
func audioClip(d *timeline.Document) timeline.Item {
	it := timeline.NewItem("itm_av", timeline.ItemClip, trkBottom, 60, 90)
	it.Asset, it.SourceIn = "ast_v", 60
	d.Assets["ast_v"] = timeline.Asset{
		ID: "ast_v", Kind: timeline.AssetVideo, FrameRate: timeline.Rational{Num: 30, Den: 1}, FrameCount: 900,
		HasAudio: true, Width: 1080, Height: 1920,
	}

	return it
}

func TestJAndLCutsWidenTheAudioSource(t *testing.T) {
	t.Parallel()

	d := newDoc()
	it := audioClip(d)
	put(d, it)

	plain := Audio(d, 0, 400)
	if len(plain) != 1 || plain[0].StartSample != 60*1600 || plain[0].Samples != 90*1600 ||
		plain[0].SourceStart != 60*1600 {
		t.Fatalf("plain source %+v", plain)
	}

	it.AudioLead, it.AudioTail = 30, 15
	it.FadeIn, it.FadeOut = 10, 10
	put(d, it)

	src := Audio(d, 0, 400)
	if len(src) != 1 {
		t.Fatalf("sources %+v", src)
	}

	a := src[0]
	if a.StartSample != 30*1600 || a.SourceStart != 30*1600 || a.Samples != (30+90+15)*1600 {
		t.Errorf("J and L cut: start %d source %d samples %d", a.StartSample, a.SourceStart, a.Samples)
	}

	// The fades are counted from the ends of the longer window.
	first, last := a.Gain[0], a.Gain[len(a.Gain)-1]
	if first.Gain != 0 || last.Gain != 0 {
		t.Errorf("the fade-in starts at silence and the fade-out ends in it: %+v ... %+v", first, last)
	}

	if mid := a.Gain[1]; mid.Sample != 10*1600 || mid.Gain != 1 {
		t.Errorf("the fade-in ends %d samples in, at gain %v", mid.Sample, mid.Gain)
	}

	// A window that holds only the lead is still a source: the sound is heard before the picture.
	if only := Audio(d, 30, 60); len(only) != 1 || only[0].Samples != 30*1600 || only[0].SourceStart != 30*1600 {
		t.Errorf("lead only: %+v", only)
	}

	// The window of the preview has the same extent.
	w := Window(d, 0, 200)
	if len(w.Audio) != 1 || w.Audio[0].First != 30 || w.Audio[0].Last != 164 || w.Audio[0].SourceSeconds != 1 {
		t.Errorf("window audio: %+v", w.Audio)
	}
}

func TestJCutBelowTheSourceStartOfAFasterClip(t *testing.T) {
	t.Parallel()

	d := newDoc()
	it := audioClip(d)
	it.Speed, it.Duration, it.AudioLead = timeline.Rational{Num: 2, Den: 1}, 45, 15
	put(d, it)

	// 15 frames of lead at 2x read 30 source frames before source_in.
	a := Audio(d, 0, 400)[0]
	if a.StartSample != 45*1600 || a.SourceStart != 30*1600 {
		t.Errorf("start %d source %d, want %d and %d", a.StartSample, a.SourceStart, 45*1600, 30*1600)
	}
}
