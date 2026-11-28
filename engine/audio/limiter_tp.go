package audio

import (
	"math"
)

// The look-ahead true-peak limiter of the loudness stage (SDD-026 section 6): the peak of every frame is found on
// the signal oversampled four times (the points between two samples, with the filter of the meter), the gain
// that brings it under the ceiling is held for the look-ahead and spread over it, so it arrives before the peak
// does, and it comes back to 1 with a release. The output is the input delayed by Delay frames.
const (
	limiterLook      = SampleRate * 3 / 2000 // 1.5 ms
	limiterReleaseMS = 100.0
	tpLead           = 5 // frames the detection needs after a sample to know the points between it and its neighbour
	tpRing           = 256
)

// LimiterDelay is how many frames the limiter delays its output by.
const LimiterDelay = limiterLook + tpLead

type deque struct {
	idx []int64
	val []float64
}

func (d *deque) push(i int64, v float64) {
	for len(d.val) > 0 && d.val[len(d.val)-1] >= v {
		d.val, d.idx = d.val[:len(d.val)-1], d.idx[:len(d.idx)-1]
	}

	d.val, d.idx = append(d.val, v), append(d.idx, i)
}

func (d *deque) drop(before int64) {
	for len(d.idx) > 0 && d.idx[0] < before {
		d.val, d.idx = d.val[1:], d.idx[1:]
	}
}

type tpLimiter struct {
	ceil    float64
	release float64
	phase   [truePeakPhases][truePeakTaps]float64

	n    int64 // frames pushed
	x    [2][tpRing]float64
	win  deque
	m    [limiterLook + 1]float64 // the last values of the held gain
	sum  float64
	gain float64
	// reduced says the limiter took something off at some point.
	reduced bool
}

func newTPLimiter(ceilingDB float64) *tpLimiter {
	t := &tpLimiter{
		ceil:    fromDB(ceilingDB),
		release: 1 - math.Exp(-1/(limiterReleaseMS*SampleRate/1000)),
		gain:    1,
	}

	for p := 1; p < truePeakPhases; p++ {
		f := float64(p) / truePeakPhases

		for j := range truePeakTaps {
			d := float64(truePeakTaps/2) - float64(j) - f
			t.phase[p][j] = sinc(d) * (0.5 + 0.5*math.Cos(math.Pi*d/float64(truePeakTaps/2)))
		}
	}

	for i := range t.m {
		t.m[i] = 1
	}

	t.sum = float64(len(t.m))

	return t
}

// detect is the highest absolute value of the frame n-5 and of the points between it and the frame before it,
// once frame n has been stored.
func (t *tpLimiter) detect(n int64) float64 {
	peak := 0.0

	for c := range 2 {
		peak = math.Max(peak, math.Abs(t.x[c][(n-tpLead)&(tpRing-1)]))

		for p := 1; p < truePeakPhases; p++ {
			var y float64

			for j, h := range t.phase[p] {
				y += mul(t.x[c][(n-int64(j))&(tpRing-1)], h)
			}

			peak = math.Max(peak, math.Abs(y))
		}
	}

	return peak
}

// push takes one frame and gives back the frame LimiterDelay frames older, limited; ok is false while the
// limiter is filling.
func (t *tpLimiter) push(l, r float64) (ol, or float64, ok bool) {
	n := t.n
	t.x[0][n&(tpRing-1)], t.x[1][n&(tpRing-1)] = l, r
	t.n++

	m := n - tpLead
	if m < 0 {
		return 0, 0, false
	}

	det := t.detect(n)

	target := 1.0
	if det > t.ceil {
		target = t.ceil / det
	}

	t.win.push(m, target)
	t.win.drop(m - limiterLook)
	held := t.win.val[0]

	slot := int(m % int64(len(t.m)))
	t.sum += held - t.m[slot]
	t.m[slot] = held
	smooth := t.sum / float64(len(t.m))

	if smooth < 0.9999 {
		t.reduced = true
	}

	t.gain = math.Min(smooth, t.gain+(1-t.gain)*t.release)

	o := m - limiterLook
	if o < 0 {
		return 0, 0, false
	}

	i := o & (tpRing - 1)

	return mul(t.x[0][i], t.gain), mul(t.x[1][i], t.gain), true
}
