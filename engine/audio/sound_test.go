package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"maps"
	"math"
	"math/rand/v2"
	"testing"

	coreaudio "github.com/AlexGalhardo/stuarty/core/audio"
)

type memSource map[string][2][]float32

func (m memSource) Frames(h string) (int64, bool) {
	s, ok := m[h]

	return int64(len(s[0])), ok
}

func (m memSource) ReadAt(h string, at int64, l, r []float32) error {
	s := m[h]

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

func toneOf(freq, ampDB float64, frames int) [2][]float32 {
	a := fromDB(ampDB)
	l, r := make([]float32, frames), make([]float32, frames)

	for i := range l {
		v := float32(a * math.Sin(2*math.Pi*freq*float64(i)/SampleRate))
		l[i], r[i] = v, v
	}

	return [2][]float32{l, r}
}

// speechLike is bursts of band-limited noise with pauses, a signal with a crest factor and a loudness range like a
// voice, from a seeded generator so every run is the same.
func voiceOf(seconds int, peakDB float64) [2][]float32 {
	rng := rand.New(rand.NewPCG(7, 11))
	n := seconds * SampleRate
	l, r := make([]float32, n), make([]float32, n)

	var lp float64

	for i := range n {
		sec := float64(i) / SampleRate
		env := 0.0

		if math.Mod(sec, 1.6) < 1.1 { // a word of 1.1 s, a pause of 0.5 s
			env = 0.5 + 0.5*math.Sin(2*math.Pi*3.5*sec)
		}

		lp += 0.25 * ((rng.Float64()*2 - 1) - lp)
		l[i] = float32(lp * env)
		r[i] = l[i]
	}

	var peak float64
	for _, v := range l {
		peak = math.Max(peak, math.Abs(float64(v)))
	}

	g := fromDB(peakDB) / peak
	for i := range l {
		l[i] *= float32(g)
		r[i] = l[i]
	}

	return [2][]float32{l, r}
}

// peaky is a voice with a short, loud peak every two seconds: to reach a loudness target it needs the limiter.
func peaky(seconds int) [2][]float32 {
	sig := voiceOf(seconds, -24)

	for at := SampleRate; at+8 < len(sig[0]); at += 2 * SampleRate {
		for k := range 6 {
			v := float32(0.8 * math.Sin(math.Pi*float64(k)/5))
			sig[0][at+k], sig[1][at+k] = v, v
		}
	}

	return sig
}

const (
	srcHash   = "sha256:src"
	srcHashB  = "sha256:srcb"
	trackName = "atk_a000000001"
)

func docWith(samples map[string]int, clips ...coreaudio.Clip) *coreaudio.Document {
	d := coreaudio.New("aud_test000001", "t", coreaudio.Rate48k)
	d.Assets = map[string]coreaudio.AssetRef{}

	for h, n := range samples {
		d.Assets[h] = coreaudio.AssetRef{Name: h, Samples: int64(n), Channels: 2}
	}

	d.Tracks = []coreaudio.Track{{
		ID: trackName, Name: "T", Kind: coreaudio.TrackVoice, Clips: clips,
	}}

	return d
}

func clip(id string, start, in, length int64) coreaudio.Clip {
	return coreaudio.Clip{
		ID:       id,
		Asset:    srcHash,
		Start:    start,
		SourceIn: in,
		Length:   length,
		Speed:    coreaudio.NormalSpeed,
	}
}

func renderRaw(t *testing.T, d *coreaudio.Document, src Source) ([]byte, int64) {
	t.Helper()

	var buf bytes.Buffer

	n, err := RenderMix(context.Background(), d, src, &buf)
	if err != nil {
		t.Fatal(err)
	}

	return buf.Bytes(), n
}

func floats(raw []byte) (l, r []float32) {
	for i := 0; i+8 <= len(raw); i += 8 {
		l = append(l, math.Float32frombits(binary.LittleEndian.Uint32(raw[i:])))
		r = append(r, math.Float32frombits(binary.LittleEndian.Uint32(raw[i+4:])))
	}

	return l, r
}

func finish(t *testing.T, raw []byte, frames int64, o FinishOptions) (FinishResult, []byte) {
	t.Helper()

	var out bytes.Buffer

	res, err := Finish(bytes.NewReader(raw), frames, &out, o)
	if err != nil {
		t.Fatal(err)
	}

	return res, out.Bytes()
}

func measureRaw(raw []byte) MixLoudness {
	m := NewMeter()

	l, r := floats(raw)
	inter := make([]float32, 0, len(l)*2)

	for i := range l {
		inter = append(inter, l[i], r[i])
	}

	m.Write(inter)

	return MixLoudness{Measurement: m.Result(), LRA: m.LRA()}
}

func TestOneSineClipIsRenderedWithNoChange(t *testing.T) {
	src := memSource{srcHash: toneOf(1000, -20, 48000)}
	d := docWith(map[string]int{srcHash: 48000}, clip("acl_c000000001", 0, 0, 48000))

	raw, n := renderRaw(t, d, src)
	if n != 48000 {
		t.Fatalf("frames %d", n)
	}

	l, _ := floats(raw)
	for i := range l {
		if l[i] != src[srcHash][0][i] {
			t.Fatalf("frame %d: %v, want %v", i, l[i], src[srcHash][0][i])
		}
	}
}

func TestASplitClipRendersTheSameAsTheWhole(t *testing.T) {
	src := memSource{srcHash: voiceOf(3, -6)}
	whole := docWith(map[string]int{srcHash: 3 * 48000}, clip("acl_c000000001", 0, 0, 3*48000))
	split := docWith(map[string]int{srcHash: 3 * 48000},
		clip("acl_c000000001", 0, 0, 70001), clip("acl_c000000002", 70001, 70001, 3*48000-70001))

	a, _ := renderRaw(t, whole, src)
	b, _ := renderRaw(t, split, src)

	if !bytes.Equal(a, b) {
		t.Fatal("a split changed the sound")
	}
}

func TestRenderIsByteIdenticalOnTwoRuns(t *testing.T) {
	src := memSource{srcHash: voiceOf(4, -6)}
	d := docWith(map[string]int{srcHash: 4 * 48000}, clip("acl_c000000001", 0, 0, 4*48000))
	d.Tracks[0].Fx = []coreaudio.Fx{
		{
			ID:      "afx_f000000001",
			Kind:    "eq",
			Enabled: true,
			Params:  map[string]float64{"hp_hz": 80, "b2_hz": 250, "b2_gain_db": -3},
		},
		{ID: "afx_f000000002", Kind: "compressor", Enabled: true},
		{ID: "afx_f000000003", Kind: "reverb", Enabled: true},
		{ID: "afx_f000000004", Kind: "delay", Enabled: true},
	}
	d.Master.Fx = []coreaudio.Fx{{ID: "afx_f000000005", Kind: "limiter", Enabled: true}}

	a, _ := renderRaw(t, d, src)
	b, _ := renderRaw(t, d, src)

	if !bytes.Equal(a, b) {
		t.Fatal("two renders differ")
	}
}

func TestLoudnessTargetsAndTruePeak(t *testing.T) {
	signals := map[string][2][]float32{
		"sine":   toneOf(1000, -30, 10*48000),
		"speech": voiceOf(20, -12),
		"peaky":  peaky(20),
	}

	for name, sig := range signals {
		for _, target := range []float64{-14, -16, -19, -23} {
			t.Run(name, func(t *testing.T) {
				src := memSource{srcHash: sig}
				frames := len(sig[0])
				d := docWith(map[string]int{srcHash: frames}, clip("acl_c000000001", 0, 0, int64(frames)))

				raw, n := renderRaw(t, d, src)
				res, out := finish(t, raw, n, FinishOptions{TargetLUFS: &target, CeilingDBTP: -1})

				got := measureRaw(out)
				t.Logf(
					"%s -> %v LUFS: measured %.2f LUFS, %.2f dBTP; gain %.1f dB, %d passes, limited %v",
					name,
					target,
					deref(got.IntegratedLUFS),
					deref(got.TruePeakDBTP),
					res.GainDB,
					res.Passes,
					res.Limited,
				)

				if got.IntegratedLUFS == nil || math.Abs(*got.IntegratedLUFS-target) > 0.5 {
					t.Fatalf(
						"target %v: loudness %v after %d passes (%+v)",
						target,
						deref(got.IntegratedLUFS),
						res.Passes,
						res,
					)
				}

				if got.TruePeakDBTP == nil || *got.TruePeakDBTP > -1.0 {
					t.Fatalf(
						"target %v: true peak %v dBTP, want at most -1.0 (%+v)",
						target,
						deref(got.TruePeakDBTP),
						res,
					)
				}

				if res.Final.IntegratedLUFS == nil || math.Abs(*res.Final.IntegratedLUFS-*got.IntegratedLUFS) > 0.05 {
					t.Fatalf(
						"the reported loudness %v is not the measured %v",
						deref(res.Final.IntegratedLUFS),
						*got.IntegratedLUFS,
					)
				}

				if int64(len(out)) != n*frameBytes {
					t.Fatalf("the stage wrote %d bytes for %d frames", len(out), n)
				}
			})
		}
	}
}

func deref(p *float64) float64 {
	if p == nil {
		return math.NaN()
	}

	return *p
}

func TestTheLimiterHoldsAnInterSamplePeak(t *testing.T) {
	// A sine at a quarter of the sample rate with a phase of 45 degrees: the samples reach 0.707 of the peak and
	// the true peak is the whole amplitude.
	n := 5 * 48000
	l, r := make([]float32, n), make([]float32, n)

	for i := range l {
		v := float32(0.95 * math.Sin(2*math.Pi*float64(i)/4+math.Pi/4))
		l[i], r[i] = v, v
	}

	src := memSource{srcHash: {l, r}}
	d := docWith(map[string]int{srcHash: n}, clip("acl_c000000001", 0, 0, int64(n)))
	raw, frames := renderRaw(t, d, src)

	target := -10.0
	_, out := finish(t, raw, frames, FinishOptions{TargetLUFS: &target, CeilingDBTP: -1})

	got := measureRaw(out)
	if got.TruePeakDBTP == nil || *got.TruePeakDBTP > -1.0 {
		t.Fatalf("true peak %v dBTP", deref(got.TruePeakDBTP))
	}
}

func TestNoTargetLeavesTheMixAlone(t *testing.T) {
	src := memSource{srcHash: toneOf(1000, -20, 48000)}
	d := docWith(map[string]int{srcHash: 48000}, clip("acl_c000000001", 0, 0, 48000))
	raw, n := renderRaw(t, d, src)

	res, out := finish(t, raw, n, FinishOptions{CeilingDBTP: -1})
	if !bytes.Equal(raw, out) || res.GainDB != 0 || res.Passes != 1 {
		t.Fatalf("the mix changed: %+v", res)
	}
}

func TestSilenceHasNoLoudnessToReach(t *testing.T) {
	n := 48000
	src := memSource{srcHash: {make([]float32, n), make([]float32, n)}}
	d := docWith(map[string]int{srcHash: n}, clip("acl_c000000001", 0, 0, int64(n)))
	raw, frames := renderRaw(t, d, src)

	target := -16.0

	res, out := finish(t, raw, frames, FinishOptions{TargetLUFS: &target, CeilingDBTP: -1})
	if res.GainDB != 0 || !bytes.Equal(raw, out) {
		t.Fatalf("silence got a gain: %+v", res)
	}
}

func TestDitherIsDeterministicAndSmall(t *testing.T) {
	src := memSource{srcHash: toneOf(1000, -20, 48000)}
	d := docWith(map[string]int{srcHash: 48000}, clip("acl_c000000001", 0, 0, 48000))
	raw, n := renderRaw(t, d, src)

	_, a := finish(t, raw, n, FinishOptions{CeilingDBTP: -1, DitherBits: 16, Seed: 5})
	_, b := finish(t, raw, n, FinishOptions{CeilingDBTP: -1, DitherBits: 16, Seed: 5})
	_, c := finish(t, raw, n, FinishOptions{CeilingDBTP: -1, DitherBits: 16, Seed: 6})

	if !bytes.Equal(a, b) || bytes.Equal(a, c) {
		t.Fatal("the dither is not a function of the seed")
	}

	la, _ := floats(a)
	for i, v := range la {
		if math.Abs(float64(v-src[srcHash][0][i])) > 2.0/32768 {
			t.Fatalf("frame %d moved by %v", i, v-src[srcHash][0][i])
		}
	}
}

func TestSpeedReverseAndFades(t *testing.T) {
	ramp := make([]float32, 4800)
	for i := range ramp {
		ramp[i] = float32(i) / 4800
	}

	src := memSource{srcHash: {ramp, ramp}}

	t.Run("double speed plays every other frame", func(t *testing.T) {
		c := clip("acl_c000000001", 0, 0, 1200)
		c.Speed = 2000
		raw, n := renderRaw(t, docWith(map[string]int{srcHash: 4800}, c), src)

		l, _ := floats(raw)
		if n != 1200 || math.Abs(float64(l[600]-ramp[1200])) > 1e-6 {
			t.Fatalf("n %d, l[600] %v want %v", n, l[600], ramp[1200])
		}
	})

	t.Run("reverse plays the window backwards", func(t *testing.T) {
		c := clip("acl_c000000001", 0, 1000, 1000)
		c.Reverse = true
		raw, _ := renderRaw(t, docWith(map[string]int{srcHash: 4800}, c), src)

		l, _ := floats(raw)
		if l[0] != ramp[1999] || l[999] != ramp[1000] {
			t.Fatalf("l[0] %v l[999] %v", l[0], l[999])
		}
	})

	t.Run("a fade in and out shapes the ends", func(t *testing.T) {
		flat := memSource{srcHash: toneOf(1000, 0, 4800)}
		c := clip("acl_c000000001", 0, 0, 4800)
		c.FadeIn, c.FadeOut = 480, 480
		raw, _ := renderRaw(t, docWith(map[string]int{srcHash: 4800}, c), flat)

		l, _ := floats(raw)
		if math.Abs(float64(l[0])) > 0.01 || math.Abs(float64(l[4799])) > 0.01 {
			t.Fatalf("ends %v %v", l[0], l[4799])
		}
	})

	t.Run("a crossfade keeps the level of a steady signal", func(t *testing.T) {
		dc := memSource{srcHash: {half(9600), half(9600)}}
		a := clip("acl_c000000001", 0, 0, 4800)
		b := clip("acl_c000000002", 4000, 0, 4800)
		a.FadeOut, b.FadeIn = 800, 800

		raw, _ := renderRaw(t, docWith(map[string]int{srcHash: 9600}, a, b), dc)

		l, _ := floats(raw)
		for i := 4000; i < 4800; i++ {
			if math.Abs(float64(l[i])-0.5) > 1e-5 {
				t.Fatalf("frame %d: %v", i, l[i])
			}
		}
	})
}

func half(n int) []float32 {
	out := make([]float32, n)
	for i := range out {
		out[i] = 0.5
	}

	return out
}

func TestTracksPanEnvelopeMuteAndSolo(t *testing.T) {
	src := memSource{srcHash: {half(4800), half(4800)}}

	build := func() *coreaudio.Document {
		d := docWith(map[string]int{srcHash: 4800}, clip("acl_c000000001", 0, 0, 4800))
		d.Tracks = append(d.Tracks, coreaudio.Track{
			ID: "atk_b000000002", Name: "B", Kind: coreaudio.TrackMusic,
			Clips: []coreaudio.Clip{clip("acl_c000000002", 0, 0, 4800)},
		})

		return d
	}

	level := func(d *coreaudio.Document) (float32, float32) {
		raw, _ := renderRaw(t, d, src)
		l, r := floats(raw)

		return l[2400], r[2400]
	}

	d := build()
	if l, r := level(d); math.Abs(float64(l)-1) > 1e-6 || math.Abs(float64(r)-1) > 1e-6 {
		t.Fatalf("two tracks of 0.5 sum to %v %v", l, r)
	}

	d = build()
	d.Tracks[1].Mute = true

	if l, _ := level(d); math.Abs(float64(l)-0.5) > 1e-6 {
		t.Fatalf("muted: %v", l)
	}

	d = build()
	d.Tracks[1].Solo = true

	if l, _ := level(d); math.Abs(float64(l)-0.5) > 1e-6 {
		t.Fatalf("solo: %v", l)
	}

	d = build()
	d.Tracks[0].Pan = -100

	if l, r := level(d); math.Abs(float64(l)-1) > 1e-6 || math.Abs(float64(r)-0.5) > 1e-6 {
		t.Fatalf("hard left on one track: %v %v", l, r)
	}

	d = build()
	d.Tracks[0].GainDB = -6.0206
	d.Tracks[0].Volume = []coreaudio.Point{{At: 0, Value: 0}, {At: 4800, Value: -20}}

	l, _ := level(d)
	// The envelope replaces the gain: at the middle it is -10 dB on a track of 0.5, plus the other track.
	want := 0.5*fromDB(-10) + 0.5

	if math.Abs(float64(l)-want) > 1e-3 {
		t.Fatalf("envelope: %v want %v", l, want)
	}

	d = build()
	d.Tracks[1].Kind = coreaudio.TrackBus
	d.Tracks[1].Clips = nil

	if l, _ := level(d); math.Abs(float64(l)-0.5) > 1e-6 {
		t.Fatalf("bus: %v", l)
	}
}

func TestTheTailOfAnEffectIsKept(t *testing.T) {
	imp := make([]float32, 480)
	imp[0] = 1
	src := memSource{srcHash: {imp, imp}}
	d := docWith(map[string]int{srcHash: 480}, clip("acl_c000000001", 0, 0, 480))
	d.Tracks[0].Fx = []coreaudio.Fx{
		{ID: "afx_f000000001", Kind: "reverb", Enabled: true, Params: map[string]float64{"mix": 0.5}},
	}

	raw, n := renderRaw(t, d, src)
	if n <= 480+SampleRate {
		t.Fatalf("no tail: %d frames", n)
	}

	l, _ := floats(raw)

	var tail float64
	for _, v := range l[4800:24000] {
		tail += float64(v * v)
	}

	if tail == 0 {
		t.Fatal("the room is silent")
	}

	for _, v := range l {
		if math.IsNaN(float64(v)) || math.Abs(float64(v)) > 4 {
			t.Fatalf("unstable reverb: %v", v)
		}
	}
}

func TestDelayEchoesAtItsTime(t *testing.T) {
	imp := make([]float32, 4800)
	imp[0] = 1
	src := memSource{srcHash: {imp, imp}}
	d := docWith(map[string]int{srcHash: 4800}, clip("acl_c000000001", 0, 0, 4800))
	d.Tracks[0].Fx = []coreaudio.Fx{{
		ID: "afx_f000000001", Kind: "delay", Enabled: true,
		Params: map[string]float64{"time_ms": 100, "feedback": 0.5, "mix": 1, "lowpass_hz": 20000},
	}}

	raw, _ := renderRaw(t, d, src)
	l, _ := floats(raw)

	if l[0] != 1 || l[4800] < 0.3 || l[4799] != 0 {
		t.Fatalf("first echo: l[0]=%v l[4799]=%v l[4800]=%v", l[0], l[4799], l[4800])
	}

	if l[9600] < 0.1 || l[9600] > l[4800] {
		t.Fatalf("second echo %v after the first %v", l[9600], l[4800])
	}
}

func TestEQResponseMatchesTheFilter(t *testing.T) {
	bell := map[string]float64{"b1_hz": 1000, "b1_gain_db": 6, "b1_q": 1, "b1_type": 0}
	resp := EQResponse(bell, []float64{1000, 100, 10000})

	if math.Abs(resp[0]-6) > 0.05 || math.Abs(resp[1]) > 0.5 || math.Abs(resp[2]) > 0.5 {
		t.Fatalf("bell response %v", resp)
	}

	low := EQResponse(map[string]float64{"b1_hz": 200, "b1_gain_db": 6, "b1_q": 0.7, "b1_type": 1}, []float64{30, 5000})
	if low[0] < 5 || math.Abs(low[1]) > 0.3 {
		t.Fatalf("low shelf %v", low)
	}

	high := EQResponse(
		map[string]float64{"b1_hz": 6000, "b1_gain_db": -6, "b1_q": 0.7, "b1_type": 2},
		[]float64{300, 18000},
	)
	if high[1] > -5 || math.Abs(high[0]) > 0.3 {
		t.Fatalf("high shelf %v", high)
	}

	hp := EQResponse(map[string]float64{"hp_hz": 200}, []float64{20, 200, 2000})
	if hp[0] > -30 || math.Abs(hp[1]+3) > 0.5 || math.Abs(hp[2]) > 0.1 {
		t.Fatalf("high-pass %v", hp)
	}

	// The curve is the gain a sine really gets through the stage.
	st := newMultiEQ(fullEQ(bell))
	l, r := make([]float64, 48000), make([]float64, 48000)

	for i := range l {
		l[i] = 0.1 * math.Sin(2*math.Pi*1000*float64(i)/SampleRate)
		r[i] = l[i]
	}

	st.process(l, r)

	var peak float64
	for _, v := range l[24000:] {
		peak = math.Max(peak, math.Abs(v))
	}

	if got := 20 * math.Log10(peak/0.1); math.Abs(got-6) > 0.1 {
		t.Fatalf("the sine gained %.2f dB, want 6", got)
	}
}

func fullEQ(p map[string]float64) map[string]float64 { return maps.Clone(p) }

func TestMeterSeriesOfASteadyTone(t *testing.T) {
	sig := toneOf(1000, -23, 10*48000)
	m := NewMeter()

	inter := make([]float32, 0, len(sig[0])*2)
	for i := range sig[0] {
		inter = append(inter, sig[0][i], sig[1][i])
	}

	m.Write(inter)

	series := m.Series()
	if len(series) != 100 {
		t.Fatalf("%d points for 10 s", len(series))
	}

	if series[2].Momentary != nil || series[3].Momentary == nil || series[28].ShortTerm != nil ||
		series[29].ShortTerm == nil {
		t.Fatal("the windows fill late")
	}

	if v := *series[50].Momentary; math.Abs(v+23) > 0.1 {
		t.Fatalf("momentary %v, want -23", v)
	}

	if v := *series[99].ShortTerm; math.Abs(v+23) > 0.1 {
		t.Fatalf("short-term %v, want -23", v)
	}

	if tp := *series[50].TruePeakDBTP; math.Abs(tp+23) > 0.2 {
		t.Fatalf("true peak %v, want about -23", tp)
	}

	if lra := m.LRA(); lra > 0.1 {
		t.Fatalf("a steady tone has a range of %v", lra)
	}

	if got := *m.Result().IntegratedLUFS; math.Abs(got+23) > 0.1 {
		t.Fatalf("integrated %v", got)
	}
}

func TestLoudnessRangeOfTwoLevels(t *testing.T) {
	quiet, loud := toneOf(1000, -40, 30*48000), toneOf(1000, -20, 30*48000)
	m := NewMeter()
	inter := make([]float32, 0, 120*48000)

	for _, s := range [][2][]float32{quiet, loud} {
		for i := range s[0] {
			inter = append(inter, s[0][i], s[1][i])
		}
	}

	m.Write(inter)

	if lra := m.LRA(); lra < 15 || lra > 21 {
		t.Fatalf("a range of 20 LU measured %v", lra)
	}
}

func TestEnvelopeInterpolation(t *testing.T) {
	pts := []envPoint{{100, -10}, {200, 0}, {400, 20}}

	for f, want := range map[int64]float64{0: -10, 100: -10, 150: -5, 200: 0, 300: 10, 400: 20, 999: 20} {
		if got := envAt(pts, f); math.Abs(got-want) > 1e-9 {
			t.Errorf("envAt(%d) = %v, want %v", f, got, want)
		}
	}
}

func TestBalance(t *testing.T) {
	if l, r := balance(0); l != 1 || r != 1 {
		t.Fatalf("centre %v %v", l, r)
	}

	if l, r := balance(100); l > 1e-9 || r != 1 {
		t.Fatalf("hard right %v %v", l, r)
	}

	if l, r := balance(-50); math.Abs(l-1) > 1e-9 || math.Abs(r-math.Cos(math.Pi/4)) > 1e-9 {
		t.Fatalf("half left %v %v", l, r)
	}
}
