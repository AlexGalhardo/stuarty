package image

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/AlexGalhardo/stuarty/core/command"
)

func itoa(i int) string { return strconv.Itoa(i) }

// The shapes of epic 114 (SDD-021 section 3.3), besides rect, rounded_rect and ellipse.
const (
	ShapePolygon     = "polygon"
	ShapeStar        = "star"
	ShapeArrow       = "arrow"
	ShapeLine        = "line"
	ShapeFrameArch   = "frame_arch"
	ShapeFrameCircle = "frame_circle"
	ShapeFrameStar   = "frame_star"
	ShapeFrameBadge  = "frame_badge"
	ShapeFrameDevice = "frame_device"
)

// The kinds of mask of epic 114: the frames of the shapes with the same names, and the brush.
const (
	MaskFrameArch   = ShapeFrameArch
	MaskFrameCircle = ShapeFrameCircle
	MaskFrameStar   = ShapeFrameStar
	MaskFrameBadge  = ShapeFrameBadge
	MaskFrameDevice = ShapeFrameDevice
	MaskStrokes     = "strokes"
)

// The kinds of gradient and the bases of a brush mask.
const (
	GradientLinear = "linear"
	GradientRadial = "radial"
	BaseAll        = "all"
	BaseNone       = "none"
)

// Limits of epic 114 (SDD-021 section 12).
const (
	MaxGradientStops  = 8
	MinPolygonSides   = 3
	MaxPolygonSides   = 12
	DefaultPolygon    = 6
	DefaultStarPoints = 5
	DefaultStarInner  = 500
	DefaultArrowShaft = 400
	MinInnerRatio     = 100
	MaxInnerRatio     = 900
	DefaultLineWidth  = 4
	MaxCurveArc       = 360
	MinLetterSpacing  = -20
	MaxLetterSpacing  = 200
	MaxStrokes        = 64
	MaxStrokePoints   = 256
	MaxBrushPoints    = 4096
	MaxHealStamps     = 64
	MaxHealRadius     = 512
)

// Shapes is every shape of a shape layer, in the order of SDD-021 section 3.3.
var Shapes = []string{
	ShapeRect, ShapeRoundedRect, ShapeEllipse, ShapePolygon, ShapeStar, ShapeArrow, ShapeLine, ShapeFrameArch,
	ShapeFrameCircle, ShapeFrameStar, ShapeFrameBadge, ShapeFrameDevice,
}

// FrameKinds are the shapes that are also kinds of mask.
var FrameKinds = []string{ShapeFrameArch, ShapeFrameCircle, ShapeFrameStar, ShapeFrameBadge, ShapeFrameDevice}

// IsFrame reports whether the kind is a frame.
func IsFrame(kind string) bool { return slices.Contains(FrameKinds, kind) }

// Gradient is a linear or radial gradient of a shape, a fill or a text (SDD-021 section 3.3).
type Gradient struct {
	Kind  string         `json:"kind"`
	Angle int            `json:"angle,omitempty"`
	Stops []GradientStop `json:"stops"           minitems:"2" maxitems:"8"`
}

// GradientStop is one colour of a gradient at an offset in thousandths.
type GradientStop struct {
	Offset int    `json:"offset" min:"0" max:"1000"`
	Color  string `json:"color"                     desc:"#RRGGBB or #RRGGBBAA."`
}

// BrushPoint is a point of a stroke, in thousandths of the box.
type BrushPoint struct {
	X int `json:"x" min:"0" max:"1000"`
	Y int `json:"y" min:"0" max:"1000"`
}

// Stroke is one stroke of a brush mask: points in thousandths of the box, and a radius and a feather in
// thousandths of its shorter side.
type Stroke struct {
	Points  []BrushPoint `json:"points"            minitems:"1" maxitems:"256"`
	Radius  int          `json:"radius"`
	Feather int          `json:"feather,omitempty"`
	Erase   bool         `json:"erase,omitempty"`
}

// Stamp is one spot-heal stamp of an image layer, in pixels of its source.
type Stamp struct {
	X       int `json:"x"`
	Y       int `json:"y"`
	FromX   int `json:"from_x"`
	FromY   int `json:"from_y"`
	Radius  int `json:"radius"`
	Feather int `json:"feather,omitempty"`
}

