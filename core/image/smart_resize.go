package image

import (
	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/core/plan"
	"github.com/AlexGalhardo/stuarty/core/timeline"
)

func init() {
	register(
		command.DefineIn(command.Spec{
			Name:    "canvas.smart_resize",
			Summary: "Changes the size of the canvas and reflows every layer to fit it (Magic Resize).",
			Description: "The layers are scaled by the smaller of the two ratios of the new size to the old one. A layer " +
				"that covers the old canvas (a background) covers the new one. Any other layer keeps its place relative to " +
				"the top, the middle or the bottom of the canvas, and to its left, centre or right, so a title stays on top " +
				"of a story made from a thumbnail; text sizes are scaled and kept readable; a layer that was inside the old " +
				"canvas stays inside the new one, margin pixels from the edges (default 4 per cent of the smaller side). " +
				"The size is 1 to 4096 on each side and must differ from the old one.",
			Example: `{"width": 1080, "height": 1920}`,
			Errors:  []string{command.CodeValidation},
			Scope:   command.ScopeEdit,
		}, applySmartResize),
	)
}

type smartResizeArgs struct {
	Width  int  `json:"width"            desc:"Pixels, 1 to 4096."                                              min:"1" max:"4096"`
	Height int  `json:"height"           desc:"Pixels, 1 to 4096."                                              min:"1" max:"4096"`
	Margin *int `json:"margin,omitempty" desc:"Pixels kept clear at the edges; default 4% of the smaller side." min:"0" max:"2048"`
}

// resizer is the ratio of a reflow and its geometry: every length scaled is rounded half up.
type resizer struct {
	ow, oh, nw, nh int
	sn, sd         int // the scale as a fraction
	margin         int
	minText        int
	env            *Env
	d              *Document
}

func (r *resizer) scale(v int) int { return roundDiv(v*r.sn, r.sd) }

func applySmartResize(c *command.Context, d *Document, a *smartResizeArgs) error {
	if a.Width == d.Width && a.Height == d.Height {
		return invalid("args", "The canvas already is %dx%d.", d.Width, d.Height).
			WithHint("Give another size, or use the layers as they are.")
	}

	margin := orElse(a.Margin, roundDiv(4*min(a.Width, a.Height), 100))
	if 2*margin >= min(a.Width, a.Height) {
		return invalid("args.margin", "A margin of %d leaves no room on a %dx%d canvas.", margin, a.Width, a.Height).
			WithHint("Give a smaller margin.")
	}

	r := &resizer{ow: d.Width, oh: d.Height, nw: a.Width, nh: a.Height, margin: margin, env: envOf(c), d: d}
	r.minText = DefaultMinText

	for _, p := range Presets {
		if p.Width == a.Width && p.Height == a.Height {
			r.minText = p.MinText
		}
	}

	if a.Width*d.Height <= a.Height*d.Width {
		r.sn, r.sd = a.Width, d.Width
	} else {
		r.sn, r.sd = a.Height, d.Height
	}

	boxes := map[string]map[string]int{}

	for i := range d.Layers {
		l := &d.Layers[i]
		if r.background(l) {
			boxes[l.ID] = map[string]int{"x": l.X, "y": l.Y, "w": l.W, "h": l.H}

			continue
		}

		r.reflow(l)

		if b, ok := extent(l); ok {
			boxes[l.ID] = map[string]int{"x": b.x, "y": b.y, "w": b.w, "h": b.h}
		}
	}

	d.Width, d.Height, d.Preset = a.Width, a.Height, ""

	for _, p := range Presets {
		if p.Width == a.Width && p.Height == a.Height {
			d.Preset = p.Name
		}
	}

	c.SetEffective("width", d.Width)
	c.SetEffective("height", d.Height)
	c.SetEffective("scale", roundDiv(1000*r.sn, r.sd))
	c.SetEffective("boxes", boxes)

	return nil
}

