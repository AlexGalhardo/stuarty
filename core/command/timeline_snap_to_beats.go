package command

import (
	"slices"

	"github.com/AlexGalhardo/stuarty/core/timeline"
)

func init() {
	Register(Define(Spec{
		Name:    "timeline.snap_to_beats",
		Summary: "Cuts clips to the music beats.",
		Description: "Cuts to the beat in one step: reference_id is a music item that has beat markers (audio.mark_beats writes " +
			"them), item_ids are the clips in the order they play, and every is how many beats each clip lasts (1, 2 or " +
			"4). The first clip starts on the first marker, each clip ends where the next one starts, and a clip longer " +
			"than its slot is shortened from the end; one that is shorter keeps its length and leaves a gap, listed in " +
			"effective.gaps. Clips past the last beat are not moved (effective.placed counts the others). transition " +
			"({kind, duration}) is put on the start of every clip but the first. The clips keep their tracks; none may be " +
			"linked, reversed, a freeze frame or have a speed curve, and none may overlap another item afterwards.",
		Example: `{"reference_id": "itm_a1a1a1a1a1", "item_ids": ["itm_c1c1c1c1c1", "itm_c2c2c2c2c2"], "every": 2}`,
		Errors: []string{
			CodeValidation, CodeInvalidTime, CodeNotFound, CodeTypeMismatch, CodeInvalidState, CodeOverlap,
		},
		Scope: ScopeEdit,
	}, applyTimelineSnapToBeats))
}

type snapTransitionArgs struct {
	Kind     string `json:"kind"               desc:"A transition kind of item.set_transition."                           enum:"fade,slide_left,slide_right,slide_up,slide_down,zoom,whip,dip,wipe,spin,shrink,grow,whip_pan,zoom_in,zoom_out,slide_push,glitch,light_leak"`
	Duration *Time  `json:"duration,omitempty" desc:"Length of the transition; default 0.25s, shortened to fit the clip."`
}

