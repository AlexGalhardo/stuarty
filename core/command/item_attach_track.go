package command

import (
	"math"
	"strings"

	"github.com/AlexGalhardo/stuarty/core/timeline"
	"github.com/AlexGalhardo/stuarty/core/videoanalysis"
)

func init() {
	Register(Define(Spec{
		Name:    "item.attach_track",
		Summary: "Pins an item to a tracked object.",
		Description: "Makes a text, a shape, a caption of position custom, a clip or a blur region follow an object that moves in " +
			"source_item_id: the path comes from a video_analysis job of analysis track that the service supplies in " +
			"resolved (the job tracks a box the person drew; the command never starts one). The item sits at the " +
			"object plus offset_x and offset_y project pixels, as the source clip is drawn at each frame (its " +
			"keyframes, crop, flip, speed and stabilization included), and holds the first or last position where it " +
			"does not overlap the source clip in time; follow_scale true also makes it grow and shrink with the " +
			"object, from its size at its first frame. The path is written as keyframes of x and y (and scale); a " +
			"blur region, the masked copy of the source clip that clip.blur_region makes, keeps its picture in place " +
			"and gets keyframes of its mask instead. At most 100 keyframes a property; the same path and options " +
			"always give the same ones. enabled false removes them. The item must have no keyframes of its own " +
			"on those properties.",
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
	FollowScale  *bool             `json:"follow_scale,omitempty"   desc:"true also follows the size of the object; default false."`
	Enabled      *bool             `json:"enabled,omitempty"        desc:"false removes the attachment; default true."`
	Track        string            `json:"track,omitempty"          desc:"The track of the job result to follow, when the asset has several; default the newest."`
	Resolved     *ResolvedAnalysis `json:"resolved,omitempty"       desc:"Filled by the service from the track analysis of the asset; never sent by a caller."                                                                                  internal:"true"`
}

// attachedProps are the properties an attachment writes.
func attachedProps(t *timeline.TrackAttach) []string {
	switch {
	case t.Mask && t.FollowScale:
		return []string{"mask_x", "mask_y", "mask_width", "mask_height"}
	case t.Mask:
		return []string{"mask_x", "mask_y"}
	case t.FollowScale:
		return []string{"x", "y", "scale"}
	}

	return []string{"x", "y"}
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

	if old := it.TrackAttach; old != nil { // the keyframes of an earlier attachment go, whatever comes next
		drop := map[string][]timeline.Keyframe{}
		for _, p := range attachedProps(old) {
			drop[p] = nil
		}

		withKeyframes(&it, drop)
		it.TrackAttach = nil
	}

	if a.Enabled != nil && !*a.Enabled {
		c.Doc.Items[a.ItemID] = it
		c.SetEffective("enabled", false)

		return nil
	}

	for _, o := range []struct {
		path string
		v    *float64
	}{{"args.offset_x", a.OffsetX}, {"args.offset_y", a.OffsetY}} {
		if o.v != nil && (math.IsNaN(*o.v) || math.Abs(*o.v) > 4096) {
			return Errorf(CodeValidation, "%s must be between -4096 and 4096.", o.path).
				WithHint("Use a number of project pixels.").WithPath(o.path)
		}
	}

	src, asset, err := c.trackedClip(a)
	if err != nil {
		return err
	}

	if position := c.captionPosition(&it); position != "custom" {
		return Errorf(
			CodeInvalidState,
			"Caption %s is placed by its style position, %s, not by x and y.",
			it.ID,
			position,
		).
			WithHint("Set position custom first, with caption.set_style or track.set_caption_style.").
			WithPath("args.item_id")
	}

	mark := &timeline.TrackAttach{
		Source: a.SourceItemID,
		// The blurred, masked copy that clip.blur_region makes: moving it would move its picture off the source.
		Mask:        it.Type == timeline.ItemClip && it.Mask != nil && it.Blur > 0 && it.Asset == src.Asset,
		FollowScale: a.FollowScale != nil && *a.FollowScale,
	}

	if props := attachedProps(mark); hasKeyframes(&it, props...) {
		return Errorf(CodeInvalidState, "Item %s already has keyframes of its own on one of %s.",
			a.ItemID, strings.Join(props, ", ")).
			WithHint("Remove them first with keyframe.clear.").WithPath("args.item_id")
	}

	track, rerr := analysisOf(a.Resolved, videoanalysis.AnalysisTrack)
	if rerr != nil {
		return rerr
	}

	set, worst := c.attachKeyframes(&it, &src, &asset, mark, a, track)

	most := 0
	for _, kfs := range set {
		most = max(most, len(kfs))
	}

	withKeyframes(&it, set)
	it.TrackAttach = mark
	c.Doc.Items[a.ItemID] = it

	c.SetEffective("keyframes", most)
	c.SetEffective("max_error", round3(worst))
	c.SetEffective("track_samples", len(track.Path))

	return nil
}

// trackedClip is the clip of a video whose object the item follows.
func (c *Context) trackedClip(a *itemAttachTrackArgs) (src timeline.Item, asset timeline.Asset, err *Error) {
	if a.SourceItemID == "" {
		return src, asset, Errorf(CodeValidation, "args.source_item_id is required.").
			WithHint("Name the clip that holds the moving object.").WithPath("args.source_item_id")
	}

	if e := idForm("args.source_item_id", timeline.PrefixItem, a.SourceItemID); e != nil {
		return src, asset, e
	}

	if src, err = c.item(a.SourceItemID); err != nil {
		return src, asset, err.WithPath("args.source_item_id")
	}

	if src.Type != timeline.ItemClip {
		return src, asset, Errorf(
			CodeTypeMismatch,
			"Item %s is %s item, not a clip.",
			a.SourceItemID,
			article(src.Type),
		).
			WithHint("Name the clip of the video that holds the object.").
			WithPath("args.source_item_id")
	}

	asset, ok := c.Doc.Assets[src.Asset]
	if !ok || asset.Kind != timeline.AssetVideo || asset.Width < 1 || asset.Height < 1 {
		return src, asset, Errorf(CodeTypeMismatch, "Item %s is not a clip of a video.", a.SourceItemID).
			WithHint("Only a video can be tracked.").WithPath("args.source_item_id")
	}

	if a.SourceItemID == a.ItemID {
		return src, asset, Errorf(CodeInvalidState, "Item %s cannot follow itself.", a.ItemID).
			WithHint("Name another clip as source_item_id.").WithPath("args.source_item_id")
	}

	return src, asset, nil
}

// captionPosition is where the style of a caption puts it, the last position set by the track and the item; any
// other item is at its x and y, "custom".
func (c *Context) captionPosition(it *timeline.Item) string {
	if it.Type != timeline.ItemCaption {
		return "custom"
	}

	position := "bottom"

	for _, st := range []*timeline.CaptionStyle{c.Doc.Tracks[it.Track].CaptionStyle, it.Style} {
		if st != nil && st.Position != nil {
			position = *st.Position
		}
	}

	return position
}

// attachKeyframes are the keyframes that make the item follow the path, and the largest error of x and y (or of
// the sides of the region, for a mask) in project pixels.
func (c *Context) attachKeyframes(
	it, src *timeline.Item,
	asset *timeline.Asset,
	mark *timeline.TrackAttach,
	a *itemAttachTrackArgs,
	track *videoanalysis.Artifact,
) (set map[string][]timeline.Keyframe, worst float64) {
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

	pose := c.poses(src, asset)

	for r := range n {
		rs := min(max(it.Start+r-src.Start, 0), src.Duration-1)
		in.AssetMS[r] = int(src.ShownAt(asset, c.Doc.Settings.FPS, rs) / 1000)
		in.Pose[r] = pose(rs)
	}

	xs, ys, size := videoanalysis.Attach(in)
	set = map[string][]timeline.Keyframe{}

	// put simplifies one value per frame within tol; px is the project pixels of one unit of it.
	put := func(prop string, values []float64, tol, px float64) {
		kfs, e := keyframesOf(values, tol)
		set[prop] = kfs
		worst = max(worst, e*px)
	}

	if !mark.Mask {
		put("x", xs, 0.25, 1)
		put("y", ys, 0.25, 1)

		if mark.FollowScale {
			for i := range size {
				size[i] = min(max(it.Scale*size[i], timeline.MinScale), timeline.MaxScale)
			}

			put("scale", size, 0.002, 0)
		}

		return set, worst
	}

	// A region: its middle follows the object inside the picture of the item, and it stays inside that picture.
	own := c.poses(it, asset)
	first := own(0)
	w, h := make([]float64, n), make([]float64, n)

	for r := range n {
		p := own(r)
		fx, fy := p.Fraction(xs[r], ys[r])
		w[r], h[r] = it.Mask.Width, it.Mask.Height

		if mark.FollowScale { // the sides are fractions of a picture whose own size may change
			f := size[r] * first.K / p.K
			w[r], h[r] = min(max(w[r]*f, 0.001), 1), min(max(h[r]*f, 0.001), 1)
		}

		xs[r], ys[r] = min(max(fx-w[r]/2, 0), 1-w[r]), min(max(fy-h[r]/2, 0), 1-h[r])
	}

	pxW, pxH := first.CropW*first.K, first.CropH*first.K

	put("mask_x", xs, 0.001, pxW)
	put("mask_y", ys, 0.001, pxH)

	if mark.FollowScale {
		put("mask_width", w, 0.001, pxW)
		put("mask_height", h, 0.001, pxH)
	}

	return set, worst
}
