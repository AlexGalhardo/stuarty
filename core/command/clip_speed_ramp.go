package command

import (
	"fmt"

	"github.com/AlexGalhardo/stuarty/core/timeline"
)

func init() {
	Register(Define(Spec{
		Name:    "clip.set_speed_ramp",
		Summary: "Applies a speed ramp.",
		Description: "Plays the item along a speed ramp: a preset (montage: slow, fast, slow; hero: a slow middle; bullet: a " +
			"very slow middle between fast ends; jump_cut: a burst of 4x; flash_in: fast then normal; flash_out: " +
			"normal then fast) or your own points, 2 to 8 of {pos_permille, speed_pct, easing}: the place in the item " +
			"in thousandths (first 0, last 1000), the speed in percent (25 to 1600) and how it goes to the next point " +
			"(linear by default). It is clip.set_speed with that curve: the duration, the fades, the transitions and " +
			"the keyframes are rescaled by the same rule, ripple track shifts the later items, and the picture and " +
			"the sound, which keeps its pitch, follow the same exact frame mapping in the preview and in the export.",
		Example: `{"item_id": "itm_m1n2p3q4r5", "preset": "montage"}`,
		Errors: []string{
			CodeValidation, CodeNotFound, CodeTypeMismatch, CodeOutOfSource, CodeInvalidTime, CodeOverlap,
		},
		Scope: ScopeEdit,
	}, applyClipSetSpeedRamp))
}

type clipSpeedRampArgs struct {
	ItemID string          `json:"item_id"          desc:"A clip of a video asset, or an audio item."                                           pattern:"^itm_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Preset string          `json:"preset,omitempty" desc:"montage, hero, bullet, jump_cut, flash_in or flash_out. Not with points."                                                                    enum:"montage,hero,bullet,jump_cut,flash_in,flash_out"`
	Points []rampPointArgs `json:"points,omitempty" desc:"Your own ramp: first pos_permille 0, last 1000, increasing. Not with preset."                                                                                                                       minitems:"2" maxitems:"8"`
	Ripple string          `json:"ripple,omitempty" desc:"none (default) or track: shift the later items of the track."                                                                                enum:"none,track"`
}

type rampPointArgs struct {
	PosPermille int    `json:"pos_permille"     desc:"Place in the item, in thousandths."                    min:"0"  max:"1000"`
	SpeedPct    int    `json:"speed_pct"        desc:"The speed there, in percent."                          min:"25" max:"1600"`
	Easing      string `json:"easing,omitempty" desc:"How the speed goes to the next point; default linear."                     enum:"linear,ease_in,ease_out,ease_in_out"`
}

func applyClipSetSpeedRamp(c *Context, a *clipSpeedRampArgs) error {
	if (a.Preset == "") == (len(a.Points) == 0) {
		return Errorf(CodeValidation, "Give one of args.preset and args.points.").
			WithHint("Use a preset, for example montage, or the points of your own ramp.").WithPath("args.preset")
	}

	curve := timeline.SpeedRampCurve(a.Preset)
	if curve == nil && a.Preset != "" {
		return Errorf(CodeValidation, "args.preset %q is not a speed ramp preset.", a.Preset).
			WithHint("Use montage, hero, bullet, jump_cut, flash_in or flash_out.").WithPath("args.preset")
	}

	for i, p := range a.Points {
		if p.PosPermille < 0 || p.PosPermille > 1000 || p.SpeedPct < 25 || p.SpeedPct > timeline.MaxCurveSpeed*100 {
			return Errorf(CodeValidation, "args.points[%d] is outside its limits.", i).
				WithHint("Use pos_permille from 0 to 1000 and speed_pct from 25 to 1600.").
				WithPath(fmt.Sprintf("args.points[%d]", i))
		}

		g := int(gcd(int64(p.SpeedPct), 100))
		pt := timeline.SpeedPoint{
			T: float64(p.PosPermille) / 1000, Speed: timeline.Rational{Num: p.SpeedPct / g, Den: 100 / g}, Easing: p.Easing,
		}

		if p.Easing == "linear" {
			pt.Easing = ""
		}

		curve = append(curve, pt)
	}

	if msg := timeline.CurveError(curve); msg != "" {
		return Errorf(CodeValidation, "args.points is not a speed ramp: %s.", msg).
			WithHint("Use 2 to 8 points from pos_permille 0 to 1000, each after the one before.").WithPath("args.points")
	}

	points := make([]speedPointArgs, len(curve))
	for i, p := range curve {
		points[i] = speedPointArgs{T: p.T, Speed: speedWord(p.Speed.Num, p.Speed.Den), Easing: p.Easing}
	}

	if err := applyClipSetSpeed(c, &clipSpeedArgs{ItemID: a.ItemID, Curve: points, Ripple: a.Ripple}); err != nil {
		return err
	}

	if a.Preset != "" {
		c.SetEffective("preset", a.Preset)
	}

	return nil
}
