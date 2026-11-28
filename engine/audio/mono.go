package audio

import "math"

// ToRenderFrames converts a position of a document, in samples of its rate, to frames of the render (48 kHz).
func ToRenderFrames(rate int, x int64) int64 { return toRender(rate, x) }

// FromRenderFrames converts frames of the render to samples of a document rate, half up.
func FromRenderFrames(rate int, f int64) int64 {
	if rate == SampleRate {
		return f
	}

	return (f*int64(rate) + SampleRate/2) / SampleRate
}

// MonoLossDB is how far the power of the mono sum of a stereo mix is under the mean power of its two channels, in
// dB: 0 for a mix whose channels are the same and more as they cancel each other (SDD-026 section 6).
func MonoLossDB(read FrameReader, frames int64) (float64, error) {
	l, r := make([]float32, peakChunk), make([]float32, peakChunk)

	var stereo, mono float64

	for at := int64(0); at < frames; at += peakChunk {
		n := int(min(int64(peakChunk), frames-at))
		if err := read(at, l[:n], r[:n]); err != nil {
			return 0, err
		}

		for i := range n {
			a, b := float64(l[i]), float64(r[i])
			stereo += (a*a + b*b) / 2
			m := (a + b) / 2
			mono += m * m
		}
	}

	if stereo == 0 || mono >= stereo {
		return 0, nil
	}

	return math.Max(10*math.Log10(stereo/math.Max(mono, 1e-18)), 0), nil
}
