package compositor

import (
	"bytes"
	"fmt"
	"image"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/plan"
	"github.com/AlexGalhardo/stuarty/engine/bitmap"
)

// shrinkingFrame is a frame of w by h that holds one bitmap layer drawn at that size: a title whose scale is animated.
func shrinkingFrame(spec *plan.BitmapSpec, w, h int) plan.FramePlan {
	return plan.FramePlan{Background: "#203040", Layers: []plan.Layer{{
		ItemID: "title", Kind: plan.Bitmap, Bitmap: spec, Opacity: 1,
		CX: float64(w) / 2, CY: float64(h) / 2, W: float64(w), H: float64(h),
	}}}
}

// A title that is scaled over a long export asks for one smaller picture per size: they may not pile up past the
// budget, and a frame drawn from a cache that was emptied is the frame of a compositor that never had one.
func TestAnimatedScaleOfABitmapStaysInTheBudget(t *testing.T) {
	const side = 1024

	bm := straightBitmap(side, side, 9)
	spec := plan.BitmapSpec{Kind: "text", Text: "zoom"}
	source := func(plan.BitmapSpec) (bitmap.Bitmap, error) { return *bm, nil }
	long := &Compositor{Bitmaps: source}

	for i := range 100 {
		w := side/2 - i
		fp := shrinkingFrame(&spec, w, w)
		got := image.NewRGBA(image.Rect(0, 0, w, w))

		if err := long.Compose(got, fp, 1); err != nil {
			t.Fatal(err)
		}

		held := 0
		for _, img := range long.premul {
			held += len(img.Pix)
		}

		if long.premulN > premulBudget || held != long.premulN {
			t.Fatalf("after %d sizes the cache counts %d bytes and holds %d, want the same and at most %d",
				i+1, long.premulN, held, premulBudget)
		}

		if i%20 != 19 { // every comparison draws the frame again from the full bitmap
			continue
		}

		want := image.NewRGBA(got.Rect)
		if err := (&Compositor{Bitmaps: source}).Compose(want, fp, 1); err != nil {
			t.Fatal(err)
		}

		if !bytes.Equal(got.Pix, want.Pix) {
			t.Fatalf("the frame at %d pixels differs from the one of a new compositor", w)
		}
	}
}

// A picture that does not fit beside the bitmap it is made from is returned and not kept: keeping it would drop the
// bitmap, and every frame would then premultiply it again.
func TestShrunkBitmapThatDoesNotFitIsNotKept(t *testing.T) {
	const w, h = 4096, 3000 // 47 MiB, which leaves no room for a quarter of it

	src := Image{Pix: make([]byte, w*h*4), W: w, H: h}
	c := &Compositor{premul: map[string]Image{"big": src}, premulN: len(src.Pix)}

	if got := c.shrunk("big", src, w/2, h/2); got.W != w/2 || got.H != h/2 {
		t.Fatalf("the picture is %d by %d", got.W, got.H)
	}

	if _, ok := c.premul["big"]; !ok || len(c.premul) != 1 || c.premulN != len(src.Pix) {
		t.Errorf("the cache holds %d pictures and %d bytes, want only the bitmap", len(c.premul), c.premulN)
	}
}

// shrunk makes the cache it needs, whoever is called first.
func TestShrunkBeforeAnyBitmapWasKept(t *testing.T) {
	src := pattern(64, 48, 3)

	for _, size := range [][2]int{{32, 24}, {20, 10}, {7, 5}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			c := &Compositor{}

			if got, want := c.shrunk(
				"k",
				src,
				size[0],
				size[1],
			), Resize(
				src,
				size[0],
				size[1],
			); !bytes.Equal(
				got.Pix,
				want.Pix,
			) {
				t.Error("the picture is not the one of Resize")
			}

			if c.premulN != size[0]*size[1]*4 {
				t.Errorf("the cache counts %d bytes", c.premulN)
			}
		})
	}
}
