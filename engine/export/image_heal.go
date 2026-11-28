package export

import (
	"github.com/AlexGalhardo/stuarty/core/plan"
	"github.com/AlexGalhardo/stuarty/engine/compositor"
)

// healed draws the spot-heal stamps of an image layer on a copy of its decoded source (SDD-013 section 3.11.5):
// in order, each stamp reading what the one before wrote, in whole-number arithmetic only. The source the run
// shares between layers is never changed.
func healed(src compositor.Image, stamps []plan.HealSpec) compositor.Image {
	out := src
	out.Pix = append([]byte(nil), src.Pix...)

	for _, s := range stamps {
		stamp(out, s)
	}

	return out
}

// patch is one pixel a stamp writes: where, the pixels it is copied from, and the weight of the copy.
type patch struct {
	to, from, w int
}

func stamp(img compositor.Image, s plan.HealSpec) {
	if s.Radius < 1 {
		return
	}

	r2 := s.Radius * s.Radius

	var patches []patch

	for py := s.Y - s.Radius + 1; py < s.Y+s.Radius; py++ {
		for px := s.X - s.Radius + 1; px < s.X+s.Radius; px++ {
			dx, dy := px-s.X, py-s.Y

			d2 := dx*dx + dy*dy
			if d2 >= r2 {
				continue
			}

			fx, fy := px-s.X+s.FromX, py-s.Y+s.FromY
			if px < 0 || py < 0 || px >= img.W || py >= img.H || fx < 0 || fy < 0 || fx >= img.W || fy >= img.H {
				continue
			}

			w := 255

			if d := isqrt(d2); s.Feather > 0 && d > s.Radius-s.Feather {
				w = (255*(s.Radius-d) + s.Feather/2) / s.Feather
			}

			patches = append(patches, patch{to: (py*img.W + px) * 4, from: (fy*img.W + fx) * 4, w: w})
		}
	}

	// The pixels are read before any is written, so a disc that overlaps the one it copies reads the old picture.
	src := make([]byte, len(patches)*4)
	for i, p := range patches {
		copy(src[i*4:i*4+4], img.Pix[p.from:p.from+4])
	}

	for i, p := range patches {
		for c := range 4 {
			mixed := (int(src[i*4+c])*p.w + int(img.Pix[p.to+c])*(255-p.w) + 127) / 255
			img.Pix[p.to+c] = byte(mixed) //nolint:gosec // G115: a weighted mean of two bytes is a byte
		}
	}
}

// isqrt is the largest integer whose square is at most n.
func isqrt(n int) int {
	r := 0
	for (r+1)*(r+1) <= n {
		r++
	}

	return r
}
