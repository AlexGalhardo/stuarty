package audio

import "math"

// The reverb of an audio document is the public domain Freeverb of Jezar: eight damped comb filters in parallel and
// four all-pass filters in series per channel, the right channel's delays longer by a fixed spread. The lengths are
// those of the original at 44.1 kHz, scaled to the rate of the mix (SDD-026 section 5).
var (
	combLengths    = [8]int{1116, 1188, 1277, 1356, 1422, 1491, 1557, 1617}
	allpassLengths = [4]int{556, 441, 341, 225}
)

const (
	freeverbRate   = 44100.0
	stereoSpread   = 23
	allpassFeed    = 0.5
	reverbFixedGn  = 0.015
	reverbRoomMul  = 0.28
	reverbRoomBase = 0.7
	reverbDampMul  = 0.4
)

func scaled(n int) int { return max(1, int(math.Round(float64(n)*SampleRate/freeverbRate))) }

type comb struct {
	buf      []float64
	pos      int
	store    float64
	feedback float64
	damp1    float64
	damp2    float64
}

func (c *comb) run(x float64) float64 {
	out := c.buf[c.pos]
	c.store = mul(out, c.damp2) + mul(c.store, c.damp1)
	c.buf[c.pos] = x + mul(c.store, c.feedback)

	c.pos++
	if c.pos == len(c.buf) {
		c.pos = 0
	}

	return out
}

type allpass struct {
	buf []float64
	pos int
}

func (a *allpass) run(x float64) float64 {
	b := a.buf[a.pos]
	out := b - x
	a.buf[a.pos] = x + mul(b, allpassFeed)

	a.pos++
	if a.pos == len(a.buf) {
		a.pos = 0
	}

	return out
}

type reverbChannel struct {
	combs   [8]comb
	allpass [4]allpass
}

func newReverbChannel(spread int, feedback, damp float64) *reverbChannel {
	c := &reverbChannel{}
	for i, n := range combLengths {
		c.combs[i] = comb{buf: make([]float64, scaled(n+spread)), feedback: feedback, damp1: damp, damp2: 1 - damp}
	}

	for i, n := range allpassLengths {
		c.allpass[i] = allpass{buf: make([]float64, scaled(n+spread))}
	}

	return c
}

func (c *reverbChannel) run(x float64) float64 {
	in := mul(x, reverbFixedGn)

	var sum float64
	for i := range c.combs {
		sum += c.combs[i].run(in)
	}

	for i := range c.allpass {
		sum = c.allpass[i].run(sum)
	}

	return sum
}

// reverb is the stage: the wet signal is mixed with the dry by mix, after a pre-delay.
type reverb struct {
	l, r      *reverbChannel
	mix       float64
	pre       [2][]float64
	prePos    int
	wetGain   float64
	preActive bool
}

func newReverb(p map[string]float64) *reverb {
	room, damping := p["room"], p["damping"]
	feedback := room*reverbRoomMul + reverbRoomBase
	damp := damping * reverbDampMul

	pre := int(math.Round(p["predelay_ms"] * SampleRate / 1000))
	rv := &reverb{
		l: newReverbChannel(0, feedback, damp), r: newReverbChannel(stereoSpread, feedback, damp),
		mix: p["mix"], wetGain: 3,
	}

	if pre > 0 {
		rv.pre = [2][]float64{make([]float64, pre), make([]float64, pre)}
		rv.preActive = true
	}

	return rv
}

func (v *reverb) latency() int { return 0 }

func (v *reverb) process(l, r []float64) {
	for i := range l {
		dl, dr := l[i], r[i]
		wl, wr := dl, dr

		if v.preActive {
			wl, wr = v.pre[0][v.prePos], v.pre[1][v.prePos]
			v.pre[0][v.prePos], v.pre[1][v.prePos] = dl, dr

			v.prePos++
			if v.prePos == len(v.pre[0]) {
				v.prePos = 0
			}
		}

		// The wet signal is the sum of both inputs on each side, so a mono source fills the room.
		in := (wl + wr) / 2
		l[i] = mul(dl, 1-v.mix) + mul(mul(v.l.run(in), v.wetGain), v.mix)
		r[i] = mul(dr, 1-v.mix) + mul(mul(v.r.run(in), v.wetGain), v.mix)
	}
}

// delay is an echo: the signal comes back after time_ms, again and again by feedback, darker each time by a
// low-pass in the loop, and is added to the dry by mix.
type delay struct {
	buf      [2][]float64
	pos      int
	feedback float64
	mix      float64
	lp       [2]float64
	lpCoef   float64
}

func newDelay(p map[string]float64) *delay {
	n := max(1, int(math.Round(p["time_ms"]*SampleRate/1000)))

	// A one-pole low-pass: y = y + a (x - y), a from the cutoff.
	a := 1 - math.Exp(-2*math.Pi*p["lowpass_hz"]/SampleRate)

	return &delay{
		buf:      [2][]float64{make([]float64, n), make([]float64, n)},
		feedback: p["feedback"], mix: p["mix"], lpCoef: a,
	}
}

func (d *delay) latency() int { return 0 }

func (d *delay) process(l, r []float64) {
	for i := range l {
		in := [2]float64{l[i], r[i]}
		var out [2]float64

		for c := range 2 {
			echo := d.buf[c][d.pos]
			d.lp[c] += mul(d.lpCoef, echo-d.lp[c])
			d.buf[c][d.pos] = in[c] + mul(d.lp[c], d.feedback)
			out[c] = in[c] + mul(echo, d.mix)
		}

		l[i], r[i] = out[0], out[1]

		d.pos++
		if d.pos == len(d.buf[0]) {
			d.pos = 0
		}
	}
}

// TailFrames is how long after the last clip a chain still sounds: the room of a reverb and the repeats of a
// delay, capped. It is what the render adds at the end so an effect is not cut off.
func TailFrames(fx []FxSpec) int {
	var tail float64

	for _, f := range fx {
		if !f.Enabled {
			continue
		}

		switch f.Kind {
		case "reverb":
			tail = math.Max(tail, 1.5+4*f.Params["room"]*f.Params["mix"]*5)
		case "delay":
			repeats := 6.0
			if fb := f.Params["feedback"]; fb > 0 && fb < 1 {
				repeats = math.Min(math.Ceil(math.Log(0.001)/math.Log(fb)), 20)
			}

			tail = math.Max(tail, f.Params["time_ms"]/1000*repeats)
		}
	}

	return int(math.Round(math.Min(tail, 8) * SampleRate))
}
