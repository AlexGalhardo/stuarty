package audio

import (
	"slices"

	"github.com/AlexGalhardo/stuarty/core/command"
)

func init() {
	register(
		command.DefineIn(command.Spec{
			Name:    "clip.add",
			Summary: "Places a slice of a sound file on a track.",
			Description: "asset is the content hash of a ready audio file (or a video, whose audio is used). start is where " +
				"it begins on the time line and source_in where in the file; length defaults to the rest of the file. " +
				"Positions are whole samples of the sound's rate. effective.clip_id and effective.end name the result.",
			Example: `{"track_id": "atk_a1b2c3d4e5", "asset": "sha256:0f1e2d3c4b5a69788796a5b4c3d2e1f00f1e2d3c4b5a69788796a5b4c3d2e1f0", "start": 0}`,
			Errors: []string{
				command.CodeValidation, command.CodeNotFound, command.CodeIDExists, command.CodeLimit,
				command.CodeOverlap, command.CodeOutOfSource, command.CodeInvalidState,
			},
			Scope: command.ScopeEdit,
		}, applyClipAdd),
		command.DefineIn(command.Spec{
			Name:    "clip.move",
			Summary: "Moves a clip on the time line, and to another track if asked.",
			Description: "start is the new position in samples. Clips of one track may overlap only through a crossfade " +
				"(clip.crossfade); a move that overlaps is E_OVERLAP.",
			Example: `{"clip_id": "acl_m1n2p3q4r5", "start": 96000}`,
			Errors: []string{
				command.CodeValidation, command.CodeNotFound, command.CodeOverlap, command.CodeInvalidState,
			},
			Scope: command.ScopeEdit,
		}, applyClipMove),
		command.DefineIn(command.Spec{
			Name:    "clip.trim",
			Summary: "Moves the start or the end edge of a clip.",
			Description: "edge is start or end and to is a sample of the time line. Trimming the start keeps the sound " +
				"under the clip where it was; with ripple the clips after it close the gap. Taking an edge past the file " +
				"is E_OUT_OF_SOURCE.",
			Example: `{"clip_id": "acl_m1n2p3q4r5", "edge": "end", "to": 240000}`,
			Errors: []string{
				command.CodeValidation, command.CodeNotFound, command.CodeOutOfSource, command.CodeOverlap,
				command.CodeInvalidState,
			},
			Scope: command.ScopeEdit,
		}, applyClipTrim),
		command.DefineIn(command.Spec{
			Name:    "clip.slip",
			Summary: "Slides the sound under a clip without moving the clip.",
			Description: "by is a number of samples, positive to play a later part of the file; the result must stay " +
				"inside the file.",
			Example: `{"clip_id": "acl_m1n2p3q4r5", "by": 4800}`,
			Errors: []string{
				command.CodeValidation,
				command.CodeNotFound,
				command.CodeOutOfSource,
				command.CodeInvalidState,
			},
			Scope: command.ScopeEdit,
		}, applyClipSlip),
		command.DefineIn(command.Spec{
			Name:    "clip.split",
			Summary: "Cuts a clip in two at a point.",
			Description: "at is a sample of the time line strictly inside the clip. The two clips play exactly what the " +
				"one played; the first keeps the fade in and the second the fade out. effective.clip_id names the second.",
			Example: `{"clip_id": "acl_m1n2p3q4r5", "at": 120000}`,
			Errors: []string{
				command.CodeValidation, command.CodeNotFound, command.CodeIDExists, command.CodeLimit,
				command.CodeInvalidState,
			},
			Scope: command.ScopeEdit,
		}, applyClipSplit),
		command.DefineIn(command.Spec{
			Name:        "clip.delete",
			Summary:     "Removes a clip.",
			Description: "With ripple the clips after it on the track move earlier by its length. Undo puts it back.",
			Example:     `{"clip_id": "acl_m1n2p3q4r5", "ripple": true}`,
			Errors:      []string{command.CodeValidation, command.CodeNotFound, command.CodeInvalidState},
			Scope:       command.ScopeEdit,
		}, applyClipDelete),
		command.DefineIn(command.Spec{
			Name:    "clip.duplicate",
			Summary: "Copies a clip with a new id.",
			Description: "The copy goes right after the original on the same track, or at start on track_id. " +
				"effective.clip_id names the copy.",
			Example: `{"clip_id": "acl_m1n2p3q4r5"}`,
			Errors: []string{
				command.CodeValidation, command.CodeNotFound, command.CodeIDExists, command.CodeLimit,
				command.CodeOverlap, command.CodeInvalidState,
			},
			Scope: command.ScopeEdit,
		}, applyClipDuplicate),
		command.DefineIn(command.Spec{
			Name:        "clip.set_gain",
			Summary:     "Sets the gain of a clip in dB.",
			Description: "gain_db is -60 to 24, rounded to 0.1; it is applied before the effects of the track.",
			Example:     `{"clip_id": "acl_m1n2p3q4r5", "gain_db": -4.5}`,
			Errors:      []string{command.CodeValidation, command.CodeNotFound, command.CodeInvalidState},
			Scope:       command.ScopeEdit,
		}, applyClipGain),
		command.DefineIn(command.Spec{
			Name:    "clip.set_fade",
			Summary: "Sets the fade in and the fade out of a clip.",
			Description: "Lengths are samples, from 0 (no fade) to the length of the clip; the curve is a raised cosine. " +
				"Give at least one of fade_in and fade_out.",
			Example: `{"clip_id": "acl_m1n2p3q4r5", "fade_in": 480, "fade_out": 4800}`,
			Errors:  []string{command.CodeValidation, command.CodeNotFound, command.CodeInvalidState},
			Scope:   command.ScopeEdit,
		}, applyClipFade),
		command.DefineIn(command.Spec{
			Name:    "clip.crossfade",
			Summary: "Overlaps a clip and the next one on its track with a crossfade.",
			Description: "The next clip moves so that the two overlap by length samples, the clips after it move by the " +
				"same amount, and the fade out of the clip and the fade in of the next are set to length.",
			Example: `{"clip_id": "acl_m1n2p3q4r5", "length": 2400}`,
			Errors: []string{
				command.CodeValidation, command.CodeNotFound, command.CodeInvalidState, command.CodeOverlap,
			},
			Scope: command.ScopeEdit,
		}, applyClipCrossfade),
		command.DefineIn(command.Spec{
			Name:        "clip.reverse",
			Summary:     "Plays a clip backwards, or forwards again.",
			Description: "Without reverse the setting is toggled.",
			Example:     `{"clip_id": "acl_m1n2p3q4r5", "reverse": true}`,
			Errors:      []string{command.CodeValidation, command.CodeNotFound, command.CodeInvalidState},
			Scope:       command.ScopeEdit,
		}, applyClipReverse),
		command.DefineIn(command.Spec{
			Name:    "clip.set_speed",
			Summary: "Changes the speed of a clip, and its pitch with it.",
			Description: "speed is in thousandths, 500 to 2000 (1000 is the speed of the file). The clip keeps the same " +
				"part of the file, so its length on the time line changes.",
			Example: `{"clip_id": "acl_m1n2p3q4r5", "speed": 1250}`,
			Errors: []string{
				command.CodeValidation,
				command.CodeNotFound,
				command.CodeOverlap,
				command.CodeInvalidState,
			},
			Scope: command.ScopeEdit,
		}, applyClipSpeed),
		command.DefineIn(command.Spec{
			Name:    "clip.remove_silences",
			Summary: "Cuts out the silent stretches of a clip.",
			Description: "A stretch quieter than threshold_db (default -45) and longer than min_ms (default 400) loses all " +
				"but keep_ms (default 120) on each side. With ripple (the default) the pieces close up and the clips " +
				"after move earlier. Only a clip at normal speed and not reversed can be cut. effective.removed_samples " +
				"and effective.clips report the result.",
			Example: `{"clip_id": "acl_m1n2p3q4r5", "threshold_db": -45, "min_ms": 400}`,
			Errors: []string{
				command.CodeValidation, command.CodeNotFound, command.CodeInvalidState, command.CodeLimit,
				command.CodeIDExists,
			},
			Scope: command.ScopeEdit,
		}, applyRemoveSilences),
	)
}

