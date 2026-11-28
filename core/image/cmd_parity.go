package image

import (
	"slices"
	"strconv"

	"github.com/AlexGalhardo/stuarty/core/command"
)

func init() {
	register(
		command.DefineIn(command.Spec{
			Name:    "layer.distribute",
			Summary: "Spaces three or more layers evenly along an axis.",
			Description: "axis horizontal or vertical. mode edges (default) leaves the same gap between the edges of " +
				"neighbouring layers; mode centers leaves the same distance between their centres. The layers are ordered " +
				"by their position, the first and the last stay where they are and the others move; the box of a group is " +
				"the union of its children and rotation is ignored.",
			Example: `{"layer_ids": ["lyr_a1b2c3d4e5", "lyr_f6g7h8j9k0", "lyr_m1n2p3q4r5"], "axis": "horizontal"}`,
			Errors:  []string{command.CodeValidation, command.CodeNotFound, command.CodeInvalidState},
			Scope:   command.ScopeEdit,
		}, applyDistribute),
		command.DefineIn(command.Spec{
			Name:    "layer.set_flip",
			Summary: "Mirrors a layer horizontally or vertically.",
			Description: "flip_x mirrors the layer across its own vertical axis and flip_y across its horizontal one; " +
				"false removes the flip. Not valid for a group.",
			Example: `{"layer_id": "lyr_a1b2c3d4e5", "flip_x": true}`,
			Errors: []string{
				command.CodeValidation, command.CodeNotFound, command.CodeTypeMismatch, command.CodeInvalidState,
			},
			Scope: command.ScopeEdit,
		}, applySetFlip),
		command.DefineIn(command.Spec{
			Name:    "layer.set_gradient",
			Summary: "Gives a shape, a fill or a text a linear or radial gradient, or removes it.",
			Description: "kind linear or radial, angle (linear only, degrees clockwise from the left-to-right direction, 0 to " +
				"359) and stops (2 to 8 of offset 0 to 1000 and a colour #RRGGBB or #RRGGBBAA). The members are merged into " +
				"the gradient the layer has, and a layer with none needs kind and stops. clear true removes the gradient. " +
				"The gradient replaces the flat fill of a shape or a fill and the colour of a text.",
			Example: `{"layer_id": "lyr_a1b2c3d4e5", "kind": "linear", "angle": 90, "stops": [{"offset": 0, "color": "#FF6B00"}, {"offset": 1000, "color": "#FFE600"}]}`,
			Errors: []string{
				command.CodeValidation, command.CodeNotFound, command.CodeTypeMismatch, command.CodeInvalidState,
			},
			Scope: command.ScopeEdit,
		}, applySetGradient),
		command.DefineIn(command.Spec{
			Name:    "layer.spot_heal",
			Summary: "Copies a round part of an image layer over another part of it, without changing the file.",
			Description: "x and y are the centre of the disc to cover and from_x and from_y the centre of the disc to copy, " +
				"in pixels of the source; radius 1 to 512 and feather 0 to the radius (the soft edge inside it). Both " +
				"discs must be inside the source. At most 64 stamps per layer, drawn in order before the crop and every " +
				"look. reset true removes the stamps.",
			Example: `{"layer_id": "lyr_a1b2c3d4e5", "x": 420, "y": 300, "from_x": 520, "from_y": 300, "radius": 24, "feather": 8}`,
			Errors: []string{
				command.CodeValidation, command.CodeNotFound, command.CodeTypeMismatch, command.CodeInvalidState,
				command.CodeLimit,
			},
			Scope: command.ScopeEdit,
		}, applySpotHeal),
	)
}

