package command

import "github.com/AlexGalhardo/stuarty/core/timeline"

func init() {
	Register(Define(Spec{
		Name:    "item.set_audio_offset",
		Summary: "Makes a J or L cut.",
		Description: "Sets how long before the first picture the clip's own audio starts (lead, a J cut: the next scene is " +
			"heard before it is seen) and how long after the last picture it goes on (tail, an L cut: the sound " +
			"of a scene under the next one). A time of 0s removes it; a value not given is kept. The picture, the " +
			"start, the duration and the transitions do not change; the audio reads the source before source_in " +
			"and after its last played frame, so the clip needs that much source, and lead cannot pass the " +
			"start of the timeline. The clip must have sound and play forward at a constant speed, not a freeze " +
			"frame.",
		Example: `{"item_id": "itm_m1n2p3q4r5", "lead": "0.5s"}`,
		Errors: []string{
			CodeValidation, CodeInvalidTime, CodeNotFound, CodeTypeMismatch, CodeInvalidState, CodeOutOfSource,
		},
		Scope: ScopeEdit,
	}, applyItemSetAudioOffset))
}

type itemAudioOffsetArgs struct {
	ItemID string `json:"item_id"        desc:"A clip of a video asset with audio."                                  pattern:"^itm_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Lead   *Time  `json:"lead,omitempty" desc:"How long before the picture the audio starts (J cut); 0s removes it."`
	Tail   *Time  `json:"tail,omitempty" desc:"How long after the picture the audio ends (L cut); 0s removes it."`
}

func applyItemSetAudioOffset(c *Context, a *itemAudioOffsetArgs) error {
	if err := atLeastOne([]string{"lead", "tail"}, a.Lead != nil, a.Tail != nil); err != nil {
		return err
	}

	lead, tail := -1, -1

	if a.Lead != nil {
		f, err := c.length("args.lead", string(*a.Lead), true)
		if err != nil {
			return err
		}

		lead = f
	}

	if a.Tail != nil {
		f, err := c.length("args.tail", string(*a.Tail), true)
		if err != nil {
			return err
		}

		tail = f
	}

	it, err := c.clipItem(a.ItemID, "an audio offset")
	if err != nil {
		return err
	}

	asset, ok := c.Doc.Assets[it.Asset]
	if !ok || asset.Kind != timeline.AssetVideo || !asset.HasAudio {
		return Errorf(CodeTypeMismatch, "Item %s has no sound: its asset is not a video with audio.", a.ItemID).
			WithHint("Only a clip of a video with audio has an audio to move.").WithPath("args.item_id")
	}

	if it.Freeze || it.Reverse || len(it.SpeedCurve) > 0 {
		return Errorf(CodeInvalidState, "Item %s is a freeze frame, plays backwards or has a speed curve.", a.ItemID).
			WithHint("A J or an L cut needs a clip that plays forward at a constant speed.").WithPath("args.item_id")
	}

	if lead >= 0 {
		it.AudioLead = lead
	}

	if tail >= 0 {
		it.AudioTail = tail
	}

	if it.AudioLead > it.Start {
		return Errorf(
			CodeInvalidState,
			"The audio would start %d frames before the picture, before the start of the timeline.",
			it.AudioLead,
		).
			WithHint("Use a lead of at most \"%df\" (%s), the start of the item.", it.Start, c.seconds(it.Start)).
			WithPath("args.lead")
	}

	if need := timeline.LeadSourceFrames(&it); need > it.SourceIn {
		most := it.SourceIn * it.Speed.Den / it.Speed.Num

		return Errorf(CodeOutOfSource, "The lead reads %d source frames before source_in %d.", need, it.SourceIn).
			WithHint("Use a lead of at most \"%df\" (%s), what the source has before the first picture.", most, c.seconds(most)).
			WithPath("args.lead")
	}

	if total, ok := timeline.AssetDuration(asset, c.Doc.Settings.FPS); ok {
		after := total - it.SourceIn - it.SourceSpan()
		if timeline.TailSourceFrames(&it) > after {
			most := max(after, 0) * it.Speed.Den / it.Speed.Num

			return Errorf(
				CodeOutOfSource,
				"The tail reads %d source frames past the end of asset %s.",
				timeline.TailSourceFrames(&it),
				it.Asset,
			).
				WithHint("Use a tail of at most \"%df\" (%s), what the source has after the last picture.", most, c.seconds(most)).
				WithPath("args.tail")
		}
	}

	c.Doc.Items[a.ItemID] = it

	if a.Lead != nil {
		c.SetEffectiveTime("lead", it.AudioLead, string(*a.Lead))
	}

	if a.Tail != nil {
		c.SetEffectiveTime("tail", it.AudioTail, string(*a.Tail))
	}

	return nil
}
