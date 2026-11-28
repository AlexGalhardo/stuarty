package audio

import "math"

// Span is a stretch of frames; the end is exclusive.
type Span struct{ From, To int64 }

// silenceWindow is the length of the blocks whose level is compared with the threshold: 10 ms.
const silenceWindow = SampleRate / 100

// FindSilences lists the stretches of [from, to) in which the level of every 10 ms block (the RMS of both
// channels) stays under thresholdDB for at least minFrames frames. It is how remove_silences knows where the
// quiet is (SDD-026 section 3).
func FindSilences(read FrameReader, from, to int64, thresholdDB float64, minFrames int64) ([]Span, error) {
	var out []Span

	threshold := fromDB(thresholdDB)
	l, r := make([]float32, silenceWindow), make([]float32, silenceWindow)
	start := int64(-1)

	closeRun := func(end int64) {
		if start >= 0 && end-start >= minFrames {
			out = append(out, Span{start, end})
		}

		start = -1
	}

	for at := from; at < to; at += silenceWindow {
		n := int(min(int64(silenceWindow), to-at))
		if err := read(at, l[:n], r[:n]); err != nil {
			return nil, err
		}

		var sum float64

		for i := range n {
			sum += float64(l[i])*float64(l[i]) + float64(r[i])*float64(r[i])
		}

		if math.Sqrt(sum/float64(2*n)) < threshold {
			if start < 0 {
				start = at
			}

			continue
		}

		closeRun(at)
	}

	closeRun(to)

	return out, nil
}
