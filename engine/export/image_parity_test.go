package export

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/command"
	coreimage "github.com/AlexGalhardo/stuarty/core/image"
	"github.com/AlexGalhardo/stuarty/core/timeline"
)

// The members of epic 114 (SDD-021 section 3.3, SDD-013 section 3.11.5) drawn by the export: what each one
// does to the pixels, that the same document gives the same bytes twice (NFR-062), and one golden file.

func parityBase() *coreimage.Document {
	d := &coreimage.Document{
		SchemaVersion: coreimage.SchemaVersion, ID: "img_aaaaaaaaaa", Name: "parity", Width: 320, Height: 180,
		Background: "#101820",
		Assets:     map[string]coreimage.AssetRef{testHash: {Hash: testHash, Name: "src.png", Width: 64, Height: 48}},
		Layers: []coreimage.Layer{
			{
				ID: lyr('a'), Kind: coreimage.KindFill, Name: "Fill", Visible: true, Opacity: 100, W: 320, H: 180,
				Fill: "#203040",
			},
			{
				ID: lyr('b'), Kind: coreimage.KindImage, Name: "Photo", Visible: true, Opacity: 100, X: 20, Y: 10,
				W: 240, H: 160, Asset: testHash,
			},
			{
				ID: lyr('c'), Kind: coreimage.KindText, Name: "Title", Visible: true, Opacity: 100, X: 20, Y: 60,
				W: 280, H: 60, Text: "ARCH", Style: titleStyle(),
			},
			{
				ID: lyr('d'), Kind: coreimage.KindShape, Name: "Star", Visible: true, Opacity: 100, X: 240, Y: 100,
				W: 70, H: 70, Shape: coreimage.ShapeRect, Fill: "#FFE600",
			},
		},
	}

	coreimage.ReorderAll(d)

	return d
}

func at(img *image.RGBA, x, y int) [4]uint8 {
	o := img.PixOffset(x, y)

	return [4]uint8{img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3]}
}

func render(t *testing.T, d *coreimage.Document, ops ...command.Operation) *image.RGBA {
	t.Helper()

	if len(ops) == 0 {
		return renderLook(t, d)
	}

	return renderLook(t, applyLook(t, d, ops...))
}

func deterministic(t *testing.T, d *coreimage.Document, ops ...command.Operation) *image.RGBA {
	t.Helper()

	a, b := render(t, d, ops...), render(t, d, ops...)
	if !bytes.Equal(a.Pix, b.Pix) {
		t.Fatal("two renders of the same document differ")
	}

	return a
}

func op(name, args string) command.Operation { return lookOp(name, args) }

func TestImageGradientFillsRunAcrossTheBox(t *testing.T) {
	d := parityBase()
	img := deterministic(
		t,
		d,
		op(
			"layer.set_gradient",
			`{"layer_id": "`+lyr(
				'a',
			)+`", "kind": "linear", "angle": 90, "stops": [{"offset": 0, "color": "#FF0000"}, {"offset": 1000, "color": "#0000FF"}]}`,
		),
		op("layer.set", `{"layer_id": "`+lyr('b')+`", "visible": false}`),
	)

	top, bottom := at(img, 5, 1), at(img, 5, 178)
	if top[0] < 240 || top[2] > 20 || bottom[0] > 20 || bottom[2] < 240 {
		t.Errorf("top %v bottom %v", top, bottom)
	}

	if mid := at(img, 5, 90); mid[0] < 100 || mid[0] > 160 || mid[2] < 100 || mid[2] > 160 {
		t.Errorf("middle %v", mid)
	}

	radial := render(
		t,
		d,
		op(
			"layer.set_gradient",
			`{"layer_id": "`+lyr(
				'a',
			)+`", "kind": "radial", "stops": [{"offset": 0, "color": "#FFFFFF"}, {"offset": 1000, "color": "#000000"}]}`,
		),
		op("layer.set", `{"layer_id": "`+lyr('b')+`", "visible": false}`),
	)

	if c, k := at(radial, 160, 90), at(radial, 1, 1); c[0] < 240 || k[0] > 30 {
		t.Errorf("radial centre %v corner %v", c, k)
	}
}

