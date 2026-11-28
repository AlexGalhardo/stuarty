package audio

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"

	coreaudio "github.com/AlexGalhardo/stuarty/core/audio"
)

// RenderBlock is how many frames the render handles at once, so its memory does not grow with the length of the mix.
const RenderBlock = 4096

// Source gives the decoded audio of a file of the document: 48 kHz stereo float samples, by content hash.
type Source interface {
	// Frames is the length of the file in frames, and false for a file it does not have.
	Frames(hash string) (int64, bool)
	// ReadAt fills l and r with the frames starting at frame at; what is past the end of the file is zero.
	ReadAt(hash string, at int64, l, r []float32) error
}

// toRender converts a position of a document (samples of its own rate) to frames of the render, which is always
// 48 kHz, half up.
func toRender(rate int, x int64) int64 {
	if rate == SampleRate {
		return x
	}

	return (x*SampleRate + int64(rate)/2) / int64(rate)
}

// FxSpecs turns a chain of a document into what the render runs, with every parameter given.
func FxSpecs(chain []coreaudio.Fx) []FxSpec {
	out := make([]FxSpec, len(chain))
	for i, f := range chain {
		out[i] = FxSpec{Kind: f.Kind, Enabled: f.Enabled, Params: f.FullParams()}
	}

	return out
}

// DocumentTail is the frames after the last clip that the render keeps for the tail of the effects of the mix.
func DocumentTail(d *coreaudio.Document) int64 {
	tail := TailFrames(FxSpecs(d.Master.Fx))

	for i := range d.Tracks {
		tail = max(tail, TailFrames(FxSpecs(d.Tracks[i].Fx)))
	}

	return int64(tail)
}

// RenderFrames is how many frames RenderMix writes: the document and the tail of its effects.
func RenderFrames(d *coreaudio.Document) int64 {
	if coreaudio.Duration(d) == 0 {
		return 0
	}

	return toRender(d.SampleRate, coreaudio.Duration(d)) + DocumentTail(d)
}

// trackRun is a track being rendered: its chain, its gains and what it needs to be heard.
type trackRun struct {
	t      *coreaudio.Track
	chain  *fxChain
	active bool
	lat    int
	primed bool
	vol    []envPoint
	pan    []envPoint
	rate   int
	src    Source
	scr    scratch
}

type scratch struct {
	l, r []float32
}

type envPoint struct {
	at    int64
	value float64
}

func envPoints(rate int, pts []coreaudio.Point) []envPoint {
	out := make([]envPoint, len(pts))
	for i, p := range pts {
		out[i] = envPoint{toRender(rate, p.At), p.Value}
	}

	return out
}

// envAt is the value of an envelope at a frame: straight lines between points, the nearest point outside them.
func envAt(pts []envPoint, f int64) float64 {
	i, found := slices.BinarySearchFunc(pts, f, func(p envPoint, at int64) int {
		switch {
		case p.at < at:
			return -1
		case p.at > at:
			return 1
		}

		return 0
	})

	switch {
	case found:
		return pts[i].value
	case i == 0:
		return pts[0].value
	case i == len(pts):
		return pts[len(pts)-1].value
	}

	a, b := pts[i-1], pts[i]
	frac := float64(f-a.at) / float64(b.at-a.at)

	return a.value + mul(b.value-a.value, frac)
}

// fadeCurve is the raised cosine, 0 at x = 0 and 1 at x = 1: a fade in; 1 - fadeCurve(x) is the fade out that
// crosses it with no change of level.
func fadeCurve(x float64) float64 { return 0.5 - 0.5*math.Cos(math.Pi*math.Min(math.Max(x, 0), 1)) }

