package image

import (
	"math"

	"github.com/AlexGalhardo/stuarty/core/plan"
)

// planGradient is the gradient of the plan: the colours resolved to #RRGGBBAA.
func planGradient(g *Gradient) *plan.GradientSpec {
	if g == nil {
		return nil
	}

	out := &plan.GradientSpec{Kind: g.Kind, Angle: g.Angle, Stops: make([]plan.GradientStop, len(g.Stops))}

	for i, s := range g.Stops {
		col := s.Color
		if len(col) == 7 {
			col += "FF"
		}

		out.Stops[i] = plan.GradientStop{Offset: s.Offset, Color: col}
	}

	return out
}

// shapeSpec is the shape bitmap of a shape or a fill layer (SDD-021 section 5).
func shapeSpec(l *Layer) *plan.ShapeSpec {
	shape, stroke := l.Shape, l.StrokeColor

	if l.Kind == KindFill {
		shape = ShapeRect
	}

	if stroke == "" {
		stroke = "#000000"
	}

	spec := &plan.ShapeSpec{
		Shape: shape, Width: float64(l.W), Height: float64(l.H), Radius: float64(l.Radius), Fill: l.Fill,
		StrokeColor: stroke, StrokeWidth: float64(l.StrokeWidth), Gradient: planGradient(l.Gradient),
	}

	switch shape {
	case ShapePolygon, ShapeStar:
		spec.Sides = l.Sides
		spec.Inner = l.InnerRatio
	case ShapeArrow:
		spec.Inner = l.InnerRatio
	case ShapeLine:
		// A line is its thickness: the colour is the stroke colour, or the fill when there is none.
		spec.Thickness, spec.StrokeWidth = float64(l.StrokeWidth), 0

		if l.StrokeColor != "" {
			spec.Fill = l.StrokeColor
		}
	}

	return spec
}

// maskStencil adds the stencil layer a frame or a brush mask of a layer is drawn from (SDD-021 section 5): the
// layer that the clip of the masked layer names. It goes just before the masked layer.
func (p *planner) maskStencil(l *Layer, dx, dy int, fp *plan.FramePlan) {
	m := l.Mask
	if m == nil || (m.Kind != MaskStrokes && !IsFrame(m.Kind)) {
		return
	}

	w, h := float64(l.W), float64(l.H)
	cx, cy := float64(l.X+dx)+w/2, float64(l.Y+dy)+h/2

	st := plan.Layer{
		ItemID: maskItem(l.ID), Kind: plan.Bitmap, Rotation: float64(l.Rotation), Scale: 1, Opacity: 1, Stencil: true,
	}

	if m.Kind == MaskStrokes {
		st.CX, st.CY, st.W, st.H = round3(cx), round3(cy), w, h
		st.Bitmap = &plan.BitmapSpec{
			Kind: "strokes", ActiveWord: -1, PixelScale: p.ps, Strokes: strokesSpec(m, w, h),
		}
		fp.Layers = append(fp.Layers, st)

		return
	}

	bw, bh := w*float64(m.W)/1000, h*float64(m.H)/1000
	// The centre of the sub-box, turned around the centre of the layer by the layer's rotation.
	ox, oy := w*(float64(m.X)+float64(m.W)/2)/1000-w/2, h*(float64(m.Y)+float64(m.H)/2)/1000-h/2
	sin, cos := math.Sincos(float64(l.Rotation) * math.Pi / 180)

	st.CX = round3(cx + ox*cos - oy*sin)
	st.CY = round3(cy + ox*sin + oy*cos)
	st.W, st.H = round3(bw), round3(bh)
	st.Bitmap = &plan.BitmapSpec{
		Kind: "shape", ActiveWord: -1, PixelScale: p.ps,
		Shape: &plan.ShapeSpec{Shape: m.Kind, Width: st.W, Height: st.H, Fill: "#FFFFFF", StrokeColor: "#000000"},
	}
	fp.Layers = append(fp.Layers, st)
}

// maskItem is the item id of the stencil layer of the mask of a layer.
func maskItem(id string) string { return id + "~mask" }

// strokesSpec is the brush of the plan: points and lengths in pixels of the box.
func strokesSpec(m *Mask, w, h float64) *plan.StrokesSpec { return BrushSpec(m.Base, m.Strokes, w, h) }

// BrushSpec is the brush of the plan for strokes drawn on a picture of w by h pixels: the points and the lengths
// of the strokes, which are thousandths of the box, in pixels (SDD-021 section 5). The service uses it to draw the
// mask it sends to a provider with the same renderer (SDD-016 section 2.4).
func BrushSpec(baseName string, strokes []Stroke, w, h float64) *plan.StrokesSpec {
	base := BaseAll
	if baseName == BaseNone {
		base = BaseNone
	}

	short := math.Min(w, h)
	out := &plan.StrokesSpec{Width: w, Height: h, Base: base, Strokes: make([]plan.StrokeSpec, len(strokes))}

	for i, s := range strokes {
		pts := make([][2]float64, len(s.Points))
		for j, pt := range s.Points {
			pts[j] = [2]float64{round3(w * float64(pt.X) / 1000), round3(h * float64(pt.Y) / 1000)}
		}

		out.Strokes[i] = plan.StrokeSpec{
			Points:  pts,
			Radius:  round3(short * float64(s.Radius) / 1000),
			Feather: round3(short * float64(s.Feather) / 1000),
			Erase:   s.Erase,
		}
	}

	return out
}