func cloneGradient(g *Gradient) *Gradient {
	if g == nil {
		return nil
	}

	out := *g
	out.Stops = slices.Clone(g.Stops)

	return &out
}

func cloneStrokes(in []Stroke) []Stroke {
	if in == nil {
		return nil
	}

	out := make([]Stroke, len(in))
	for i := range in {
		out[i] = in[i]
		out[i].Points = slices.Clone(in[i].Points)
	}

	return out
}

// shapeDefaults gives the members of a shape their default when the shape needs one, and removes the ones it does
// not take, so the stored form is canonical.
func shapeDefaults(l *Layer) {
	if l.Shape != ShapePolygon && l.Shape != ShapeStar {
		l.Sides = 0
	}

	if l.Shape != ShapeStar && l.Shape != ShapeArrow {
		l.InnerRatio = 0
	}

	switch l.Shape {
	case ShapePolygon:
		if l.Sides == 0 {
			l.Sides = DefaultPolygon
		}
	case ShapeStar:
		if l.Sides == 0 {
			l.Sides = DefaultStarPoints
		}

		if l.InnerRatio == 0 {
			l.InnerRatio = DefaultStarInner
		}
	case ShapeArrow:
		if l.InnerRatio == 0 {
			l.InnerRatio = DefaultArrowShaft
		}
	case ShapeLine:
		if l.StrokeWidth == 0 {
			l.StrokeWidth = DefaultLineWidth
		}
	}

	if l.Shape != ShapeRoundedRect {
		l.Radius = 0
	}
}

// validateBrush lists what is wrong with a mask of kind strokes (SDD-021 section 3.3).
func validateBrush(m *Mask, prefix string, add func(path, format string, a ...any)) {
	if m.X != 0 || m.Y != 0 || m.W != 0 || m.H != 0 || m.Radius != 0 || m.Feather != 0 || m.Source != "" {
		add(prefix, "a mask of kind strokes has only base, strokes and invert")
	}

	if m.Base != "" && m.Base != BaseAll && m.Base != BaseNone {
		add(prefix+".base", "the base %q is not all or none", m.Base)
	}

	if len(m.Strokes) < 1 || len(m.Strokes) > MaxStrokes {
		add(prefix+".strokes", "a brush has %d strokes; it needs 1 to %d", len(m.Strokes), MaxStrokes)
	}

	total := 0

	for i := range m.Strokes {
		s := &m.Strokes[i]
		p := prefix + ".strokes[" + itoa(i) + "]"
		total += len(s.Points)

		if len(s.Points) < 1 || len(s.Points) > MaxStrokePoints {
			add(p+".points", "a stroke has %d points; it needs 1 to %d", len(s.Points), MaxStrokePoints)
		}

		for _, pt := range s.Points {
			if pt.X < 0 || pt.X > 1000 || pt.Y < 0 || pt.Y > 1000 {
				add(p+".points", "the point %d,%d is outside 0 to 1000", pt.X, pt.Y)

				break
			}
		}

		if s.Radius < 1 || s.Radius > 500 {
			add(p+".radius", "radius is %d; it must be 1 to 500", s.Radius)
		}

		if s.Feather < 0 || s.Feather > 500 {
			add(p+".feather", "feather is %d; it must be 0 to 500", s.Feather)
		}
	}

	if total > MaxBrushPoints {
		add(prefix+".strokes", "a brush has %d points; the limit is %d", total, MaxBrushPoints)
	}
}

// BrushViolations lists what is wrong with a brush given on its own (the strokes of an operation with a model, SDD-016
// section 6.5): the messages, with the path of the member after the prefix.
func BrushViolations(prefix, base string, strokes []Stroke) []string {
	m := Mask{Kind: MaskStrokes, Base: base, Strokes: strokes}

	var out []string

	validateBrush(
		&m,
		prefix,
		func(path, format string, a ...any) { out = append(out, path+": "+fmt.Sprintf(format, a...)) },
	)

	return out
}

