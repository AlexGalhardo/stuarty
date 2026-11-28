package command

import (
	"math"

	"github.com/AlexGalhardo/stuarty/core/timeline"
	"github.com/AlexGalhardo/stuarty/core/videoanalysis"
)

var stabilizedProps = []string{"x", "y", "rotation", "scale"}

func init() {
	Register(Define(Spec{
		Name:    "clip.set_stabilization",
		Summary: "Steadies shaky footage.",
		Description: "Writes keyframes of x, y, rotation and scale that move the picture against its own shake, so the camera " +
			"seems to glide: the shake is the difference between the motion of the camera and its smoothed path " +
			"(smoothness 0 to 100, default 50), and the clip is enlarged just enough to hide its borders, by at " +
			"most max_crop_pct percent (0 to 25, default 8; the correction is reduced when it needs more). The " +
			"motion comes from a video_analysis job of analysis stabilize that the service supplies in resolved; the " +
			"command never starts one, and the same motion and options always give the same keyframes (at most " +
			"100 a property; a long shaky clip is steadier when split). enabled false removes them. The clip must play " +
			"forward at a constant speed and have no keyframes of its own on x, y, rotation or scale: the " +
			"stabilization would replace them.",
		Example: `{"item_id": "itm_m1n2p3q4r5", "smoothness": 70, "max_crop_pct": 10}`,
		Errors:  []string{CodeValidation, CodeNotFound, CodeTypeMismatch, CodeInvalidState},
		Scope:   ScopeEdit,
	}, applyClipSetStabilization))
}

type clipStabilizationArgs struct {
	ItemID     string            `json:"item_id"                desc:"A clip of a video asset."                                                                pattern:"^itm_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Smoothness *int              `json:"smoothness,omitempty"   desc:"How smooth the camera becomes, 0 to 100; default 50."                                                                                           min:"0" max:"100"`
	MaxCropPct *int              `json:"max_crop_pct,omitempty" desc:"The most the clip is enlarged to hide its borders, in percent, 0 to 25; default 8."                                                             min:"0" max:"25"`
	Enabled    *bool             `json:"enabled,omitempty"      desc:"false removes the stabilization; default true."`
	Resolved   *ResolvedAnalysis `json:"resolved,omitempty"     desc:"Filled by the service from the stabilize analysis of the asset; never sent by a caller."                                                                          internal:"true"`
}

func applyClipSetStabilization(c *Context, a *clipStabilizationArgs) error {
	it, err := c.clipItem(a.ItemID, "stabilization")
	if err != nil {
		return err
	}

	asset, ok := c.Doc.Assets[it.Asset]
	if !ok || asset.Kind != timeline.AssetVideo || asset.Width < 1 || asset.Height < 1 {
		return Errorf(CodeTypeMismatch, "Item %s is not a clip of a video.", a.ItemID).
			WithHint("Only a clip of a video can be stabilized.").WithPath("args.item_id")
	}

	if a.Enabled != nil && !*a.Enabled {
		if it.Stabilization != nil {
			withKeyframes(&it, map[string][]timeline.Keyframe{"x": nil, "y": nil, "rotation": nil, "scale": nil})
			it.Stabilization = nil
			c.Doc.Items[a.ItemID] = it
		}

		c.SetEffective("enabled", false)

		return nil
	}

	smoothness, crop := 50, 8
	if a.Smoothness != nil {
		smoothness = *a.Smoothness
	}

	if a.MaxCropPct != nil {
		crop = *a.MaxCropPct
	}

	if smoothness < 0 || smoothness > 100 || crop < 0 || crop > 25 {
		return Errorf(CodeValidation, "args.smoothness is 0 to 100 and args.max_crop_pct is 0 to 25.").
			WithHint("Use for example smoothness 50 and max_crop_pct 8.").WithPath("args")
	}

	if it.Freeze || it.Reverse || len(it.SpeedCurve) > 0 {
		return Errorf(CodeInvalidState, "Item %s is a freeze frame, plays backwards or has a speed curve.", a.ItemID).
			WithHint("Stabilization needs a clip that plays forward at a constant speed.").WithPath("args.item_id")
	}

	if it.Stabilization == nil && hasKeyframes(&it, stabilizedProps...) {
		return Errorf(CodeInvalidState, "Item %s already has keyframes of x, y, rotation or scale.", a.ItemID).
			WithHint("Remove them first with keyframe.clear, or animate the clip after the stabilization is set.").
			WithPath("args.item_id")
	}

	track, rerr := analysisOf(a.Resolved, videoanalysis.AnalysisStabilize)
	if rerr != nil {
		return rerr
	}

	pose := c.clipPoseAt(&it, &asset, 0)
	st := c.Doc.Settings
	ms := make([]int, it.Duration)

	for r := range ms {
		ms[r] = c.assetMS(&it, r)
	}

	plan := videoanalysis.Stabilize(&videoanalysis.StabilizeInput{
		Camera:  track.Camera,
		AssetMS: ms,
		FPS:     float64(st.FPS.Num) / float64(st.FPS.Den),
		Layout: videoanalysis.Layout{
			K: pose.K, SrcW: float64(asset.Width), DrawW: pose.CropW * pose.K, DrawH: pose.CropH * pose.K,
			FrameW: float64(st.Width), FrameH: float64(st.Height),
		},
		Smoothness: smoothness,
		MaxCropPct: crop,
	})

	x0, y0 := float64(st.Width)/2, float64(st.Height)/2
	if it.X != nil {
		x0 = *it.X
	}

	if it.Y != nil {
		y0 = *it.Y
	}

	series := func(base float64, comp []float64) []float64 {
		out := make([]float64, len(comp))
		for i, v := range comp {
			out[i] = base + v
		}

		return out
	}

	set := map[string][]timeline.Keyframe{}
	worst := 0.0
	biggest := 0

	for _, p := range []struct {
		prop string
		vals []float64
		tol  float64
		px   bool
	}{
		{"x", series(x0, plan.DX), 0.05, true},
		{"y", series(y0, plan.DY), 0.05, true},
		{"rotation", series(it.Rotation, plan.Rot), 0.005, false},
	} {
		kfs, e := keyframesOf(p.vals, p.tol)
		set[p.prop] = kfs
		biggest = max(biggest, len(kfs))

		if p.px {
			worst = max(worst, e)
		}
	}

	if plan.Zoom > 1 {
		z := round3(math.Min(it.Scale*plan.Zoom, timeline.MaxScale))
		set["scale"] = []timeline.Keyframe{timeline.NewKeyframe(0, z)}

		if it.Duration > 1 {
			set["scale"] = append(set["scale"], timeline.NewKeyframe(it.Duration-1, z))
		}
	} else {
		set["scale"] = nil
	}

	withKeyframes(&it, set)
	it.Stabilization = &timeline.Stabilization{Smoothness: smoothness, MaxCropPct: crop, Zoom: plan.Zoom}
	c.Doc.Items[a.ItemID] = it

	c.SetEffective("zoom", plan.Zoom)
	c.SetEffective("keyframes", biggest)
	c.SetEffective("max_error", round3(worst))
	c.SetEffective("track_samples", len(track.Camera))

	return nil
}
