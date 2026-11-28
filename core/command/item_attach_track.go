package command

import (
	"math"

	"github.com/AlexGalhardo/stuarty/core/timeline"
	"github.com/AlexGalhardo/stuarty/core/videoanalysis"
)

var attachedProps = []string{"x", "y"}

func init() {
	Register(Define(Spec{
		Name:    "item.attach_track",
		Summary: "Pins an item to a tracked object.",
		Description: "Writes keyframes of x and y so a text, a shape, a caption, a clip or a blur region follows an object that " +
			"moves in source_item_id: the path comes from a video_analysis job of analysis track that the service " +
			"supplies in resolved (the job tracks a box the person drew; the command never starts one). The item " +
			"sits at the object plus offset_x and offset_y project pixels, as the source clip is drawn at each frame, " +
			"and holds the first or last position where it does not overlap the source clip in time. At most 100 " +
			"keyframes a property, the same path and options always give the same ones. enabled false removes " +
			"them. The source clip must play forward at a constant speed; the item must have no keyframes of its " +
			"own on x or y. The tracker follows a position only, not the size or the turn of the object.",
		Example: `{"item_id": "itm_t1t1t1t1t1", "source_item_id": "itm_m1n2p3q4r5", "offset_y": -120}`,
		Errors:  []string{CodeValidation, CodeNotFound, CodeTypeMismatch, CodeInvalidState},
		Scope:   ScopeEdit,
	}, applyItemAttachTrack))
}

type itemAttachTrackArgs struct {
	ItemID       string            `json:"item_id"                  desc:"The item that follows: a clip, text, caption, shape or composition."                    pattern:"^itm_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	SourceItemID string            `json:"source_item_id,omitempty" desc:"The clip that holds the moving object; not needed with enabled false."                  pattern:"^itm_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	OffsetX      *float64          `json:"offset_x,omitempty"       desc:"Project pixels from the object to the centre of the item, -4096 to 4096; default 0."                                                           min:"-4096" max:"4096"`
	OffsetY      *float64          `json:"offset_y,omitempty"       desc:"As offset_x, downwards; default 0."                                                                                                            min:"-4096" max:"4096"`
	Enabled      *bool             `json:"enabled,omitempty"        desc:"false removes the attachment; default true."`
	Track        string            `json:"track,omitempty"          desc:"The track of the job result to follow, when the asset has several; default the newest."`
	Resolved     *ResolvedAnalysis `json:"resolved,omitempty"       desc:"Filled by the service from the track analysis of the asset; never sent by a caller."                                                                                  internal:"true"`
}

func applyItemAttachTrack(c *Context, a *itemAttachTrackArgs) error {
	if err := idForm("args.item_id", timeline.PrefixItem, a.ItemID); err != nil {
		return err
	}

	it, err := c.item(a.ItemID)
	if err != nil {
		return err
	}

	if !isVisual(it.Type) {
		return Errorf(CodeTypeMismatch, "Item %s is an audio item; only a visual item can follow an object.", a.ItemID).
			WithHint("Use a text, a shape, a caption or a clip.").WithPath("args.item_id")
	}

	if a.Enabled != nil && !*a.Enabled {
		if it.TrackAttach != nil {
			withKeyframes(&it, map[string][]timeline.Keyframe{"x": nil, "y": nil})
			it.TrackAttach = nil
			c.Doc.Items[a.ItemID] = it
		}

		c.SetEffective("enabled", false)

		return nil
	}

	for _, o := range []struct {
		path string
		v    *float64
	}{{"args.offset_x", a.OffsetX}, {"args.offset_y", a.OffsetY}} {
		if o.v == nil {
			continue
		}

		if math.IsNaN(*o.v) || math.Abs(*o.v) > 4096 {
			return Errorf(CodeValidation, "%s must be between -4096 and 4096.", o.path).
				WithHint("Use a number of project pixels.").WithPath(o.path)
		}
	}

	if a.SourceItemID == "" {
		return Errorf(CodeValidation, "args.source_item_id is required.").
			WithHint("Name the clip that holds the moving object.").WithPath("args.source_item_id")
	}

	if err := idForm("args.source_item_id", timeline.PrefixItem, a.SourceItemID); err != nil {
		return err
	}

	src, err := c.item(a.SourceItemID)
	if err != nil {
		return err.WithPath("args.source_item_id")
	}

	if src.Type != timeline.ItemClip {
		return Errorf(CodeTypeMismatch, "Item %s is %s item, not a clip.", a.SourceItemID, article(src.Type)).
			WithHint("Name the clip of the video that holds the object.").WithPath("args.source_item_id")
	}

	asset, ok := c.Doc.Assets[src.Asset]
	if !ok || asset.Kind != timeline.AssetVideo || asset.Width < 1 || asset.Height < 1 {
		return Errorf(CodeTypeMismatch, "Item %s is not a clip of a video.", a.SourceItemID).
			WithHint("Only a video can be tracked.").WithPath("args.source_item_id")
	}

	if a.SourceItemID == a.ItemID {
		return Errorf(CodeInvalidState, "Item %s cannot follow itself.", a.ItemID).
			WithHint("Name another clip as source_item_id.").WithPath("args.source_item_id")
	}

	if src.Freeze || src.Reverse || len(src.SpeedCurve) > 0 {
		return Errorf(
			CodeInvalidState,
			"Item %s is a freeze frame, plays backwards or has a speed curve.",
			a.SourceItemID,
		).
			WithHint("The tracked clip must play forward at a constant speed.").
			WithPath("args.source_item_id")
	}

	if it.TrackAttach == nil && hasKeyframes(&it, attachedProps...) {
		return Errorf(CodeInvalidState, "Item %s already has keyframes of x or y.", a.ItemID).
			WithHint("Remove them first with keyframe.clear.").WithPath("args.item_id")
	}

	track, rerr := analysisOf(a.Resolved, videoanalysis.AnalysisTrack)
	if rerr != nil {
		return rerr
	}

	n := it.Duration
	in := &videoanalysis.AttachInput{
		Path: track.Path, AssetMS: make([]int, n), Pose: make([]videoanalysis.Pose, n),
		SrcW: float64(asset.Width), SrcH: float64(asset.Height),
	}

	if a.OffsetX != nil {
		in.OffsetX = *a.OffsetX
	}

	if a.OffsetY != nil {
		in.OffsetY = *a.OffsetY
	}

	for r := range n {
		rs := min(max(it.Start+r-src.Start, 0), src.Duration-1)
		in.AssetMS[r] = c.assetMS(&src, rs)
		in.Pose[r] = c.clipPoseAt(&src, &asset, rs)
	}

	xs, ys := videoanalysis.Attach(in)
	kx, ex := keyframesOf(xs, 0.25)
	ky, ey := keyframesOf(ys, 0.25)

	withKeyframes(&it, map[string][]timeline.Keyframe{"x": kx, "y": ky})
	it.TrackAttach = &timeline.TrackAttach{Source: a.SourceItemID}
	c.Doc.Items[a.ItemID] = it

	c.SetEffective("keyframes", max(len(kx), len(ky)))
	c.SetEffective("max_error", round3(max(ex, ey)))
	c.SetEffective("track_samples", len(track.Path))

	return nil
}
