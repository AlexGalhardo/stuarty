package renderhost

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
)

// textRequest builds a text request by hand (SDD-013 section 4.2): mode, kind 1, scale, no document
// fonts or the given ones, a plain Inter style of size 40 and the text.
func textRequest(mode byte, family string, docs map[string]string, text string) []byte {
	var b []byte

	u32 := func(v int) { b = binary.LittleEndian.AppendUint32(b, uint32(v)) }
	f64 := func(v float64) { b = binary.LittleEndian.AppendUint64(b, math.Float64bits(v)) }
	str := func(s string) { u32(len(s)); b = append(b, s...) }
	col := func(r, g, bl, a byte) { b = append(b, r, g, bl, a) }

	b = append(b, mode, 1)
	f64(1)
	u32(len(docs))

	for name, hash := range docs {
		str(name)
		u32(1)
		u32(400)
		str(hash)
	}

	str(family)
	u32(400)
	f64(40)
	col(255, 255, 255, 255)
	col(0, 0, 0, 0)
	f64(0)
	col(0, 0, 0, 0)
	f64(0)
	f64(0)
	f64(0)
	b = append(b, 0)
	f64(0)
	f64(0)
	b = append(b, 1)
	f64(1.2)
	f64(800)
	b = append(b, 0, 0)
	col(0, 0, 0, 0)
	b = append(b, 0)
	str(text)

	return b
}

func newTextHost(t *testing.T) *Host {
	t.Helper()

	h, err := New(context.Background(), Config{})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = h.Close(context.Background()) })

	return h
}

func TestTextRendersAndMeasuresTheSameSize(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := newTextHost(t)

	drawn, err := h.RunText(ctx, textRequest(0, "Inter", nil, "Wow"))
	if err != nil {
		t.Fatal(err)
	}

	w, ht := int(binary.LittleEndian.Uint32(drawn)), int(binary.LittleEndian.Uint32(drawn[4:]))
	if w == 0 || ht == 0 || len(drawn) != 44+w*ht*4 {
		t.Fatalf("a %dx%d bitmap in %d bytes", w, ht, len(drawn))
	}

	measured, err := h.RunText(ctx, textRequest(1, "Inter", nil, "Wow"))
	if err != nil {
		t.Fatal(err)
	}

	if len(measured) != 44 || !bytes.Equal(measured[8:24], drawn[8:24]) {
		t.Fatalf("measured %d bytes, natural size %x, drawn %x", len(measured), measured[8:24], drawn[8:24])
	}

	again, err := h.RunText(ctx, textRequest(0, "Inter", nil, "Wow"))
	if err != nil || !bytes.Equal(again, drawn) {
		t.Fatalf("a second request drew other bytes (err %v)", err)
	}
}

func TestTextAsksForTheUserFontItNeeds(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := newTextHost(t)
	hash := strings.Repeat("ab", 32)
	req := textRequest(0, "Mine", map[string]string{"Mine": hash}, "x")

	var te *TextError
	if _, err := h.RunText(ctx, req); !errors.As(err, &te) || te.Reason != FontNeeded || te.Detail != hash {
		t.Fatalf("error = %v, want font_needed for %s", err, hash)
	}

	if err := h.PutFont(ctx, hash, []byte("not a font")); err != nil {
		t.Fatal(err)
	}

	if _, err := h.RunText(ctx, req); !errors.As(err, &te) || te.Reason != TextFailed {
		t.Fatalf("bytes that do not hash to the digest: %v", err)
	}

	if err := h.PutFont(ctx, strings.Repeat("A", 64), nil); err != nil {
		t.Logf("an upper-case digest is refused: %v", err)
	} else {
		t.Fatal("an upper-case digest was accepted")
	}

	_, err := h.RunText(ctx, textRequest(0, "Nope", nil, "x"))
	if !errors.As(err, &te) || te.Reason != FontUnknown || len(te.Data) == 0 {
		t.Fatalf("an unknown family: %v", err)
	}
}

func TestValidateFontRefusesJunkWithItsReason(t *testing.T) {
	t.Parallel()

	var te *TextError

	err := newTextHost(t).ValidateFont(context.Background(), []byte("this is not a font file at all"))
	if !errors.As(err, &te) || te.Reason != FontInvalid || len(te.Data) == 0 {
		t.Fatalf("error = %v", err)
	}
}

// A request is attacker-shaped input as far as the module is concerned (the plan names the text): the
// module refuses what it cannot read and the instance stays usable.
func TestSecurity_T36_TextRequestsSurviveHostileInput(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := newTextHost(t)
	good := textRequest(0, "Inter", nil, "ok")
	rng := rand.New(rand.NewPCG(7, 9))

	for range 300 {
		b := append([]byte(nil), good...)

		switch rng.IntN(3) {
		case 0:
			b = b[:rng.IntN(len(b))]
		case 1:
			b[rng.IntN(len(b))] = byte(rng.IntN(256))
		default:
			b = append(b[:rng.IntN(len(b))], b[rng.IntN(len(b)):]...)
		}

		if _, err := h.RunText(ctx, b); err != nil {
			var re *Error

			var te *TextError

			if h.dead != nil || (!errors.As(err, &re) && !errors.As(err, &te)) {
				t.Fatalf("a hostile request broke the instance: %v", err)
			}
		}
	}

	if _, err := h.RunText(ctx, good); err != nil {
		t.Fatalf("the instance is no longer usable: %v", err)
	}
}

