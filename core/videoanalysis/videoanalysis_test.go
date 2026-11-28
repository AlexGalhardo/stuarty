package videoanalysis

import (
	"errors"
	"math"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/timeline"
)

func camera(n int, f func(i int) (dx, dy, rot int)) []CameraSample {
	out := make([]CameraSample, n)
	for i := range out {
		dx, dy, rot := f(i)
		out[i] = CameraSample{TMS: i * 100, DX: dx, DY: dy, Rot: rot}
	}

	return out
}

func TestValidate(t *testing.T) {
	good := Artifact{
		Version: Version, Analysis: AnalysisStabilize, Provider: Provider, Source: Source{Width: 1920, Height: 1080},
		EndMS: 1000, FPS: 10, Camera: camera(5, func(int) (int, int, int) { return 0, 0, 0 }),
	}
	if err := good.Validate(); err != nil {
		t.Fatalf("a valid camera track: %v", err)
	}

	for name, mut := range map[string]func(a *Artifact){
		"version":         func(a *Artifact) { a.Version = 2 },
		"analysis":        func(a *Artifact) { a.Analysis = "blur" },
		"fps":             func(a *Artifact) { a.FPS = 31 },
		"empty range":     func(a *Artifact) { a.EndMS = 0 },
		"one sample":      func(a *Artifact) { a.Camera = a.Camera[:1] },
		"times":           func(a *Artifact) { a.Camera[2].TMS = a.Camera[1].TMS },
		"out of range":    func(a *Artifact) { a.Camera[1].DX = 11 * Unit },
		"outside range":   func(a *Artifact) { a.Camera[4].TMS = 5000 },
		"color no levels": func(a *Artifact) { a.Analysis = AnalysisColor },
		"track no box":    func(a *Artifact) { a.Analysis = AnalysisTrack },
	} {
		a := good
		a.Camera = append([]CameraSample(nil), good.Camera...)
		mut(&a)

		if err := a.Validate(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
}

func layout() Layout {
	return Layout{K: 1, SrcW: 1080, DrawW: 1080, DrawH: 1920, FrameW: 1080, FrameH: 1920}
}

func TestStabilizeRemovesJitter(t *testing.T) {
	// A pan of 2 px per frame with a +-12 px jitter: after the compensation the picture moves smoothly.
	n := 90
	jitter := []int{0, 9, -11, 6, -4, 12, -8, 3, -12, 7}
	cam := camera(n, func(i int) (int, int, int) { return (i*2*Unit/1080 + jitter[i%len(jitter)]*Unit/1080), 0, 0 })
	ms := make([]int, n)

	for i := range ms {
		ms[i] = i * 100
	}

	in := &StabilizeInput{Camera: cam, AssetMS: ms, FPS: 10, Layout: layout(), Smoothness: 60, MaxCropPct: 25}
	st := Stabilize(in)

	var worst float64

	for i := 6; i < n-6; i++ {
		raw := float64(cam[i].DX) * 1080 / Unit
		got := raw + st.DX[i]
		want := float64(i * 2)
		worst = max(worst, math.Abs(got-want))
	}

	if worst > 1.5 {
		t.Fatalf("residual jitter %.2f px, want at most 1.5", worst)
	}

	if st.Zoom < 1 || st.Zoom > 1.25 {
		t.Errorf("zoom %v outside 1 to 1.25", st.Zoom)
	}

	again := Stabilize(in)
	for i := range st.DX {
		if st.DX[i] != again.DX[i] || st.Rot[i] != again.Rot[i] {
			t.Fatalf("not deterministic at frame %d", i)
		}
	}
}

func TestStabilizeCapsTheZoom(t *testing.T) {
	n := 30
	cam := camera(n, func(i int) (int, int, int) { return (i % 2) * 800, 0, 0 })
	ms := make([]int, n)

	for i := range ms {
		ms[i] = i * 100
	}

	l := layout()
	free := Stabilize(&StabilizeInput{Camera: cam, AssetMS: ms, FPS: 10, Layout: l, Smoothness: 100, MaxCropPct: 25})
	capped := Stabilize(&StabilizeInput{Camera: cam, AssetMS: ms, FPS: 10, Layout: l, Smoothness: 100, MaxCropPct: 2})

	if capped.Zoom > 1.02 {
		t.Fatalf("capped zoom %v, want at most 1.02", capped.Zoom)
	}

	if free.Zoom <= capped.Zoom {
		t.Fatalf("free zoom %v is not above the capped %v", free.Zoom, capped.Zoom)
	}

	none := Stabilize(&StabilizeInput{Camera: cam, AssetMS: ms, FPS: 10, Layout: l, Smoothness: 0, MaxCropPct: 8})
	if none.Zoom != 1 || none.DX[3] != 0 {
		t.Fatalf("smoothness 0 must change nothing, got zoom %v dx %v", none.Zoom, none.DX[3])
	}
}

func TestSimplify(t *testing.T) {
	v := make([]float64, 300)
	for i := range v {
		v[i] = math.Sin(float64(i)/7) * 20
	}

	keep, e := Simplify(v, 0.05, 96)
	if len(keep) > 96 || keep[0] != 0 || keep[len(keep)-1] != 299 {
		t.Fatalf("kept %d points, first %d last %d", len(keep), keep[0], keep[len(keep)-1])
	}

	if e <= 0 || e > 5 {
		t.Fatalf("max error %v", e)
	}

	line := []float64{0, 1, 2, 3, 4}
	if keep, e = Simplify(line, 0.01, 96); len(keep) != 2 || e != 0 {
		t.Fatalf("a straight line keeps 2 points, got %v error %v", keep, e)
	}
}

func TestAttachFollowsThePath(t *testing.T) {
	path := []PathSample{{TMS: 0, X: 2500, Y: 5000}, {TMS: 1000, X: 7500, Y: 5000}}
	ms := []int{0, 500, 1000, 2000}
	poses := make([]Pose, len(ms))

	for i := range poses {
		poses[i] = Pose{CX: 540, CY: 960, K: 1, CropW: 1080, CropH: 1920}
	}

	x, y := Attach(&AttachInput{Path: path, AssetMS: ms, Pose: poses, SrcW: 1080, SrcH: 1920, OffsetY: -100})
	want := []float64{540 - 270, 540, 540 + 270, 540 + 270}

	for i := range want {
		if math.Abs(x[i]-want[i]) > 1e-9 || math.Abs(y[i]-860) > 1e-9 {
			t.Errorf("frame %d = (%v, %v), want (%v, 860)", i, x[i], y[i], want[i])
		}
	}

	poses[0].Rot = 90
	x, y = Attach(&AttachInput{Path: path, AssetMS: ms[:1], Pose: poses[:1], SrcW: 1080, SrcH: 1920})

	// The point is 270 px left of the centre; a quarter turn clockwise puts it above it.
	if math.Abs(x[0]-540) > 1e-6 || math.Abs(y[0]-(960-270)) > 1e-6 {
		t.Errorf("rotated point = (%v, %v)", x[0], y[0])
	}
}

func TestSolveColor(t *testing.T) {
	neutral := &ColorLevels{Samples: 10, R: Levels{16, 128, 240}, G: Levels{16, 128, 240}, B: Levels{16, 128, 240}}
	if w := SolveColor(neutral, 100); !w.Zero() {
		t.Errorf("a picture on its targets needs no wheel, got %+v", w)
	}

	cool := &ColorLevels{Samples: 10, R: Levels{10, 100, 200}, G: Levels{16, 128, 235}, B: Levels{30, 160, 250}}
	w := SolveColor(cool, 100)

	if w.Gain[0] <= w.Gain[2] {
		t.Errorf("the red whites must gain more than the blue ones: %+v", w)
	}

	for c, lv := range [3]Levels{cool.R, cool.G, cool.B} {
		hi := timeline.LGGTable(w.Lift[c], w.Gamma[c], w.Gain[c])[lv.P99]
		if d := int(hi) - targetWhite; d < -6 || d > 6 {
			t.Errorf("channel %d white lands on %d, want about %d", c, hi, targetWhite)
		}
	}

	half := SolveColor(cool, 50)
	for c := range 3 {
		if half.Gain[c] != scaleStrength(w.Gain[c], 50) {
			t.Errorf("strength 50 on gain %d: %d", c, half.Gain[c])
		}
	}

	if scaleStrength(-3, 50) != -2 || scaleStrength(3, 50) != 2 || scaleStrength(1, 40) != 0 {
		t.Error("scaleStrength must round half away from zero")
	}
}
