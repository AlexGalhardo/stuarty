package analysis

import "github.com/AlexGalhardo/stuarty/core/videoanalysis"

// Histogram counts the pixels of an image by the value of each channel.
type Histogram struct {
	Count [3][256]int64
	N     int64
}

// AddRGB24 counts the pixels of a picture of 8-bit R, G, B triples.
func (h *Histogram) AddRGB24(pix []byte) {
	for i := 0; i+2 < len(pix); i += 3 {
		h.Count[0][pix[i]]++
		h.Count[1][pix[i+1]]++
		h.Count[2][pix[i+2]]++
		h.N++
	}
}

// Levels are the 1st, 50th and 99th percentile of every channel (SDD-004 §3.19): the smallest value whose
// cumulative count reaches that share of the pixels.
func (h *Histogram) Levels() *videoanalysis.ColorLevels {
	l := &videoanalysis.ColorLevels{Samples: int(h.N)}

	for c, dst := range []*videoanalysis.Levels{&l.R, &l.G, &l.B} {
		dst.P1, dst.P50, dst.P99 = h.percentile(c, 1), h.percentile(c, 50), h.percentile(c, 99)
	}

	return l
}

func (h *Histogram) percentile(c, pct int) int {
	var cum int64

	counts := &h.Count[c]

	for v, n := range counts {
		cum += n
		if cum*100 >= h.N*int64(pct) {
			return v
		}
	}

	return 255
}