// shiftAfter moves the clips of a track that start at or after from by delta samples.
func shiftAfter(t *Track, from, delta int64, except string) {
	for i := range t.Clips {
		if t.Clips[i].ID != except && t.Clips[i].Start >= from {
			t.Clips[i].Start += delta
		}
	}
}

func outOfSource(path, format string, a ...any) *command.Error {
	return command.Errorf(command.CodeOutOfSource, format, a...).WithPath(path).
		WithHint("Keep the clip inside the file: use clip.slip or a shorter length.")
}

type clipAddArgs struct {
	TrackID  string   `json:"track_id"            pattern:"^atk_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Asset    string   `json:"asset"                                                                      max:"128" desc:"The content hash of the file, sha256:..."`
	Start    int      `json:"start"                                                                                desc:"Where the clip begins on the time line, in samples." min:"0"`
	SourceIn *int     `json:"source_in,omitempty"                                                                  desc:"Where in the file it begins, in samples."            min:"0"`
	Length   *int     `json:"length,omitempty"                                                                     desc:"Samples; the rest of the file by default."           min:"1"`
	GainDB   *float64 `json:"gain_db,omitempty"                                                          max:"24"                                                             min:"-60"`
	ID       string   `json:"id,omitempty"        pattern:"^acl_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
}

