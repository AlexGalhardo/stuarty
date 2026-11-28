package videoanalysis

import "github.com/AlexGalhardo/stuarty/core/timeline"

// The targets of the auto colour (SDD-004 §3.18): where the blacks and the whites of every channel go.
const (
	targetBlack = 16
	targetWhite = 240
)

// Wheels is the lift, gamma and gain of the three channels, in the order r, g, b.
type Wheels struct {
	Lift, Gamma, Gain [3]int
}

// Zero reports whether no wheel moves a pixel.
func (w Wheels) Zero() bool { return w == Wheels{} }

// SolveColor finds the wheels that move the levels of every channel to the targets (SDD-004 §3.18): the gain
// from the whites, then the lift from the blacks, then the gamma from the middle, which goes to the mean of the
// three middles so the picture loses its cast. strength (0 to 100) scales every value.
func SolveColor(l *ColorLevels, strength int) Wheels {
	ch := [3]Levels{l.R, l.G, l.B}

	var w Wheels

	for c, lv := range ch {
		w.Gain[c] = bestOf(func(v int) int { return diff(timeline.LGGTable(0, 0, v)[lv.P99], targetWhite) })
		w.Lift[c] = bestOf(func(v int) int { return diff(timeline.LGGTable(v, 0, w.Gain[c])[lv.P1], targetBlack) })
	}

	// The middle of every channel after the gain and the lift; its mean is the target of the gamma.
	var mids [3]int

	sum := 0
	for c, lv := range ch {
		mids[c] = int(timeline.LGGTable(w.Lift[c], 0, w.Gain[c])[lv.P50])
		sum += mids[c]
	}

	target := (sum + 1) / 3

	for c, lv := range ch {
		w.Gamma[c] = bestOf(func(v int) int { return diff(timeline.LGGTable(w.Lift[c], v, w.Gain[c])[lv.P50], target) })
	}

	for _, p := range []*[3]int{&w.Lift, &w.Gamma, &w.Gain} {
		for c := range p {
			p[c] = scaleStrength(p[c], strength)
		}
	}

	return w
}

func diff(a uint8, b int) int {
	d := int(a) - b
	if d < 0 {
		return -d
	}

	return d
}

// bestOf is the integer from -100 to 100 with the least cost, the first one on a tie.
func bestOf(cost func(int) int) int {
	best, at := 1<<30, 0

	for v := -100; v <= 100; v++ {
		if c := cost(v); c < best {
			best, at = c, v
		}
	}

	return at
}

// scaleStrength is v x strength / 100 rounded half away from zero.
func scaleStrength(v, strength int) int {
	p := v * strength
	if p >= 0 {
		return (p + 50) / 100
	}

	return -((-p + 50) / 100)
}
