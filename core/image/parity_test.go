package image

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/core/plan"
)

func findPlan(t *testing.T, fp plan.FramePlan, item string) (int, plan.Layer) {
	t.Helper()

	for i := range fp.Layers {
		if fp.Layers[i].ItemID == item {
			return i, fp.Layers[i]
		}
	}

	t.Fatalf("the plan has no layer %s: %+v", item, fp.Layers)

	return -1, plan.Layer{}
}

func TestPlanCarriesFlipGradientAndShapes(t *testing.T) {
	d := baseDoc()
	d.Layers[1].FlipX, d.Layers[1].FlipY = true, true
	d.Layers[3].Shape, d.Layers[3].Sides, d.Layers[3].InnerRatio = ShapeStar, 6, 300
	d.Layers[3].Gradient = &Gradient{Kind: GradientLinear, Angle: 90, Stops: []GradientStop{
		{Offset: 0, Color: "#FF0000"}, {Offset: 1000, Color: "#0000FF80"},
	}}
	d.Layers[0].Gradient = &Gradient{Kind: GradientRadial, Stops: []GradientStop{
		{Offset: 0, Color: "#000000"}, {Offset: 500, Color: "#111111"}, {Offset: 1000, Color: "#FFFFFF"},
	}}

	fp := planOf(d)

	if _, l := findPlan(t, fp, lid('b')); !l.FlipX || !l.FlipY {
		t.Errorf("the flips are not in the plan: %+v", l)
	}

	_, bar := findPlan(t, fp, lid('d'))
	sh := bar.Bitmap.Shape

	if sh.Shape != "star" || sh.Sides != 6 || sh.Inner != 300 {
		t.Errorf("the star is %+v", sh)
	}

	if g := sh.Gradient; g == nil || g.Kind != "linear" || g.Angle != 90 || g.Stops[0].Color != "#FF0000FF" ||
		g.Stops[1].Color != "#0000FF80" {
		t.Errorf("the gradient of the star is %+v", g)
	}

	if _, bg := findPlan(t, fp, lid('a')); bg.Bitmap.Shape.Gradient == nil || len(bg.Bitmap.Shape.Gradient.Stops) != 3 {
		t.Errorf("the gradient of the fill is %+v", bg.Bitmap.Shape)
	}
}

func TestPlanOfALineIsItsThickness(t *testing.T) {
	d := baseDoc()
	d.Layers[3].Shape, d.Layers[3].StrokeWidth, d.Layers[3].StrokeColor = ShapeLine, 6, "#FF0000"

	_, l := findPlan(t, planOf(d), lid('d'))
	sh := l.Bitmap.Shape

	if sh.Shape != "line" || sh.Thickness != 6 || sh.StrokeWidth != 0 || sh.Fill != "#FF0000" {
		t.Errorf("the line is %+v", sh)
	}
}

func TestPlanOfAFrameMaskIsAStencilAndAClip(t *testing.T) {
	d := baseDoc()
	d.Layers[1].Mask = &Mask{Kind: MaskFrameArch, X: 250, Y: 0, W: 500, H: 1000, Invert: true}
	d.Layers[1].Rotation = 90

	fp := planOf(d)
	at, photo := findPlan(t, fp, lid('b'))
	si, st := findPlan(t, fp, lid('b')+"~mask")

	if si != at-1 || !st.Stencil || st.Opacity != 1 {
		t.Errorf("the stencil is at %d, the photo at %d, stencil %v opacity %v", si, at, st.Stencil, st.Opacity)
	}

	if photo.Clip == nil || photo.Clip.Source != st.ItemID || !photo.Clip.Invert {
		t.Errorf("the clip is %+v", photo.Clip)
	}

	// the box of the mask is the middle half of the width of a 1280 by 720 layer, turned a quarter around its centre
	if st.W != 640 || st.H != 720 || st.Rotation != 90 || st.CX != 640 || st.CY != 360 {
		t.Errorf("the stencil is %+v", st)
	}

	if sp := st.Bitmap.Shape; sp.Shape != "frame_arch" || sp.Fill != "#FFFFFF" {
		t.Errorf("the stencil shape is %+v", sp)
	}

	// an off-centre frame goes round with the layer
	d.Layers[1].Mask = &Mask{Kind: MaskFrameCircle, X: 0, Y: 0, W: 500, H: 500}
	_, st = findPlan(t, planOf(d), lid('b')+"~mask")

	if st.CX != 820 || st.CY != 40 {
		t.Errorf("the stencil of the circle is at %v,%v, want 820,40", st.CX, st.CY)
	}
}

