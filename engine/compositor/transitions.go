package compositor

import "github.com/AlexGalhardo/stuarty/core/plan"

// This file is the glitch and the light leak of SDD-004 section 3.17, the two creator transitions that draw
// pixels. Like dipMix they work on the layer's own premultiplied pixels, after its effects and its whip blur
// and before the mask, and they do not pad the layer. All arithmetic is integer: the Rust renderer
// (renderer/stuarty-renderer/src/effects.rs) does the same and a frame has the same bytes in both.

// glitchSeed is the third argument of the hash of a glitch band.
const glitchSeed = 0x676C6974

// glitchMix displaces horizontal bands of the layer and splits its channels. q = 65536 - P is how strong the
// glitch still is, so it fades away as the item settles.
func glitchMix(src Image, p int64) Image {
	w, h := src.W, src.H
	q := 65536 - p
	out := Image{Pix: append([]byte(nil), src.Pix...), W: w, H: h}
	bandH := max(1, h/24)

	for b := 0; b*bandH < h; b++ {
		hv := plan.Hash3(uint32(b), uint32(p>>4), glitchSeed) //nolint:gosec // G115: p is 0 to 65536, b is small
		if int64(hv&0xFFFF) >= q {
			continue
		}

		v := int64(hv>>16) - 32768
		dx := (v * int64(w) * q) >> 33
		s := (int64(w) * q) >> 21

		for y := b * bandH; y < min((b+1)*bandH, h); y++ {
			for x := range w {
				var px [4]byte

				gx := int64(x) - dx
				if gx >= 0 && gx < int64(w) {
					o := (y*w + int(gx)) * 4
					px[1], px[3] = src.Pix[o+1], src.Pix[o+3]
				}

				if rx := gx - s; rx >= 0 && rx < int64(w) {
					px[0] = src.Pix[(y*w+int(rx))*4]
				}

				if bx := gx + s; bx >= 0 && bx < int64(w) {
					px[2] = src.Pix[(y*w+int(bx))*4+2]
				}

				copy(out.Pix[(y*w+x)*4:], px[:])
			}
		}
	}

	return out
}

// leakColour is the colour of the light of a light leak.
var leakColour = [3]int64{255, 150, 60}

// lightLeakMix adds a warm light that comes from the top right corner and peaks at the middle of the
// transition, a screen limited by the alpha of each pixel.
func lightLeakMix(src Image, p int64) Image {
	w, h := src.W, src.H
	out := Image{Pix: make([]byte, len(src.Pix)), W: w, H: h, Opaque: src.Opaque}
	i := 2 * min(p, 65536-p)
	iq := (i*255 + 32768) >> 16
	den := int64(max(w+h, 1))

	for y := range h {
		for x := range w {
			d := int64(w-1-x) + int64(y)
			f := 255 - (d*255)/den
			g := div255(div255(f*f) * iq)
			o := (y*w + x) * 4
			a := int64(src.Pix[o+3])

			for k := range 3 {
				c := int64(src.Pix[o+k])
				l := div255(leakColour[k] * g)
				out.Pix[o+k] = u8(c + div255(max(a-c, 0)*l))
			}

			out.Pix[o+3] = src.Pix[o+3]
		}
	}

	return out
}