// validateGradient lists what is wrong with a gradient.
func validateGradient(g *Gradient, prefix string, add func(path, format string, a ...any)) {
	switch g.Kind {
	case GradientLinear:
		if g.Angle < 0 || g.Angle > 359 {
			add(prefix+".angle", "angle is %d; it must be 0 to 359", g.Angle)
		}
	case GradientRadial:
		if g.Angle != 0 {
			add(prefix+".angle", "a radial gradient has no angle")
		}
	default:
		add(prefix+".kind", "the gradient kind %q is not linear or radial", g.Kind)
	}

	if len(g.Stops) < 2 || len(g.Stops) > MaxGradientStops {
		add(prefix+".stops", "a gradient has %d stops; it needs 2 to %d", len(g.Stops), MaxGradientStops)
	}

	prev := 0

	for i, s := range g.Stops {
		p := prefix + ".stops[" + itoa(i) + "]"

		if s.Offset < 0 || s.Offset > 1000 || s.Offset < prev {
			add(p+".offset", "offset is %d; it is 0 to 1000 and never lower than the stop before", s.Offset)
		}

		prev = s.Offset

		if !ValidColour(s.Color) {
			add(p+".color", "the colour %q is not #RRGGBB or #RRGGBBAA", s.Color)
		}
	}
}

// validateParity lists what is wrong with the members epic 114 added to a layer.
func (v *validator) parity(l *Layer, p string) {
	add := func(path, format string, a ...any) { v.add("parity", path, l.ID, format, a...) }
	isShape := l.Kind == KindShape

	if l.Kind == KindGroup && (l.FlipX || l.FlipY || l.Gradient != nil) {
		add(p, "a group has no flip and no gradient")
	}

	if l.Gradient != nil {
		if l.Kind != KindShape && l.Kind != KindFill && l.Kind != KindText {
			add(p+".gradient", "only a shape, a fill or a text has a gradient")
		} else {
			validateGradient(l.Gradient, p+".gradient", add)
		}
	}

	if !isShape && (l.Sides != 0 || l.InnerRatio != 0) {
		add(p, "sides and inner_ratio belong to a shape")
	}

	if isShape {
		shapeParity(l, p, add)
	}

	textParity(l, p, add)

	if len(l.Heal) > 0 {
		v.heal(l, p, add)
	}
}

// shapeParity lists what is wrong with the sides, the inner ratio and the line of a shape layer.
func shapeParity(l *Layer, p string, add func(path, format string, a ...any)) {
	{
		switch {
		case l.Shape == ShapePolygon || l.Shape == ShapeStar:
			if l.Sides < MinPolygonSides || l.Sides > MaxPolygonSides {
				add(p+".sides", "sides is %d; it must be %d to %d", l.Sides, MinPolygonSides, MaxPolygonSides)
			}
		case l.Sides != 0:
			add(p+".sides", "sides is only valid for a polygon or a star")
		}

		switch {
		case l.Shape == ShapeStar || l.Shape == ShapeArrow:
			if l.InnerRatio < MinInnerRatio || l.InnerRatio > MaxInnerRatio {
				add(
					p+".inner_ratio",
					"inner_ratio is %d; it must be %d to %d",
					l.InnerRatio,
					MinInnerRatio,
					MaxInnerRatio,
				)
			}
		case l.InnerRatio != 0:
			add(p+".inner_ratio", "inner_ratio is only valid for a star or an arrow")
		}

		if l.Shape == ShapeLine && (l.StrokeWidth < 1 || l.StrokeWidth > 1000) {
			add(p+".stroke_width", "a line is stroke_width thick, 1 to 1000")
		}
	}
}

// textParity lists what is wrong with the curve and the letter spacing of a layer.
func textParity(l *Layer, p string, add func(path, format string, a ...any)) {
	if l.Kind != KindText && (l.CurveArc != 0 || l.LetterSpacing != 0) {
		add(p, "curve_arc and letter_spacing belong to a text")
	}

	if l.CurveArc < -MaxCurveArc || l.CurveArc > MaxCurveArc {
		add(p+".curve_arc", "curve_arc is %d; it must be -%d to %d", l.CurveArc, MaxCurveArc, MaxCurveArc)
	}

	if l.LetterSpacing < MinLetterSpacing || l.LetterSpacing > MaxLetterSpacing {
		add(
			p+".letter_spacing",
			"letter_spacing is %d; it must be %d to %d",
			l.LetterSpacing,
			MinLetterSpacing,
			MaxLetterSpacing,
		)
	}
}