type distributeArgs struct {
	LayerIDs []string `json:"layer_ids"      min:"3" max:"100" pattern:"^lyr_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Axis     string   `json:"axis"                                                                                    enum:"horizontal,vertical"`
	Mode     string   `json:"mode,omitempty"                                                                          enum:"edges,centers"       desc:"edges (default) or centers."`
}

type spaced struct {
	id   string
	at   int // the start of the box on the axis
	size int
	c2   int // twice the centre on the axis
}

func applyDistribute(c *command.Context, d *Document, a *distributeArgs) error {
	items := make([]spaced, 0, len(a.LayerIDs))
	seen := map[string]bool{}

	for i, id := range a.LayerIDs {
		path := "args.layer_ids[" + strconv.Itoa(i) + "]"

		if seen[id] {
			return invalid(path, "Layer %s is listed twice.", id).WithHint("List each layer once.")
		}

		seen[id] = true

		l, err := target(d, id, path)
		if err != nil {
			return err
		}

		b, ok := absolute(d, l)
		if !ok {
			return command.Errorf(command.CodeInvalidState, "Layer %s has nothing in it, so it has no box.", id).
				WithHint("Add a layer to the group first.").WithPath(path)
		}

		at, size := b.x, b.w
		if a.Axis == "vertical" {
			at, size = b.y, b.h
		}

		items = append(items, spaced{id: id, at: at, size: size, c2: 2*at + size})
	}

	byCentre := a.Mode == "centers"

	slices.SortStableFunc(items, func(p, q spaced) int {
		kp, kq := p.at, q.at
		if byCentre {
			kp, kq = p.c2, q.c2
		}

		return kp - kq
	})

	n := len(items)
	targets := make([]int, n) // the new start of each, in order

	if byCentre {
		first, last := items[0].c2, items[n-1].c2
		for i := range items {
			c2 := first + roundDiv(i*(last-first), n-1)
			targets[i] = floorDiv(c2-items[i].size, 2)
		}
	} else {
		sum := 0
		for _, it := range items {
			sum += it.size
		}

		span := items[n-1].at + items[n-1].size - items[0].at
		gap := span - sum
		each, extra := floorDiv(gap, n-1), gap-floorDiv(gap, n-1)*(n-1)
		pos := items[0].at

		for i := range items {
			targets[i] = pos
			pos += items[i].size + each

			if i < extra {
				pos++
			}
		}
	}

	boxes := map[string]map[string]int{}

	for i, it := range items {
		l, _ := Find(d, it.id)
		delta := targets[i] - it.at

		if a.Axis == "vertical" {
			l.Y += delta
		} else {
			l.X += delta
		}

		if b, ok := absolute(d, l); ok {
			boxes[it.id] = map[string]int{"x": b.x, "y": b.y, "w": b.w, "h": b.h}
		}
	}

	c.SetEffective("layer_ids", a.LayerIDs)
	c.SetEffective("boxes", boxes)

	return nil
}

type setFlipArgs struct {
	LayerID string `json:"layer_id"         pattern:"^lyr_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	FlipX   *bool  `json:"flip_x,omitempty"                                                        desc:"Mirror across the vertical axis."`
	FlipY   *bool  `json:"flip_y,omitempty"                                                        desc:"Mirror across the horizontal axis."`
}

func applySetFlip(c *command.Context, d *Document, a *setFlipArgs) error {
	if err := atLeastOne([]string{"flip_x", "flip_y"}, a.FlipX != nil, a.FlipY != nil); err != nil {
		return err
	}

	l, err := target(d, a.LayerID, "args.layer_id")
	if err != nil {
		return err
	}

	if l.Kind == KindGroup {
		return command.Errorf(command.CodeTypeMismatch, "Layer %s is a group; it cannot be flipped.", l.ID).
			WithHint("Flip the layers inside the group.").WithPath("args.layer_id")
	}

	if a.FlipX != nil {
		l.FlipX = *a.FlipX
	}

	if a.FlipY != nil {
		l.FlipY = *a.FlipY
	}

	c.SetEffective("layer_id", l.ID)
	c.SetEffective("flip_x", l.FlipX)
	c.SetEffective("flip_y", l.FlipY)

	return nil
}

