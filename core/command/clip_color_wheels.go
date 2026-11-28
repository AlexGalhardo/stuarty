package command

import (
	"github.com/AlexGalhardo/stuarty/core/timeline"
	"github.com/AlexGalhardo/stuarty/core/videoanalysis"
)

func init() {
	Register(Define(Spec{
		Name:    "clip.set_color_wheels",
		Summary: "Sets lift, gamma and gain.",
		Description: "Sets lift (the blacks), gamma (the middle) and gain (the whites) per colour channel, each r, g and b an " +
			"integer from -100 to 100 (a channel not given is 0). A group given replaces the stored one and a group " +
			"of zeros ({}) removes it; a group not given is kept. Lift raises or lowers the blacks and leaves the " +
			"white, gamma bends the middle, gain scales the picture from half to one and a half. All three at 0 " +
			"is the picture as it was. Applied after the HSL bands and the wheels of clip.set_color, before its curves.",
		Example: `{"item_id": "itm_m1n2p3q4r5", "lift": {"b": 8}, "gain": {"r": 10, "g": 4}}`,
		Errors:  []string{CodeValidation, CodeNotFound, CodeTypeMismatch},
		Scope:   ScopeEdit,
	}, applyClipSetColorWheels))

	Register(Define(Spec{
		Name:    "clip.auto_color",
		Summary: "Balances a clip's colour.",
		Description: "Moves the blacks, the middle and the whites of each channel of the clip to neutral targets with the " +
			"lift, gamma and gain wheels, so a colour cast goes away. The levels come from a video_analysis job of " +
			"analysis color that the service supplies in resolved; the command never starts one. strength (0 to " +
			"100, default 100) is how much of the correction is kept. It replaces the lift, gamma and gain of the " +
			"clip; the same levels and strength always give the same wheels.",
		Example: `{"item_id": "itm_m1n2p3q4r5", "strength": 80}`,
		Errors:  []string{CodeValidation, CodeNotFound, CodeTypeMismatch},
		Scope:   ScopeEdit,
	}, applyClipAutoColor))
}

// ResolvedAnalysis is the analysis the service puts in `resolved` (SDD-004 §3.19): the videoanalysis artifact of
// the clip's asset, of the analysis the command needs.
type ResolvedAnalysis struct {
	Track videoanalysis.Artifact `json:"track" desc:"The videoanalysis artifact of the clip's asset."`
}

type rgbArgs struct {
	R *int `json:"r,omitempty" desc:"Red, -100 to 100; default 0."   min:"-100" max:"100"`
	G *int `json:"g,omitempty" desc:"Green, -100 to 100; default 0." min:"-100" max:"100"`
	B *int `json:"b,omitempty" desc:"Blue, -100 to 100; default 0."  min:"-100" max:"100"`
}

type clipColorWheelsArgs struct {
	ItemID string   `json:"item_id"         desc:"A clip."                           pattern:"^itm_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Lift   *rgbArgs `json:"lift,omitempty"  desc:"The blacks; {} removes the group."`
	Gamma  *rgbArgs `json:"gamma,omitempty" desc:"The middle; {} removes the group."`
	Gain   *rgbArgs `json:"gain,omitempty"  desc:"The whites; {} removes the group."`
}

func (r *rgbArgs) value(path string) (timeline.RGB, *Error) {
	var out timeline.RGB

	for _, p := range []struct {
		name string
		in   *int
		out  *int
	}{{"r", r.R, &out.R}, {"g", r.G, &out.G}, {"b", r.B, &out.B}} {
		if p.in == nil {
			continue
		}

		if *p.in < -100 || *p.in > 100 {
			return out, Errorf(CodeValidation, "%s.%s is %d; it must be -100 to 100.", path, p.name, *p.in).
				WithHint("Use an integer from -100 to 100.").WithPath(path + "." + p.name)
		}

		*p.out = *p.in
	}

	return out, nil
}

func applyClipSetColorWheels(c *Context, a *clipColorWheelsArgs) error {
	if err := atLeastOne([]string{"lift", "gamma", "gain"}, a.Lift != nil, a.Gamma != nil, a.Gain != nil); err != nil {
		return err
	}

	it, err := c.clipItem(a.ItemID, "colour wheels")
	if err != nil {
		return err
	}

	l := timeline.LiftGammaGain{}
	if it.LGG != nil {
		l = *it.LGG
	}

	for _, g := range []struct {
		name string
		in   *rgbArgs
		out  **timeline.RGB
	}{{"lift", a.Lift, &l.Lift}, {"gamma", a.Gamma, &l.Gamma}, {"gain", a.Gain, &l.Gain}} {
		if g.in == nil {
			continue
		}

		v, verr := g.in.value("args." + g.name)
		if verr != nil {
			return verr
		}

		*g.out = &v
		if v.IsZero() {
			*g.out = nil
		}
	}

	c.setLGG(a.ItemID, &it, l)

	return nil
}

// setLGG stores the wheels of a clip, or removes them when no group is left, and reports them in effective.
func (c *Context) setLGG(id string, it *timeline.Item, l timeline.LiftGammaGain) {
	it.LGG = &l
	if l.Lift == nil && l.Gamma == nil && l.Gain == nil {
		it.LGG = nil
	}

	c.Doc.Items[id] = *it

	rgb := func(v *timeline.RGB) map[string]int {
		if v == nil {
			return map[string]int{"r": 0, "g": 0, "b": 0}
		}

		return map[string]int{"r": v.R, "g": v.G, "b": v.B}
	}

	c.SetEffective("lift", rgb(l.Lift))
	c.SetEffective("gamma", rgb(l.Gamma))
	c.SetEffective("gain", rgb(l.Gain))
}

type clipAutoColorArgs struct {
	ItemID   string            `json:"item_id"            desc:"A clip."                                                                              pattern:"^itm_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Strength *int              `json:"strength,omitempty" desc:"How much of the correction is kept, 0 to 100; default 100."                                                                                  min:"0" max:"100"`
	Resolved *ResolvedAnalysis `json:"resolved,omitempty" desc:"Filled by the service from the colour analysis of the asset; never sent by a caller."                                                                          internal:"true"`
}

func applyClipAutoColor(c *Context, a *clipAutoColorArgs) error {
	strength := 100
	if a.Strength != nil {
		strength = *a.Strength
	}

	if strength < 0 || strength > 100 {
		return Errorf(CodeValidation, "args.strength is %d; it must be 0 to 100.", strength).WithPath("args.strength")
	}

	it, err := c.clipItem(a.ItemID, "auto colour")
	if err != nil {
		return err
	}

	t, rerr := analysisOf(a.Resolved, videoanalysis.AnalysisColor)
	if rerr != nil {
		return rerr
	}

	w := videoanalysis.SolveColor(t.Levels, strength)
	l := timeline.LiftGammaGain{}

	for _, g := range []struct {
		v   [3]int
		out **timeline.RGB
	}{{w.Lift, &l.Lift}, {w.Gamma, &l.Gamma}, {w.Gain, &l.Gain}} {
		if rgb := (timeline.RGB{R: g.v[0], G: g.v[1], B: g.v[2]}); !rgb.IsZero() {
			*g.out = &rgb
		}
	}

	c.setLGG(a.ItemID, &it, l)
	c.SetEffective("levels", map[string]videoanalysis.Levels{"r": t.Levels.R, "g": t.Levels.G, "b": t.Levels.B})

	return nil
}
