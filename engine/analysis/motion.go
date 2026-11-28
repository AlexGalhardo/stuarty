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
	blockGrid    = 4   // blocks per side
	searchRange  = 12  // pixels of the small picture either way
	coarseFactor = 3   // the small picture is the whole one with squares of 3 by 3 pixels averaged
	outlierPx    = 3.0 // pixels of the whole picture
	minBlocks    = 3
	minBlock     = 16
)

// at is the pixel (x, y); the caller keeps both inside the picture.
func (g *Gray) at(x, y int) int { return int(g.Pix[y*g.W+x]) }

// shrink averages squares of f by f pixels.
func (g *Gray) shrink(f int) *Gray {
	out := &Gray{W: g.W / f, H: g.H / f}
	out.Pix = make([]byte, out.W*out.H)

	for y := range out.H {
		for x := range out.W {
			sum := f * f / 2

			for j := range f {
				row := g.Pix[(y*f+j)*g.W+x*f:]
				for i := range f {
					sum += int(row[i])
				}
			}

			out.Pix[y*out.W+x] = byte(sum / (f * f)) //nolint:gosec // G115: the mean of bytes
		}
	}

	return out
}

// level is a picture and the small one the search starts on; f is how many pixels of the picture one pixel of
// the small one covers (1 for a picture that is already small).
type level struct {
	full, coarse *Gray
	f            int
}

func newLevel(g *Gray) level {
	if min(g.W, g.H)/coarseFactor < 2*(searchRange+minBlock) {
		return level{full: g, coarse: g, f: 1}
	}

	return level{full: g, coarse: g.shrink(coarseFactor), f: coarseFactor}
}

// step is the motion of the content from prev to cur: dx and dy in pixels (the content moved by that much) and
// rot in radians, clockwise.
type step struct{ dx, dy, rot float64 }

// vec is the motion of one block: where its middle is from the middle of the picture, and how far it moved.
type vec struct{ px, py, vx, vy float64 }

// estimate finds the motion of the picture between two frames by block matching (SDD-004 §3.19): a grid of
// blocks around the middle, an exhaustive search on the small pictures by the sum of absolute differences, a
// second search around it on the whole ones, the sub-pixel position (subPixel), the median of the vectors
// for the translation and the least-squares angle of what is left for the rotation. Blocks of flat texture,
// where no position is better than another, are not used.
func estimate(prev, cur level) step {
	small := cur.coarse
	bs := max(minBlock, min(small.W, small.H)/6)

	if small.W < 2*(searchRange+bs) || small.H < 2*(searchRange+bs) ||
		prev.full.W != cur.full.W || prev.full.H != cur.full.H {
		return step{}
	}

	var vs []vec

	for gy := range blockGrid {
		for gx := range blockGrid {
			bx := searchRange + (small.W-2*searchRange-bs)*gx/(blockGrid-1)
			by := searchRange + (small.H-2*searchRange-bs)*gy/(blockGrid-1)

			cx, cy, ok := matchBlock(prev.coarse, small, bx, by, bs)
			if !ok {
				continue
			}

			f := cur.f
			sx, sy := refineBlock(prev.full, cur.full, bx*f, by*f, bs*f, cx*f, cy*f, f)
			mid := float64(bs*f) / 2

			vs = append(vs, vec{
				px: float64(bx*f) + mid - float64(cur.full.W)/2, py: float64(by*f) + mid - float64(cur.full.H)/2,
				vx: -sx, vy: -sy,
			})
		}
	}

	if len(vs) < minBlocks {
		return step{}
	}

	out := fit(vs)

	// Drop the blocks that the translation and the rotation do not explain, and fit again.
	kept := slices.DeleteFunc(slices.Clone(vs), func(v vec) bool {
		return math.Hypot(v.vx-out.dx+out.rot*v.py, v.vy-out.dy-out.rot*v.px) > outlierPx
	})
	if len(kept) >= minBlocks && len(kept) < len(vs) {
		out = fit(kept)
	}

	return out
}

