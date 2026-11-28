package analysis

import (
	"math"
	"slices"

	"github.com/AlexGalhardo/stuarty/core/videoanalysis"
)

// Gray is one 8-bit grey picture, row by row.
type Gray struct {
	W, H int
	Pix  []byte
}

// The constants of the camera motion estimate (SDD-004 §3.19).
const (
	blockGrid   = 4  // blocks per side
	searchRange = 12 // pixels either way
	outlierPx   = 2.0
	minBlocks   = 3
)

// at is the pixel (x, y); the caller keeps both inside the picture.
func (g *Gray) at(x, y int) int { return int(g.Pix[y*g.W+x]) }

// step is the motion of the content from prev to cur: dx and dy in pixels (the content moved by that much) and
// rot in radians, clockwise.
type step struct{ dx, dy, rot float64 }

// estimate finds the motion of the picture between two frames by block matching (SDD-004 §3.19): a grid of
// blocks around the middle, an exhaustive search by the sum of absolute differences, a parabola for the
// sub-pixel position, the median of the vectors for the translation and the least-squares angle of what is
// left for the rotation. Blocks of flat texture, where no position is better than another, are not used.
func estimate(prev, cur *Gray) step {
	bs := max(16, min(cur.W, cur.H)/6)
	if cur.W < 2*(searchRange+bs) || cur.H < 2*(searchRange+bs) || prev.W != cur.W || prev.H != cur.H {
		return step{}
	}

	type vec struct{ px, py, vx, vy float64 }

	var vs []vec

	for gy := range blockGrid {
		for gx := range blockGrid {
			bx := searchRange + (cur.W-2*searchRange-bs)*gx/(blockGrid-1)
			by := searchRange + (cur.H-2*searchRange-bs)*gy/(blockGrid-1)

			sx, sy, ok := matchBlock(prev, cur, bx, by, bs)
			if !ok {
				continue
			}

			vs = append(vs, vec{
				px: float64(bx) + float64(bs)/2 - float64(cur.W)/2, py: float64(by) + float64(bs)/2 - float64(cur.H)/2,
				vx: -sx, vy: -sy,
			})
		}
	}

	if len(vs) < minBlocks {
		return step{}
	}

	xs, ys := make([]float64, len(vs)), make([]float64, len(vs))
	for i, v := range vs {
		xs[i], ys[i] = v.vx, v.vy
	}

	tx, ty := median(xs), median(ys)
	theta := fitRotation(vs, tx, ty, func(v vec) (float64, float64, float64, float64) { return v.px, v.py, v.vx, v.vy })

	// Drop the blocks that the translation and the rotation do not explain, and fit again.
	kept := vs[:0:0]

	for _, v := range vs {
		ex := v.vx - tx + theta*v.py
		ey := v.vy - ty - theta*v.px

		if math.Hypot(ex, ey) <= outlierPx {
			kept = append(kept, v)
		}
	}

	if len(kept) >= minBlocks && len(kept) < len(vs) {
		for i, v := range kept {
			xs[i], ys[i] = v.vx, v.vy
		}

		tx, ty = median(xs[:len(kept)]), median(ys[:len(kept)])
		theta = fitRotation(
			kept,
			tx,
			ty,
			func(v vec) (float64, float64, float64, float64) { return v.px, v.py, v.vx, v.vy },
		)
	}

	return step{dx: tx, dy: ty, rot: theta}
}

// fitRotation is the angle theta (radians, clockwise) that best explains the vectors left after the translation:
// the displacement of a point (px, py) from the middle is theta x (-py, px).
func fitRotation[T any](vs []T, tx, ty float64, f func(T) (px, py, vx, vy float64)) float64 {
	var num, den float64

	for _, v := range vs {
		px, py, vx, vy := f(v)
		num += -py*(vx-tx) + px*(vy-ty)
		den += px*px + py*py
	}

	if den == 0 {
		return 0
	}

	return num / den
}

func median(v []float64) float64 {
	s := slices.Clone(v)
	slices.Sort(s)

	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}

	return (s[n/2-1] + s[n/2]) / 2
}

// matchBlock finds where the block of cur at (bx, by) was in prev: the offset (sx, sy) that makes prev(p + s)
// most like cur(p), by the sum of absolute differences over every second row and column, refined by a parabola.
// ok is false for a block whose cost hardly changes with the offset.
func matchBlock(prev, cur *Gray, bx, by, bs int) (sx, sy float64, ok bool) {
	const n = 2*searchRange + 1

	var cost [n][n]int

	best, bi, bj, total := math.MaxInt, 0, 0, 0

	for j := range n {
		for i := range n {
			c := 0

			for y := 0; y < bs; y += 2 {
				for x := 0; x < bs; x += 2 {
					d := cur.at(bx+x, by+y) - prev.at(bx+x+i-searchRange, by+y+j-searchRange)
					if d < 0 {
						d = -d
					}

					c += d
				}
			}

			cost[j][i] = c
			total += c

			if c < best {
				best, bi, bj = c, i, j
			}
		}
	}

	samples := (bs / 2) * (bs / 2)
	if total/(n*n)-best < samples/2 {
		return 0, 0, false
	}

	sx, sy = float64(bi-searchRange), float64(bj-searchRange)

	at := func(j, i int) int { return cost[j][i] }

	if bi > 0 && bi < n-1 {
		sx += parabola(at(bj, bi-1), best, at(bj, bi+1))
	}

	if bj > 0 && bj < n-1 {
		sy += parabola(at(bj-1, bi), best, at(bj+1, bi))
	}

	return sx, sy, true
}

// parabola is the position of the minimum of the parabola through three costs at -1, 0 and 1, between -0.5 and
// 0.5.
func parabola(a, b, c int) float64 {
	den := a - 2*b + c
	if den <= 0 {
		return 0
	}

	return min(max(float64(a-c)/float64(2*den), -0.5), 0.5)
}

// CameraTrack is the motion of the camera along the frames (SDD-004 §3.19): the motion of the picture since the
// first one, each step estimated between two frames. times are the instants of the frames in the asset, in ms.
func CameraTrack(frames []*Gray, times []int) []videoanalysis.CameraSample {
	out := make([]videoanalysis.CameraSample, 0, len(frames))

	var (
		cx, cy, cr float64
		prev       *Gray
	)

	for i, f := range frames {
		if prev != nil {
			s := estimate(prev, f)
			cx, cy, cr = cx+s.dx, cy+s.dy, cr+s.rot
		}

		prev = f

		out = append(out, videoanalysis.CameraSample{
			TMS: times[i],
			DX:  clampInt(math.Round(cx*videoanalysis.Unit/float64(f.W)), 10*videoanalysis.Unit),
			DY:  clampInt(math.Round(cy*videoanalysis.Unit/float64(f.W)), 10*videoanalysis.Unit),
			Rot: clampInt(math.Round(cr*180/math.Pi*1000), 90_000),
		})
	}

	return out
}

func clampInt(v float64, limit int) int {
	return int(min(max(v, -float64(limit)), float64(limit)))
}
