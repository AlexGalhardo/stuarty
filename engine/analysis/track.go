package analysis

import (
	"context"
	"math"

	"github.com/AlexGalhardo/stuarty/core/videoanalysis"
)

// The constants of the box tracker (SDD-004 §3.19).
const (
	// lostMAD is the mean absolute difference (0 to 255) above which the patch is not found.
	lostMAD     = 48
	minTemplate = 8
	// The search reaches from minReach to maxReach pixels around the last position, half the box when between.
	minReach = 20
	maxReach = 64
	// maxPoints is about how many pixels of the patch are compared at one position.
	maxPoints = 1600
	// A size is tried in steps of 3%, and kept only when it fits at least 4% better than the one before.
	scaleStep  = 1.03
	scaleGain  = 0.96
	scaleTries = 3
)

// patch is the picture under the box at one size.
type patch struct {
	w, h int
	pix  []byte
}

// resized is the patch at f times its size, by bilinear sampling; nil when it would be too small or not fit in fw by
// fh.
func (t *patch) resized(f float64, fw, fh int) *patch {
	out := &patch{w: int(math.Round(float64(t.w) * f)), h: int(math.Round(float64(t.h) * f))}
	if out.w < minTemplate || out.h < minTemplate || out.w > fw || out.h > fh {
		return nil
	}

	out.pix = make([]byte, out.w*out.h)

	for y := range out.h {
		sy := min(max((float64(y)+0.5)*float64(t.h)/float64(out.h)-0.5, 0), float64(t.h-1))
		y0 := int(sy)
		y1, fy := min(y0+1, t.h-1), sy-float64(y0)

		for x := range out.w {
			sx := min(max((float64(x)+0.5)*float64(t.w)/float64(out.w)-0.5, 0), float64(t.w-1))
			x0 := int(sx)
			x1, fx := min(x0+1, t.w-1), sx-float64(x0)
			at := func(px, py int) float64 { return float64(t.pix[py*t.w+px]) }
			top := at(x0, y0)*(1-fx) + at(x1, y0)*fx
			low := at(x0, y1)*(1-fx) + at(x1, y1)*fx
			out.pix[y*out.w+x] = byte(top*(1-fy) + low*fy + 0.5)
		}
	}

	return out
}

// match is where a patch was found: its middle, its size against the box that was drawn and how well it fits.
type match struct {
	cx, cy, scale, mad float64
}

// TrackBox follows the patch under a box (in ten-thousandths of the frame, drawn on frame at) through the
// frames, forward and backward (SDD-004 §3.19): around the last position it looks for the offset with the least
// sum of absolute differences, refined to sub-pixels, and then tries the patch a little smaller and a little
// larger. A frame where the patch is not found keeps the last good position and size. times are the instants of
// the frames in the asset, in ms. The path has one sample per frame. progress, which may be nil, is told how many
// frames were searched; the search stops with the error of ctx when it ends.
func TrackBox(
	ctx context.Context,
	frames []*Gray,
	times []int,
	at int,
	box videoanalysis.Box,
	progress func(done int),
) ([]videoanalysis.PathSample, error) {
	n := len(frames)
	if at < 0 || at >= n {
		return nil, nil
	}

	ref := frames[at]
	pixels := func(v, side int) int { return (v*side + videoanalysis.Unit/2) / videoanalysis.Unit }
	tpl := &patch{
		w: min(max(pixels(box.Width, ref.W), minTemplate), ref.W),
		h: min(max(pixels(box.Height, ref.H), minTemplate), ref.H),
	}
	x0 := min(max(pixels(box.X, ref.W), 0), ref.W-tpl.w)
	y0 := min(max(pixels(box.Y, ref.H), 0), ref.H-tpl.h)
	start := match{cx: float64(x0) + float64(tpl.w)/2, cy: float64(y0) + float64(tpl.h)/2, scale: 1}

	// The patch is whole pixels: the path keeps the middle of the box the person drew.
	offX := float64(2*box.X+box.Width)*float64(ref.W)/(2*videoanalysis.Unit) - start.cx
	offY := float64(2*box.Y+box.Height)*float64(ref.H)/(2*videoanalysis.Unit) - start.cy

	for y := range tpl.h {
		tpl.pix = append(tpl.pix, ref.Pix[(y0+y)*ref.W+x0:][:tpl.w]...)
	}

	out := make([]videoanalysis.PathSample, n)
	sample := func(i int, m match, score int, lost bool) {
		out[i] = videoanalysis.PathSample{
			TMS:   times[i],
			X:     min(max(int(math.Round((m.cx+offX)*videoanalysis.Unit/float64(ref.W))), 0), videoanalysis.Unit),
			Y:     min(max(int(math.Round((m.cy+offY)*videoanalysis.Unit/float64(ref.H))), 0), videoanalysis.Unit),
			Scale: min(max(int(math.Round(m.scale*1000)), videoanalysis.MinPathScale), videoanalysis.MaxPathScale),
			Score: score,
			Lost:  lost,
		}
	}

	sample(at, start, 1000, false)

	done := 1

	for _, dir := range []int{1, -1} {
		last, cur := start, tpl

		for i := at + dir; i >= 0 && i < n; i += dir {
			if err := ctx.Err(); err != nil {
				return nil, err
			}

			found, p := follow(frames[i], tpl, cur, last)
			lost := found.mad > lostMAD

			if !lost {
				last, cur = found, p
			}

			sample(i, last, min(max(1000-int(found.mad*1000/255), 0), 1000), lost)

			done++
			if progress != nil {
				progress(done)
			}
		}
	}

	return out, nil
}