// The requests of epic 114 (SDD-013 section 4.2.1): a shape with the extras, a text with a curve, spacing and a
// gradient, and a brush. A hostile count, a number that is not a number and a gradient that is not one are
// refused with an error and the instance stays usable.
func TestSecurity_T36_NewRequestKindsSurviveHostileInput(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := newTextHost(t)

	gradient := func(stops int, angle float64) []byte {
		buf := []byte{1, 0} // present, linear
		buf = binary.LittleEndian.AppendUint64(buf, math.Float64bits(angle))
		buf = binary.LittleEndian.AppendUint32(buf, uint32(stops))

		for i := range stops {
			buf = binary.LittleEndian.AppendUint32(buf, uint32(i*100))
			buf = append(buf, 255, 0, 0, 255)
		}

		return buf
	}

	shape := func(kind byte, extras []byte) []byte {
		var b []byte

		b = append(b, 0, 0)
		b = binary.LittleEndian.AppendUint64(b, math.Float64bits(1))
		b = append(b, kind)

		for _, v := range []float64{40, 30, 0, 0} {
			b = binary.LittleEndian.AppendUint64(b, math.Float64bits(v))
		}

		b = append(b, 255, 255, 255, 255, 0, 0, 0, 0)

		return append(b, extras...)
	}

	withHead := func(sides, inner uint32, thickness float64, g []byte) []byte {
		var e []byte

		e = binary.LittleEndian.AppendUint32(e, sides)
		e = binary.LittleEndian.AppendUint32(e, inner)
		e = binary.LittleEndian.AppendUint64(e, math.Float64bits(thickness))

		return append(e, g...)
	}

	brush := func(strokes uint32, radius float64, points uint32) []byte {
		var b []byte

		b = append(b, 0, 3)
		b = binary.LittleEndian.AppendUint64(b, math.Float64bits(1))
		b = binary.LittleEndian.AppendUint64(b, math.Float64bits(64))
		b = binary.LittleEndian.AppendUint64(b, math.Float64bits(48))
		b = append(b, 0)
		b = binary.LittleEndian.AppendUint32(b, strokes)

		if strokes == 0 || strokes > 64 {
			return b
		}

		b = append(b, 0)
		b = binary.LittleEndian.AppendUint64(b, math.Float64bits(radius))
		b = binary.LittleEndian.AppendUint64(b, math.Float64bits(0))
		b = binary.LittleEndian.AppendUint32(b, points)

		for range min(points, 8) {
			b = binary.LittleEndian.AppendUint64(b, math.Float64bits(3))
			b = binary.LittleEndian.AppendUint64(b, math.Float64bits(3))
		}

		return b
	}

	text := func(curve, spacing float64, g []byte) []byte {
		b := textRequest(0, "Inter", nil, "ok")
		b = binary.LittleEndian.AppendUint64(b, math.Float64bits(curve))
		b = binary.LittleEndian.AppendUint64(b, math.Float64bits(spacing))

		return append(b, g...)
	}

	nan := math.NaN()

	refused := map[string][]byte{
		"nine stops":              shape(3, withHead(5, 500, 0, gradient(9, 0))),
		"one stop":                shape(0, withHead(0, 0, 0, gradient(1, 0))),
		"a gradient angle of NaN": shape(0, withHead(0, 0, 0, gradient(2, nan))),
		"a gradient that is cut":  shape(0, withHead(0, 0, 0, gradient(2, 0)[:12])),
		"an unknown shape":        shape(12, nil),
		"extras that are cut":     shape(3, []byte{1, 2, 3}),
		"a brush of no strokes":   brush(0, 3, 1),
		"too many strokes":        brush(65, 3, 1),
		"four billion strokes":    brush(math.MaxUint32, 3, 1),
		"a radius of NaN":         brush(1, nan, 1),
		"a radius of zero":        brush(1, 0, 1),
		"no points":               brush(1, 3, 0),
		"too many points":         brush(1, 3, 257),
		"a curve of NaN":          text(nan, 0, []byte{0}),
		"a curve out of range":    text(1e9, 0, []byte{0}),
		"a spacing out of range":  text(0, 1e12, []byte{0}),
		"a gradient of nine":      text(0, 0, gradient(9, 0)),
	}

	for name, req := range refused {
		if _, err := h.RunText(ctx, req); err == nil {
			t.Errorf("%s: the request was drawn", name)
		} else if h.dead != nil {
			t.Fatalf("%s: the request broke the instance: %v", name, err)
		}
	}

	for name, req := range map[string][]byte{
		"a shape with extras": shape(4, withHead(6, 400, 0, gradient(3, 45))),
		"a brush":             brush(1, 3, 4),
		"a bent text":         text(120, 4, gradient(2, 0)),
	} {
		if _, err := h.RunText(ctx, req); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}

	// mutated, they never break the instance
	rng := rand.New(rand.NewPCG(114, 7))
	seeds := [][]byte{shape(4, withHead(6, 400, 0, gradient(3, 45))), brush(2, 3, 5), text(120, 4, gradient(2, 0))}

	for range 600 {
		b := append([]byte(nil), seeds[rng.IntN(len(seeds))]...)

		switch rng.IntN(3) {
		case 0:
			b = b[:rng.IntN(len(b))]
		case 1:
			b[rng.IntN(len(b))] = byte(rng.IntN(256))
		default:
			b = append(b[:rng.IntN(len(b))], b[rng.IntN(len(b)):]...)
		}

		if _, err := h.RunText(ctx, b); err != nil {
			var re *Error

			var te *TextError

			if h.dead != nil || (!errors.As(err, &re) && !errors.As(err, &te)) {
				t.Fatalf("a hostile request broke the instance: %v", err)
			}
		}
	}

	if _, err := h.RunText(ctx, brush(1, 3, 4)); err != nil {
		t.Fatalf("the instance is no longer usable: %v", err)
	}
}