func applyClipAdd(c *command.Context, d *Document, a *clipAddArgs) error {
	t, err := editableTrack(d, a.TrackID, "args.track_id")
	if err != nil {
		return err
	}

	if t.Kind == TrackBus {
		return command.Errorf(command.CodeInvalidState, "Track %s is a bus and holds no clips.", t.ID).
			WithHint("Add the clip to a voice, music or sfx track.").WithPath("args.track_id")
	}

	if err := limit("clips on the track", len(t.Clips), MaxClipsPerTrack); err != nil {
		return err
	}

	if _, n := Counts(d); n >= MaxClips {
		return limit("clips", n, MaxClips)
	}

	ref, known := d.Assets[a.Asset]

	if !known {
		env := envOf(c)

		var ok bool

		if env.Asset != nil {
			ref, ok = env.Asset(a.Asset)
		}

		if !ok {
			return command.Errorf(command.CodeNotFound, "The file %s is not a ready audio file of the workspace.", a.Asset).
				WithHint("Use the hash of a Sound Asset or of an imported audio or video file.").
				WithDetail("kind", "asset").
				WithPath("args.asset")
		}

		if err := limit("files", len(d.Assets), MaxAssets); err != nil {
			return err
		}
	}

	in := int64(0)
	if a.SourceIn != nil {
		in = int64(*a.SourceIn)
	}

	if in >= ref.Samples {
		return outOfSource(
			"args.source_in",
			"args.source_in %d is not inside the file, which has %d samples.",
			in,
			ref.Samples,
		)
	}

	length := ref.Samples - in
	if a.Length != nil {
		length = int64(*a.Length)
	}

	if in+length > ref.Samples {
		return outOfSource("args.length", "The clip would reach sample %d of a file of %d.", in+length, ref.Samples)
	}

	id, err := newID(c, d, PrefixClip, a.ID)
	if err != nil {
		return err
	}

	if d.Assets == nil {
		d.Assets = map[string]AssetRef{}
	}

	d.Assets[a.Asset] = ref

	clip := Clip{
		ID: id, Asset: a.Asset, Start: int64(a.Start), SourceIn: in, Length: length, Speed: NormalSpeed,
	}
	if a.GainDB != nil {
		clip.GainDB = roundTo(*a.GainDB, 1)
	}

	t.Clips = append(t.Clips, clip)

	c.SetEffective("clip_id", id)
	c.SetEffective("length", length)
	c.SetEffective("end", clip.End())

	return nil
}

type clipMoveArgs struct {
	ClipID  string `json:"clip_id"            pattern:"^acl_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Start   int    `json:"start"                                                                     min:"0"`
	TrackID string `json:"track_id,omitempty" pattern:"^atk_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
}

func applyClipMove(_ *command.Context, d *Document, a *clipMoveArgs) error {
	cl, from, err := clipFor(d, a.ClipID)
	if err != nil {
		return err
	}

	cl.Start = int64(a.Start)

	if a.TrackID == "" || a.TrackID == from.ID {
		return nil
	}

	to, err := editableTrack(d, a.TrackID, "args.track_id")
	if err != nil {
		return err
	}

	if to.Kind == TrackBus {
		return command.Errorf(command.CodeInvalidState, "Track %s is a bus and holds no clips.", to.ID).
			WithHint("Move the clip to a voice, music or sfx track.").WithPath("args.track_id")
	}

	if err := limit("clips on the track", len(to.Clips), MaxClipsPerTrack); err != nil {
		return err
	}

	moved := *cl
	from.Clips = slices.DeleteFunc(from.Clips, func(x Clip) bool { return x.ID == moved.ID })
	to.Clips = append(to.Clips, moved)

	return nil
}

