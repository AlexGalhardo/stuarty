package analysis

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/timeline"
	"github.com/AlexGalhardo/stuarty/core/videoanalysis"
	"github.com/AlexGalhardo/stuarty/engine/ffmpeg"
	"github.com/AlexGalhardo/stuarty/engine/ingest/mediagen"
)

// The size of the pictures of the camera tests: what a 16:9 video is analysed at.
const (
	camW = CameraSide
	camH = CameraSide * 9 / 16
)

// texture is a picture with detail at every scale, as a function of the position, so a frame shifted or turned by
// any amount is computed exactly and not interpolated.
func texture(x, y float64) float64 {
	x, y = x/3, y/3
	v := 128 + 40*math.Sin(x*0.21+math.Sin(y*0.07)*2) + 30*math.Sin(y*0.17-x*0.05) + 20*math.Sin((x+y)*0.43) +
		15*math.Sin(x*0.9)*math.Sin(y*0.8)

	return min(max(v, 0), 255)
}

// frame draws the texture moved by (dx, dy) pixels and turned by rot radians about the middle.
func frame(dx, dy, rot float64) *Gray {
	g := &Gray{W: camW, H: camH, Pix: make([]byte, camW*camH)}
	cs, sn := math.Cos(rot), math.Sin(rot)

	for y := range g.H {
		for x := range g.W {
			// The content moved by (dx, dy) and turned by rot: invert both to find the source of a pixel.
			px, py := float64(x)-float64(g.W)/2-dx, float64(y)-float64(g.H)/2-dy
			sx, sy := px*cs+py*sn, -px*sn+py*cs
			g.Pix[y*g.W+x] = byte(texture(sx+float64(g.W)/2, sy+float64(g.H)/2))
		}
	}

	return g
}

func times(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i * 100
	}

	return out
}

// shakyX and shakyY are a pan of 1.5 px a frame with a shake of up to 12 px each way.
func shakyX(i int) float64 {
	return float64(i)*1.5 + []float64{0, 10.5, -6.75, 12, -9, 5.25, -12, 7.5, -3, 9}[i%10]
}

func shakyY(i int) float64 {
	return []float64{3, -6, 9, -10.5, 6, 1.5, -4.5, 9, -7.5, 3.75}[i%10]
}

func TestCameraTrackFollowsTheShake(t *testing.T) {
	n := 40
	frames := make([]*Gray, n)

	for i := range n {
		frames[i] = frame(shakyX(i), shakyY(i), 0)
	}

	cam := CameraTrack(frames, times(n))

	var worst float64

	for i := range n {
		dx, dy := float64(cam[i].DX)*camW/videoanalysis.Unit, float64(cam[i].DY)*camW/videoanalysis.Unit
		worst = max(worst, math.Abs(dx-(shakyX(i)-shakyX(0))), math.Abs(dy-(shakyY(i)-shakyY(0))))
	}

	if worst > 1 {
		t.Fatalf("the camera track is %.2f px off the true motion, want at most 1", worst)
	}

	t.Logf("worst error %.3f px of %d", worst, camW)
}

func TestStabilizeLeavesLessThanOnePixelOfJitter(t *testing.T) {
	n := 60
	frames := make([]*Gray, n)

	for i := range n {
		frames[i] = frame(shakyX(i), shakyY(i)/2, 0)
	}

	cam := CameraTrack(frames, times(n))
	st := videoanalysis.Stabilize(&videoanalysis.StabilizeInput{
		Camera: cam, Rate: timeline.Rational{Num: 10, Den: 1}, ToUS: int64(n-1) * 100_000,
		Layout:     videoanalysis.NewLayout(camW, camW, camH, camW/2, camH/2, 0, camW, camH),
		Smoothness: 100, MaxCropPct: 25,
	})

	// One window of the moving mean holds whole turns of the shake (10 pictures), so what is left is what the
	// estimate got wrong.
	var rawWorst, worst, left, n0 float64

	for i := 10; i < n-10; i++ {
		left += shakyX(i) - float64(i)*1.5 + float64(st.Samples[i].DX)*camW/videoanalysis.Unit
		n0++
	}

	for i := 10; i < n-10; i++ {
		shake := shakyX(i) - float64(i)*1.5
		rawWorst = max(rawWorst, math.Abs(shake))
		worst = max(worst, math.Abs(shake+float64(st.Samples[i].DX)*camW/videoanalysis.Unit-left/n0))
	}

	if worst > 1.2 || rawWorst < 5*worst {
		t.Fatalf("%.2f px of jitter left of %.2f, want at most 1.2 (0.2%% of the width)", worst, rawWorst)
	}
}