// background reflows a layer that covers the old canvas so that it covers the new one, and reports whether it
// was one.
func (r *resizer) background(l *Layer) bool {
	if l.Kind == KindGroup || l.Rotation != 0 || l.X > 0 || l.Y > 0 || l.X+l.W < r.ow || l.Y+l.H < r.oh {
		return false
	}

	if l.Kind == KindImage {
		if src, ok := r.d.Assets[l.Asset]; ok {
			cr := cropOf(l, src)
			b := fitBox(cr.W, cr.H, 0, 0, r.nw, r.nh, false)
			l.X, l.Y, l.W, l.H = b.x, b.y, b.w, b.h

			return true
		}
	}

	l.X, l.Y, l.W, l.H = 0, 0, r.nw, r.nh

	return true
}

// reflow scales a layer, then puts it where its zone of the old canvas says, inside the margin.
func (r *resizer) reflow(l *Layer) {
	old, ok := extent(l)
	if !ok {
		return
	}

	inside := old.x >= 0 && old.y >= 0 && old.x+old.w <= r.ow && old.y+old.h <= r.oh

	if l.Kind == KindGroup {
		l.X, l.Y = 0, 0 // the extent that follows is relative to the origin of the group
	}

	r.content(l)

	nb, ok := extent(l)
	if !ok {
		return
	}

	x := r.anchor(old.x, old.w, r.ow, r.nw, nb.w)
	y := r.anchor(old.y, old.h, r.oh, r.nh, nb.h)

	if inside {
		x, y = r.keepInside(x, nb.w, r.nw), r.keepInside(y, nb.h, r.nh)
	}

	if l.Kind == KindGroup {
		l.X, l.Y = x-nb.x, y-nb.y

		return
	}

	l.X, l.Y = x, y
}

// content scales what is in a layer: its size and the lengths of its look, and for a group, its children.
func (r *resizer) content(l *Layer) {
	if l.Kind == KindGroup {
		for i := range l.Children {
			ch := &l.Children[i]
			ch.X, ch.Y = r.scale(ch.X), r.scale(ch.Y)
			r.content(ch)
		}

		return
	}

	l.W, l.H = max(r.scale(l.W), 1), max(r.scale(l.H), 1)
	l.StrokeWidth = r.scale(l.StrokeWidth)
	l.Radius = r.scale(l.Radius)
	l.LetterSpacing = min(max(r.scale(l.LetterSpacing), MinLetterSpacing), MaxLetterSpacing)

	if l.Kind == KindShape && l.Shape == ShapeLine && l.StrokeWidth < 1 {
		l.StrokeWidth = 1
	}

	if l.Kind == KindText {
		r.text(l)
	}
}

// text scales the size and the lengths of the style of a text layer, keeps the size readable, and measures the
// height of the box again.
func (r *resizer) text(l *Layer) {
	var ts *timeline.TextStyle
	if l.Style != nil {
		ts = &l.Style.TextStyle
	}

	old := plan.ResolveTextStyle(r.ow, ts).Size
	size := min(float64(max(r.scale(int(old+0.5)), 1)), 1000)

	if floor := float64(min(int(old+0.5), r.minText)); size < floor {
		size = floor
	}

	if l.Style == nil {
		l.Style = &timeline.CaptionStyle{}
	}

	l.Style.Size = &size

	scaled := func(p **float64) {
		if *p != nil {
			v := float64(r.scale(int(**p + 0.5)))
			*p = &v
		}
	}

	scaled(&l.Style.StrokeWidth)
	scaled(&l.Style.BackgroundPadding)
	scaled(&l.Style.BackgroundRadius)
	scaled(&l.Style.ShadowBlur)

	remeasure(r.env, r.d, l)
}

// anchor is the new start of a box on one axis: the old start p and size, on a canvas o, go to a canvas n where
// the box has the size ns. The first third keeps the scaled distance to the near edge, the last third that to the
// far edge, the middle that to the centre.
func (r *resizer) anchor(p, size, o, n, ns int) int {
	c2 := 2*p + size

	switch {
	case 3*c2 < 2*o:
		return r.scale(p)
	case 3*c2 > 4*o:
		return n - r.scale(o-p-size) - ns
	default:
		return floorDiv(n-ns+roundDiv((c2-o)*r.sn, r.sd), 2)
	}
}

// keepInside moves a box of size ns on a canvas n to lie margin pixels inside it; one that does not fit is centred.
func (r *resizer) keepInside(p, ns, n int) int {
	if ns > n-2*r.margin {
		return floorDiv(n-ns, 2)
	}

	return min(max(p, r.margin), n-r.margin-ns)
}