type timelineSnapToBeatsArgs struct {
	ReferenceID string              `json:"reference_id"         desc:"The music item whose markers are the beats."             pattern:"^itm_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	ItemIDs     []string            `json:"item_ids"             desc:"The clips, in the order they play."                      pattern:"^itm_[0123456789abcdefghjkmnpqrstvwxyz]{10}$" minitems:"1" maxitems:"100"`
	Every       *int                `json:"every,omitempty"      desc:"Beats per clip: 1, 2 or 4; default 1."                                                                                                      min:"1" max:"4"`
	Transition  *snapTransitionArgs `json:"transition,omitempty" desc:"A transition for the start of every clip but the first."`
}

func applyTimelineSnapToBeats(c *Context, a *timelineSnapToBeatsArgs) error {
	every, err := snapOptions(a)
	if err != nil {
		return err
	}

	transition, tlen, terr := c.snapTransition(a.Transition)
	if terr != nil {
		return terr
	}

	cuts, err := c.beatCuts(a.ReferenceID, every)
	if err != nil {
		return err
	}

	items, err := c.snapClips(a.ItemIDs)
	if err != nil {
		return err
	}

	placed := min(len(items), len(cuts)-1)
	gaps := make([]map[string]any, 0)

	for i := range placed {
		start, slot := cuts[i], cuts[i+1]-cuts[i]

		n, nerr := c.snapped(&items[i], start, slot)
		if nerr != nil {
			return nerr
		}

		if transition != "" && i > 0 {
			n.TransitionIn = snapTransitionIn(&n, transition, tlen)
		}

		if n.Duration < slot {
			gaps = append(
				gaps,
				map[string]any{"item_id": n.ID, "start": start + n.Duration, "frames": slot - n.Duration},
			)
		}

		c.Doc.Items[n.ID] = n
	}

	for i := range placed {
		n := c.Doc.Items[items[i].ID]
		if oerr := c.checkOverlap(n.ID, n.Track, n.Start, n.Duration); oerr != nil {
			return oerr.WithPath("args.item_ids")
		}
	}

	c.SetEffective("every", every)
	c.SetEffective("cuts", cuts)
	c.SetEffective("placed", placed)
	c.SetEffective("gaps", gaps)

	return nil
}

// snapOptions checks every and the list of clips and returns every.
func snapOptions(a *timelineSnapToBeatsArgs) (int, *Error) {
	every := 1
	if a.Every != nil {
		every = *a.Every
	}

	if every != 1 && every != 2 && every != 4 {
		return 0, Errorf(CodeValidation, "args.every is %d; it must be 1, 2 or 4.", every).
			WithHint("Use 1 for a cut on every beat, 2 or 4 for a slower montage.").WithPath("args.every")
	}

	if len(a.ItemIDs) < 1 || len(a.ItemIDs) > 100 {
		return 0, Errorf(CodeValidation, "args.item_ids has %d items; it must have 1 to 100.", len(a.ItemIDs)).
			WithHint("List the clips of the montage in the order they play.").WithPath("args.item_ids")
	}

	for i, id := range a.ItemIDs {
		if err := idForm("args.item_ids", timeline.PrefixItem, id); err != nil {
			return 0, err
		}

		if slices.Index(a.ItemIDs, id) != i {
			return 0, Errorf(CodeValidation, "args.item_ids lists %s twice.", id).
				WithHint("A clip is placed once.").WithPath("args.item_ids")
		}
	}

	return every, nil
}

// beatCuts is the frames of the timeline at which the clips start: every every-th marker of the music item.
func (c *Context) beatCuts(referenceID string, every int) ([]int, *Error) {
	ref, err := c.item(referenceID)
	if err != nil {
		return nil, err.WithPath("args.reference_id")
	}

	if ref.Type != timeline.ItemAudio {
		return nil, Errorf(CodeTypeMismatch, "Item %s is %s item, not music.", referenceID, article(ref.Type)).
			WithHint("Name the audio item that audio.mark_beats marked.").WithPath("args.reference_id")
	}

	if len(ref.Markers) < 2 {
		return nil, Errorf(CodeInvalidState, "Item %s has %d markers; a montage needs at least 2 beats.",
			referenceID, len(ref.Markers)).
			WithHint("Run audio.mark_beats on the music first.").WithPath("args.reference_id")
	}

	var cuts []int

	for i := 0; i < len(ref.Markers); i += every {
		cuts = append(cuts, ref.Start+ref.Markers[i].Frame)
	}

	if len(cuts) < 2 {
		return nil, Errorf(
			CodeInvalidState,
			"Item %s has too few markers for a cut every %d beats.",
			referenceID,
			every,
		).
			WithHint("Use a smaller every, or mark more beats.").
			WithPath("args.every")
	}

	return cuts, nil
}

// snapClips loads the clips of the montage and checks that each can be moved on its own.
func (c *Context) snapClips(ids []string) ([]timeline.Item, *Error) {
	items := make([]timeline.Item, len(ids))

	for i, id := range ids {
		it, err := c.item(id)
		if err != nil {
			return nil, err.WithPath("args.item_ids")
		}

		switch {
		case it.Type != timeline.ItemClip:
			return nil, Errorf(CodeTypeMismatch, "Item %s is %s item, not a clip.", id, article(it.Type)).
				WithHint("Only clips are laid on the beats.").WithPath("args.item_ids")
		case it.Link != "":
			return nil, Errorf(CodeInvalidState, "Item %s is linked to other items.", id).
				WithHint("Unlink it with item.unlink first: the montage moves each clip on its own.").
				WithPath("args.item_ids")
		case it.Freeze || it.Reverse || len(it.SpeedCurve) > 0:
			return nil, Errorf(
				CodeInvalidState,
				"Item %s is a freeze frame, plays backwards or has a speed curve.",
				id,
			).
				WithHint("The montage needs clips that play forward at a constant speed.").
				WithPath("args.item_ids")
		}

		items[i] = it
	}

	return items, nil
}

// snapped is the clip moved to start and shortened from its end to fit the slot (never lengthened).
func (c *Context) snapped(it *timeline.Item, start, slot int) (timeline.Item, *Error) {
	moved := *it
	moved.Start = start
	n := timeline.CloneItem(moved)

	if want := min(slot, moved.Duration); want < moved.Duration {
		if err := c.trimEnd(&moved, &n, start+want); err != nil {
			return n, err.WithPath("args.item_ids")
		}
	}

	fitFix(&n)

	return n, nil
}

// snapTransitionIn is the transition on the start of a clip of the montage, shortened to fit the clip.
func snapTransitionIn(n *timeline.Item, kind string, length int) *timeline.Transition {
	length = min(length, n.Duration)
	if n.TransitionOut != nil {
		length = min(length, n.Duration-n.TransitionOut.Duration)
	}

	if length < 1 {
		return n.TransitionIn
	}

	return &timeline.Transition{Kind: kind, Duration: length}
}

// snapTransition checks the transition argument and returns its kind and length in frames, or "" and 0.
func (c *Context) snapTransition(t *snapTransitionArgs) (string, int, *Error) {
	if t == nil {
		return "", 0, nil
	}

	if !slices.Contains(transitionKinds, t.Kind) {
		return "", 0, Errorf(CodeValidation, "args.transition.kind %q is not a transition kind.", t.Kind).
			WithHint("Use a kind of item.set_transition.").WithPath("args.transition.kind")
	}

	requested := "0.25s"
	if t.Duration != nil {
		requested = string(*t.Duration)
	}

	length, err := c.length("args.transition.duration", requested, false)
	if err != nil {
		return "", 0, err
	}

	return t.Kind, length, nil
}
