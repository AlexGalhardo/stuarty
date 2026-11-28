package videoanalysis

import (
	"math"

	"github.com/AlexGalhardo/stuarty/core/timeline"
)

// Layout says how a clip is drawn in the frame (SDD-004 §3.4), the numbers a stabilization needs: Px is the project
// pixels that the width of the source takes, DrawW and DrawH the drawn size of the cropped clip, and Left, Top,
// Right and Bottom the part of the frame the clip covers, from the middle of the clip. The corrected picture keeps
// covering that part.
type Layout struct {
	Px                       float64
	DrawW, DrawH             float64
	Left, Top, Right, Bottom float64
}

// NewLayout is the layout of a clip drawn w by h pixels around (cx, cy) in a frame of fw by fh pixels. A turned
// clip keeps the middle of the frame covered, as far as it did.
func NewLayout(px, w, h, cx, cy, rot, fw, fh float64) Layout {
	l := Layout{Px: px, DrawW: w, DrawH: h}

	if rot != 0 {
		l.Right, l.Bottom = min(w, fw)/2, min(h, fh)/2
		l.Left, l.Top = -l.Right, -l.Bottom

		return l
	}

	l.Left, l.Right = max(-cx, -w/2), min(fw-cx, w/2)
	l.Top, l.Bottom = max(-cy, -h/2), min(fh-cy, h/2)

	if l.Left >= l.Right || l.Top >= l.Bottom { // out of the frame: nothing to keep covered
		l.Left, l.Right, l.Top, l.Bottom = 0, 0, 0, 0
	}

	return l
}

// StabilizeInput is what the stabilization of a clip needs (SDD-004 §3.19).
type StabilizeInput struct {
	Camera  []CameraSample
	StartMS int
	// Rate is the samples a second of the analysis.
	Rate timeline.Rational
	// FromUS and ToUS are the first and the last instant of the asset that the clip shows, in microseconds.
	FromUS, ToUS int64
	Layout       Layout
	Smoothness   int
	MaxCropPct   int
}

// Stabilization is the correction of every sample of the range the clip plays, from sample First of the analysis
// on, the constant enlargement that hides the borders, and how much of the whole correction it kept, in 1/1024.
type Stabilization struct {
	First   int
	Samples []timeline.MotionSample
	Zoom    float64
	Kept    int
}

// Stabilize computes the correction of a clip (SDD-004 §3.19): the smoothed path of the camera minus the path
// itself, at every sample of the analysis, so no shake is lost however long the clip is. It is deterministic: the
// same input gives the same numbers.
func Stabilize(in *StabilizeInput) Stabilization {
	n := len(in.Camera)
	raw := [3][]float64{make([]float64, n), make([]float64, n), make([]float64, n)}

	for i, s := range in.Camera {
		raw[0][i], raw[1][i], raw[2][i] = float64(s.DX), float64(s.DY), float64(s.Rot)
	}

	radius := int(math.Round(float64(in.Smoothness) * float64(in.Rate.Num) / float64(in.Rate.Den) / 100))

	var comp [3][]float64

	for k := range comp {
		comp[k] = movingMean(raw[k], radius)
		for i := range comp[k] {
			comp[k][i] -= raw[k][i]
		}
	}

	first, last := sampleAt(in, in.FromUS, false), sampleAt(in, in.ToUS, true)

	for k := range comp {
		comp[k] = comp[k][first : last+1]
	}

	out := Stabilization{First: first, Kept: 1024}
	capZoom := 1 + float64(in.MaxCropPct)/100

	if requiredZoom(&comp, 1, &in.Layout) > capZoom {
		lo, hi := 0, 1024 // the largest part, in 1/1024, that fits
		for lo < hi {
			mid := (lo + hi + 1) / 2
			if requiredZoom(&comp, float64(mid)/1024, &in.Layout) <= capZoom {
				lo = mid
			} else {
				hi = mid - 1
			}
		}

		out.Kept = lo
	}

	k := float64(out.Kept) / 1024
	out.Samples = make([]timeline.MotionSample, len(comp[0]))

	for i := range out.Samples {
		out.Samples[i] = timeline.MotionSample{
			DX:  bounded(comp[0][i]*k, timeline.MaxMotionMove),
			DY:  bounded(comp[1][i]*k, timeline.MaxMotionMove),
			Rot: bounded(comp[2][i]*k, timeline.MaxMotionTurn),
		}
	}

	out.Zoom = min(math.Ceil(requiredZoom(&comp, k, &in.Layout)*1000)/1000, capZoom)

	return out
}

func bounded(v float64, limit int) int {
	return int(min(max(math.Round(v), -float64(limit)), float64(limit)))
}

// sampleAt is the sample at or before the instant us (or at or after it, with up), kept inside the analysis.
func sampleAt(in *StabilizeInput, us int64, up bool) int {
	num := (us - int64(in.StartMS)*1000) * int64(in.Rate.Num)
	den := 1_000_000 * int64(in.Rate.Den)

	if up {
		num += den - 1
	}

	return int(min(max(num/den, 0), int64(len(in.Camera)-1)))
}

// movingMean is the mean of v over the frames i-r to i+r, the window shortened near the ends so that it stays
// inside v.
func movingMean(v []float64, r int) []float64 {
	out := make([]float64, len(v))
	if r <= 0 {
		copy(out, v)
		return out
	}

	pre := make([]float64, len(v)+1)
	for i, x := range v {
		pre[i+1] = pre[i] + x
	}

	for i := range v {
		w := min(r, i, len(v)-1-i)
		out[i] = (pre[i+w+1] - pre[i-w]) / float64(2*w+1)
	}

	return out
}

// requiredZoom is the least z >= 1 for which the part of the frame the clip covers stays inside the clip drawn z
// times larger after the correction scaled by k. The sides are kept one by one, so a clip that is not in the
// middle of the frame needs no more than the side it is short of.
func requiredZoom(c *[3][]float64, k float64, l *Layout) float64 {
	z := 1.0
	px := l.Px * k / Unit

	for i := range c[0] {
		dx, dy := c[0][i]*px, c[1][i]*px
		sn, cs := math.Sincos(c[2][i] * k / 1000 * math.Pi / 180)

		for _, cx := range [2]float64{l.Left, l.Right} {
			for _, cy := range [2]float64{l.Top, l.Bottom} {
				x, y := cx-dx, cy-dy
				z = max(z, 2*math.Abs(x*cs+y*sn)/l.DrawW, 2*math.Abs(-x*sn+y*cs)/l.DrawH)
			}
		}
	}

	return z
}