func TestCameraTrackSeesTheRotation(t *testing.T) {
	frames := []*Gray{frame(0, 0, 0), frame(0, 0, 0.02), frame(0, 0, 0.04)}
	cam := CameraTrack(frames, times(3))
	got := float64(cam[2].Rot) / 1000 * math.Pi / 180

	if math.Abs(got-0.04) > 0.004 {
		t.Fatalf("rotation %.4f rad, want 0.04", got)
	}
}

// TestCameraTrackOfASmallPicture is a picture too small for a smaller one: the search is on the picture itself.
func TestCameraTrackOfASmallPicture(t *testing.T) {
	frames := []*Gray{frame(0, 0, 0).shrink(3), frame(9, -6, 0).shrink(3)}

	if l := newLevel(frames[0]); l.f != 1 {
		t.Fatalf("factor %d for %d by %d, want 1", l.f, frames[0].W, frames[0].H)
	}

	cam := CameraTrack(frames, times(2))
	if dx := float64(cam[1].DX) * 192 / videoanalysis.Unit; math.Abs(dx-3) > 0.3 {
		t.Fatalf("dx %.2f, want 3", dx)
	}
}

// squares draws a textured square of side(i) pixels with its middle at (x(i), y(i)) on a moving background.
func squares(n int, side, x, y func(i int) float64) []*Gray {
	const w, h = TrackSide, TrackSide * 9 / 16

	frames := make([]*Gray, n)

	for i := range frames {
		g := &Gray{W: w, H: h, Pix: make([]byte, w*h)}
		half := side(i) / 2

		for p := range g.Pix {
			px, py := float64(p%w), float64(p/w)
			g.Pix[p] = byte(texture(px, py)/3 + 20)

			if u, v := (px-x(i))/half, (py-y(i))/half; math.Abs(u) < 1 && math.Abs(v) < 1 {
				g.Pix[p] = byte(180 + 40*math.Sin(u*5+1)*math.Cos(v*4) + 25*u)
			}
		}

		frames[i] = g
	}

	return frames
}

func boxAt(cx, cy, side float64) videoanalysis.Box {
	const w, h = TrackSide, TrackSide * 9 / 16

	return videoanalysis.Box{
		X: int((cx - side/2) * videoanalysis.Unit / w), Y: int((cy - side/2) * videoanalysis.Unit / h),
		Width: int(side * videoanalysis.Unit / w), Height: int(side * videoanalysis.Unit / h),
	}
}

func TestTrackBoxFollowsAMovingSquare(t *testing.T) {
	n := 60
	side := func(int) float64 { return 34 }
	x := func(i int) float64 { return 50 + float64(i)*3.7 }
	y := func(i int) float64 { return 90 + 33*math.Sin(float64(i)/9) }
	frames := squares(n, side, x, y)
	done := 0

	path, err := TrackBox(t.Context(), frames, times(n), 0, boxAt(x(0), y(0), 40), func(d int) { done = d })
	if err != nil || len(path) != n || done != n {
		t.Fatalf("path has %d samples, %d searched (%v), want %d", len(path), done, err, n)
	}

	for i, s := range path {
		gx, gy := float64(s.X)*TrackSide/videoanalysis.Unit, float64(s.Y)*float64(frames[0].H)/videoanalysis.Unit
		if math.Abs(gx-x(i)) > 1.5 || math.Abs(gy-y(i)) > 1.5 || s.Lost || s.Scale < 930 || s.Scale > 1070 {
			t.Fatalf("frame %d: (%.2f, %.2f) scale %d lost %v, want (%.2f, %.2f) scale 1000",
				i, gx, gy, s.Scale, s.Lost, x(i), y(i))
		}
	}

	// Drawn on a later frame the same square is followed backward as well.
	back, err := TrackBox(t.Context(), frames, times(n), 30, boxAt(x(30), y(30), 40), nil)
	if err != nil {
		t.Fatal(err)
	}

	if got := float64(back[5].X) * TrackSide / videoanalysis.Unit; math.Abs(got-x(5)) > 2 {
		t.Fatalf("backward: x %.2f at frame 5, want %.2f", got, x(5))
	}
}

