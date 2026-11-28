package audio

import (
	"math"
	"testing"
)

func readerOf(s [2][]float32) FrameReader {
	return func(at int64, l, r []float32) error {
		for i := range l {
			p := at + int64(i)
			if p < 0 || p >= int64(len(s[0])) {
				l[i], r[i] = 0, 0

				continue
			}

			l[i], r[i] = s[0][p], s[1][p]
		}

		return nil
	}
}

func TestPeaksOfASquare(t *testing.T) {
	sig := half(4800)
	for i := 2400; i < 4800; i++ {
		sig[i] = -0.25
	}

	p, err := Peaks(readerOf([2][]float32{sig, sig}), 0, 4800, 2)
	if err != nil {
		t.Fatal(err)
	}

	if p.Max[0] != 64 || p.Min[0] != 64 || p.Max[1] != -32 || p.Min[1] != -32 {
		t.Fatalf("peaks %+v", p)
	}

	// More buckets than frames repeats the neighbour instead of leaving a hole.
	q, err := Peaks(readerOf([2][]float32{sig, sig}), 0, 4, 8)
	if err != nil || len(q.Max) != 8 || q.Max[7] != 64 {
		t.Fatalf("short range: %+v %v", q, err)
	}

	if _, err := Peaks(readerOf([2][]float32{sig, sig}), 10, 10, 4); err == nil {
		t.Fatal("an empty range was accepted")
	}

	if _, err := Peaks(readerOf([2][]float32{sig, sig}), 0, 10, MaxBuckets+1); err == nil {
		t.Fatal("too many buckets were accepted")
	}
}

func TestSpectrogramPutsASineInItsBin(t *testing.T) {
	sig := toneOf(1000, -6, 48000)

	cols, err := Spectrogram(readerOf(sig), 0, 48000, 4, 128)
	if err != nil {
		t.Fatal(err)
	}

	if len(cols) != 4 || len(cols[0]) != 128 {
		t.Fatalf("shape %d x %d", len(cols), len(cols[0]))
	}

	// 1 kHz on a log axis from 20 Hz to 20 kHz is a third of the way up in decades: bin 128 * log(50)/log(1000).
	want := int(128 * math.Log(1000.0/MinSpectrumHz) / math.Log(MaxSpectrumHz/MinSpectrumHz))

	best := 0
	for b, v := range cols[2] {
		if v > cols[2][best] {
			best = b
		}
	}

	if best < want-1 || best > want+1 {
		t.Fatalf("the peak is in bin %d, want about %d", best, want)
	}

	// -6 dBFS of a range of 80 dB is 74 / 80 of the scale.
	if v := cols[2][best]; v < 230 || v > 245 {
		t.Fatalf("level %d, want about %d", v, 235)
	}

	if cols[2][0] > 5 {
		t.Fatalf("the bottom of the axis is %d for a pure tone", cols[2][0])
	}

	for _, bad := range [][3]int{{0, 4, 4}, {4, 0, 4}, {4, 4, 0}, {MaxColumns + 1, 4, 4}} {
		if _, err := Spectrogram(readerOf(sig), 0, 48000, bad[0], bad[1]); err == nil && bad[2] != 0 {
			t.Fatalf("%v was accepted", bad)
		}
	}
}

func TestSpectrumUnderThePlayhead(t *testing.T) {
	sig := toneOf(1000, -20, 48000)

	bands, err := Spectrum(readerOf(sig), 24000, 64)
	if err != nil || len(bands) != 64 {
		t.Fatalf("%v %v", len(bands), err)
	}

	best := 0
	for b, v := range bands {
		if v > bands[best] {
			best = b
		}
	}

	if math.Abs(bands[best]+20) > 1.5 {
		t.Fatalf("the tone is %v dB, want -20", bands[best])
	}
}

func TestFindSilences(t *testing.T) {
	sig := toneOf(440, -10, 3*48000)
	for i := 48000; i < 96000; i++ { // a second of silence in the middle
		sig[0][i], sig[1][i] = 0, 0
	}

	got, err := FindSilences(readerOf(sig), 0, 3*48000, -45, 24000)
	if err != nil || len(got) != 1 || got[0].From != 48000 || got[0].To != 96000 {
		t.Fatalf("%+v %v", got, err)
	}

	short, _ := FindSilences(readerOf(sig), 0, 3*48000, -45, 60000)
	if len(short) != 0 {
		t.Fatalf("a silence shorter than the minimum was found: %+v", short)
	}

	// A silence at the end of the range is closed by the range.
	tail := toneOf(440, -10, 48000)
	for i := 24000; i < 48000; i++ {
		tail[0][i], tail[1][i] = 0, 0
	}

	end, _ := FindSilences(readerOf(tail), 0, 48000, -45, 4800)
	if len(end) != 1 || end[0].To != 48000 {
		t.Fatalf("%+v", end)
	}
}

func TestFloatWAVHeader(t *testing.T) {
	h, err := FloatWAVHeader(48000)
	if err != nil || len(h) != 44 || string(h[:4]) != "RIFF" || string(h[8:12]) != "WAVE" {
		t.Fatalf("%q %v", h, err)
	}
}
