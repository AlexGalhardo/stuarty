package videoanalysis

import (
	"errors"
	"fmt"

	"github.com/AlexGalhardo/stuarty/core/timeline"
)

// The constants of the artifact (SDD-004 §3.19).
const (
	Version  = 1
	Provider = "stuarty-analysis-1"
	// Unit is the denominator of a position: ten-thousandths of the source frame.
	Unit = 10000
	// MaxSamples bounds a track: 10 minutes at 30 samples a second.
	MaxSamples = 18000
	// MaxSide bounds the size of the source a track names.
	MaxSide = 16384
	// MaxBytes bounds the stored artifact.
	MaxBytes = 5 << 20
)

// The three analyses.
const (
	AnalysisStabilize = "stabilize"
	AnalysisTrack     = "track"
	AnalysisColor     = "color"
)

// Source is the pixel size of the video that was analysed.
type Source struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// CameraSample is the motion of the picture since the first analysed frame: DX and DY in ten-thousandths of
// the source width, Rot in thousandths of a degree, clockwise.
type CameraSample struct {
	TMS int `json:"t_ms"`
	DX  int `json:"dx"`
	DY  int `json:"dy"`
	Rot int `json:"rot"`
}

// PathSample is the centre of the tracked box at TMS, in ten-thousandths of the source frame, and Scale its size in
// thousandths of the box that was drawn. Score is 0 to 1000 (how well the patch matched) and Lost says the patch was
// not found, so the last good position and size are kept.
type PathSample struct {
	TMS   int  `json:"t_ms"`
	X     int  `json:"x"`
	Y     int  `json:"y"`
	Scale int  `json:"scale"`
	Score int  `json:"score"`
	Lost  bool `json:"lost,omitempty"`
}

// Box is a rectangle of the source frame in ten-thousandths of its size.
type Box struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Levels are the 1st, 50th and 99th percentile of one channel, 0 to 255.
type Levels struct {
	P1  int `json:"p1"`
	P50 int `json:"p50"`
	P99 int `json:"p99"`
}

// ColorLevels are the levels of the three channels over `Samples` analysed pixels.
type ColorLevels struct {
	Samples int    `json:"samples"`
	R       Levels `json:"r"`
	G       Levels `json:"g"`
	B       Levels `json:"b"`
}

// Artifact is the content of videoanalysis-1-<variant>.json. Rate is the samples a second.
type Artifact struct {
	Version  int               `json:"version"`
	Analysis string            `json:"analysis"`
	Provider string            `json:"provider"`
	Source   Source            `json:"source"`
	StartMS  int               `json:"start_ms"`
	EndMS    int               `json:"end_ms"`
	Rate     timeline.Rational `json:"rate"`
	Camera   []CameraSample    `json:"camera,omitempty"`
	Box      *Box              `json:"box,omitempty"`
	AtMS     int               `json:"at_ms,omitempty"`
	Path     []PathSample      `json:"path,omitempty"`
	Levels   *ColorLevels      `json:"levels,omitempty"`
}

// MinPathScale and MaxPathScale bound the size of a tracked object, in thousandths of the box that was drawn.
const (
	MinPathScale = 250
	MaxPathScale = 4000
)

// ErrInvalid is wrapped by every error of Validate.
var ErrInvalid = errors.New("invalid video analysis")

func bad(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// Validate checks the artifact the way a command needs it: the version and the analysis, the sizes, the
// times that strictly increase, and every value inside its range.
func (a *Artifact) Validate() error {
	switch {
	case a.Version != Version:
		return bad("version %d, want %d", a.Version, Version)
	case a.Source.Width < 1 || a.Source.Height < 1 || a.Source.Width > MaxSide || a.Source.Height > MaxSide:
		return bad("the source size is outside the limits")
	case !timeline.ValidSampleRate(a.Rate):
		return bad("rate is above 0 and at most 30")
	case a.StartMS < 0 || a.EndMS <= a.StartMS:
		return bad("the range is empty")
	}

	switch a.Analysis {
	case AnalysisStabilize:
		return a.validateCamera()
	case AnalysisTrack:
		return a.validatePath()
	case AnalysisColor:
		return a.validateLevels()
	}

	return bad("analysis %q is not stabilize, track or color", a.Analysis)
}

func (a *Artifact) validateCamera() error {
	if len(a.Camera) < 2 || len(a.Camera) > MaxSamples {
		return bad("a camera track has 2 to %d samples", MaxSamples)
	}

	for i, s := range a.Camera {
		if i > 0 && s.TMS <= a.Camera[i-1].TMS {
			return bad("camera times must increase")
		}

		if s.TMS < a.StartMS || s.TMS > a.EndMS {
			return bad("camera sample %d is outside the range", i)
		}

		// A correction is found by the position of its sample (Stabilize), so every picture has its sample.
		if want := a.StartMS + i*1000*a.Rate.Den/a.Rate.Num; abs(s.TMS-want) > 1 {
			return bad("camera sample %d is at %d ms, not %d", i, s.TMS, want)
		}

		if abs(s.DX) > 10*Unit || abs(s.DY) > 10*Unit || abs(s.Rot) > 90_000 {
			return bad("camera sample %d is out of range", i)
		}
	}

	return nil
}

func (a *Artifact) validatePath() error {
	if len(a.Path) < 2 || len(a.Path) > MaxSamples {
		return bad("a path has 2 to %d samples", MaxSamples)
	}

	if b := a.Box; b == nil || b.Width < 1 || b.Height < 1 || b.X < 0 || b.Y < 0 || b.X+b.Width > Unit ||
		b.Y+b.Height > Unit {
		return bad("the box is not inside the frame")
	}

	for i, s := range a.Path {
		if i > 0 && s.TMS <= a.Path[i-1].TMS {
			return bad("path times must increase")
		}

		if s.TMS < a.StartMS || s.TMS > a.EndMS {
			return bad("path sample %d is outside the range", i)
		}

		if s.X < 0 || s.X > Unit || s.Y < 0 || s.Y > Unit || s.Score < 0 || s.Score > 1000 ||
			s.Scale < MinPathScale || s.Scale > MaxPathScale {
			return bad("path sample %d is out of range", i)
		}
	}

	return nil
}

func (a *Artifact) validateLevels() error {
	l := a.Levels
	if l == nil || l.Samples < 1 {
		return bad("a colour analysis has levels over at least one pixel")
	}

	for _, c := range []Levels{l.R, l.G, l.B} {
		if c.P1 < 0 || c.P99 > 255 || c.P1 > c.P50 || c.P50 > c.P99 {
			return bad("the levels of a channel are 0 to 255 and increase")
		}
	}

	return nil
}

func abs(v int) int {
	if v < 0 {
		return -v
	}

	return v
}