type clipTrimArgs struct {
	ClipID string `json:"clip_id"          pattern:"^acl_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Edge   string `json:"edge"                                                                    enum:"start,end"`
	To     int    `json:"to"                                                                                       min:"0"`
	Ripple bool   `json:"ripple,omitempty"`
}

func applyClipTrim(c *command.Context, d *Document, a *clipTrimArgs) error {
	cl, t, err := clipFor(d, a.ClipID)
	if err != nil {
		return err
	}

	to := int64(a.To)
	oldStart, oldEnd := cl.Start, cl.End()
	speed := int64(cl.Speed)

	switch a.Edge {
	case "end":
		if to <= cl.Start {
			return invalid("args.to", "args.to %d is not after the start of the clip, %d.", to, cl.Start).
				WithHint("Use clip.delete to remove a clip.")
		}

		newLen := to - cl.Start
		delta := newLen - cl.Length // negative when shortening

		if cl.Reverse {
			// The window is played backwards: the end of the timeline is the start of the window.
			cl.SourceIn -= delta * speed / NormalSpeed
			if cl.SourceIn < 0 {
				return outOfSource("args.to", "The clip cannot be extended past the start of the file.")
			}
		}

		cl.Length = newLen
		cl.FadeIn = min(cl.FadeIn, cl.Length)
		cl.FadeOut = min(cl.FadeOut, cl.Length)

		if a.Ripple {
			shiftAfter(t, oldEnd, cl.End()-oldEnd, cl.ID)
		}
	default: // start
		if to >= oldEnd {
			return invalid("args.to", "args.to %d is not before the end of the clip, %d.", to, oldEnd).
				WithHint("Use clip.delete to remove a clip.")
		}

		delta := to - oldStart // positive when shortening from the head
		srcDelta := delta * speed / NormalSpeed

		if !cl.Reverse {
			cl.SourceIn += srcDelta
			if cl.SourceIn < 0 {
				return outOfSource("args.to", "The clip cannot be extended past the start of the file.")
			}
		}

		cl.Length -= delta
		cl.FadeIn = min(cl.FadeIn, cl.Length)
		cl.FadeOut = min(cl.FadeOut, cl.Length)

		if a.Ripple {
			shiftAfter(t, oldEnd, -delta, cl.ID)
		} else {
			cl.Start = to
		}
	}

	c.SetEffective("start", cl.Start)
	c.SetEffective("length", cl.Length)

	return nil
}

type clipSlipArgs struct {
	ClipID string `json:"clip_id" pattern:"^acl_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	By     int    `json:"by"                                                             min:"-691200000" max:"691200000"`
}

func applyClipSlip(c *command.Context, d *Document, a *clipSlipArgs) error {
	cl, _, err := clipFor(d, a.ClipID)
	if err != nil {
		return err
	}

	in := cl.SourceIn + int64(a.By)

	switch {
	case in < 0:
		return outOfSource("args.by", "The clip would begin %d samples before the start of the file.", -in)
	case in+cl.SourceSpan() > d.Assets[cl.Asset].Samples:
		return outOfSource("args.by", "The clip would run %d samples past the end of the file.",
			in+cl.SourceSpan()-d.Assets[cl.Asset].Samples)
	}

	cl.SourceIn = in
	c.SetEffective("source_in", in)

	return nil
}

type clipSplitArgs struct {
	ClipID string `json:"clip_id"      pattern:"^acl_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	At     int    `json:"at"                                                                  min:"1"`
	ID     string `json:"id,omitempty" pattern:"^acl_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
}

func applyClipSplit(c *command.Context, d *Document, a *clipSplitArgs) error {
	cl, t, err := clipFor(d, a.ClipID)
	if err != nil {
		return err
	}

	at := int64(a.At)
	if at <= cl.Start || at >= cl.End() {
		return invalid(
			"args.at",
			"args.at %d is not inside the clip, which runs from %d to %d.",
			at,
			cl.Start,
			cl.End(),
		).
			WithHint("Choose a sample strictly between the start and the end of the clip.")
	}

	if err := limit("clips on the track", len(t.Clips), MaxClipsPerTrack); err != nil {
		return err
	}

	if _, n := Counts(d); n >= MaxClips {
		return limit("clips", n, MaxClips)
	}

	id, err := newID(c, d, PrefixClip, a.ID)
	if err != nil {
		return err
	}

	firstLen := at - cl.Start
	second := *cl
	second.ID = id
	second.Start = at
	second.Length = cl.End() - at
	second.FadeIn = 0

	span := cl.SourceSpan()
	firstSpan := firstLen * int64(cl.Speed) / NormalSpeed

	if cl.Reverse {
		second.SourceIn = cl.SourceIn
		cl.SourceIn += span - firstSpan
	} else {
		second.SourceIn = cl.SourceIn + firstSpan
	}

	cl.Length = firstLen
	cl.FadeOut = 0
	cl.FadeIn = min(cl.FadeIn, cl.Length)
	second.FadeOut = min(second.FadeOut, second.Length)

	t.Clips = append(t.Clips, second)

	c.SetEffective("clip_id", id)

	return nil
}