type setGradientArgs struct {
	LayerID string         `json:"layer_id"        pattern:"^lyr_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Kind    string         `json:"kind,omitempty"                                                         enum:"linear,radial"`
	Angle   *int           `json:"angle,omitempty"                                                                             min:"0" max:"359" desc:"Degrees clockwise: 0 runs left to right, 90 top to bottom; linear only."`
	Stops   []GradientStop `json:"stops,omitempty"                                                                                               desc:"2 to 8 stops, offsets never decreasing."                                 maxitems:"8"`
	Clear   bool           `json:"clear,omitempty"                                                                                               desc:"Remove the gradient; no other argument."`
}

func applySetGradient(c *command.Context, d *Document, a *setGradientArgs) error {
	given := a.Kind != "" || a.Angle != nil || a.Stops != nil

	switch {
	case a.Clear && given:
		return invalid("args.clear", "Give clear, or the members of a gradient, not both.").
			WithHint("Remove the members, or remove clear.")
	case !a.Clear && !given:
		return invalid("args", "Give kind, angle or stops, or clear.").WithHint("Add the members of the gradient.")
	}

	l, err := target(d, a.LayerID, "args.layer_id")
	if err != nil {
		return err
	}

	if l.Kind != KindShape && l.Kind != KindFill && l.Kind != KindText {
		return command.Errorf(command.CodeTypeMismatch, "Layer %s is a %s; a gradient is for a shape, a fill or a text.", l.ID, l.Kind).
			WithHint("Use a shape, a fill or a text layer.").
			WithPath("args.layer_id")
	}

	if a.Clear {
		l.Gradient = nil

		c.SetEffective("layer_id", l.ID)

		return nil
	}

	g := cloneGradient(l.Gradient)
	if g == nil {
		if a.Kind == "" || a.Stops == nil {
			return invalid("args", "A layer with no gradient needs kind and stops.").
				WithHint("Give kind (linear or radial) and stops.")
		}

		g = &Gradient{}
	}

	if a.Kind != "" {
		g.Kind = a.Kind
		if a.Kind == GradientRadial {
			g.Angle = 0
		}
	}

	if a.Angle != nil {
		if g.Kind == GradientRadial {
			return invalid("args.angle", "A radial gradient has no angle.").
				WithHint("Remove angle, or use kind linear.")
		}

		g.Angle = *a.Angle
	}

	if a.Stops != nil {
		g.Stops = make([]GradientStop, len(a.Stops))

		for i, s := range a.Stops {
			col, cerr := colour("args.stops["+strconv.Itoa(i)+"].color", s.Color)
			if cerr != nil {
				return cerr
			}

			g.Stops[i] = GradientStop{Offset: s.Offset, Color: col}
		}
	}

	if verr := violations(func(add func(path, format string, a ...any)) {
		validateGradient(g, "args", add)
	}); verr != nil {
		return verr
	}

	l.Gradient = g

	c.SetEffective("layer_id", l.ID)
	c.SetEffective("gradient", object(g))

	return nil
}

type spotHealArgs struct {
	LayerID string `json:"layer_id"          pattern:"^lyr_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	X       *int   `json:"x,omitempty"                                                              desc:"Pixels of the source: the centre of the disc to cover."    min:"0" max:"65536"`
	Y       *int   `json:"y,omitempty"                                                              desc:"Pixels of the source: the centre of the disc to cover."    min:"0" max:"65536"`
	FromX   *int   `json:"from_x,omitempty"                                                         desc:"Pixels of the source: the centre of the disc to copy."     min:"0" max:"65536"`
	FromY   *int   `json:"from_y,omitempty"                                                         desc:"Pixels of the source: the centre of the disc to copy."     min:"0" max:"65536"`
	Radius  *int   `json:"radius,omitempty"                                                         desc:"Pixels, 1 to 512."                                         min:"1" max:"512"`
	Feather *int   `json:"feather,omitempty"                                                        desc:"Pixels, 0 to the radius; the soft edge inside the radius." min:"0" max:"512"`
	Reset   bool   `json:"reset,omitempty"                                                          desc:"Remove every stamp; no other argument."`
}

func applySpotHeal(c *command.Context, d *Document, a *spotHealArgs) error {
	given := a.X != nil || a.Y != nil || a.FromX != nil || a.FromY != nil || a.Radius != nil || a.Feather != nil

	switch {
	case a.Reset && given:
		return invalid(
			"args.reset",
			"Give reset, or a stamp, not both.",
		).WithHint("Remove the stamp members, or remove reset.")
	case !a.Reset && (a.X == nil || a.Y == nil || a.FromX == nil || a.FromY == nil || a.Radius == nil):
		return invalid("args", "Give x, y, from_x, from_y and radius, or reset.").
			WithHint("Add the missing members of the stamp.")
	}

	l, err := target(d, a.LayerID, "args.layer_id")
	if err != nil {
		return err
	}

	if l.Kind != KindImage {
		return command.Errorf(command.CodeTypeMismatch, "Layer %s is a %s; layer.spot_heal changes image layers.", l.ID, l.Kind).
			WithHint("Use an image layer.").
			WithPath("args.layer_id")
	}

	src, ok := d.Assets[l.Asset]
	if !ok {
		return command.Errorf(command.CodeInvalidState, "Layer %s has no image yet.", l.ID).
			WithHint("Fill the slot with an image first.").WithPath("args.layer_id")
	}

	if a.Reset {
		l.Heal = nil

		c.SetEffective("layer_id", l.ID)
		c.SetEffective("stamps", 0)

		return nil
	}

	s := Stamp{X: *a.X, Y: *a.Y, FromX: *a.FromX, FromY: *a.FromY, Radius: *a.Radius, Feather: orElse(a.Feather, 0)}

	if s.Feather > s.Radius {
		return invalid("args.feather", "feather is %d; it is 0 to the radius, %d.", s.Feather, s.Radius).
			WithHint("Lower the feather or raise the radius.")
	}

	if !discInside(s.X, s.Y, s.Radius, src) || !discInside(s.FromX, s.FromY, s.Radius, src) {
		return invalid(
			"args",
			"The discs of the stamp are not inside the source, which is %dx%d.",
			src.Width,
			src.Height,
		).
			WithHint("Keep x, y, from_x and from_y at least radius pixels from every edge.")
	}

	if len(l.Heal) >= MaxHealStamps {
		return command.Errorf(command.CodeLimit, "The layer already has %d stamps; the limit is %d.", len(l.Heal), MaxHealStamps).
			WithHint("Remove the stamps with reset, then heal again.").
			WithDetail("limit", "heal_stamps").
			WithDetail("value", len(l.Heal)).
			WithDetail("ceiling", MaxHealStamps)
	}

	l.Heal = append(slices.Clone(l.Heal), s)

	c.SetEffective("layer_id", l.ID)
	c.SetEffective("stamps", len(l.Heal))

	return nil
}