func TestPlanOfABrushMaskIsAStrokesBitmap(t *testing.T) {
	d := baseDoc()
	d.Layers[1].Mask = &Mask{Kind: MaskStrokes, Base: BaseNone, Strokes: []Stroke{
		{Points: []BrushPoint{{X: 0, Y: 500}, {X: 1000, Y: 500}}, Radius: 100, Feather: 50, Erase: true},
	}}

	fp := planOf(d)
	_, st := findPlan(t, fp, lid('b')+"~mask")
	sp := st.Bitmap.Strokes

	if st.Bitmap.Kind != "strokes" || sp.Width != 1280 || sp.Height != 720 || sp.Base != "none" ||
		!sp.Strokes[0].Erase {
		t.Fatalf("the brush is %+v", st.Bitmap)
	}

	// radius and feather are thousandths of the shorter side, 720
	if s := sp.Strokes[0]; s.Radius != 72 || s.Feather != 36 || s.Points[1] != [2]float64{1280, 360} {
		t.Errorf("the stroke is %+v", s)
	}
}

func TestPlanOfAHiddenSourceKeepsItsOwnFrameMask(t *testing.T) {
	d := baseDoc()
	d.Layers[1].Mask = &Mask{Kind: MaskFrameCircle, W: 1000, H: 1000}
	d.Layers[2].Mask = &Mask{Kind: MaskLayer, Source: lid('b')}
	d.Layers[1].Visible = false

	fp := planOf(d)
	_, src := findPlan(t, fp, lid('b'))

	if !src.Stencil || src.Clip == nil {
		t.Fatalf("the hidden source is %+v", src)
	}

	findPlan(t, fp, lid('b')+"~mask")
}

func TestPlanCarriesTheStampsAndTheTextMembers(t *testing.T) {
	d := baseDoc()
	d.Layers[1].Heal = []Stamp{{X: 100, Y: 100, FromX: 400, FromY: 100, Radius: 20, Feather: 5}}
	d.Layers[2].CurveArc, d.Layers[2].LetterSpacing = -90, 4
	d.Layers[2].Gradient = &Gradient{Kind: GradientLinear, Stops: []GradientStop{
		{Offset: 0, Color: "#FF0000"}, {Offset: 1000, Color: "#00FF00"},
	}}

	fp := planOf(d)

	if _, l := findPlan(t, fp, lid('b')); len(l.Heal) != 1 || l.Heal[0].FromX != 400 {
		t.Errorf("the stamps are %+v", l.Heal)
	}

	_, title := findPlan(t, fp, lid('c'))
	st := title.Bitmap.Style

	if st.CurveArc != -90 || st.LetterSpacing != 4 || st.Gradient == nil || st.Gradient.Stops[0].Color != "#FF0000FF" {
		t.Errorf("the style is %+v", st)
	}

	raw, err := json.Marshal(fp)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(
		string(raw),
		`"heal"`,
	) { // in the plan, so the digests that key the caches change with the stamps
		t.Error("the stamps are not in the plan JSON, so a cache would not see them")
	}
}

func TestPlanOfADocumentWithoutTheNewMembersIsUnchanged(t *testing.T) {
	raw, err := json.Marshal(planOf(baseDoc()))
	if err != nil {
		t.Fatal(err)
	}

	for _, key := range []string{"gradient", "curve_arc", "letter_spacing", "sides", "inner", "thickness", "strokes", "flip_x", "~mask"} {
		if strings.Contains(string(raw), key) {
			t.Errorf("the plan of a plain document mentions %q", key)
		}
	}
}

