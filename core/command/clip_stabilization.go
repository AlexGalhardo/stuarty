package command

import (
	"math"

	"github.com/AlexGalhardo/stuarty/core/timeline"
	"github.com/AlexGalhardo/stuarty/core/videoanalysis"
)

func init() {
	Register(Define(Spec{
		Name:    "clip.set_stabilization",
		Summary: "Steadies shaky footage.",
		Description: "Moves and turns the picture against its own shake at every frame, so the camera seems to glide: the shake " +
			"is the difference between the motion of the camera and its smoothed path (smoothness 0 to 100, default " +
			"50), and the clip is enlarged just enough to hide its borders, by at most max_crop_pct percent (0 to " +
			"25, default 8; the correction is reduced when it needs more, and effective.kept_pct says how much of " +
			"it was kept). It is added to the position, the scale, the rotation and the keyframes of the clip and " +
			"follows a trim, a split, a speed ramp and a reverse. The motion comes from a video_analysis job of " +
			"analysis stabilize that the service supplies in resolved; the command never starts one, and the same " +
			"motion and options always give the same result. enabled false removes it. A freeze frame has no shake.",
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

	if it.Freeze {
		return Errorf(CodeInvalidState, "Item %s is a freeze frame, which does not shake.", a.ItemID).
			WithHint("Stabilize the clip it was taken from.").WithPath("args.item_id")
	}

	track, rerr := analysisOf(a.Resolved, videoanalysis.AnalysisStabilize)
	if rerr != nil {
		return rerr
	}

	in := c.stabilizeInput(&it, &asset, track)
	in.Smoothness, in.MaxCropPct = smoothness, crop

	plan := videoanalysis.Stabilize(in)
	if len(plan.Samples) > timeline.MaxMotionSamples {
		return Errorf(CodeInvalidState, "Item %s plays %d analysed pictures; a stabilized clip has at most %d.",
			a.ItemID, len(plan.Samples), timeline.MaxMotionSamples).
			WithHint("Split the clip and stabilize each part.").WithPath("args.item_id")
	}

	it.Stabilization = &timeline.Stabilization{
		Smoothness: smoothness, MaxCropPct: crop, Zoom: plan.Zoom,
		StartMS: track.StartMS, First: plan.First, Rate: track.Rate, Motion: timeline.EncodeMotion(plan.Samples),
	}
	c.Doc.Items[a.ItemID] = it

	c.SetEffective("zoom", plan.Zoom)
	c.SetEffective("kept_pct", (plan.Kept*100+512)/1024)
	c.SetEffective("samples", len(plan.Samples))
	c.SetEffective("track_samples", len(track.Camera))

	return nil
}

// stabilizeInput is the range of the asset the clip shows, whatever its speed and its direction, and its place at
// the frame where it is drawn smallest, which needs the most enlargement.
func (c *Context) stabilizeInput(
	it *timeline.Item,
	asset *timeline.Asset,
	track *videoanalysis.Artifact,
) *videoanalysis.StabilizeInput {
	in := &videoanalysis.StabilizeInput{
		Camera: track.Camera, StartMS: track.StartMS, Rate: track.Rate, FromUS: math.MaxInt64,
	}
	pose := c.clipPoseAt(it, asset, 0)

	for r := range it.Duration {
		at := it.ShownAt(asset, c.Doc.Settings.FPS, r)
		in.FromUS, in.ToUS = min(in.FromUS, at), max(in.ToUS, at)

		if p := c.clipPoseAt(it, asset, r); p.K < pose.K {
			pose = p
		}
	}

	in.Layout = videoanalysis.NewLayout(
		pose.K*float64(asset.Width), pose.CropW*pose.K, pose.CropH*pose.K, pose.CX, pose.CY, pose.Rot,
		float64(c.Doc.Settings.Width), float64(c.Doc.Settings.Height),
	)

	return in
}