type clipDeleteArgs struct {
	ClipID string `json:"clip_id"          pattern:"^acl_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Ripple bool   `json:"ripple,omitempty"`
}

func applyClipDelete(_ *command.Context, d *Document, a *clipDeleteArgs) error {
	cl, t, err := clipFor(d, a.ClipID)
	if err != nil {
		return err
	}

	gone := *cl
	t.Clips = slices.DeleteFunc(t.Clips, func(x Clip) bool { return x.ID == gone.ID })

	if a.Ripple {
		shiftAfter(t, gone.End(), -gone.Length, "")
	}

	return nil
}

type clipDuplicateArgs struct {
	ClipID  string `json:"clip_id"            pattern:"^acl_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	TrackID string `json:"track_id,omitempty" pattern:"^atk_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Start   *int   `json:"start,omitempty"                                                           min:"0"`
	ID      string `json:"id,omitempty"       pattern:"^acl_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
}

func applyClipDuplicate(c *command.Context, d *Document, a *clipDuplicateArgs) error {
	cl, from, err := clipFor(d, a.ClipID)
	if err != nil {
		return err
	}

	to := from
	if a.TrackID != "" {
		if to, err = editableTrack(d, a.TrackID, "args.track_id"); err != nil {
			return err
		}
	}

	if to.Kind == TrackBus {
		return command.Errorf(command.CodeInvalidState, "Track %s is a bus and holds no clips.", to.ID).
			WithHint("Use a voice, music or sfx track.").WithPath("args.track_id")
	}

	if err := limit("clips on the track", len(to.Clips), MaxClipsPerTrack); err != nil {
		return err
	}

	if _, n := Counts(d); n >= MaxClips {
		return limit("clips", n, MaxClips)
	}

	id, err := newID(c, d, PrefixClip, a.ID)
	if err != nil {
		return err
	}

	cp := *cl
	cp.ID = id
	cp.Start = cl.End()

	if a.Start != nil {
		cp.Start = int64(*a.Start)
	}

	to.Clips = append(to.Clips, cp)

	c.SetEffective("clip_id", id)

	return nil
}

type clipGainArgs struct {
	ClipID string  `json:"clip_id" pattern:"^acl_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	GainDB float64 `json:"gain_db"                                                        min:"-60" max:"24"`
}

func applyClipGain(c *command.Context, d *Document, a *clipGainArgs) error {
	cl, _, err := clipFor(d, a.ClipID)
	if err != nil {
		return err
	}

	cl.GainDB = roundTo(a.GainDB, 1)
	c.SetEffective("gain_db", cl.GainDB)

	return nil
}

type clipFadeArgs struct {
	ClipID  string `json:"clip_id"            pattern:"^acl_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	FadeIn  *int   `json:"fade_in,omitempty"                                                         min:"0"`
	FadeOut *int   `json:"fade_out,omitempty"                                                        min:"0"`
}

func applyClipFade(c *command.Context, d *Document, a *clipFadeArgs) error {
	cl, _, err := clipFor(d, a.ClipID)
	if err != nil {
		return err
	}

	if err := atLeastOne([]string{"fade_in", "fade_out"}, a.FadeIn != nil, a.FadeOut != nil); err != nil {
		return err
	}

	// A slice, not a map: the error of a batch must be the same on every run (fade_in is reported first).
	for _, f := range []struct {
		path string
		v    *int
	}{{"args.fade_in", a.FadeIn}, {"args.fade_out", a.FadeOut}} {
		if path, v := f.path, f.v; v != nil && int64(*v) > cl.Length {
			return invalid(path, "%s %d is longer than the clip, %d samples.", path, *v, cl.Length).
				WithHint("A fade is at most as long as the clip.")
		}
	}

	if a.FadeIn != nil {
		cl.FadeIn = int64(*a.FadeIn)
	}

	if a.FadeOut != nil {
		cl.FadeOut = int64(*a.FadeOut)
	}

	c.SetEffective("fade_in", cl.FadeIn)
	c.SetEffective("fade_out", cl.FadeOut)

	return nil
}

type clipCrossfadeArgs struct {
	ClipID string `json:"clip_id" pattern:"^acl_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Length int    `json:"length"                                                         min:"1"`
}

