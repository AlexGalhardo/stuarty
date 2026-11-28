package analysis

import (
	"math"

	"github.com/AlexGalhardo/stuarty/core/videoanalysis"
)

const (
	// lostMAD is the mean absolute difference (0 to 255) above which the patch is not found.
	lostMAD     = 48
	minTemplate = 8
)

// TrackBox follows the patch under a box (in ten-thousandths of the frame, drawn on frame `at`) through the
// frames, forward and backward (SDD-004 §3.19): around the last position it looks for the offset with the least
// sum of absolute differences, refined by a parabola. A frame where the patch is not found keeps the last good
// position. times are the instants of the frames in the asset, in ms. The path has one sample per frame.
func TrackBox(frames []*Gray, times []int, at int, box videoanalysis.Box) []videoanalysis.PathSample {
	n := len(frames)
	out := make([]videoanalysis.PathSample, n)

	if n == 0 || at < 0 || at >= n {
		return nil
	}

	ref := frames[at]
	w := min(max(box.Width*ref.W/videoanalysis.Unit, minTemplate), ref.W)
	h := min(max(box.Height*ref.H/videoanalysis.Unit, minTemplate), ref.H)
	x0 := min(max(box.X*ref.W/videoanalysis.Unit, 0), ref.W-w)
	y0 := min(max(box.Y*ref.H/videoanalysis.Unit, 0), ref.H-h)

	tpl := make([]byte, w*h)
	for y := range h {
		copy(tpl[y*w:(y+1)*w], ref.Pix[(y0+y)*ref.W+x0:(y0+y)*ref.W+x0+w])
	}

	sample := func(i int, px, py float64, score int, lost bool) {
		out[i] = videoanalysis.PathSample{
			TMS:   times[i],
			X:     clampInt(math.Round((px+float64(w)/2)*videoanalysis.Unit/float64(ref.W)), videoanalysis.Unit),
			Y:     clampInt(math.Round((py+float64(h)/2)*videoanalysis.Unit/float64(ref.H)), videoanalysis.Unit),
			Score: score,
			Lost:  lost,
		}
	}

	sample(at, float64(x0), float64(y0), 1000, false)

	for _, dir := range []int{1, -1} {
		px, py := float64(x0), float64(y0)

		for i := at + dir; i >= 0 && i < n; i += dir {
			nx, ny, mad := findPatch(frames[i], tpl, w, h, int(math.Round(px)), int(math.Round(py)))
			lost := mad > lostMAD

			if !lost {
				px, py = nx, ny
			}

			sample(i, px, py, max(0, 1000-int(mad*1000/255)), lost)
		}
	}

	return out
}

// findPatch looks for the template around the top left corner (cx, cy) and returns the corner of the best match,
// in sub-pixels, and its mean absolute difference.
func findPatch(f *Gray, tpl []byte, w, h, cx, cy int) (x, y, mad float64) {
	r := max(12, max(w, h)/2)
	xlo, xhi := max(cx-r, 0), min(cx+r, f.W-w)
	ylo, yhi := max(cy-r, 0), min(cy+r, f.H-h)

	if xlo > xhi || ylo > yhi {
		return float64(cx), float64(cy), 255
	}

	step := 1
	if w*h > 1600 {
		step = 2
	}

	cols, rows := xhi-xlo+1, yhi-ylo+1
	cost := make([]int, cols*rows)
	best, bi, bj := math.MaxInt, 0, 0

	for j := range rows {
		for i := range cols {
			c := 0

			for ty := 0; ty < h; ty += step {
				row := (ylo + j + ty) * f.W

				for tx := 0; tx < w; tx += step {
					d := int(f.Pix[row+xlo+i+tx]) - int(tpl[ty*w+tx])
					if d < 0 {
						d = -d
					}

					c += d
				}
			}

			cost[j*cols+i] = c

			if c < best {
				best, bi, bj = c, i, j
			}
		}
	}

	x, y = float64(xlo+bi), float64(ylo+bj)

	if bi > 0 && bi < cols-1 {
		x += parabola(cost[bj*cols+bi-1], best, cost[bj*cols+bi+1])
	}

	if bj > 0 && bj < rows-1 {
		y += parabola(cost[(bj-1)*cols+bi], best, cost[(bj+1)*cols+bi])
	}

	samples := ((h + step - 1) / step) * ((w + step - 1) / step)

	return x, y, float64(best) / float64(samples)
}