// renderClip adds the part of a clip that falls in frames [f0, f0+n) of the render to l and r.
func (tr *trackRun) renderClip(c *coreaudio.Clip, f0 int64, n int, l, r []float64) error {
	start := toRender(tr.rate, c.Start)
	end := toRender(tr.rate, c.End())
	from, to := max(start, f0), min(end, f0+int64(n))

	if from >= to {
		return nil
	}

	length := end - start
	srcIn := toRender(tr.rate, c.SourceIn)
	speed := int64(c.Speed)
	window := length * speed / coreaudio.NormalSpeed // frames of the file the clip plays
	gain := fromDB(c.GainDB)
	fadeIn, fadeOut := toRender(tr.rate, c.FadeIn), toRender(tr.rate, c.FadeOut)

	// The frames of the file this block needs, with two on each side for the interpolation.
	first, last := tr.srcPos(
		c.Reverse,
		srcIn,
		window,
		speed,
		from-start,
	), tr.srcPos(
		c.Reverse,
		srcIn,
		window,
		speed,
		to-1-start,
	)
	lo, hi := min(first, last)/coreaudio.NormalSpeed-1, max(first, last)/coreaudio.NormalSpeed+2
	size := int(hi - lo + 1)

	tr.scr.l, tr.scr.r = grow32(tr.scr.l, size), grow32(tr.scr.r, size)

	if err := tr.src.ReadAt(c.Asset, lo, tr.scr.l, tr.scr.r); err != nil {
		return err
	}

	for f := from; f < to; f++ {
		t := f - start
		pos := tr.srcPos(c.Reverse, srcIn, window, speed, t)
		idx, frac := pos/coreaudio.NormalSpeed-lo, float64(pos%coreaudio.NormalSpeed)/coreaudio.NormalSpeed
		g := gain

		if fadeIn > 0 && t < fadeIn {
			g = mul(g, fadeCurve((float64(t)+0.5)/float64(fadeIn)))
		}

		if fadeOut > 0 && length-t <= fadeOut {
			g = mul(g, 1-fadeCurve((float64(t)+0.5-float64(length-fadeOut))/float64(fadeOut)))
		}

		i := int(f - f0)

		if frac == 0 {
			l[i] += mul(float64(tr.scr.l[idx]), g)
			r[i] += mul(float64(tr.scr.r[idx]), g)

			continue
		}

		l[i] += mul(cubic(tr.scr.l, int(idx), frac), g)
		r[i] += mul(cubic(tr.scr.r, int(idx), frac), g)
	}

	return nil
}

// srcPos is the position in the file, in thousandths of a frame, that the frame t of a clip plays.
func (tr *trackRun) srcPos(reverse bool, srcIn, window, speed, t int64) int64 {
	if !reverse {
		return srcIn*coreaudio.NormalSpeed + t*speed
	}

	return (srcIn+window-1)*coreaudio.NormalSpeed - t*speed
}

func grow32(b []float32, n int) []float32 {
	if cap(b) < n {
		return make([]float32, n)
	}

	return b[:n]
}

// cubic is the Catmull-Rom interpolation between the samples idx and idx+1 at the fraction frac.
func cubic(s []float32, idx int, frac float64) float64 {
	p0, p1, p2, p3 := float64(s[idx-1]), float64(s[idx]), float64(s[idx+1]), float64(s[idx+2])

	return p1 + 0.5*frac*(p2-p0+frac*(2*p0-5*p1+4*p2-p3+frac*(3*(p1-p2)+p3-p0)))
}

// mixTrack renders the frames [f0, f0+n) of a track, after its chain, gain, envelope and pan, into l and r.
func (tr *trackRun) mixTrack(f0 int64, n int, l, r []float64) error {
	if !tr.primed {
		tr.primed = true

		if tr.lat > 0 {
			// The chain delays its output: run the first frames through and drop what comes out.
			pl, pr := make([]float64, tr.lat), make([]float64, tr.lat)
			if err := tr.clipsInto(0, tr.lat, pl, pr); err != nil {
				return err
			}

			tr.chain.process(pl, pr)
		}
	}

	if err := tr.clipsInto(f0+int64(tr.lat), n, l, r); err != nil {
		return err
	}

	tr.chain.process(l, r)

	constGain := fromDB(tr.t.GainDB)
	constL, constR := balance(float64(tr.t.Pan))

	for i := range l {
		f := f0 + int64(i)
		g, gl, gr := constGain, constL, constR

		if len(tr.vol) > 0 {
			g = fromDB(envAt(tr.vol, f))
		}

		if len(tr.pan) > 0 {
			gl, gr = balance(envAt(tr.pan, f))
		}

		l[i] = mul(mul(l[i], g), gl)
		r[i] = mul(mul(r[i], g), gr)
	}

	return nil
}

// balance is the gains of the two channels for a pan from -100 (left) to 100 (right): the channel on the side of
// the pan keeps its level and the other falls by a quarter of a cosine, so the centre is untouched.
func balance(pan float64) (l, r float64) {
	p := math.Min(math.Max(pan/100, -1), 1)

	return math.Cos(math.Max(p, 0) * math.Pi / 2), math.Cos(math.Max(-p, 0) * math.Pi / 2)
}

func (tr *trackRun) clipsInto(f0 int64, n int, l, r []float64) error {
	for i := range l[:n] {
		l[i], r[i] = 0, 0
	}

	for i := range tr.t.Clips {
		if err := tr.renderClip(&tr.t.Clips[i], f0, n, l, r); err != nil {
			return err
		}
	}

	return nil
}

