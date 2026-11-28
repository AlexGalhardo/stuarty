package image

import (
	"strings"
)

// three bars in a row, unequally spaced, and the locked frame of the base document.
func threeBars() *Document {
	d := baseDoc()
	d.Layers = []Layer{
		{
			ID: lid('a'), Kind: KindShape, Name: "A", Visible: true, Opacity: 100, X: 100, Y: 100, W: 100, H: 50,
			Shape: ShapeRect, Fill: "#FF0000",
		},
		{
			ID: lid('b'), Kind: KindShape, Name: "B", Visible: true, Opacity: 100, X: 300, Y: 220, W: 200, H: 80,
			Shape: ShapeRect, Fill: "#00FF00",
		},
		{
			ID: lid('c'), Kind: KindShape, Name: "C", Visible: true, Opacity: 100, X: 1000, Y: 600, W: 60, H: 60,
			Shape: ShapeRect, Fill: "#0000FF",
		},
		{
			ID: lid('h'), Kind: KindShape, Name: "Locked", Visible: true, Locked: true, Opacity: 100, X: 10, Y: 10,
			W: 50, H: 50, Shape: ShapeRect, Fill: "#00FF00",
		},
	}
	d.Assets = nil

	ReorderAll(d)

	return d
}

func withGradient() *Document {
	d := baseDoc()
	d.Layers[3].Gradient = &Gradient{Kind: GradientLinear, Angle: 45, Stops: []GradientStop{
		{Offset: 0, Color: "#FF6B00"}, {Offset: 1000, Color: "#FFE600"},
	}}

	return d
}

func withStamps(n int) func() *Document {
	return func() *Document {
		d := baseDoc()
		for range n {
			d.Layers[1].Heal = append(d.Layers[1].Heal, Stamp{X: 100, Y: 100, FromX: 300, FromY: 100, Radius: 20})
		}

		return d
	}
}

func star(sides int) func() *Document {
	return func() *Document {
		d := baseDoc()
		d.Layers[3].Shape, d.Layers[3].Sides, d.Layers[3].InnerRatio = ShapeStar, sides, 500

		return d
	}
}

const (
	twoStops  = `[{"offset": 0, "color": "#ff6b00"}, {"offset": 1000, "color": "#FFE600"}]`
	oneStroke = `[{"points": [{"x": 100, "y": 100}, {"x": 400, "y": 300}], "radius": 60, "feather": 20}]`
)