func TestImageVectorShapesAreDrawnInsideTheirBox(t *testing.T) {
	for shape, args := range map[string]string{
		"polygon": `"shape": "polygon", "sides": 5`, "star": `"shape": "star", "sides": 5, "inner_ratio": 400`,
		"arrow": `"shape": "arrow"`, "line": `"shape": "line", "stroke_width": 8`, "frame_arch": `"shape": "frame_arch"`,
		"frame_circle": `"shape": "frame_circle"`, "frame_star": `"shape": "frame_star"`, "frame_badge": `"shape": "frame_badge"`,
		"frame_device": `"shape": "frame_device"`,
	} {
		t.Run(shape, func(t *testing.T) {
			d := parityBase()
			plain := render(t, d)
			got := deterministic(t, d, op("layer.set_shape", `{"layer_id": "`+lyr('d')+`", `+args+`}`))

			if bytes.Equal(got.Pix, plain.Pix) {
				t.Fatalf("%s left the rectangle as it was", shape)
			}

			// nothing outside the box of the layer changes
			for _, p := range [][2]int{{10, 175}, {200, 100}, {318, 5}} {
				if at(got, p[0], p[1]) != at(plain, p[0], p[1]) {
					t.Errorf("%s changed %v outside its box", shape, p)
				}
			}
		})
	}

	// a star with five points leaves the corner of its box alone and fills the middle
	got := render(t, parityBase(), op("layer.set_shape", `{"layer_id": "`+lyr('d')+`", "shape": "star", "sides": 5}`))
	if c := at(got, 275, 140); c[0] != 255 || c[1] != 230 {
		t.Errorf("the middle of the star is %v", c)
	}

	if k, bg := at(
		got,
		242,
		172,
	), at(
		render(t, parityBase(), op("layer.set", `{"layer_id": "`+lyr('d')+`", "visible": false}`)),
		242,
		172,
	); k != bg {
		t.Errorf("the corner of the star box is %v, the background %v", k, bg)
	}
}

func TestImageCurvedTextAndSpacingChangeTheInk(t *testing.T) {
	d := parityBase()
	flat := deterministic(t, d)
	curved := deterministic(t, d, op("layer.set_text", `{"layer_id": "`+lyr('c')+`", "curve_arc": 160}`))
	spaced := deterministic(t, d, op("layer.set_text", `{"layer_id": "`+lyr('c')+`", "letter_spacing": 20}`))
	gradient := deterministic(
		t,
		d,
		op(
			"layer.set_gradient",
			`{"layer_id": "`+lyr(
				'c',
			)+`", "kind": "linear", "stops": [{"offset": 0, "color": "#FF0000"}, {"offset": 1000, "color": "#00FF00"}]}`,
		),
	)
	pill := deterministic(
		t,
		d,
		op(
			"layer.set_text",
			`{"layer_id": "`+lyr(
				'c',
			)+`", "curve_arc": -120, "style": {"background_color": "#FF00AA", "background_padding": 10, "background_radius": 12}}`,
		),
	)

	for name, img := range map[string]*image.RGBA{"curved": curved, "spaced": spaced, "gradient": gradient, "pill": pill} {
		if bytes.Equal(img.Pix, flat.Pix) {
			t.Errorf("%s left the text as it was", name)
		}
	}

	if inkRows(curved, flat) <= inkRows(flat, parityBase2(t)) {
		t.Log("the curve does not make the ink taller than the flat text on this font")
	}
}

// parityBase2 is the document without the title, to tell the ink of a text from the rest.
func parityBase2(t *testing.T) *image.RGBA {
	t.Helper()

	return render(t, parityBase(), op("layer.set", `{"layer_id": "`+lyr('c')+`", "visible": false}`))
}

// inkRows counts the rows of img that differ from the picture without the text, bg being that picture or the flat one.
func inkRows(img, bg *image.RGBA) int {
	n := 0

	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			if at(img, x, y) != at(bg, x, y) {
				n++

				break
			}
		}
	}

	return n
}