// follow finds the patch in the next frame: at its last size first, then, around what it found, up to scaleTries
// steps smaller or larger for as long as each fits better than the one before.
func follow(f *Gray, tpl, cur *patch, last match) (match, *patch) {
	reach := min(max(max(cur.w, cur.h)/2, minReach), maxReach)
	same := findPatch(f, cur, last.cx, last.cy, reach, 2)
	same.scale = last.scale
	best, size := same, cur

	for _, step := range []float64{1 / scaleStep, scaleStep} {
		at, scale := same, last.scale

		for range scaleTries {
			scale *= step
			if scale*1000 < videoanalysis.MinPathScale || scale*1000 > videoanalysis.MaxPathScale {
				break
			}

			p := tpl.resized(scale, f.W, f.H)
			if p == nil {
				break
			}

			m := findPatch(f, p, at.cx, at.cy, 2, 1)
			if m.mad >= at.mad*scaleGain {
				break
			}

			m.scale = scale
			at = m

			if m.mad < best.mad {
				best, size = m, p
			}
		}
	}

	return best, size
}

// findPatch looks for the patch with its middle within reach pixels of (cx, cy), first every stride pixels and then
// around the best of them, and refines the middle in sub-pixels.
func findPatch(f *Gray, p *patch, cx, cy float64, reach, stride int) match {
	px, py := int(math.Round(cx-float64(p.w)/2)), int(math.Round(cy-float64(p.h)/2))
	xlo, xhi := max(px-reach, 0), min(px+reach, f.W-p.w)
	ylo, yhi := max(py-reach, 0), min(py+reach, f.H-p.h)

	if xlo > xhi || ylo > yhi {
		return match{cx: cx, cy: cy, mad: 255}
	}

	skip := int(math.Ceil(math.Sqrt(float64(p.w*p.h) / maxPoints)))
	skip = max(skip, 1)

	cost := func(x, y int) int {
		if x < xlo || x > xhi || y < ylo || y > yhi {
			return -1
		}

		c := 0

		for ty := 0; ty < p.h; ty += skip {
			a, b := f.Pix[(y+ty)*f.W+x:][:p.w], p.pix[ty*p.w:][:p.w]

			for tx := 0; tx < p.w; tx += skip {
				d := int(a[tx]) - int(b[tx])
				if d < 0 {
					d = -d
				}

				c += d
			}
		}

		return c
	}

	best, bx, by := math.MaxInt, xlo, ylo

	search := func(x0, x1, y0, y1, step int) {
		for y := y0; y <= y1; y += step {
			for x := x0; x <= x1; x += step {
				if c := cost(x, y); c >= 0 && c < best {
					best, bx, by = c, x, y
				}
			}
		}
	}

	search(xlo, xhi, ylo, yhi, stride)

	if stride > 1 {
		search(bx-stride, bx+stride, by-stride, by+stride, 1)
	}

	points := ((p.h + skip - 1) / skip) * ((p.w + skip - 1) / skip)

	return match{
		cx:  float64(bx) + subPixel(cost(bx-1, by), best, cost(bx+1, by)) + float64(p.w)/2,
		cy:  float64(by) + subPixel(cost(bx, by-1), best, cost(bx, by+1)) + float64(p.h)/2,
		mad: float64(best) / float64(points),
	}
}