func init() {
	addCases(
		// canvas.smart_resize
		gc("canvas.smart_resize", "thumbnail_to_story", `{"width": 1080, "height": 1920}`),
		gc("canvas.smart_resize", "thumbnail_to_square", `{"width": 1080, "height": 1080, "margin": 30}`),
		gc("canvas.smart_resize", "same_size", `{"width": 1280, "height": 720}`),
		gc("canvas.smart_resize", "margin_too_large", `{"width": 100, "height": 100, "margin": 60}`),
		// layer.distribute
		gc(
			"layer.distribute",
			"horizontal_edges",
			`{"layer_ids": ["`+lid('a')+`", "`+lid('b')+`", "`+lid('c')+`"], "axis": "horizontal"}`,
		).
			on(threeBars),
		gc(
			"layer.distribute",
			"vertical_centers",
			`{"layer_ids": ["`+lid('c')+`", "`+lid('a')+`", "`+lid('b')+`"], "axis": "vertical", "mode": "centers"}`,
		).
			on(threeBars),
		gc(
			"layer.distribute",
			"listed_twice",
			`{"layer_ids": ["`+lid('a')+`", "`+lid('b')+`", "`+lid('a')+`"], "axis": "horizontal"}`,
		).
			on(threeBars),
		gc(
			"layer.distribute",
			"missing",
			`{"layer_ids": ["`+lid('a')+`", "`+lid('b')+`", "`+lid('z')+`"], "axis": "horizontal"}`,
		).
			on(threeBars),
		gc(
			"layer.distribute",
			"locked",
			`{"layer_ids": ["`+lid('a')+`", "`+lid('b')+`", "`+lid('h')+`"], "axis": "horizontal"}`,
		).
			on(threeBars),
		// layer.set_flip
		gc("layer.set_flip", "flip_the_photo", `{"layer_id": "`+lid('b')+`", "flip_x": true}`),
		gc("layer.set_flip", "flip_back", `{"layer_id": "`+lid('b')+`", "flip_x": false, "flip_y": true}`),
		gc("layer.set_flip", "nothing_given", `{"layer_id": "`+lid('b')+`"}`),
		gc("layer.set_flip", "missing", `{"layer_id": "`+lid('z')+`", "flip_x": true}`),
		gc("layer.set_flip", "a_group", `{"layer_id": "`+lid('e')+`", "flip_x": true}`),
		gc("layer.set_flip", "locked", `{"layer_id": "`+lid('h')+`", "flip_x": true}`),
		// layer.set_gradient
		gc(
			"layer.set_gradient",
			"linear_on_a_shape",
			`{"layer_id": "`+lid('d')+`", "kind": "linear", "angle": 90, "stops": `+twoStops+`}`,
		),
		gc(
			"layer.set_gradient",
			"radial_on_a_fill",
			`{"layer_id": "`+lid('a')+`", "kind": "radial", "stops": `+twoStops+`}`,
		),
		gc("layer.set_gradient", "on_a_text", `{"layer_id": "`+lid('c')+`", "kind": "linear", "stops": `+twoStops+`}`),
		gc("layer.set_gradient", "angle_merged", `{"layer_id": "`+lid('d')+`", "angle": 180}`).on(withGradient),
		gc("layer.set_gradient", "cleared", `{"layer_id": "`+lid('d')+`", "clear": true}`).on(withGradient),
		gc("layer.set_gradient", "nothing_given", `{"layer_id": "`+lid('d')+`"}`),
		gc("layer.set_gradient", "needs_kind_and_stops", `{"layer_id": "`+lid('d')+`", "angle": 10}`),
		gc(
			"layer.set_gradient",
			"stops_out_of_order",
			`{"layer_id": "`+lid(
				'd',
			)+`", "kind": "linear", "stops": [{"offset": 600, "color": "#FF0000"}, {"offset": 100, "color": "#00FF00"}]}`,
		),
		gc(
			"layer.set_gradient",
			"radial_with_an_angle",
			`{"layer_id": "`+lid('d')+`", "kind": "radial", "angle": 30, "stops": `+twoStops+`}`,
		),
		gc("layer.set_gradient", "missing", `{"layer_id": "`+lid('z')+`", "kind": "linear", "stops": `+twoStops+`}`),
		gc(
			"layer.set_gradient",
			"on_an_image",
			`{"layer_id": "`+lid('b')+`", "kind": "linear", "stops": `+twoStops+`}`,
		),
		gc("layer.set_gradient", "locked", `{"layer_id": "`+lid('h')+`", "kind": "linear", "stops": `+twoStops+`}`),
		// layer.spot_heal
		gc(
			"layer.spot_heal",
			"one_stamp",
			`{"layer_id": "`+lid(
				'b',
			)+`", "x": 420, "y": 300, "from_x": 620, "from_y": 300, "radius": 24, "feather": 8}`,
		),
		gc(
			"layer.spot_heal",
			"a_second_stamp",
			`{"layer_id": "`+lid('b')+`", "x": 100, "y": 100, "from_x": 300, "from_y": 100, "radius": 20}`,
		).on(withStamps(1)),
		gc("layer.spot_heal", "reset", `{"layer_id": "`+lid('b')+`", "reset": true}`).on(withStamps(2)),
		gc("layer.spot_heal", "missing_members", `{"layer_id": "`+lid('b')+`", "x": 420}`),
		gc(
			"layer.spot_heal",
			"disc_outside_the_source",
			`{"layer_id": "`+lid('b')+`", "x": 10, "y": 300, "from_x": 620, "from_y": 300, "radius": 24}`,
		),
		gc("layer.spot_heal", "missing", `{"layer_id": "`+lid('z')+`", "reset": true}`),
		gc("layer.spot_heal", "not_an_image", `{"layer_id": "`+lid('c')+`", "reset": true}`),
		gc("layer.spot_heal", "no_image_yet", `{"layer_id": "`+lid('b')+`", "reset": true}`).on(emptyImageSlot),
		gc(
			"layer.spot_heal",
			"too_many_stamps",
			`{"layer_id": "`+lid('b')+`", "x": 100, "y": 100, "from_x": 300, "from_y": 100, "radius": 20}`,
		).on(withStamps(MaxHealStamps)),
		// the members the older commands took
		gc(
			"layer.add_shape",
			"star",
			`{"shape": "star", "w": 200, "h": 200, "sides": 7, "inner_ratio": 400, "fill": "#ffe600"}`,
			lid('n'),
		),
		gc("layer.add_shape", "polygon_default_sides", `{"shape": "polygon", "w": 200, "h": 200}`, lid('n')),
		gc("layer.add_shape", "arrow", `{"shape": "arrow", "w": 300, "h": 120}`, lid('n')),
		gc(
			"layer.add_shape",
			"line",
			`{"shape": "line", "w": 400, "h": 12, "stroke_width": 6, "stroke_color": "#ff0000"}`,
			lid('n'),
		),
		gc("layer.add_shape", "frame_arch", `{"shape": "frame_arch", "w": 300, "h": 400}`, lid('n')),
		gc(
			"layer.add_shape",
			"with_a_gradient",
			`{"shape": "ellipse", "w": 300, "h": 300, "gradient": {"kind": "radial", "stops": `+twoStops+`}}`,
			lid('n'),
		),
		gc("layer.add_shape", "sides_on_a_rectangle", `{"shape": "rect", "w": 10, "h": 10, "sides": 5}`, lid('n')),
		gc(
			"layer.add_shape",
			"inner_ratio_on_a_polygon",
			`{"shape": "polygon", "w": 10, "h": 10, "inner_ratio": 500}`,
			lid('n'),
		),
		gc(
			"layer.add_shape",
			"bad_gradient",
			`{"shape": "rect", "w": 10, "h": 10, "gradient": {"kind": "linear", "stops": [{"offset": 0, "color": "red"}, {"offset": 1000, "color": "#FFFFFF"}]}}`,
			lid('n'),
		),
		gc(
			"layer.add_fill",
			"gradient_background",
			`{"color": "#101820", "gradient": {"kind": "linear", "angle": 90, "stops": `+twoStops+`}}`,
			lid('n'),
		),
		gc("layer.set_shape", "to_a_star", `{"layer_id": "`+lid('d')+`", "shape": "star", "sides": 6}`),
		gc("layer.set_shape", "star_ratio", `{"layer_id": "`+lid('d')+`", "inner_ratio": 300}`).on(star(5)),
		gc("layer.set_shape", "star_back_to_a_rectangle", `{"layer_id": "`+lid('d')+`", "shape": "rect"}`).on(star(5)),
		gc("layer.set_shape", "sides_on_a_rectangle", `{"layer_id": "`+lid('d')+`", "sides": 5}`),
		gc("layer.set_text", "curved", `{"layer_id": "`+lid('c')+`", "curve_arc": 120, "letter_spacing": 6}`),
		gc("layer.set_text", "curve_removed", `{"layer_id": "`+lid('c')+`", "curve_arc": 0}`),
		gc("layer.set_text", "curve_out_of_range", `{"layer_id": "`+lid('c')+`", "curve_arc": 400}`),
		gc(
			"layer.mask_set",
			"frame_arch",
			`{"layer_id": "`+lid('b')+`", "kind": "frame_arch", "x": 200, "y": 100, "w": 600, "h": 800}`,
		),
		gc(
			"layer.mask_set",
			"frame_with_a_feather",
			`{"layer_id": "`+lid('b')+`", "kind": "frame_circle", "feather": 10}`,
		),
		gc(
			"layer.mask_set",
			"brush",
			`{"layer_id": "`+lid('b')+`", "kind": "strokes", "base": "none", "strokes": `+oneStroke+`, "invert": true}`,
		),
		gc(
			"layer.mask_set",
			"brush_with_a_box",
			`{"layer_id": "`+lid('b')+`", "kind": "strokes", "x": 10, "strokes": `+oneStroke+`}`,
		),
		gc(
			"layer.mask_set",
			"strokes_on_a_rectangle",
			`{"layer_id": "`+lid('b')+`", "kind": "rect", "strokes": `+oneStroke+`}`,
		),
		gc(
			"layer.mask_set",
			"too_many_strokes",
			`{"layer_id": "`+lid('b')+`", "kind": "strokes", "strokes": `+manyStrokes()+`}`,
		),
		gc(
			"layer.mask_set",
			"brush_point_outside",
			`{"layer_id": "`+lid(
				'b',
			)+`", "kind": "strokes", "strokes": [{"points": [{"x": 1100, "y": 0}], "radius": 10}]}`,
		),
	)
}

func manyStrokes() string {
	var b strings.Builder

	b.WriteString("[")

	for i := range MaxStrokes + 1 {
		if i > 0 {
			b.WriteString(",")
		}

		b.WriteString(`{"points": [{"x": 1, "y": 1}], "radius": 10}`)
	}

	b.WriteString("]")

	return b.String()
}