// RenderMix renders the mix of a document, after the master chain and its gain but before the loudness stage, as
// 32-bit float little-endian stereo frames (no header) to out, and returns how many frames it wrote. Every
// product goes through mul so the bytes are the same on every machine.
func RenderMix(ctx context.Context, d *coreaudio.Document, src Source, out io.Writer) (int64, error) {
	total := RenderFrames(d)
	if total == 0 {
		return 0, nil
	}

	for h := range d.Assets {
		if _, ok := src.Frames(h); !ok {
			return 0, fmt.Errorf("audio: the file %s is not available", h)
		}
	}

	tracks, err := newTrackRuns(d, src)
	if err != nil {
		return 0, err
	}

	master, err := newFxChain(FxSpecs(d.Master.Fx))
	if err != nil {
		return 0, err
	}

	mrun := &masterRun{chain: master, gain: fromDB(d.Master.GainDB)}
	mrun.lat = master.lat

	room := RenderBlock + mrun.lat

	for _, t := range tracks {
		room = max(room, RenderBlock+mrun.lat+t.lat)
	}

	bl, br := make([]float64, room), make([]float64, room)
	tl, trr := make([]float64, room), make([]float64, room)
	buf := make([]byte, 0, RenderBlock*8)

	for f0 := int64(0); f0 < total; f0 += RenderBlock {
		if err := ctx.Err(); err != nil {
			return 0, err
		}

		n := int(min(int64(RenderBlock), total-f0))
		if err := mixTracks(tracks, f0, n, mrun, bl, br, tl, trr); err != nil {
			return 0, err
		}

		buf = buf[:0]
		for i := range n {
			buf = binary.LittleEndian.AppendUint32(buf, math.Float32bits(float32(bl[i])))
			buf = binary.LittleEndian.AppendUint32(buf, math.Float32bits(float32(br[i])))
		}

		if _, err := out.Write(buf); err != nil {
			return 0, err
		}
	}

	return total, nil
}

type masterRun struct {
	chain  *fxChain
	gain   float64
	lat    int
	primed bool
}

func newTrackRuns(d *coreaudio.Document, src Source) ([]*trackRun, error) {
	soloed := false

	for i := range d.Tracks {
		soloed = soloed || d.Tracks[i].Solo
	}

	var out []*trackRun

	for i := range d.Tracks {
		t := &d.Tracks[i]

		ch, err := newFxChain(FxSpecs(t.Fx))
		if err != nil {
			return nil, err
		}

		out = append(out, &trackRun{
			t: t, chain: ch, lat: ch.lat, rate: d.SampleRate, src: src,
			active: !t.Mute && (!soloed || t.Solo) && t.Kind != coreaudio.TrackBus,
			vol:    envPoints(d.SampleRate, t.Volume), pan: envPoints(d.SampleRate, t.PanEnv),
		})
	}

	return out, nil
}

// mixTracks sums the tracks of a block into the master buffers bl and br, runs the master chain and its gain, and
// leaves the n frames of the block, aligned, at the start of bl and br.
func mixTracks(tracks []*trackRun, f0 int64, n int, m *masterRun, bl, br, tl, tr []float64) error {
	lat := m.lat

	// The master chain delays its output by lat frames, so it is fed the frames from lat later.
	if !m.primed {
		m.primed = true

		if lat > 0 {
			pl, pr := make([]float64, lat), make([]float64, lat)
			if err := sumTracks(tracks, 0, lat, pl, pr, tl, tr); err != nil {
				return err
			}

			m.chain.process(pl, pr)
		}
	}

	if err := sumTracks(tracks, f0+int64(lat), n, bl[:n], br[:n], tl, tr); err != nil {
		return err
	}

	m.chain.process(bl[:n], br[:n])

	for i := range n {
		bl[i], br[i] = mul(bl[i], m.gain), mul(br[i], m.gain)
	}

	return nil
}

// sumTracks renders the frames [at, at+n) of every active track and adds them into l and r. The frames of a track
// are asked for at the position it would play them, so a chain with latency is aligned by its own mixTrack.
func sumTracks(tracks []*trackRun, at int64, n int, l, r, tl, tr []float64) error {
	for i := range l[:n] {
		l[i], r[i] = 0, 0
	}

	for _, t := range tracks {
		if !t.active {
			// A silent track still runs its chain so that its tail and state stay in step.
			continue
		}

		if len(tl) < n {
			return errors.New("audio: the render buffer is too small")
		}

		if err := t.mixTrack(at, n, tl[:n], tr[:n]); err != nil {
			return err
		}

		for i := range n {
			l[i] += tl[i]
			r[i] += tr[i]
		}
	}

	return nil
}
