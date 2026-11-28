package timeline

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"math"
)

// The limits of the motion of a stabilized clip (SDD-001 §3.5).
const (
	// MaxMotionSamples is two minutes at 30 samples a second and a little more.
	MaxMotionSamples = 3700
	// MaxMotionText bounds the text of a motion.
	MaxMotionText = 65536
	// MotionUnit is the denominator of a distance: ten-thousandths of the width of the source.
	MotionUnit = 10000
	// MaxMotionMove and MaxMotionTurn are the largest correction: a whole source width and a half turn.
	MaxMotionMove = MotionUnit
	MaxMotionTurn = 180_000
)

// MotionSample is how a picture is moved and turned to steady it: DX and DY in ten-thousandths of the width of the
// source and Rot in thousandths of a degree, clockwise.
type MotionSample struct{ DX, DY, Rot int }

var errMotion = errors.New("the motion is not valid")

// EncodeMotion is the text form of a motion: every value as the difference from the sample before it, a zigzag
// varint, in base64 without padding. Two minutes at 30 samples a second take about 15 KB.
func EncodeMotion(samples []MotionSample) string {
	var buf []byte

	prev := MotionSample{}
	for _, s := range samples {
		buf = binary.AppendVarint(buf, int64(s.DX-prev.DX))
		buf = binary.AppendVarint(buf, int64(s.DY-prev.DY))
		buf = binary.AppendVarint(buf, int64(s.Rot-prev.Rot))
		prev = s
	}

	return base64.RawStdEncoding.EncodeToString(buf)
}

// DecodeMotion reads the text of EncodeMotion and checks its limits.
func DecodeMotion(text string) ([]MotionSample, error) {
	if text == "" || len(text) > MaxMotionText {
		return nil, errMotion
	}

	buf, err := base64.RawStdEncoding.Strict().DecodeString(text)
	if err != nil {
		return nil, errMotion
	}

	var (
		out  []MotionSample
		prev [3]int
	)

	for len(buf) > 0 {
		if len(out) == MaxMotionSamples {
			return nil, errMotion
		}

		for i, limit := range [3]int{MaxMotionMove, MaxMotionMove, MaxMotionTurn} {
			v, n := binary.Varint(buf)
			if n <= 0 || v < int64(-2*limit) || v > int64(2*limit) {
				return nil, errMotion
			}

			prev[i] += int(v)
			if prev[i] < -limit || prev[i] > limit {
				return nil, errMotion
			}

			buf = buf[n:]
		}

		out = append(out, MotionSample{DX: prev[0], DY: prev[1], Rot: prev[2]})
	}

	return out, nil
}

// motionAt is the correction at the instant us (microseconds) of the asset: linear between two samples and held
// at the ends. An instant within a sixteenth of a sample is that sample: the picture shown is the one that was
// analysed, and a rounded start of the range must not mix its neighbour in.
func (s *Stabilization) motionAt(samples []MotionSample, us int64) (dx, dy, rot float64) {
	if len(samples) == 0 || s.Rate.Den < 1 {
		return 0, 0, 0
	}

	const one = 1_000_000 // a sample, in millionths

	at := (us-int64(s.StartMS)*1000)*int64(s.Rate.Num)/int64(s.Rate.Den) - int64(s.First)*one
	if near := (at + one/2) / one * one; max(at-near, near-at) <= one/16 {
		at = near
	}

	at = min(max(at, 0), int64(len(samples)-1)*one)
	i, f := int(at/one), float64(at%one)/one
	a, b := samples[i], samples[min(i+1, len(samples)-1)]
	mix := func(x, y int) float64 { return float64(x) + float64(y-x)*f }

	return mix(a.DX, b.DX), mix(a.DY, b.DY), mix(a.Rot, b.Rot)
}

// ShownAt is the instant of the asset, in microseconds, of the picture an item shows at its local frame r, with its
// speed, its speed curve, its reverse and its freeze (SourceOffset): the start of the source frame when the rate
// of the asset is known, as SDD-004 §3.3 chooses it.
func (it *Item) ShownAt(a *Asset, fps Rational, r int) int64 {
	if fps.Num < 1 || it.Speed.Den < 1 {
		return 0
	}

	pos := (int64(it.SourceIn) + int64(it.SourceOffset(r))) * int64(fps.Den)
	if a.FrameRate.Num < 1 || a.FrameRate.Den < 1 {
		return pos * 1_000_000 / int64(fps.Num)
	}

	frame := pos * int64(a.FrameRate.Num) / (int64(fps.Num) * int64(a.FrameRate.Den))
	if a.FrameCount > 0 {
		frame = min(frame, int64(a.FrameCount)-1)
	}

	return frame * 1_000_000 * int64(a.FrameRate.Den) / int64(a.FrameRate.Num)
}

// Picture is how the picture of a clip is placed before it is steadied: Px the project pixels that the width of the
// source takes, OffX and OffY the middle of the crop from the middle of the source in project pixels, Rot the
// rotation in degrees, clockwise, and the flips.
type Picture struct {
	Px, OffX, OffY, Rot float64
	FlipX, FlipY        bool
}

// Steady is how far the middle of a stabilized picture moves, in project pixels, and how much the picture turns, in
// degrees, at the instant us of the asset (SDD-004 §3.19). samples is the decoded Motion. The camera moves and turns
// the source, around its middle, so the correction follows the crop, the flips and the rotation of the item.
func (s *Stabilization) Steady(samples []MotionSample, us int64, p Picture) (dx, dy, turn float64) {
	dx, dy, turn = s.motionAt(samples, us)
	dx, dy, turn = dx*p.Px/MotionUnit, dy*p.Px/MotionUnit, turn/1000

	if p.FlipX {
		dx, p.OffX, turn = -dx, -p.OffX, -turn
	}

	if p.FlipY {
		dy, p.OffY, turn = -dy, -p.OffY, -turn
	}

	sn, cs := math.Sincos(turn * math.Pi / 180)
	dx += p.OffX*cs - p.OffY*sn - p.OffX
	dy += p.OffX*sn + p.OffY*cs - p.OffY

	sn, cs = math.Sincos(p.Rot * math.Pi / 180)

	return dx*cs - dy*sn, dx*sn + dy*cs, turn
}

// StabilizationProblem says why a stabilization is not valid, or "".
func StabilizationProblem(s *Stabilization) string {
	switch {
	case s == nil:
		return ""
	case s.Smoothness < 0 || s.Smoothness > 100 || s.MaxCropPct < 0 || s.MaxCropPct > 25 || !inRange(s.Zoom, 1, 1.25):
		return "stabilization smoothness is 0 to 100, max_crop_pct 0 to 25 and zoom 1 to 1.25"
	case s.StartMS < 0 || s.First < 0 || s.First > MaxMotionSamples || !ValidSampleRate(s.Rate):
		return "stabilization start_ms and first are not negative and rate is above 0 and at most 30"
	}

	if _, err := DecodeMotion(s.Motion); err != nil {
		return "stabilization motion cannot be read"
	}

	return ""
}

// ValidSampleRate reports whether r is the rate of an analysis: above 0 and at most 30 samples a second.
func ValidSampleRate(r Rational) bool {
	return r.Num >= 1 && r.Den >= 1 && r.Num <= 30*r.Den && r.Num <= 1_000_000
}
