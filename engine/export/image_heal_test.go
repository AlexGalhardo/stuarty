package export

import (
	"bytes"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/plan"
	"github.com/AlexGalhardo/stuarty/engine/compositor"
)

func stripes(w, h int) compositor.Image {
	img := compositor.Image{Pix: make([]byte, w*h*4), W: w, H: h}

	for y := range h {
		for x := range w {
			o := (y*w + x) * 4
			img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = byte(x*10), byte(y*10), 7, 255
		}
	}

	return img
}

func TestHealedCopiesADiscAndLeavesTheSourceAlone(t *testing.T) {
	src := stripes(20, 20)
	orig := append([]byte(nil), src.Pix...)

	out := healed(src, []plan.HealSpec{{X: 5, Y: 5, FromX: 14, FromY: 12, Radius: 3}})

	if !bytes.Equal(src.Pix, orig) {
		t.Fatal("the shared source was changed")
	}

	at := func(img compositor.Image, x, y int) [4]byte {
		o := (y*img.W + x) * 4

		return [4]byte{img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3]}
	}

	if got, want := at(out, 5, 5), at(src, 14, 12); got != want {
		t.Errorf("the centre is %v, want %v", got, want)
	}

	if got, want := at(out, 7, 5), at(src, 16, 12); got != want {
		t.Errorf("a pixel inside is %v, want %v", got, want)
	}

	if got, want := at(out, 8, 5), at(src, 8, 5); got != want {
		t.Errorf("a pixel at the radius changed: %v, want %v", got, want)
	}

	if got, want := at(out, 0, 0), at(src, 0, 0); got != want {
		t.Errorf("a pixel outside changed")
	}
}

func TestHealedFeatherMixesTheEdge(t *testing.T) {
	src := stripes(40, 40)
	out := healed(src, []plan.HealSpec{{X: 10, Y: 10, FromX: 30, FromY: 30, Radius: 8, Feather: 8}})

	// at distance 4 the weight is (255 * 4 + 4) / 8 = 128: the pixel is halfway between the two
	o, f := (10*40+14)*4, (30*40+34)*4
	want := byte((int(src.Pix[f])*128 + int(src.Pix[o])*127 + 127) / 255)

	if out.Pix[o] != want {
		t.Errorf("the feathered pixel is %d, want %d", out.Pix[o], want)
	}
}

func TestHealedOverlappingDiscReadsTheOldPicture(t *testing.T) {
	src := stripes(30, 10)
	out := healed(src, []plan.HealSpec{{X: 10, Y: 5, FromX: 12, FromY: 5, Radius: 3}})

	// the pixel at 10,5 takes the old 12,5, and the one at 11,5 takes the old 13,5 (not what was just written)
	if out.Pix[(5*30+11)*4] != src.Pix[(5*30+13)*4] {
		t.Error("the stamp read pixels it had already written")
	}
}

func TestHealedStampsAreSequentialAndDeterministic(t *testing.T) {
	src := stripes(30, 30)
	two := []plan.HealSpec{
		{X: 5, Y: 5, FromX: 20, FromY: 20, Radius: 4},
		{X: 20, Y: 20, FromX: 5, FromY: 5, Radius: 4, Feather: 2},
	}

	a, b := healed(src, two), healed(src, two)

	if !bytes.Equal(a.Pix, b.Pix) {
		t.Error("two runs differ")
	}

	// the second stamp copies the first one's work: 20,20 now holds the old 20,20 again... through 5,5 (old 20,20)
	o := (20*30 + 20) * 4
	if a.Pix[o] != src.Pix[o] {
		t.Errorf("the second stamp should bring the old centre back: %d vs %d", a.Pix[o], src.Pix[o])
	}
}