func applyClipCrossfade(c *command.Context, d *Document, a *clipCrossfadeArgs) error {
	cl, t, err := clipFor(d, a.ClipID)
	if err != nil {
		return err
	}

	sorted := make([]int, len(t.Clips))
	for i := range sorted {
		sorted[i] = i
	}

	slices.SortStableFunc(sorted, func(x, y int) int {
		if t.Clips[x].Start != t.Clips[y].Start {
			return cmpInt64(t.Clips[x].Start, t.Clips[y].Start)
		}

		return cmpString(t.Clips[x].ID, t.Clips[y].ID)
	})

	pos := slices.IndexFunc(sorted, func(i int) bool { return t.Clips[i].ID == cl.ID })
	if pos == len(sorted)-1 {
		return command.Errorf(command.CodeInvalidState, "Clip %s is the last on its track, so there is nothing to crossfade into.", cl.ID).
			WithHint("Crossfade a clip that has another after it.").
			WithPath("args.clip_id")
	}

	next := &t.Clips[sorted[pos+1]]
	length := int64(a.Length)

	if length > cl.Length || length > next.Length {
		return invalid("args.length", "args.length %d is longer than one of the two clips.", length).
			WithHint("A crossfade is at most as long as the shorter clip.")
	}

	delta := (cl.End() - length) - next.Start
	shiftAfter(t, next.Start, delta, "")
	cl.FadeOut = length
	next.FadeIn = length

	c.SetEffective("next_clip_id", next.ID)
	c.SetEffective("moved_by", delta)

	return nil
}

type clipReverseArgs struct {
	ClipID  string `json:"clip_id"           pattern:"^acl_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Reverse *bool  `json:"reverse,omitempty"`
}

func applyClipReverse(c *command.Context, d *Document, a *clipReverseArgs) error {
	cl, _, err := clipFor(d, a.ClipID)
	if err != nil {
		return err
	}

	if a.Reverse != nil {
		cl.Reverse = *a.Reverse
	} else {
		cl.Reverse = !cl.Reverse
	}

	// The fades keep their sides of the time line: the sound is what turns around.
	c.SetEffective("reverse", cl.Reverse)

	return nil
}

type clipSpeedArgs struct {
	ClipID string `json:"clip_id" pattern:"^acl_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Speed  int    `json:"speed"                                                          min:"500" max:"2000"`
}

func applyClipSpeed(c *command.Context, d *Document, a *clipSpeedArgs) error {
	cl, _, err := clipFor(d, a.ClipID)
	if err != nil {
		return err
	}

	span := cl.SourceSpan()
	cl.Speed = a.Speed
	cl.Length = max(1, (span*NormalSpeed+int64(a.Speed)/2)/int64(a.Speed))
	cl.FadeIn = min(cl.FadeIn, cl.Length)
	cl.FadeOut = min(cl.FadeOut, cl.Length)

	c.SetEffective("length", cl.Length)

	return nil
}