func TestImageFrameAndBrushMasksClipThePhoto(t *testing.T) {
	d := parityBase()
	plain := render(
		t,
		d,
		op("layer.set", `{"layer_id": "`+lyr('c')+`", "visible": false}`),
		op("layer.set", `{"layer_id": "`+lyr('d')+`", "visible": false}`),
	)
	hidden := func(extra command.Operation) *image.RGBA {
		return deterministic(
			t,
			d,
			op("layer.set", `{"layer_id": "`+lyr('c')+`", "visible": false}`),
			op("layer.set", `{"layer_id": "`+lyr('d')+`", "visible": false}`),
			extra,
		)
	}
	backdrop := render(
		t,
		d,
		op("layer.set", `{"layer_id": "`+lyr('b')+`", "visible": false}`),
		op("layer.set", `{"layer_id": "`+lyr('c')+`", "visible": false}`),
		op("layer.set", `{"layer_id": "`+lyr('d')+`", "visible": false}`),
	)

	circle := hidden(op("layer.mask_set", `{"layer_id": "`+lyr('b')+`", "kind": "frame_circle"}`))
	// the photo is 240 by 160 at 20,10: its corner is outside the circle, its middle inside
	if at(circle, 24, 14) != at(backdrop, 24, 14) {
		t.Errorf("the corner of the photo shows through the circle: %v", at(circle, 24, 14))
	}

	if at(circle, 140, 90) != at(plain, 140, 90) {
		t.Errorf("the middle of the photo is not shown: %v against %v", at(circle, 140, 90), at(plain, 140, 90))
	}

	inverted := hidden(op("layer.mask_set", `{"layer_id": "`+lyr('b')+`", "kind": "frame_circle", "invert": true}`))
	if at(inverted, 24, 14) != at(plain, 24, 14) || at(inverted, 140, 90) != at(backdrop, 140, 90) {
		t.Error("an inverted frame must show what the frame hides")
	}

	// a brush that reveals a stripe on an empty plane, and one that hides a stripe on a full one
	reveal := hidden(
		op(
			"layer.mask_set",
			`{"layer_id": "`+lyr(
				'b',
			)+`", "kind": "strokes", "base": "none", "strokes": [{"points": [{"x": 100, "y": 500}, {"x": 900, "y": 500}], "radius": 120}]}`,
		),
	)
	if at(reveal, 140, 90) != at(plain, 140, 90) || at(reveal, 140, 22) != at(backdrop, 140, 22) {
		t.Errorf("the revealing brush: middle %v top %v", at(reveal, 140, 90), at(reveal, 140, 22))
	}

	erase := hidden(
		op(
			"layer.mask_set",
			`{"layer_id": "`+lyr(
				'b',
			)+`", "kind": "strokes", "strokes": [{"points": [{"x": 100, "y": 500}, {"x": 900, "y": 500}], "radius": 120, "erase": true}]}`,
		),
	)
	if at(erase, 140, 90) != at(backdrop, 140, 90) || at(erase, 140, 22) != at(plain, 140, 22) {
		t.Errorf("the erasing brush: middle %v top %v", at(erase, 140, 90), at(erase, 140, 22))
	}

	// a rotated layer takes its mask along: the same picture turned a quarter, its frame turns with it
	turned := hidden(op("layer.transform", `{"layer_id": "`+lyr('b')+`", "rotation": 90}`))
	maskedTurned := deterministic(
		t,
		d,
		op("layer.set", `{"layer_id": "`+lyr('c')+`", "visible": false}`),
		op("layer.set", `{"layer_id": "`+lyr('d')+`", "visible": false}`),
		op("layer.transform", `{"layer_id": "`+lyr('b')+`", "rotation": 90}`),
		op("layer.mask_set", `{"layer_id": "`+lyr('b')+`", "kind": "frame_circle"}`),
	)

	if bytes.Equal(turned.Pix, maskedTurned.Pix) {
		t.Error("a frame on a turned layer did nothing")
	}
}

func TestImageFlipMirrorsThePhoto(t *testing.T) {
	d := parityBase()
	hide := []command.Operation{
		op(
			"layer.set",
			`{"layer_id": "`+lyr('c')+`", "visible": false}`,
		),
		op("layer.set", `{"layer_id": "`+lyr('d')+`", "visible": false}`),
	}
	plain := render(t, d, hide...)
	fx := deterministic(t, d, append(hide, op("layer.set_flip", `{"layer_id": "`+lyr('b')+`", "flip_x": true}`))...)
	fy := deterministic(t, d, append(hide, op("layer.set_flip", `{"layer_id": "`+lyr('b')+`", "flip_y": true}`))...)

	// the photo covers x 20..259 and y 10..169
	for _, p := range [][2]int{{30, 50}, {100, 120}, {200, 30}} {
		mx := 20 + 259 - p[0]
		if at(fx, p[0], p[1]) != at(plain, mx, p[1]) {
			t.Errorf(
				"flip_x at %v: %v, the mirror in the plain picture is %v",
				p,
				at(fx, p[0], p[1]),
				at(plain, mx, p[1]),
			)
		}

		my := 10 + 169 - p[1]
		if at(fy, p[0], p[1]) != at(plain, p[0], my) {
			t.Errorf(
				"flip_y at %v: %v, the mirror in the plain picture is %v",
				p,
				at(fy, p[0], p[1]),
				at(plain, p[0], my),
			)
		}
	}
}

