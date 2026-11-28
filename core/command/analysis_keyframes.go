package command

import (
	"slices"

	"github.com/AlexGalhardo/stuarty/core/timeline"
	"github.com/AlexGalhardo/stuarty/core/videoanalysis"
)

// The keyframes that the commands of an analysis write (SDD-004 §3.19) stay under what a property may hold.
const analysisKeyframeBudget = 96

// valueAt is the value of an animated property of an item at frame r, keyframes in any order.
func valueAt(it *timeline.Item, prop string, static float64, r int) float64 {
	kfs := it.Keyframes[prop]
	if len(kfs) == 0 {
		return static
	}

	if !slices.IsSortedFunc(kfs, func(a, b timeline.Keyframe) int { return a.T - b.T }) {
		kfs = slices.Clone(kfs)
		slices.SortStableFunc(kfs, func(a, b timeline.Keyframe) int { return a.T - b.T })
	}

	return timeline.ValueAtProp(prop, kfs, r, static)
}

// clipPoseAt is how a clip is drawn at its frame r (SDD-004 §3.4): where its picture sits in the project, how many
// project pixels one pixel of the source takes, and the crop in source pixels.
func (c *Context) clipPoseAt(it *timeline.Item, asset *timeline.Asset, r int) videoanalysis.Pose {
	st := c.Doc.Settings
	fw, fh := float64(st.Width), float64(st.Height)
	sw, sh := float64(asset.Width), float64(asset.Height)
	side := func(prop string) float64 {
		return min(max(valueAt(it, prop, it.CropValue(prop), r), 0), 0.999)
	}

	left, top, right, bottom := side("crop_left"), side("crop_top"), side("crop_right"), side("crop_bottom")
	right, bottom = min(right, 0.999-left), min(bottom, 0.999-top)
	cw, ch := sw*(1-left-right), sh*(1-top-bottom)

	b := 1.0

	switch it.Fit {
	case "cover":
		b = max(fw/cw, fh/ch)
	case "contain":
		b = min(fw/cw, fh/ch)
	}

	x, y := fw/2, fh/2
	if it.X != nil {
		x = *it.X
	}

	if it.Y != nil {
		y = *it.Y
	}

	return videoanalysis.Pose{
		CX: valueAt(it, "x", x, r), CY: valueAt(it, "y", y, r),
		K:     b * valueAt(it, "scale", it.Scale, r),
		Rot:   valueAt(it, "rotation", it.Rotation, r),
		CropX: sw * left, CropY: sh * top, CropW: cw, CropH: ch,
		FlipX: it.FlipX, FlipY: it.FlipY,
	}
}

// poses is the pose of a clip at its frame r with its stabilization, as the plan draws it. The motion is decoded
// once, so a command that asks for every frame stays linear.
func (c *Context) poses(it *timeline.Item, asset *timeline.Asset) func(r int) videoanalysis.Pose {
	s := it.Stabilization
	if s == nil {
		return func(r int) videoanalysis.Pose { return c.clipPoseAt(it, asset, r) }
	}

	motion, err := timeline.DecodeMotion(s.Motion)
	if err != nil {
		motion = nil // the document is validated; a motion that cannot be read steadies nothing, as in the plan
	}

	return func(r int) videoanalysis.Pose {
		p := c.clipPoseAt(it, asset, r)
		dx, dy, turn := s.Steady(motion, it.ShownAt(asset, c.Doc.Settings.FPS, r), timeline.Picture{
			Px:   p.K * float64(asset.Width),
			OffX: (p.CropX + p.CropW/2 - float64(asset.Width)/2) * p.K,
			OffY: (p.CropY + p.CropH/2 - float64(asset.Height)/2) * p.K,
			Rot:  p.Rot, FlipX: it.FlipX, FlipY: it.FlipY,
		})
		p.CX, p.CY, p.Rot, p.K = p.CX+dx, p.CY+dy, p.Rot+turn, p.K*s.Zoom

		return p
	}
}

// keyframesOf turns one value per frame into the fewest keyframes that stay within a tolerance, never more than
// analysisKeyframeBudget, and reports the largest error of the straight lines between them.
func keyframesOf(values []float64, tol float64) ([]timeline.Keyframe, float64) {
	for i, v := range values {
		values[i] = round3(v)
	}

	keep, maxErr := videoanalysis.Simplify(values, tol, analysisKeyframeBudget)
	out := make([]timeline.Keyframe, len(keep))

	for i, f := range keep {
		out[i] = timeline.NewKeyframe(f, values[f])
	}

	return out, maxErr
}

// hasKeyframes reports whether the item animates any of the properties.
func hasKeyframes(it *timeline.Item, props ...string) bool {
	return slices.ContainsFunc(props, func(p string) bool { return len(it.Keyframes[p]) > 0 })
}

// withKeyframes replaces the keyframes of the given properties of the item; an empty list removes the property.
func withKeyframes(it *timeline.Item, set map[string][]timeline.Keyframe) {
	ks := cloneKeyframes(it.Keyframes)
	for p, kfs := range set {
		if len(kfs) == 0 {
			delete(ks, p)
		} else {
			ks[p] = kfs
		}
	}

	it.Keyframes = ks
	if len(ks) == 0 {
		it.Keyframes = nil
	}
}

// analysisOf validates the analysis the service put in resolved and checks that it is the one a command needs.
func analysisOf(r *ResolvedAnalysis, want string) (*videoanalysis.Artifact, *Error) {
	if r == nil {
		return nil, Errorf(
			CodeValidation,
			"args.resolved is missing: the %s analysis of the asset is not known.",
			want,
		).
			WithHint("The service fills it from the video_analysis job of the asset; run job_start with kind "+
				"video_analysis and analysis %s first, covering the source range of the clip, then retry.", want).
			WithDetail("reason", "analysis_missing").
			WithPath("args.resolved")
	}

	t := &r.Track
	if err := t.Validate(); err != nil {
		return nil, Errorf(CodeValidation, "args.resolved.track is not valid: %s.", err.Error()).
			WithHint("Run the video_analysis job of the asset again; the stored analysis cannot be read.").
			WithPath("args.resolved")
	}

	if t.Analysis != want {
		return nil, Errorf(CodeValidation, "args.resolved.track is a %s analysis, not %s.", t.Analysis, want).
			WithHint("Run job_start with kind video_analysis and analysis %s.", want).WithPath("args.resolved")
	}

	return t, nil
}
