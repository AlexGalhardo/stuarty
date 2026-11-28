package audio

import "fmt"

// FxSpec is one effect of a chain of an audio document, with every parameter given: the render never reads a
// default of its own (SDD-026 section 5).
type FxSpec struct {
	Kind    string
	Enabled bool
	Params  map[string]float64
}

// fxChain is the enabled effects of a list, run in order. It delays its output by the sum of the latencies of its
// stages, which the render compensates.
type fxChain struct {
	stages []stage
	lat    int
}

func newFxChain(specs []FxSpec) (*fxChain, error) {
	c := &fxChain{}

	for _, s := range specs {
		if !s.Enabled {
			continue
		}

		var st stage

		switch s.Kind {
		case "eq":
			st = newMultiEQ(s.Params)
		case "compressor":
			st = newCompressor(s.Params)
		case "limiter":
			st = newLimiter(s.Params)
		case "gate":
			st = newGate(s.Params)
		case "deesser":
			st = newDeesser(s.Params)
		case "noise_reduction":
			st = newNoiseReduction(s.Params, nil)
		case "reverb":
			st = newReverb(s.Params)
		case "delay":
			st = newDelay(s.Params)
		default:
			return nil, fmt.Errorf("audio: %q is not an effect", s.Kind)
		}

		c.stages = append(c.stages, st)
		c.lat += st.latency()
	}

	return c, nil
}

func (c *fxChain) process(l, r []float64) {
	for _, s := range c.stages {
		s.process(l, r)
	}
}