// fit is the median translation of the vectors and the angle (radians, clockwise) that best explains what is left:
// the displacement of a point (px, py) from the middle is the angle times (-py, px).
func fit(vs []vec) step {
	xs, ys := make([]float64, len(vs)), make([]float64, len(vs))
	for i, v := range vs {
		xs[i], ys[i] = v.vx, v.vy
	}

	out := step{dx: median(xs), dy: median(ys)}

	var num, den float64

	for _, v := range vs {
		num += -v.py*(v.vx-out.dx) + v.px*(v.vy-out.dy)
		den += v.px*v.px + v.py*v.py
	}

	if den > 0 {
		out.rot = num / den
	}

	return out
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

// blockCost is the sum of absolute differences between the block of cur at (bx, by) and prev moved by (dx, dy), over
// every second row and column. The caller keeps both blocks inside the pictures.
func blockCost(prev, cur *Gray, bx, by, bs, dx, dy int) int {
	c := 0

	for y := 0; y < bs; y += 2 {
		a := cur.Pix[(by+y)*cur.W+bx:][:bs]
		b := prev.Pix[(by+y+dy)*prev.W+bx+dx:][:bs]

		for x := 0; x < bs; x += 2 {
			d := int(a[x]) - int(b[x])
			if d < 0 {
				d = -d
			}

			c += d
		}
	}

	return c
}

// matchBlock finds where the block of cur at (bx, by) was in prev, to the pixel: the offset that makes
// prev(p + offset) most like cur(p). ok is false for a block whose cost hardly changes with the offset.
func matchBlock(prev, cur *Gray, bx, by, bs int) (sx, sy int, ok bool) {
	const n = 2*searchRange + 1

	best, total := math.MaxInt, 0

	for dy := -searchRange; dy <= searchRange; dy++ {
		for dx := -searchRange; dx <= searchRange; dx++ {
			c := blockCost(prev, cur, bx, by, bs, dx, dy)
			total += c

			if c < best {
				best, sx, sy = c, dx, dy
			}
		}
	}

	half := (bs + 1) / 2

	return sx, sy, total/(n*n)-best >= half*half/2
}

// refineBlock searches the r pixels around an offset and refines the best one to sub-pixels on each axis.
func refineBlock(prev, cur *Gray, bx, by, bs, ox, oy, r int) (sx, sy float64) {
	cost := func(dx, dy int) int {
		if bx+dx < 0 || by+dy < 0 || bx+dx+bs > prev.W || by+dy+bs > prev.H {
			return -1
		}

		return blockCost(prev, cur, bx, by, bs, dx, dy)
	}

	best, bx0, by0 := math.MaxInt, ox, oy

	for dy := oy - r; dy <= oy+r; dy++ {
		for dx := ox - r; dx <= ox+r; dx++ {
			if c := cost(dx, dy); c >= 0 && c < best {
				best, bx0, by0 = c, dx, dy
			}
		}
	}

	return float64(bx0) + subPixel(cost(bx0-1, by0), best, cost(bx0+1, by0)),
		float64(by0) + subPixel(cost(bx0, by0-1), best, cost(bx0, by0+1))
}

// subPixel is the position of the minimum of three costs at -1, 0 and 1, between -0.5 and 0.5: where two lines of
// opposite slope meet, because a sum of absolute differences grows in a straight line from its minimum (a
// parabola pulls the result to the whole pixel). 0 when a cost is missing (negative) or the middle is not below
// both.
func subPixel(a, b, c int) float64 {
	den := 2 * (max(a, c) - b)
	if a < b || c < b || den <= 0 {
		return 0
	}

	return float64(a-c) / float64(den)
}

// cameraTracker adds up the motion of the camera picture by picture (SDD-004 §3.19): the motion of the picture since
// the first one, each step estimated between two frames. It keeps only the last picture.
type cameraTracker struct {
	prev       *level
	cx, cy, cr float64
	samples    []videoanalysis.CameraSample
}

// add takes the next picture, which it keeps until the one after, and its instant in the asset, in ms.
func (c *cameraTracker) add(g *Gray, ms int) {
	cur := newLevel(g)

	if c.prev != nil {
		s := estimate(*c.prev, cur)
		c.cx, c.cy, c.cr = c.cx+s.dx, c.cy+s.dy, c.cr+s.rot
	}

	c.prev = &cur
	c.samples = append(c.samples, videoanalysis.CameraSample{
		TMS: ms,
		DX:  clampInt(math.Round(c.cx*videoanalysis.Unit/float64(g.W)), 10*videoanalysis.Unit),
		DY:  clampInt(math.Round(c.cy*videoanalysis.Unit/float64(g.W)), 10*videoanalysis.Unit),
		Rot: clampInt(math.Round(c.cr*180/math.Pi*1000), 90_000),
	})
}

// CameraTrack is the motion of the camera along the frames. times are their instants in the asset, in ms.
func CameraTrack(frames []*Gray, times []int) []videoanalysis.CameraSample {
	var c cameraTracker
	for i, f := range frames {
		c.add(f, times[i])
	}

	return c.samples
}

func clampInt(v float64, limit int) int {
	return int(min(max(v, -float64(limit)), float64(limit)))
}
