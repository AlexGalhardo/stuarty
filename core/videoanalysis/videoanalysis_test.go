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
		EndMS: 1000, Rate: rate(10), Camera: camera(5, func(int) (int, int, int) { return 0, 0, 0 }),
	}
	if err := good.Validate(); err != nil {
		t.Fatalf("a valid camera track: %v", err)
	}

	for name, mut := range map[string]func(a *Artifact){
		"version":         func(a *Artifact) { a.Version = 2 },
		"analysis":        func(a *Artifact) { a.Analysis = "blur" },
		"rate":            func(a *Artifact) { a.Rate = rate(31) },
		"a missing one":   func(a *Artifact) { a.Camera = append(a.Camera[:1], a.Camera[2:]...) },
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
	path := []PathSample{{TMS: 0, X: 2500, Y: 5000, Scale: 1000}, {TMS: 1000, X: 7500, Y: 5000, Scale: 2000}}
	ms := []int{0, 500, 1000, 2000}
	poses := make([]Pose, len(ms))

	for i := range poses {
		poses[i] = Pose{CX: 540, CY: 960, K: 1, CropW: 1080, CropH: 1920}
	}

	poses[3].K = 2 // the source clip is drawn twice as large at the last frame
	in := &AttachInput{Path: path, AssetMS: ms, Pose: poses, SrcW: 1080, SrcH: 1920, OffsetY: -100}
	x, y, size := Attach(in)
	want := []float64{540 - 270, 540, 540 + 270, 540 + 540}
	wantSize := []float64{1, 1.5, 2, 4}

	for i := range want {
		if math.Abs(x[i]-want[i]) > 1e-9 || math.Abs(y[i]-860) > 1e-9 || math.Abs(size[i]-wantSize[i]) > 1e-9 {
			t.Errorf(
				"frame %d = (%v, %v) size %v, want (%v, 860) size %v",
				i,
				x[i],
				y[i],
				size[i],
				want[i],
				wantSize[i],
			)
		}
	}

	in.AssetMS, in.Pose, in.OffsetY = ms[:1], poses[:1], 0
	poses[0].Rot = 90

	// The point is 270 px left of the centre; a quarter turn clockwise puts it above it.
	if x, y, _ = Attach(in); math.Abs(x[0]-540) > 1e-6 || math.Abs(y[0]-(960-270)) > 1e-6 {
		t.Errorf("rotated point = (%v, %v)", x[0], y[0])
	}

	if fx, fy := poses[0].Fraction(x[0], y[0]); math.Abs(fx-0.25) > 1e-9 || math.Abs(fy-0.5) > 1e-9 {
		t.Errorf("the point is at (%v, %v) of the picture, want (0.25, 0.5)", fx, fy)
	}

	poses[0].Rot, poses[0].FlipX = 0, true

	if x, _, _ = Attach(in); math.Abs(x[0]-(540+270)) > 1e-9 {
		t.Errorf("a mirrored clip draws the point at %v, want %v", x[0], 540+270)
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