type removeSilencesArgs struct {
	ClipID      string   `json:"clip_id"                pattern:"^acl_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	ThresholdDB *float64 `json:"threshold_db,omitempty"                                                        min:"-90" max:"-10"`
	MinMS       *int     `json:"min_ms,omitempty"                                                              min:"50"  max:"10000"`
	KeepMS      *int     `json:"keep_ms,omitempty"                                                             min:"0"   max:"2000"`
	Ripple      *bool    `json:"ripple,omitempty"`
}

// cutFadeMS is the short fade put on the inside edges of the pieces that remove_silences leaves, so a cut is not
// heard as a click.
const cutFadeMS = 2

type span struct{ from, to int64 }

// silenceOptions are the settings of remove_silences with their defaults.
type silenceOptions struct {
	threshold float64
	minMS     int
	keepMS    int
	ripple    bool
}

func (a *removeSilencesArgs) options() silenceOptions {
	o := silenceOptions{threshold: -45, minMS: 400, keepMS: 120, ripple: true}

	if a.ThresholdDB != nil {
		o.threshold = *a.ThresholdDB
	}

	if a.MinMS != nil {
		o.minMS = *a.MinMS
	}

	if a.KeepMS != nil {
		o.keepMS = *a.KeepMS
	}

	if a.Ripple != nil {
		o.ripple = *a.Ripple
	}

	return o
}

// keptSpans are the parts of [from, to) that stay once each silence has lost all but keep samples on each side.
func keptSpans(silences []Range, from, to, keep int64) []span {
	var kept []span

	pos := from

	for _, s := range silences {
		s.From, s.To = max(s.From, from)+keep, min(s.To, to)-keep
		if s.To-s.From < 1 || s.From < pos {
			continue
		}

		if s.From > pos {
			kept = append(kept, span{pos, s.From})
		}

		pos = s.To
	}

	if pos < to {
		kept = append(kept, span{pos, to})
	}

	return kept
}

func applyRemoveSilences(c *command.Context, d *Document, a *removeSilencesArgs) error {
	cl, t, err := clipFor(d, a.ClipID)
	if err != nil {
		return err
	}

	if cl.Reverse || cl.Speed != NormalSpeed {
		return command.Errorf(command.CodeInvalidState, "Clip %s is reversed or not at normal speed.", cl.ID).
			WithHint("Set the speed to 1000 and play it forwards before cutting the silences.").WithPath("args.clip_id")
	}

	env := envOf(c)
	if env.Silences == nil {
		return command.Errorf(command.CodeInvalidState, "The levels of the file are not available here.").
			WithHint("Issue the command through the service, which reads the file.")
	}

	o := a.options()
	keep := MsToSamples(d.SampleRate, float64(o.keepMS))
	minLen := max(MsToSamples(d.SampleRate, float64(o.minMS)), 2*keep+1)
	from, to := cl.SourceIn, cl.SourceIn+cl.Length
	kept := keptSpans(env.Silences(cl.Asset, from, to, o.threshold, minLen), from, to, keep)

	if len(kept) == 0 || len(kept) == 1 && kept[0].from == from && kept[0].to == to {
		c.SetEffective("removed_samples", int64(0))
		c.SetEffective("clips", []string{cl.ID})

		return nil
	}

	orig := *cl
	t.Clips = slices.DeleteFunc(t.Clips, func(x Clip) bool { return x.ID == orig.ID })

	ids, total, perr := placePieces(c, d, t, orig, kept, o.ripple)
	if perr != nil {
		return perr
	}

	removed := orig.Length - total

	if o.ripple {
		shiftAfter(t, orig.End(), -removed, "")
	}

	if len(t.Clips) > MaxClipsPerTrack {
		return limit("clips on the track", len(t.Clips), MaxClipsPerTrack)
	}

	c.SetEffective("removed_samples", removed)
	c.SetEffective("clips", ids)

	return nil
}

// placePieces puts the kept parts of a clip on its track: the first keeps the id of the clip, the others get new
// ones; the cut edges get a short fade so that a cut is not heard as a click. It returns their ids and the total
// length.
func placePieces(
	c *command.Context,
	d *Document,
	t *Track,
	orig Clip,
	kept []span,
	ripple bool,
) ([]string, int64, error) {
	fade := MsToSamples(d.SampleRate, cutFadeMS)
	at := orig.Start
	ids := make([]string, 0, len(kept))

	var total int64

	for i, k := range kept {
		piece := orig
		piece.SourceIn = k.from
		piece.Length = k.to - k.from
		total += piece.Length

		if ripple {
			piece.Start = at
			at += piece.Length
		} else {
			piece.Start = orig.Start + (k.from - orig.SourceIn)
		}

		piece.FadeIn = min(orig.FadeIn, piece.Length)
		piece.FadeOut = min(orig.FadeOut, piece.Length)

		if i > 0 {
			id, err := newID(c, d, PrefixClip, "")
			if err != nil {
				return nil, 0, err
			}

			piece.ID = id
			piece.FadeIn = min(fade, piece.Length/2)
		}

		if i < len(kept)-1 {
			piece.FadeOut = min(fade, piece.Length/2)
		}

		ids = append(ids, piece.ID)
		t.Clips = append(t.Clips, piece)
	}

	return ids, total, nil
}
