package audio

import (
	"errors"
	"math"
)

// FrameReader fills l and r with the frames starting at frame at of some stereo audio; what is out of range is
// zero. A Source file and the raw mix of a render are both read through it.
type FrameReader func(at int64, l, r []float32) error

// The analysis of SDD-026 section 5.
const (
	// SpectrumWindow is the window of the transform: 2,048 points, Hann.
	SpectrumWindow = 2048
	// SpectrumRangeDB is the range of the magnitude, in dB below full scale, that maps to 0..255.
	SpectrumRangeDB = 80.0
	// MinSpectrumHz and MaxSpectrumHz bound the log frequency axis of a spectrogram.
	MinSpectrumHz = 20.0
	MaxSpectrumHz = 20000.0
	// MaxBuckets and MaxColumns bound what one request may ask for.
	MaxBuckets = 8192
	MaxColumns = 4096
	MaxBins    = 512
	peakChunk  = 1 << 16
)

// PeakBuckets are the 8-bit minimum and maximum of the louder channel of each bucket of [from, to): -127 to 127.
type PeakBuckets struct {
	Min []int8 `json:"min"`
	Max []int8 `json:"max"`
}

func int8Of(v float32) int8 {
	return int8(math.Round(math.Max(-1, math.Min(1, float64(v))) * 127))
}

// Peaks reduces the frames [from, to) to buckets minimum and maximum pairs, for drawing a waveform. A bucket that
// holds no frame (the range is shorter than the buckets) repeats its neighbour.
func Peaks(read FrameReader, from, to int64, buckets int) (PeakBuckets, error) {
	if buckets < 1 || buckets > MaxBuckets || to <= from {
		return PeakBuckets{}, errors.New("audio: the range or the buckets are empty")
	}

	out := PeakBuckets{Min: make([]int8, buckets), Max: make([]int8, buckets)}
	span := to - from
	l, r := make([]float32, peakChunk), make([]float32, peakChunk)

	lo, hi := make([]float32, buckets), make([]float32, buckets)
	seen := make([]bool, buckets)

	for at := from; at < to; at += peakChunk {
		n := int(min(int64(peakChunk), to-at))
		if err := read(at, l[:n], r[:n]); err != nil {
			return out, err
		}

		for i := range n {
			b := int((at - from + int64(i)) * int64(buckets) / span)
			v := l[i]

			if math.Abs(float64(r[i])) > math.Abs(float64(l[i])) {
				v = r[i]
			}

			if !seen[b] {
				seen[b], lo[b], hi[b] = true, v, v

				continue
			}

			lo[b], hi[b] = min(lo[b], v), max(hi[b], v)
		}
	}

	for b := range buckets {
		if !seen[b] && b > 0 {
			lo[b], hi[b] = lo[b-1], hi[b-1]
		}

		out.Min[b], out.Max[b] = int8Of(lo[b]), int8Of(hi[b])
	}

	return out, nil
}

var hann = func() []float64 {
	w := make([]float64, SpectrumWindow)
	for i := range w {
		w[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(SpectrumWindow))
	}

	return w
}()

// spectrumAt is the magnitude of the mono sum of the window that starts at frame at, in dB full scale, for each of
// the SpectrumWindow/2 bins of the transform.
func spectrumAt(f *fft, read FrameReader, at int64, re, im []float64, l, r []float32) ([]float64, error) {
	if err := read(at, l, r); err != nil {
		return nil, err
	}

	for i := range re {
		re[i], im[i] = mul(float64(l[i]+r[i])/2, hann[i]), 0
	}

	f.transform(re, im, false)

	// A full-scale sine has an amplitude of N/4 in its bin after a Hann window.
	norm := float64(SpectrumWindow) / 4
	out := make([]float64, SpectrumWindow/2)

	for k := range out {
		out[k] = 20 * math.Log10(math.Max(math.Hypot(re[k], im[k])/norm, 1e-9))
	}

	return out, nil
}

// binRange is the transform bins that the band b of n bands on the log axis covers.
func binRange(b, n int) (int, int) {
	lo := MinSpectrumHz * math.Pow(MaxSpectrumHz/MinSpectrumHz, float64(b)/float64(n))
	hi := MinSpectrumHz * math.Pow(MaxSpectrumHz/MinSpectrumHz, float64(b+1)/float64(n))
	res := float64(SampleRate) / SpectrumWindow
	first := int(math.Floor(lo / res))
	last := max(int(math.Ceil(hi/res))-1, first)

	return min(first, SpectrumWindow/2-1), min(last, SpectrumWindow/2-1)
}

func bandLevel(mags []float64, b, n int) float64 {
	first, last := binRange(b, n)
	peak := -180.0

	for k := first; k <= last; k++ {
		peak = math.Max(peak, mags[k])
	}

	return peak
}

// Spectrogram is the short-time transform of [from, to) as columns of bins bytes: the columns are evenly spaced in
// time, the bins on a log frequency axis from 20 Hz to 20 kHz (the lowest first), the value 0..255 the level in
// an SpectrumRangeDB range under full scale.
func Spectrogram(read FrameReader, from, to int64, columns, bins int) ([][]uint8, error) {
	if columns < 1 || columns > MaxColumns || bins < 1 || bins > MaxBins || to <= from {
		return nil, errors.New("audio: the range, the columns or the bins are out of bounds")
	}

	f := newFFT(SpectrumWindow)
	re, im := make([]float64, SpectrumWindow), make([]float64, SpectrumWindow)
	l, r := make([]float32, SpectrumWindow), make([]float32, SpectrumWindow)
	out := make([][]uint8, columns)

	for c := range columns {
		centre := from + (to-from)*(2*int64(c)+1)/(2*int64(columns))

		mags, err := spectrumAt(f, read, centre-SpectrumWindow/2, re, im, l, r)
		if err != nil {
			return nil, err
		}

		col := make([]uint8, bins)
		for b := range bins {
			db := bandLevel(mags, b, bins)
			col[b] = uint8(math.Round(math.Min(math.Max((db+SpectrumRangeDB)/SpectrumRangeDB, 0), 1) * 255))
		}

		out[c] = col
	}

	return out, nil
}

// Spectrum is the level, in dB full scale, of n log-spaced bands around frame at: the spectrum under the playhead.
func Spectrum(read FrameReader, at int64, n int) ([]float64, error) {
	f := newFFT(SpectrumWindow)
	re, im := make([]float64, SpectrumWindow), make([]float64, SpectrumWindow)
	l, r := make([]float32, SpectrumWindow), make([]float32, SpectrumWindow)

	mags, err := spectrumAt(f, read, at-SpectrumWindow/2, re, im, l, r)
	if err != nil {
		return nil, err
	}

	out := make([]float64, n)
	for b := range n {
		out[b] = math.Round(bandLevel(mags, b, n)*10) / 10
	}

	return out, nil
}