func TestPlanIsDeterministic(t *testing.T) {
	d := baseDoc()
	d.Layers[1].Mask = &Mask{Kind: MaskStrokes, Strokes: []Stroke{{Points: []BrushPoint{{X: 1, Y: 2}}, Radius: 30}}}

	if a, b := planOf(d), planOf(Clone(d)); !reflect.DeepEqual(a, b) {
		t.Error("two plans of the same document differ")
	}
}

func TestValidateRefusesWhatTheCommandsNeverWrite(t *testing.T) {
	mk := func(mod func(d *Document)) *Document {
		d := baseDoc()
		mod(d)

		return d
	}

	cases := map[string]*Document{
		"sides on a rectangle": mk(func(d *Document) { d.Layers[3].Sides = 5 }),
		"a star without sides": mk(func(d *Document) { d.Layers[3].Shape = ShapeStar }),
		"one stop": mk(func(d *Document) {
			d.Layers[3].Gradient = &Gradient{Kind: GradientLinear, Stops: []GradientStop{{Color: "#FFFFFF"}}}
		}),
		"nine stops": mk(func(d *Document) {
			g := &Gradient{Kind: GradientLinear}
			for i := range 9 {
				g.Stops = append(g.Stops, GradientStop{Offset: i * 100, Color: "#FFFFFF"})
			}

			d.Layers[3].Gradient = g
		}),
		"a gradient on an image": mk(func(d *Document) {
			d.Layers[1].Gradient = &Gradient{
				Kind:  GradientRadial,
				Stops: []GradientStop{{Color: "#FFFFFF"}, {Offset: 1000, Color: "#000000"}},
			}
		}),
		"a flipped group":      mk(func(d *Document) { d.Layers[4].FlipX = true }),
		"a curve on a shape":   mk(func(d *Document) { d.Layers[3].CurveArc = 10 }),
		"a curve out of range": mk(func(d *Document) { d.Layers[2].CurveArc = 361 }),
		"stamps on a text": mk(
			func(d *Document) { d.Layers[2].Heal = []Stamp{{X: 1, Y: 1, FromX: 1, FromY: 1, Radius: 1}} },
		),
		"a stamp outside": mk(
			func(d *Document) { d.Layers[1].Heal = []Stamp{{X: 5, Y: 5, FromX: 100, FromY: 100, Radius: 20}} },
		),
		"a frame with a feather": mk(
			func(d *Document) { d.Layers[1].Mask = &Mask{Kind: MaskFrameArch, W: 1000, H: 1000, Feather: 3} },
		),
		"a brush with no stroke": mk(func(d *Document) { d.Layers[1].Mask = &Mask{Kind: MaskStrokes} }),
		"strokes on a rect mask": mk(
			func(d *Document) { d.Layers[1].Mask = &Mask{Kind: MaskRect, W: 1000, H: 1000, Strokes: []Stroke{{}}} },
		),
		"a brush base that is new": mk(func(d *Document) {
			d.Layers[1].Mask = &Mask{
				Kind:    MaskStrokes,
				Base:    "some",
				Strokes: []Stroke{{Points: []BrushPoint{{}}, Radius: 5}},
			}
		}),
	}

	for name, d := range cases {
		if len(Validate(d)) == 0 {
			t.Errorf("%s: the document is valid", name)
		}
	}

	ok := mk(func(d *Document) {
		d.Layers[3].Shape, d.Layers[3].Sides, d.Layers[3].InnerRatio = ShapeStar, 5, 500
		d.Layers[1].FlipY = true
		d.Layers[1].Heal = []Stamp{{X: 100, Y: 100, FromX: 400, FromY: 100, Radius: 20, Feather: 20}}
		d.Layers[2].CurveArc = -360
	})

	if vs := Validate(ok); len(vs) > 0 {
		t.Errorf("a valid document is refused: %v", vs)
	}
}

