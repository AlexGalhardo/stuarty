package audio

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

// FinishOptions are the loudness stage of a mix (SDD-026 section 6).
type FinishOptions struct {
	// TargetLUFS is the integrated loudness to reach, or nil to leave the mix as it is (no gain, no limiter).
	TargetLUFS *float64
	// CeilingDBTP is the highest true peak the result may have.
	CeilingDBTP float64
	// DitherBits is 16 to add triangular noise of one 16-bit step before the file is rounded to 16 bits, or 0.
	DitherBits int
	// Seed seeds the noise, so two runs write the same bytes.
	Seed uint64
}

// MixLoudness is the measurement of a mix.
type MixLoudness struct {
	Measurement
	LRA float64 `json:"lra"`
}

// FinishResult is what the loudness stage did.
type FinishResult struct {
	Measured MixLoudness `json:"measured"` // the mix as it came, before the stage
	Final    MixLoudness `json:"final"`    // the mix as written
	GainDB   float64     `json:"gain_db"`  // the gain applied before the limiter
	Passes   int         `json:"passes"`
	Limited  bool        `json:"limited"` // the limiter took anything off
}

// The limits of the search of the loudness stage.
const (
	maxFinishPasses = 5
	loudnessTol     = 0.1  // LU: close enough to the target to stop
	peakTol         = 0.01 // dB over the ceiling that is tolerated
)

// frameBytes is the size of a frame of the raw mix: two 32-bit floats.
const frameBytes = 8

// Finish reads the raw float mix of RenderMix twice or more, measures it, brings it to the target loudness
// with a gain and the true-peak limiter, and writes the result as raw 32-bit float stereo frames to dst
// (nil to measure only). The same input and options give the same bytes.
func Finish(src io.ReadSeeker, frames int64, dst io.Writer, o FinishOptions) (FinishResult, error) {
	var res FinishResult

	measured, err := finishPass(src, frames, nil, passParams{gain: 1})
	if err != nil {
		return res, err
	}

	res.Measured, res.Final, res.Passes = measured.l, measured.l, 1

	if o.TargetLUFS == nil || measured.l.IntegratedLUFS == nil {
		if dst != nil {
			if _, err := finishPass(
				src,
				frames,
				dst,
				passParams{gain: 1, dither: o.DitherBits, seed: o.Seed},
			); err != nil {
				return res, err
			}
		}

		return res, nil
	}

	gainDB := *o.TargetLUFS - *measured.l.IntegratedLUFS
	ceil := o.CeilingDBTP
	chosen := passParams{}

	for res.Passes < maxFinishPasses {
		chosen = passParams{gain: fromDB(gainDB), ceilingDB: ceil, limit: true, dither: o.DitherBits, seed: o.Seed}

		out, err := finishPass(src, frames, nil, chosen)
		if err != nil {
			return res, err
		}

		res.Passes++
		res.Final, res.GainDB, res.Limited = out.l, gainDB, out.limited

		over := 0.0
		if tp := out.l.TruePeakDBTP; tp != nil {
			over = *tp - o.CeilingDBTP
		}

		switch {
		case over > peakTol:
			ceil -= over + 0.02
		case out.l.IntegratedLUFS != nil && math.Abs(*out.l.IntegratedLUFS-*o.TargetLUFS) > loudnessTol && out.limited:
			gainDB += *o.TargetLUFS - *out.l.IntegratedLUFS
		default:
			return writeFinal(src, frames, dst, chosen, res)
		}
	}

	return writeFinal(src, frames, dst, chosen, res)
}

func writeFinal(src io.ReadSeeker, frames int64, dst io.Writer, p passParams, res FinishResult) (FinishResult, error) {
	if dst == nil {
		return res, nil
	}

	_, err := finishPass(src, frames, dst, p)

	return res, err
}

type passParams struct {
	gain      float64
	ceilingDB float64
	limit     bool
	dither    int
	seed      uint64
}

type passOut struct {
	l       MixLoudness
	limited bool
}