func (v *validator) heal(l *Layer, p string, add func(path, format string, a ...any)) {
	if l.Kind != KindImage {
		add(p+".heal", "only an image layer has spot-heal stamps")

		return
	}

	if len(l.Heal) > MaxHealStamps {
		add(p+".heal", "the layer has %d stamps; the limit is %d", len(l.Heal), MaxHealStamps)
	}

	src, ok := v.d.Assets[l.Asset]

	for i, s := range l.Heal {
		sp := p + ".heal[" + itoa(i) + "]"

		if s.Radius < 1 || s.Radius > MaxHealRadius {
			add(sp+".radius", "radius is %d; it must be 1 to %d", s.Radius, MaxHealRadius)
		}

		if s.Feather < 0 || s.Feather > s.Radius {
			add(sp+".feather", "feather is %d; it must be 0 to the radius", s.Feather)
		}

		if ok && (!discInside(s.X, s.Y, s.Radius, src) || !discInside(s.FromX, s.FromY, s.Radius, src)) {
			add(sp, "the discs of the stamp are not inside the source %dx%d", src.Width, src.Height)
		}
	}
}

// discInside reports whether the disc of the radius around (x, y) lies inside the source.
func discInside(x, y, r int, src AssetRef) bool {
	return x-r >= 0 && y-r >= 0 && x+r <= src.Width && y+r <= src.Height
}

// checkGradient validates a gradient given as an argument and returns its stored form, colours in upper case.
func checkGradient(path string, g *Gradient) (*Gradient, *command.Error) {
	if g == nil {
		return nil, nil
	}

	out := cloneGradient(g)

	for i := range out.Stops {
		col, err := colour(path+".stops["+itoa(i)+"].color", out.Stops[i].Color)
		if err != nil {
			return nil, err
		}

		out.Stops[i].Color = col
	}

	if verr := violations(func(add func(path, format string, a ...any)) {
		validateGradient(out, path, add)
	}); verr != nil {
		return nil, verr
	}

	return out, nil
}

// shapeMembers refuses the members a shape does not take, with the path of the argument.
func shapeMembers(shape string, sides, inner *int) *command.Error {
	if sides != nil && shape != ShapePolygon && shape != ShapeStar {
		return invalid(
			"args.sides",
			"args.sides is only valid for shape %q or %q, got %q.",
			ShapePolygon,
			ShapeStar,
			shape,
		).
			WithHint("Use shape polygon or star with sides.")
	}

	if inner != nil && shape != ShapeStar && shape != ShapeArrow {
		return invalid(
			"args.inner_ratio",
			"args.inner_ratio is only valid for shape %q or %q, got %q.",
			ShapeStar,
			ShapeArrow,
			shape,
		).
			WithHint("Use shape star or arrow with inner_ratio.")
	}

	return nil
}

// describeParity is what the text view says of the members of epic 114 a layer has; nothing when it has none.
func describeParity(l *Layer) string {
	var parts []string

	if g := l.Gradient; g != nil {
		s := g.Kind + " gradient of " + itoa(len(g.Stops)) + " stops"
		if g.Kind == GradientLinear {
			s += " at " + itoa(g.Angle) + " degrees"
		}

		parts = append(parts, s)
	}

	if l.FlipX || l.FlipY {
		flip := "flip"
		if l.FlipX {
			flip += " x"
		}

		if l.FlipY {
			flip += " y"
		}

		parts = append(parts, flip)
	}

	if l.CurveArc != 0 {
		parts = append(parts, "curve "+itoa(l.CurveArc))
	}

	if l.LetterSpacing != 0 {
		parts = append(parts, "spacing "+itoa(l.LetterSpacing))
	}

	if len(l.Heal) > 0 {
		parts = append(parts, itoa(len(l.Heal))+" heal stamps")
	}

	if len(parts) == 0 {
		return ""
	}

	return " " + strings.Join(parts, ", ")
}
