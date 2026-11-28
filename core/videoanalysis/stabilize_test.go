package videoanalysis

import (
	"math"
	"slices"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/timeline"
)

func rate(n int) timeline.Rational { return timeline.Rational{Num: n, Den: 1} }

// layout is a clip that covers a frame of 1080 by 1920 exactly.
func layout() Layout { return NewLayout(1080, 1080, 1920, 540, 960, 0, 1080, 1920) }

// shake is the position of a pan of 2 px a sample with a jitter of up to 12 px, in ten-thousandths of 1080 px.
func shake(i int) int {
	jitter := []int{0, 9, -11, 6, -4, 12, -8, 3, -12, 7}

	return (i*2 + jitter[i%len(jitter)]) * Unit / 1080
}

// TestStabilizeRemovesJitter covers three seconds and two minutes at 30 samples a second: every sample keeps its
// correction, so a long clip is as steady as a short one.
func TestStabilizeRemovesJitter(t *testing.T) {
	for _, n := range []int{90, 3600} {
		cam := make([]CameraSample, n)
		for i := range cam {
			cam[i] = CameraSample{TMS: i * 1000 / 30, DX: shake(i)}
		}

		in := &StabilizeInput{
			Camera: cam, Rate: rate(30), ToUS: int64(n-1) * 1_000_000 / 30, Layout: layout(),
			Smoothness: 50, MaxCropPct: 25,
		}
		st := Stabilize(in)

		if len(st.Samples) != n || st.First != 0 || st.Kept != 1024 {
			t.Fatalf("%d samples from %d, kept %d, want all %d", len(st.Samples), st.First, st.Kept, n)
		}

		var worst float64

		for i := 16; i < n-16; i++ {
			got := float64(cam[i].DX+st.Samples[i].DX) * 1080 / Unit
			worst = max(worst, math.Abs(got-float64(i*2)))
		}

		if worst > 1 {
			t.Fatalf("%d samples: %.2f px of jitter left, want at most 1", n, worst)
		}

		if st.Zoom < 1 || st.Zoom > 1.25 {
			t.Errorf("zoom %v outside 1 to 1.25", st.Zoom)
		}

		if again := Stabilize(in); !slices.Equal(again.Samples, st.Samples) || again.Zoom != st.Zoom {
			t.Fatal("not deterministic")
		}

		text := timeline.EncodeMotion(st.Samples)

		back, err := timeline.DecodeMotion(text)
		if err != nil || !slices.Equal(back, st.Samples) {
			t.Fatalf("the motion does not survive its text: %v", err)
		}
	}
}

func TestStabilizeKeepsTheRangeTheClipPlays(t *testing.T) {
	cam := camera(100, func(i int) (int, int, int) { return shake(i), 0, 0 })
	whole := Stabilize(&StabilizeInput{
		Camera: cam, StartMS: 500, Rate: rate(10), FromUS: 500_000, ToUS: 10_400_000, Layout: layout(), Smoothness: 100,
		MaxCropPct: 25,
	})
	part := Stabilize(&StabilizeInput{
		Camera:     cam,
		StartMS:    500,
		Rate:       rate(10),
		FromUS:     2_530_000,
		ToUS:       4_010_000,
		Layout:     layout(),
		Smoothness: 100,
		MaxCropPct: 25,
	})

	if part.First != 20 || len(part.Samples) != 17 || !slices.Equal(part.Samples, whole.Samples[20:37]) {
		t.Fatalf("first %d, %d samples: want the samples 20 to 36 of the whole path", part.First, len(part.Samples))
	}
}

func TestStabilizeCapsTheZoom(t *testing.T) {
	run := func(smoothness, crop int, l Layout) Stabilization {
		return Stabilize(&StabilizeInput{
			Camera: camera(30, func(i int) (int, int, int) { return (i % 2) * 800, 0, 0 }),
			Rate:   rate(10), ToUS: 2_900_000, Layout: l, Smoothness: smoothness, MaxCropPct: crop,
		})
	}

	free, capped := run(100, 25, layout()), run(100, 2, layout())

	if capped.Zoom > 1.02 || capped.Kept >= 1024 || capped.Kept == 0 {
		t.Fatalf("capped zoom %v kept %d, want at most 1.02 and a part of the correction", capped.Zoom, capped.Kept)
	}

	if free.Zoom <= capped.Zoom || free.Kept != 1024 {
		t.Fatalf("free zoom %v kept %d is not the whole correction (capped %v)", free.Zoom, free.Kept, capped.Zoom)
	}

	if none := run(0, 8, layout()); none.Zoom != 1 || none.Samples[3] != (timeline.MotionSample{}) {
		t.Fatalf("smoothness 0 must change nothing, got zoom %v sample %v", none.Zoom, none.Samples[3])
	}

	// A wide clip with bands above and below it does not fill the frame: only what it covers has to stay covered.
	bands := NewLayout(1080, 1080, 608, 540, 960, 0, 1080, 1920)
	if st := run(100, 25, bands); st.Kept != 1024 || st.Zoom != free.Zoom {
		t.Fatalf("bands: zoom %v kept %d, want %v and 1024", st.Zoom, st.Kept, free.Zoom)
	}

	// A clip wider than the frame has room at its sides and needs no enlargement.
	if st := run(100, 0, NewLayout(3413, 3413, 1920, 540, 960, 0, 1080, 1920)); st.Kept != 1024 || st.Zoom != 1 {
		t.Fatalf("a wide clip: zoom %v kept %d, want 1 and 1024", st.Zoom, st.Kept)
	}
}