// passRunner is one streaming pass over the mix: the buffers and the state of the limiter, the dither and the meter.
type passRunner struct {
	bw      *bufio.Writer
	meter   *Meter
	lim     *tpLimiter
	dither  *dither
	out     []float32
	raw     []byte
	written int64
}

func (p *passRunner) emit(l, r float64) {
	l, r = p.dither.apply(l), p.dither.apply(r)
	p.out = append(p.out, float32(l), float32(r))
	p.raw = binary.LittleEndian.AppendUint32(p.raw, math.Float32bits(float32(l)))
	p.raw = binary.LittleEndian.AppendUint32(p.raw, math.Float32bits(float32(r)))
	p.written++
}

func (p *passRunner) flush() error {
	p.meter.Write(p.out)
	p.out = p.out[:0]

	if p.bw != nil {
		if _, err := p.bw.Write(p.raw); err != nil {
			return err
		}
	}

	p.raw = p.raw[:0]

	return nil
}

// frame takes one frame of the input, with the gain, through the limiter when there is one.
func (p *passRunner) frame(l, r float64) {
	if p.lim == nil {
		p.emit(l, r)

		return
	}

	if ol, or, ok := p.lim.push(l, r); ok {
		p.emit(ol, or)
	}
}

// finishPass streams the mix once: gain, limiter and dither, measured and, when dst is not nil, written.
func finishPass(src io.ReadSeeker, frames int64, dst io.Writer, p passParams) (passOut, error) {
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return passOut{}, err
	}

	run := &passRunner{
		meter: NewMeter(), dither: newDither(p.dither, p.seed),
		out: make([]float32, 0, RenderBlock*2), raw: make([]byte, 0, RenderBlock*frameBytes),
	}

	if dst != nil {
		run.bw = bufio.NewWriterSize(dst, 1<<20)
	}

	if p.limit {
		run.lim = newTPLimiter(p.ceilingDB)
	}

	br := bufio.NewReaderSize(src, 1<<20)
	in := make([]byte, RenderBlock*frameBytes)

	for left := frames; left > 0; {
		n := min(left, RenderBlock)

		chunk := in[:n*frameBytes]
		if _, err := io.ReadFull(br, chunk); err != nil {
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}

			return passOut{}, fmt.Errorf("the float mix is shorter than %d frames: %w", frames, err)
		}

		for i := 0; i < len(chunk); i += frameBytes {
			l := mul(float64(math.Float32frombits(binary.LittleEndian.Uint32(chunk[i:]))), p.gain)
			r := mul(float64(math.Float32frombits(binary.LittleEndian.Uint32(chunk[i+4:]))), p.gain)
			run.frame(l, r)
		}

		if err := run.flush(); err != nil {
			return passOut{}, err
		}

		left -= n
	}

	if run.lim != nil {
		for range LimiterDelay {
			run.frame(0, 0)
		}

		if err := run.flush(); err != nil {
			return passOut{}, err
		}
	}

	if run.written != frames {
		return passOut{}, fmt.Errorf("audio: the loudness stage wrote %d frames, want %d", run.written, frames)
	}

	if run.bw != nil {
		if err := run.bw.Flush(); err != nil {
			return passOut{}, err
		}
	}

	return passOut{
		l:       MixLoudness{Measurement: run.meter.Result(), LRA: run.meter.LRA()},
		limited: run.lim != nil && run.lim.reduced,
	}, nil
}

// dither adds triangular noise of one step of a word length, from a xorshift generator.
type dither struct {
	on    bool
	step  float64
	state uint64
}

func newDither(bits int, seed uint64) *dither {
	if bits == 0 {
		return &dither{}
	}

	return &dither{on: true, step: 1 / math.Exp2(float64(bits-1)), state: seed | 1}
}

func (d *dither) next() float64 {
	d.state ^= d.state << 13
	d.state ^= d.state >> 7
	d.state ^= d.state << 17

	return float64(d.state>>11) / float64(1<<53)
}

func (d *dither) apply(v float64) float64 {
	if !d.on {
		return v
	}

	return v + mul(d.next()-d.next(), d.step)
}
