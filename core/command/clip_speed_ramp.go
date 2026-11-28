package command

import (
	"strconv"

	"github.com/AlexGalhardo/stuarty/core/timeline"
)

func init() {
	Register(Define(Spec{
		Name:    "clip.set_speed_ramp",
		Summary: "Applies a named speed ramp.",
		Description: "Plays the item along one of six speed ramps: montage (slow, fast, slow), hero (a slow middle), bullet (a " +
			"very slow middle between fast ends), jump_cut (a burst of 4x), flash_in (fast then normal) or flash_out " +
			"(normal then fast). It is clip.set_speed with the curve of the preset: the duration, the fades, the " +
			"transitions and the keyframes are rescaled by the same rule, ripple track shifts the later items, and " +
			"the picture and the sound follow the same exact frame mapping in the preview and in the export. For " +
			"your own curve use clip.set_speed with curve.",
		Example: `{"item_id": "itm_m1n2p3q4r5", "preset": "montage"}`,
		Errors:  []string{CodeValidation, CodeNotFound, CodeTypeMismatch, CodeOverlap},
		Scope:   ScopeEdit,
	}, applyClipSetSpeedRamp))
}

type clipSpeedRampArgs struct {
	ItemID string `json:"item_id"          desc:"A clip of a video asset, or an audio item."                   pattern:"^itm_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Preset string `json:"preset"           desc:"montage, hero, bullet, jump_cut, flash_in or flash_out."                                                             enum:"montage,hero,bullet,jump_cut,flash_in,flash_out"`
	Ripple string `json:"ripple,omitempty" desc:"none (default) or track: shift the later items of the track."                                                        enum:"none,track"`
}

func applyClipSetSpeedRamp(c *Context, a *clipSpeedRampArgs) error {
	curve := timeline.SpeedRampCurve(a.Preset)
	if curve == nil {
		return Errorf(CodeValidation, "args.preset %q is not a speed ramp preset.", a.Preset).
			WithHint("Use montage, hero, bullet, jump_cut, flash_in or flash_out.").WithPath("args.preset")
	}

	points := make([]speedPointArgs, len(curve))
	for i, p := range curve {
		points[i] = speedPointArgs{
			T:     p.T,
			Speed: strconv.FormatFloat(float64(p.Speed.Num)/float64(p.Speed.Den), 'f', -1, 64) + "x",
		}
	}

	if err := applyClipSetSpeed(c, &clipSpeedArgs{ItemID: a.ItemID, Curve: points, Ripple: a.Ripple}); err != nil {
		return err
	}

	c.SetEffective("preset", a.Preset)

	return nil
}
