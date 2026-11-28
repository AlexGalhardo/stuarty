package audio

import (
	"math"
	"strconv"
)

// The band types of the equaliser of an audio document (SDD-026 section 5).
const (
	bandBell      = 0
	bandLowShelf  = 1
	bandHighShelf = 2
)

func lowShelfBiquad(f, gainDB, q float64) *biquad {
	c, _ := cookbook(f, q)
	w := 2 * math.Pi * math.Min(f, maxFilterHz) / SampleRate
	s := math.Sin(w)
	a := math.Pow(10, gainDB/40)
	alpha := s / (2 * q)
	r := 2 * math.Sqrt(a) * alpha

	return newBiquad(
		a*((a+1)-(a-1)*c+r), 2*a*((a-1)-(a+1)*c), a*((a+1)-(a-1)*c-r),
		(a+1)+(a-1)*c+r, -2*((a-1)+(a+1)*c), (a+1)+(a-1)*c-r,
	)
}

func highShelfBiquad(f, gainDB, q float64) *biquad {
	c, _ := cookbook(f, q)
	w := 2 * math.Pi * math.Min(f, maxFilterHz) / SampleRate
	s := math.Sin(w)
	a := math.Pow(10, gainDB/40)
	alpha := s / (2 * q)
	r := 2 * math.Sqrt(a) * alpha

	return newBiquad(
		a*((a+1)+(a-1)*c+r), -2*a*((a-1)+(a+1)*c), a*((a+1)+(a-1)*c-r),
		(a+1)-(a-1)*c+r, 2*((a-1)-(a+1)*c), (a+1)-(a-1)*c-r,
	)
}

// eqFilters is the filters of an equaliser with the parameters of SDD-026 section 5: the high-pass, the low-pass
// and the bands in the order b1 to b6, each a bell, a low shelf or a high shelf.
func eqFilters(p map[string]float64) []*biquad {
	var out []*biquad

	if f := p["hp_hz"]; f > 0 {
		out = append(out, highpassBiquad(f, butterworthQ))
	}

	if f := p["lp_hz"]; f > 0 {
		out = append(out, lowpassBiquad(f, butterworthQ))
	}

	for n := 1; n <= 6; n++ {
		name := "b" + strconv.Itoa(n)

		g := p[name+"_gain_db"]
		if g == 0 {
			continue
		}

		f, q := p[name+"_hz"], p[name+"_q"]

		switch int(p[name+"_type"]) {
		case bandLowShelf:
			out = append(out, lowShelfBiquad(f, g, q))
		case bandHighShelf:
			out = append(out, highShelfBiquad(f, g, q))
		default:
			out = append(out, peakingBiquad(f, g, q))
		}
	}

	return out
}

// multiEQ is the equaliser of an audio document: the stage of SDD-004 with the band types of SDD-026.
type multiEQ struct{ filters []*biquad }

func newMultiEQ(p map[string]float64) *multiEQ { return &multiEQ{filters: eqFilters(p)} }

func (e *multiEQ) latency() int { return 0 }

func (e *multiEQ) process(l, r []float64) {
	for i := range l {
		for _, q := range e.filters {
			l[i] = q.run(0, l[i])
			r[i] = q.run(1, r[i])
		}
	}
}

// magnitude is the gain of the filter at a frequency, from its transfer function on the unit circle.
func (q *biquad) magnitude(freq float64) float64 {
	w := 2 * math.Pi * freq / SampleRate
	c1, s1 := math.Cos(w), math.Sin(w)
	c2, s2 := math.Cos(2*w), math.Sin(2*w)

	nr, ni := q.b0+q.b1*c1+q.b2*c2, -(q.b1*s1 + q.b2*s2)
	dr, di := 1+q.a1*c1+q.a2*c2, -(q.a1*s1 + q.a2*s2)

	return math.Sqrt((nr*nr + ni*ni) / (dr*dr + di*di))
}

// EQResponse is the magnitude of an equaliser, in dB, at each frequency. The parameters are the full set of
// SDD-026 section 5; the same coefficients the render uses give the curve the screen draws.
func EQResponse(params map[string]float64, freqs []float64) []float64 {
	filters := eqFilters(params)
	out := make([]float64, len(freqs))

	for i, f := range freqs {
		g := 1.0
		for _, q := range filters {
			g *= q.magnitude(f)
		}

		out[i] = roundDB(20 * math.Log10(math.Max(g, 1e-9)))
	}

	return out
}

func roundDB(v float64) float64 { return math.Round(v*100) / 100 }

// LogFrequencies are n frequencies spaced evenly on a log axis from lo to hi.
func LogFrequencies(n int, lo, hi float64) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = lo * math.Pow(hi/lo, float64(i)/float64(max(n-1, 1)))
	}

	return out
}