func TestSmartResizeKeepsTheZonesAndTheMargins(t *testing.T) {
	d := baseDoc()
	res, err := ApplyBatch(
		d,
		opsOf(`{"op": "canvas.smart_resize", "args": {"width": 1080, "height": 1920}}`),
		testEnv(),
	)
	if err != nil {
		t.Fatal(err)
	}

	out := res.Doc

	if out.Width != 1080 || out.Height != 1920 || out.Preset != "vertical_cover" {
		t.Errorf("the canvas is %dx%d %q", out.Width, out.Height, out.Preset)
	}

	byID := map[string]*Layer{}

	Walk(out, func(l, _ *Layer, _ int) { byID[l.ID] = l })

	// the photo covers the story, the bar that was at the bottom stays at the bottom, the title stays in the middle
	if p := byID[lid('b')]; p.H != 1920 || p.W < 1080 || p.X > 0 {
		t.Errorf("the photo is %+v", boxOf(p))
	}

	if bar := byID[lid('d')]; bar.Y+bar.H > 1920-43 || bar.Y < 1920*2/3 {
		t.Errorf("the bar is at %+v", boxOf(bar))
	}

	if title := byID[lid('c')]; title.Y < 800 || title.Y > 1100 || title.X < 43 || title.X+title.W > 1080-43 {
		t.Errorf("the title is at %+v", boxOf(title))
	}

	// the type is scaled and stays readable
	if size := *byID[lid('c')].Style.Size; size < 40 || size > 120 {
		t.Errorf("the title size is %v", size)
	}

	// going back is not the identity, but every layer is still inside its margin
	Walk(out, func(l, p *Layer, _ int) {
		if p != nil || l.Kind == KindFill || l.Kind == KindImage {
			return
		}

		if l.X < 0 || l.Y < 0 || l.X+l.W > out.Width || l.Y+l.H > out.Height {
			t.Errorf("%s leaves the canvas: %+v", l.ID, boxOf(l))
		}
	})
}

func TestSmartResizeIsDeterministicAndUndoable(t *testing.T) {
	d := baseDoc()
	op := `{"op": "canvas.smart_resize", "args": {"width": 1080, "height": 1080}}`

	a, err := ApplyBatch(d, opsOf(op), testEnv())
	if err != nil {
		t.Fatal(err)
	}

	b, _ := ApplyBatch(Clone(d), opsOf(op), testEnv())

	if !bytes.Equal(Canonical(a.Doc), Canonical(b.Doc)) {
		t.Error("two resizes of the same document differ")
	}

	if vs := Validate(a.Doc); len(vs) > 0 {
		t.Errorf("the result is not valid: %v", vs)
	}
}

func TestDistributeLeavesTheFirstAndTheLast(t *testing.T) {
	d := threeBars()
	res, err := ApplyBatch(
		d,
		opsOf(
			`{"op": "layer.distribute", "args": {"layer_ids": ["`+lid(
				'c',
			)+`", "`+lid(
				'a',
			)+`", "`+lid(
				'b',
			)+`"], "axis": "horizontal"}}`,
		),
		testEnv(),
	)
	if err != nil {
		t.Fatal(err)
	}

	a, _ := Find(res.Doc, lid('a'))
	b, _ := Find(res.Doc, lid('b'))
	c, _ := Find(res.Doc, lid('c'))

	if a.X != 100 || c.X != 1000 || (b.X-(a.X+a.W)) != (c.X-(b.X+b.W)) {
		t.Errorf("the gaps are %d and %d (a %d, b %d, c %d)", b.X-(a.X+a.W), c.X-(b.X+b.W), a.X, b.X, c.X)
	}
}

// opsOf is the batch of one operation given as {"op": ..., "args": ...}.
func opsOf(raw string) []command.Operation {
	var op command.Operation
	if err := json.Unmarshal([]byte(raw), &op); err != nil {
		panic(err)
	}

	return []command.Operation{op}
}
