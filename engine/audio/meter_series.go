package audio

import (
	"math"
	"slices"
)

// The windows of the loudness series of ITU-R BS.1770-4 and EBU Tech 3341, in 100 ms hops.
const (
	momentaryHops = meterGateBlocks // 400 ms
	shortTermHops = 30              // 3 s
	// lraRelativeGate is the relative gate of the loudness range of EBU Tech 3342, in LU below the mean.
	lraRelativeGate = -20.0
)

// LevelPoint is one point of the series of a mix: one per 100 ms hop.
type LevelPoint struct {
	// Momentary and ShortTerm are LUFS; nil while the window is not full or the level is under the absolute gate.
	Momentary *float64 `json:"momentary"`
	ShortTerm *float64 `json:"short_term"`
	// TruePeakDBTP is the highest true peak of the hop, nil for digital silence.
	TruePeakDBTP *float64 `json:"true_peak_dbtp"`
}

func lufsOf(sum float64, n int) *float64 {
	if sum <= 0 {
		return nil
	}

	l := lufsOffset + 10*math.Log10(sum/float64(n*meterBlock))
	if l < absoluteGateLUFS {
		return nil
	}

	return &l
}

// Series is the momentary and short-term loudness and the true peak at every hop written so far: point i is the
// state at the end of the (i+1)th 100 ms.
func (m *Meter) Series() []LevelPoint {
	out := make([]LevelPoint, len(m.hops))

	var win [shortTermHops]float64 // the last hops, as a ring

	for i, h := range m.hops {
		win[i%shortTermHops] = h

		if i+1 >= momentaryHops {
			var z float64
			for k := range momentaryHops {
				z += win[(i-k+shortTermHops)%shortTermHops]
			}

			out[i].Momentary = lufsOf(z, momentaryHops)
		}

		if i+1 >= shortTermHops {
			var z float64
			for _, v := range win {
				z += v
			}

			out[i].ShortTerm = lufsOf(z, shortTermHops)
		}

		if p := m.hopPeaks[i]; p > 0 {
			db := 20 * math.Log10(p)
			out[i].TruePeakDBTP = &db
		}
	}

	return out
}

// LRA is the loudness range of EBU Tech 3342: the short-term values over the absolute gate, then over the gate 20 LU
// under their mean, and the distance between their 10th and 95th percentile. It is 0 when there are too few values.
func (m *Meter) LRA() float64 {
	var st []float64

	for _, p := range m.Series() {
		if p.ShortTerm != nil {
			st = append(st, *p.ShortTerm)
		}
	}

	if len(st) < 2 {
		return 0
	}

	var sum float64
	for _, v := range st {
		sum += math.Pow(10, v/10)
	}

	gate := 10*math.Log10(sum/float64(len(st))) + lraRelativeGate

	var kept []float64

	for _, v := range st {
		if v >= gate {
			kept = append(kept, v)
		}
	}

	if len(kept) < 2 {
		return 0
	}

	slices.Sort(kept)

	at := func(q float64) float64 { return kept[int(math.Round(q*float64(len(kept)-1)))] }

	return at(0.95) - at(0.10)
}