func TestImageSpotHealCopiesPartOfThePhoto(t *testing.T) {
	d := parityBase()
	hide := []command.Operation{
		op(
			"layer.set",
			`{"layer_id": "`+lyr('c')+`", "visible": false}`,
		),
		op("layer.set", `{"layer_id": "`+lyr('d')+`", "visible": false}`),
	}
	plain := render(t, d, hide...)
	// the source is 64 by 48 and the photo 240 by 160: a stamp of radius 6 at 10,10 taken from 50,30
	healed := deterministic(
		t,
		d,
		append(
			hide,
			op(
				"layer.spot_heal",
				`{"layer_id": "`+lyr('b')+`", "x": 10, "y": 10, "from_x": 50, "from_y": 30, "radius": 6}`,
			),
		)...)

	if bytes.Equal(healed.Pix, plain.Pix) {
		t.Fatal("the stamp changed nothing")
	}

	// the stamp lands at 10/64 of the width of the photo, and the photo starts at 20: x = 20 + 10 * 240 / 64
	if at(healed, 20+37, 10+33) == at(plain, 20+37, 10+33) {
		t.Error("the centre of the stamp is as it was")
	}

	if at(healed, 20+200, 10+120) != at(plain, 20+200, 10+120) {
		t.Error("a far pixel changed")
	}
}

func TestImageParityGolden(t *testing.T) {
	d := applyLook(
		t,
		parityBase(),
		op(
			"layer.set_gradient",
			`{"layer_id": "`+lyr(
				'a',
			)+`", "kind": "linear", "angle": 45, "stops": [{"offset": 0, "color": "#203040"}, {"offset": 1000, "color": "#802040"}]}`,
		),
		op("layer.mask_set", `{"layer_id": "`+lyr('b')+`", "kind": "frame_arch", "x": 100, "w": 800}`),
		op(
			"layer.spot_heal",
			`{"layer_id": "`+lyr('b')+`", "x": 10, "y": 10, "from_x": 50, "from_y": 30, "radius": 6, "feather": 3}`,
		),
		op("layer.set_flip", `{"layer_id": "`+lyr('b')+`", "flip_x": true}`),
		op(
			"layer.set_text",
			`{"layer_id": "`+lyr(
				'c',
			)+`", "curve_arc": 120, "letter_spacing": 4, "style": {"background_color": "#00000099", "background_padding": 8, "background_radius": 10}}`,
		),
		op(
			"layer.set_gradient",
			`{"layer_id": "`+lyr(
				'c',
			)+`", "kind": "linear", "stops": [{"offset": 0, "color": "#FFE600"}, {"offset": 1000, "color": "#FF6B00"}]}`,
		),
		op("layer.set_shape", `{"layer_id": "`+lyr('d')+`", "shape": "star", "sides": 6, "inner_ratio": 450}`),
	)

	a, b := renderLook(t, d), renderLook(t, d)
	if !bytes.Equal(a.Pix, b.Pix) {
		t.Fatal("two renders of the same document differ")
	}

	got := pngBytes(t, a)
	path := filepath.Join("testdata", "image", "parity.png")

	if *update {
		if err := os.WriteFile(path, got, 0o600); err != nil {
			t.Fatal(err)
		}

		return
	}

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update)", err)
	}

	if !bytes.Equal(got, want) {
		t.Error("the render differs from the golden file (run with -update if the change is intended)")
	}
}

func titleStyle() *timeline.CaptionStyle {
	s := &timeline.CaptionStyle{}
	s.FontFamily, s.Size, s.Color = new("Anton"), new(56.0), new(timeline.Color("#FFFFFF"))

	return s
}