// TestTrackBoxFollowsTheSize is a square that comes closer, to twice its size, and goes away again.
func TestTrackBoxFollowsTheSize(t *testing.T) {
	n := 60
	grow := func(i int) float64 { return 1 + math.Sin(float64(i)*math.Pi/59) }
	x := func(i int) float64 { return 140 + float64(i)/2 }
	y := func(int) float64 { return 90 }
	frames := squares(n, func(i int) float64 { return 34 * grow(i) }, x, y)

	path, err := TrackBox(t.Context(), frames, times(n), 0, boxAt(x(0), y(0), 34), nil)
	if err != nil {
		t.Fatal(err)
	}

	for i, s := range path {
		if want := grow(i) * 1000; s.Lost || math.Abs(float64(s.Scale)-want) > want*0.05 {
			t.Fatalf("frame %d: scale %d (lost %v), want about %.0f", i, s.Scale, s.Lost, want)
		}
	}
}

func TestTrackBoxKeepsTheLastPositionWhenTheObjectIsGone(t *testing.T) {
	frames := make([]*Gray, 6)

	for i := range frames {
		frames[i] = frame(0, 0, 0)
	}

	for i := 3; i < 6; i++ { // the picture becomes black: nothing matches
		clear(frames[i].Pix)
	}

	path, err := TrackBox(
		t.Context(), frames, times(6), 0, videoanalysis.Box{X: 4000, Y: 4000, Width: 1200, Height: 1500}, nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !path[4].Lost || path[4].X != path[2].X || path[4].Y != path[2].Y || path[4].Scale != path[2].Scale {
		t.Fatalf("frame 4 = %+v, want lost at the position of frame 2 = %+v", path[4], path[2])
	}
}

func TestTrackBoxStopsWhenItIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	frames := squares(
		30,
		func(int) float64 { return 34 },
		func(int) float64 { return 100 },
		func(int) float64 { return 90 },
	)
	searched := 0

	_, err := TrackBox(ctx, frames, times(30), 0, boxAt(100, 90, 40), func(done int) {
		searched = done
		if done == 5 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || searched != 5 {
		t.Fatalf("searched %d frames, err %v, want 5 and a cancelled context", searched, err)
	}
}

func TestHistogramLevels(t *testing.T) {
	var h Histogram

	pix := make([]byte, 0, 3*1000)
	for i := range 1000 {
		v := byte(i * 255 / 999)
		pix = append(pix, v, 128, 255-v)
	}

	h.AddRGB24(pix)
	l := h.Levels()

	if l.Samples != 1000 || l.R.P1 > 5 || l.R.P99 < 250 || l.G.P1 != 128 || l.G.P99 != 128 || l.B.P1 > 5 {
		t.Fatalf("levels %+v", l)
	}

	if l.R.P50 < 120 || l.R.P50 > 135 {
		t.Fatalf("median %d", l.R.P50)
	}
}

func input(analysis string) Input {
	in := Input{
		Analysis: analysis, Source: "a.mp4", WorkDir: &ffmpeg.RunDir{}, SrcW: 1920, SrcH: 1080, EndMS: 5000,
		Rate: timeline.Rational{Num: 10, Den: 1},
	}

	if analysis == videoanalysis.AnalysisTrack {
		in.AtMS, in.Box = 1000, &videoanalysis.Box{X: 100, Y: 100, Width: 500, Height: 500}
	}

	return in
}

func TestAnalyserSplitsTheStream(t *testing.T) {
	in := input(videoanalysis.AnalysisTrack)
	in.SrcW, in.SrcH, in.EndMS, in.AtMS = 2, 2, 100, 0
	a := newAnalyser(t.Context(), &in)

	for _, chunk := range [][]byte{{1, 2}, {3, 4, 5}, {6, 7, 8}, {9}} {
		if _, err := a.Write(chunk); err != nil {
			t.Fatal(err)
		}
	}

	if len(a.frames) != 2 || a.frames[0].Pix[0] != 1 || a.frames[1].Pix[0] != 5 || len(a.buf) != 1 {
		t.Fatalf("%d frames, rest %v", len(a.frames), a.buf)
	}

	if _, err := a.Write(make([]byte, 100)); err == nil {
		t.Fatal("more frames than the range holds must stop the run")
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := newAnalyser(ctx, &in).Write(make([]byte, 4)); !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled run must stop at a picture, got %v", err)
	}
}

// TestAnalyserKeepsOnlyWhatItNeeds: the camera and the levels are streamed, so their memory does not grow with the
// length of the range.
func TestAnalyserKeepsOnlyWhatItNeeds(t *testing.T) {
	for _, analysis := range []string{videoanalysis.AnalysisStabilize, videoanalysis.AnalysisColor} {
		in := input(analysis)
		a := newAnalyser(t.Context(), &in)

		for range 20 {
			if _, err := a.Write(make([]byte, a.size)); err != nil {
				t.Fatal(err)
			}
		}

		if len(a.frames) != 0 || cap(a.buf) > 4*a.size || a.n != 20 {
			t.Errorf("%s keeps %d frames and %d bytes after %d pictures", analysis, len(a.frames), cap(a.buf), a.n)
		}
	}
}

func TestInputValidate(t *testing.T) {
	good := input(videoanalysis.AnalysisTrack)

	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}

	if w, h := good.Size(); w != 320 || h != 180 || good.Frames() != 51 {
		t.Fatalf("size %d by %d, frames %d", w, h, good.Frames())
	}

	for name, mut := range map[string]func(in *Input){
		"rate":      func(in *Input) { in.Rate.Num = 31 },
		"no rate":   func(in *Input) { in.Rate = timeline.Rational{} },
		"range":     func(in *Input) { in.EndMS = 0 },
		"too long":  func(in *Input) { in.EndMS = 400_000 },
		"box":       func(in *Input) { in.Box.Width = 20000 },
		"at":        func(in *Input) { in.AtMS = 9000 },
		"analysis":  func(in *Input) { in.Analysis = "blur" },
		"no source": func(in *Input) { in.Source = "" },
	} {
		in := good
		box := *good.Box
		in.Box = &box
		mut(&in)

		if err := in.Validate(); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

// TestMemoryIsBoundedWhateverTheAspect covers the pictures a hostile file may declare.
func TestMemoryIsBoundedWhateverTheAspect(t *testing.T) {
	for _, size := range [][2]int{{1920, 1080}, {1080, 1920}, {1080, 1080}, {1, 16384}, {16384, 1}, {16384, 16384}, {3, 5}} {
		for _, analysis := range []string{
			videoanalysis.AnalysisStabilize, videoanalysis.AnalysisTrack, videoanalysis.AnalysisColor,
		} {
			in := input(analysis)
			in.SrcW, in.SrcH = size[0], size[1]
			w, h := in.Size()

			if w < 2 || h < 2 || w%2 != 0 || h%2 != 0 || w > CameraSide || h > CameraSide {
				t.Errorf("%v %s: analysed at %d by %d", size, analysis, w, h)
			}

			if analysis == videoanalysis.AnalysisTrack && in.Limit()*w*h > MaxTrackBytes {
				t.Errorf("%v: %d pictures of %d by %d pass the limit", size, in.Limit(), w, h)
			}
		}
	}
}

func TestSampleRate(t *testing.T) {
	r := func(num, den int) timeline.Rational { return timeline.Rational{Num: num, Den: den} }

	for _, c := range []struct {
		src   timeline.Rational
		limit int
		want  timeline.Rational
	}{
		{r(30, 1), 30, r(30, 1)},
		{r(30000, 1001), 30, r(30000, 1001)},
		{r(60000, 1001), 30, r(30000, 1001)},
		{r(60, 1), 15, r(15, 1)},
		{r(24, 1), 30, r(24, 1)},
		{r(25, 1), 15, r(25, 2)},
		{r(120, 1), 30, r(30, 1)},
		{r(1, 2), 30, r(1, 2)},
		{r(0, 1), 12, r(12, 1)},
	} {
		if got := SampleRate(c.src, c.limit); got != c.want || !timeline.ValidSampleRate(got) {
			t.Errorf("SampleRate(%v, %d) = %v, want %v", c.src, c.limit, got, c.want)
		}
	}
}

// TestRunOnARealClip decodes a real clip with the pinned FFmpeg and runs the three analyses. It skips when no
// pinned FFmpeg is installed (STUARTY_TEST_FFMPEG_DIR).
func TestRunOnARealClip(t *testing.T) {
	dir := os.Getenv("STUARTY_TEST_FFMPEG_DIR")
	if dir == "" {
		t.Skip("no pinned FFmpeg: set STUARTY_TEST_FFMPEG_DIR") // verify:env-skip no pinned FFmpeg on this machine
	}

	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}

	in, err := ffmpeg.Discover(
		context.Background(),
		ffmpeg.Config{FFmpegPath: filepath.Join(dir, name), CPUCount: runtime.NumCPU()},
	)
	if err != nil || in.Info.License.Name != "lgpl" {
		t.Skip("FFmpeg is not the pinned LGPL build") // verify:env-skip not the pinned build
	}

	ws := t.TempDir()

	r, err := ffmpeg.NewRunner(in, ws)
	if err != nil {
		t.Fatal(err)
	}

	artifacts := filepath.Join(ws, "artifacts", "aa")
	if err := os.MkdirAll(artifacts, 0o700); err != nil {
		t.Fatal(err)
	}

	gen := mediagen.Gen{Dir: artifacts, Run: func(ctx context.Context, d string, args ...string) (string, error) {
		res, err := in.FFmpeg.Run(ctx, d, args...)

		return res.Stderr, err
	}}

	clip, err := gen.Clip(context.Background(), "clip.mp4", 320, 180, 10, 3)
	if err != nil {
		t.Fatal(err)
	}

	run, err := r.NewRunDir("analysis-test")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = run.Remove() })

	for _, analysis := range []string{
		videoanalysis.AnalysisStabilize, videoanalysis.AnalysisColor, videoanalysis.AnalysisTrack,
	} {
		in := input(analysis)
		in.Source, in.InputDirs, in.WorkDir = clip, []string{artifacts}, run
		in.SrcW, in.SrcH, in.EndMS = 320, 180, 3000

		a, err := Run(context.Background(), r, &in)
		if err != nil {
			t.Fatalf("%s: %v", analysis, err)
		}

		if err := a.Validate(); err != nil {
			t.Fatalf("%s: %v", analysis, err)
		}

		again, err := Run(context.Background(), r, &in)
		if err != nil {
			t.Fatal(err)
		}

		if !reflect.DeepEqual(a, again) {
			t.Fatalf("%s: not deterministic", analysis)
		}

		if analysis == videoanalysis.AnalysisColor && a.Levels.Samples < 1000 {
			t.Fatalf("levels over %d pixels", a.Levels.Samples)
		}
	}

	// A still picture has levels too.
	still := filepath.Join(artifacts, "still.png")
	picture := image.NewRGBA(image.Rect(0, 0, 64, 48))

	for p := range 64 * 48 {
		picture.SetRGBA(p%64, p/64, color.RGBA{R: 200, G: 100, B: 50, A: 255})
	}

	file, err := os.Create(still)
	if err != nil {
		t.Fatal(err)
	}

	if err := errors.Join(png.Encode(file, picture), file.Close()); err != nil {
		t.Fatal(err)
	}

	levels := input(videoanalysis.AnalysisColor)
	levels.Source, levels.InputDirs, levels.WorkDir = still, []string{artifacts}, run
	levels.SrcW, levels.SrcH, levels.EndMS, levels.Rate = 64, 48, StillMS, StillRate

	if a, err := Run(context.Background(), r, &levels); err != nil || a.Validate() != nil ||
		math.Abs(float64(a.Levels.R.P50-200)) > 2 || math.Abs(float64(a.Levels.B.P50-50)) > 2 {
		t.Fatalf("a still picture: %+v, %v", a, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	stopped := input(videoanalysis.AnalysisStabilize)
	stopped.Source, stopped.InputDirs, stopped.WorkDir = clip, []string{artifacts}, run
	stopped.SrcW, stopped.SrcH, stopped.EndMS = 320, 180, 3000
	stopped.Progress = func(int, int) { cancel() }

	if _, err := Run(ctx, r, &stopped); !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled run returned %v", err)
	}
}
