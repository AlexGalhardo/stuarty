package analysis

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/videoanalysis"
	"github.com/AlexGalhardo/stuarty/engine/ffmpeg"
	"github.com/AlexGalhardo/stuarty/engine/ingest/mediagen"
)

// texture is a picture with detail at every scale, as a function of the position, so a frame shifted or turned by
// any amount is computed exactly and not interpolated.
func texture(x, y float64) float64 {
	v := 128 + 40*math.Sin(x*0.21+math.Sin(y*0.07)*2) + 30*math.Sin(y*0.17-x*0.05) + 20*math.Sin((x+y)*0.43) +
		15*math.Sin(x*0.9)*math.Sin(y*0.8)

	return min(max(v, 0), 255)
}

// frame draws the texture moved by (dx, dy) pixels and turned by rot radians about the middle, 192 by 108.
func frame(dx, dy, rot float64) *Gray {
	g := &Gray{W: Width, H: 108, Pix: make([]byte, Width*108)}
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

func TestCameraTrackFollowsTheShake(t *testing.T) {
	// A pan of 1.5 px a frame with a shake of up to 4 px each way, 40 frames.
	n := 40
	jx := []float64{0, 3.5, -2.25, 4, -3, 1.75, -4, 2.5, -1, 3}
	jy := []float64{1, -2, 3, -3.5, 2, 0.5, -1.5, 3, -2.5, 1.25}
	frames := make([]*Gray, n)
	truth := make([]float64, n)

	for i := range n {
		x, y := float64(i)*1.5+jx[i%len(jx)], jy[i%len(jy)]
		truth[i] = x
		frames[i] = frame(x, y, 0)
	}

	cam := CameraTrack(frames, times(n))

	var worst float64

	for i := range n {
		got := float64(cam[i].DX) * Width / videoanalysis.Unit
		worst = max(worst, math.Abs(got-(truth[i]-truth[0])))
	}

	if worst > 1 {
		t.Fatalf("the camera track is %.2f px off the true motion, want at most 1", worst)
	}
}

func TestStabilizeLeavesLessThanOnePixelOfJitter(t *testing.T) {
	n := 60
	jx := []float64{0, 3.5, -2.25, 4, -3, 1.75, -4, 2.5, -1, 3}
	frames := make([]*Gray, n)

	for i := range n {
		frames[i] = frame(float64(i)*1.0+jx[i%len(jx)], jx[(i+4)%len(jx)]/2, 0)
	}

	cam := CameraTrack(frames, times(n))
	ms := make([]int, n)

	for i := range ms {
		ms[i] = i * 100
	}

	st := videoanalysis.Stabilize(&videoanalysis.StabilizeInput{
		Camera:     cam,
		AssetMS:    ms,
		FPS:        10,
		Smoothness: 100,
		MaxCropPct: 25,
		Layout: videoanalysis.Layout{
			K:      1,
			SrcW:   Width,
			DrawW:  Width * 1.5,
			DrawH:  108 * 1.5,
			FrameW: Width,
			FrameH: 108,
		},
	})

	radius := 10

	var rawWorst, worst float64

	for i := radius; i < n-radius; i++ {
		raw := float64(cam[i].DX) * Width / videoanalysis.Unit
		want := float64(i) // the intended pan
		rawWorst = max(rawWorst, math.Abs(raw-want))
		worst = max(worst, math.Abs(raw+st.DX[i]-want))
	}

	if worst > 1 {
		t.Fatalf("%.2f px of jitter left, want at most 1 (it was %.2f)", worst, rawWorst)
	}

	if rawWorst < 2*worst {
		t.Fatalf("the shake went from %.2f to %.2f px: not reduced enough", rawWorst, worst)
	}
}

func TestCameraTrackSeesTheRotation(t *testing.T) {
	frames := []*Gray{frame(0, 0, 0), frame(0, 0, 0.02), frame(0, 0, 0.04)}
	cam := CameraTrack(frames, times(3))
	got := float64(cam[2].Rot) / 1000 * math.Pi / 180

	if math.Abs(got-0.04) > 0.008 {
		t.Fatalf("rotation %.4f rad, want 0.04", got)
	}
}

func TestTrackBoxFollowsAMovingSquare(t *testing.T) {
	n := 60
	frames := make([]*Gray, n)
	cx := make([]float64, n)

	for i := range n {
		g := &Gray{W: Width, H: 108, Pix: make([]byte, Width*108)}

		for p := range g.Pix {
			g.Pix[p] = byte(texture(float64(p%Width)*0.3, float64(p/Width)*0.3)/2 + 30)
		}

		cx[i] = math.Floor(30 + float64(i)*2.2) // the square is drawn on whole pixels
		cy := 54 + 20*math.Sin(float64(i)/9)

		for y := int(cy) - 10; y < int(cy)+10; y++ {
			for x := int(cx[i]) - 10; x < int(cx[i])+10; x++ {
				g.Pix[y*Width+x] = byte(200 + ((x-int(cx[i])+20)*7+(y-int(cy)+20)*3)%50)
			}
		}

		frames[i] = g
	}

	// The box drawn on frame 0 around the square.
	box := videoanalysis.Box{
		X: (30 - 12) * videoanalysis.Unit / Width, Y: (54 - 12) * videoanalysis.Unit / 108,
		Width: 24 * videoanalysis.Unit / Width, Height: 24 * videoanalysis.Unit / 108,
	}
	path := TrackBox(frames, times(n), 0, box)

	if len(path) != n {
		t.Fatalf("path has %d samples, want %d", len(path), n)
	}

	for i, s := range path {
		got := float64(s.X) * Width / videoanalysis.Unit
		if math.Abs(got-cx[i]) > 1.5 || s.Lost {
			t.Fatalf("frame %d: x %.2f, want %.2f (lost %v)", i, got, cx[i], s.Lost)
		}
	}

	// Drawn on a later frame the same square is followed backward as well.
	later := videoanalysis.Box{
		X:      (int(cx[30]) - 12) * videoanalysis.Unit / Width,
		Y:      box.Y,
		Width:  box.Width,
		Height: box.Height,
	}
	back := TrackBox(frames, times(n), 30, later)

	if got := float64(back[5].X) * Width / videoanalysis.Unit; math.Abs(got-cx[5]) > 2 {
		t.Fatalf("backward: x %.2f at frame 5, want %.2f", got, cx[5])
	}
}

func TestTrackBoxKeepsTheLastPositionWhenTheObjectIsGone(t *testing.T) {
	frames := make([]*Gray, 6)

	for i := range frames {
		frames[i] = frame(0, 0, 0)
	}

	for i := 3; i < 6; i++ { // the picture becomes a flat grey: nothing matches
		for p := range frames[i].Pix {
			frames[i].Pix[p] = 0
		}
	}

	path := TrackBox(frames, times(6), 0, videoanalysis.Box{X: 4000, Y: 4000, Width: 1200, Height: 1500})

	if !path[4].Lost || path[4].X != path[2].X || path[4].Y != path[2].Y {
		t.Fatalf("frame 4 = %+v, want lost at the position of frame 2 = %+v", path[4], path[2])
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

func TestFrameSinkSplitsTheStream(t *testing.T) {
	s := &frameSink{size: 4, max: 3}

	for _, chunk := range [][]byte{{1, 2}, {3, 4, 5}, {6, 7, 8}, {9}} {
		if _, err := s.Write(chunk); err != nil {
			t.Fatal(err)
		}
	}

	if len(s.frames) != 2 || s.frames[1][0] != 5 || len(s.buf) != 1 {
		t.Fatalf("frames %v rest %v", s.frames, s.buf)
	}

	over := &frameSink{size: 1, max: 1}
	if _, err := over.Write([]byte{1, 2}); err == nil {
		t.Fatal("more frames than the range holds must stop the run")
	}
}

func TestInputValidate(t *testing.T) {
	run := &ffmpeg.RunDir{}
	good := Input{
		Analysis: videoanalysis.AnalysisTrack,
		Source:   "a.mp4",
		WorkDir:  run,
		SrcW:     1920,
		SrcH:     1080,
		EndMS:    5000,
		FPS:      10,
		AtMS:     1000,
		Box:      &videoanalysis.Box{X: 100, Y: 100, Width: 500, Height: 500},
	}

	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}

	if good.Height() != 108 || good.Frames() != 51 {
		t.Fatalf("height %d frames %d", good.Height(), good.Frames())
	}

	for name, mut := range map[string]func(in *Input){
		"fps":       func(in *Input) { in.FPS = 31 },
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

	base := Input{
		Source:    clip,
		InputDirs: []string{artifacts},
		WorkDir:   run,
		SrcW:      320,
		SrcH:      180,
		EndMS:     3000,
		FPS:       10,
	}

	for _, analysis := range []string{videoanalysis.AnalysisStabilize, videoanalysis.AnalysisColor, videoanalysis.AnalysisTrack} {
		in := base
		in.Analysis = analysis
		in.Box, in.AtMS = &videoanalysis.Box{X: 3000, Y: 3000, Width: 2000, Height: 2000}, 0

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

		if len(a.Camera) != len(again.Camera) || len(a.Path) != len(again.Path) {
			t.Fatalf("%s: not deterministic", analysis)
		}

		if analysis == videoanalysis.AnalysisColor && a.Levels.Samples < 1000 {
			t.Fatalf("levels over %d pixels", a.Levels.Samples)
		}
	}
}
