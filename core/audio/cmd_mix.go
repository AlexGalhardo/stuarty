package audio

import (
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/AlexGalhardo/stuarty/core/command"
)

func init() {
	register(
		command.DefineIn(command.Spec{
			Name:    "envelope.set_point",
			Summary: "Sets a point of the volume or pan envelope of a track.",
			Description: "lane is volume (dB, -60 to 24) or pan (-100 to 100); at is a sample of the time line. A point " +
				"already at that sample is replaced. Between points the value changes in a straight line; a lane with " +
				"no point uses the constant gain_db or pan of the track.",
			Example: `{"track_id": "atk_a1b2c3d4e5", "lane": "volume", "at": 96000, "value": -12}`,
			Errors: []string{
				command.CodeValidation,
				command.CodeNotFound,
				command.CodeLimit,
				command.CodeInvalidState,
			},
			Scope: command.ScopeEdit,
		}, applyPointSet),
		command.DefineIn(command.Spec{
			Name:        "envelope.remove_point",
			Summary:     "Removes the point of an envelope at a sample.",
			Description: "The point must exist; use envelope.set_point to change it.",
			Example:     `{"track_id": "atk_a1b2c3d4e5", "lane": "volume", "at": 96000}`,
			Errors:      []string{command.CodeValidation, command.CodeNotFound, command.CodeInvalidState},
			Scope:       command.ScopeEdit,
		}, applyPointRemove),
		command.DefineIn(command.Spec{
			Name:    "fx.add",
			Summary: "Adds an effect to a track or to the master.",
			Description: "target is a track id or master; kind is eq, compressor, deesser, gate, noise_reduction, limiter, " +
				"reverb or delay; params holds the values that differ from the defaults (command_help lists them). " +
				"index is the final position in the chain, absent means last. effective.fx_id names it.",
			Example: `{"target": "atk_a1b2c3d4e5", "kind": "compressor", "params": {"threshold_db": -20, "ratio": 3}}`,
			Errors: []string{
				command.CodeValidation, command.CodeNotFound, command.CodeIDExists, command.CodeLimit,
				command.CodeInvalidState,
			},
			Scope: command.ScopeEdit,
		}, applyFxAdd),
		command.DefineIn(command.Spec{
			Name:    "fx.set",
			Summary: "Changes the parameters of an effect, or switches it on or off.",
			Description: "params is merged into the stored ones; a value equal to the default is stored as the default. " +
				"enabled false bypasses the effect and keeps its settings.",
			Example: `{"fx_id": "afx_f6g7h8j9k0", "params": {"ratio": 4}}`,
			Errors:  []string{command.CodeValidation, command.CodeNotFound, command.CodeInvalidState},
			Scope:   command.ScopeEdit,
		}, applyFxSet),
		command.DefineIn(command.Spec{
			Name:        "fx.move",
			Summary:     "Changes the position of an effect in its chain.",
			Description: "index is the final position, 0 is the first to process the sound.",
			Example:     `{"fx_id": "afx_f6g7h8j9k0", "index": 0}`,
			Errors:      []string{command.CodeValidation, command.CodeNotFound, command.CodeInvalidState},
			Scope:       command.ScopeEdit,
		}, applyFxMove),
		command.DefineIn(command.Spec{
			Name:        "fx.remove",
			Summary:     "Removes an effect.",
			Description: "Undo puts it back with its settings.",
			Example:     `{"fx_id": "afx_f6g7h8j9k0"}`,
			Errors:      []string{command.CodeNotFound, command.CodeInvalidState},
			Scope:       command.ScopeEdit,
		}, applyFxRemove),
		command.DefineIn(command.Spec{
			Name:    "fx.apply_preset",
			Summary: "Replaces the effect chain of a track or of the master by a preset.",
			Description: "preset is voice, voice_with_music, podcast, clean_noisy_room, studio, broadcast, room_rescue, " +
				"warm_room or smooth_deesser. effective.fx_ids lists the effects made.",
			Example: `{"target": "atk_a1b2c3d4e5", "preset": "studio"}`,
			Errors: []string{
				command.CodeValidation, command.CodeNotFound, command.CodeLimit, command.CodeInvalidState,
			},
			Scope: command.ScopeEdit,
		}, applyFxPreset),
		command.DefineIn(command.Spec{
			Name:    "master.set_target_lufs",
			Summary: "Sets the loudness the mix is rendered to, and its true-peak ceiling.",
			Description: "target_lufs is -70 to 0; clear removes the target. ceiling_dbtp is -12 to 0 (default -1). " +
				"gain_db trims the master. The render measures the mix and applies the gain that reaches the target.",
			Example: `{"target_lufs": -16, "ceiling_dbtp": -1}`,
			Errors:  []string{command.CodeValidation},
			Scope:   command.ScopeEdit,
		}, applyMasterTarget),
		command.DefineIn(command.Spec{
			Name:    "loudness.normalize",
			Summary: "Normalises the mix to a loudness target or a platform preset.",
			Description: "Give target_lufs, or preset: youtube (-14), podcast_stereo (-16), podcast_mono (-19) or " +
				"broadcast (-23). It sets the target of the master and makes sure its ceiling is at most -1 dBTP; " +
				"the export measures the mix and applies the gain.",
			Example: `{"preset": "podcast_stereo"}`,
			Errors:  []string{command.CodeValidation},
			Scope:   command.ScopeEdit,
		}, applyNormalize),
		command.DefineIn(command.Spec{
			Name:    "marker.add",
			Summary: "Adds a marker, optionally a chapter, at a sample.",
			Description: "A chapter marker is written to the chapters of an exported MP3, M4A, FLAC or Opus file. " +
				"effective.marker_id names it.",
			Example: `{"at": 0, "name": "Intro", "chapter": true}`,
			Errors:  []string{command.CodeValidation, command.CodeIDExists, command.CodeLimit},
			Scope:   command.ScopeEdit,
		}, applyMarkerAdd),
		command.DefineIn(command.Spec{
			Name:        "marker.set",
			Summary:     "Moves or renames a marker, or makes it a chapter.",
			Description: "Give at least one of at, name and chapter.",
			Example:     `{"marker_id": "amk_s1t2v3w4x5", "name": "Introduction"}`,
			Errors:      []string{command.CodeValidation, command.CodeNotFound},
			Scope:       command.ScopeEdit,
		}, applyMarkerSet),
		command.DefineIn(command.Spec{
			Name:        "marker.remove",
			Summary:     "Removes a marker.",
			Description: "Undo puts it back.",
			Example:     `{"marker_id": "amk_s1t2v3w4x5"}`,
			Errors:      []string{command.CodeNotFound},
			Scope:       command.ScopeEdit,
		}, applyMarkerRemove),
	)
}

type pointSetArgs struct {
	TrackID string  `json:"track_id" pattern:"^atk_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Lane    string  `json:"lane"                                                            enum:"volume,pan"`
	At      int     `json:"at"                                                                                min:"0"`
	Value   float64 `json:"value"                                                                             min:"-100" max:"100"`
}

func lane(t *Track, name string) (*[]Point, float64, float64) {
	if name == LanePan {
		return &t.PanEnv, -100, 100
	}

	return &t.Volume, MinGainDB, MaxGainDB
}

func applyPointSet(c *command.Context, d *Document, a *pointSetArgs) error {
	t, err := editableTrack(d, a.TrackID, "args.track_id")
	if err != nil {
		return err
	}

	pts, lo, hi := lane(t, a.Lane)
	if math.IsNaN(a.Value) || a.Value < lo || a.Value > hi {
		return invalid(
			"args.value",
			"args.value %v is out of range for the %s lane: %v to %v.",
			a.Value,
			a.Lane,
			lo,
			hi,
		)
	}

	v := roundTo(a.Value, 1)
	at := int64(a.At)

	if i := slices.IndexFunc(*pts, func(p Point) bool { return p.At == at }); i >= 0 {
		(*pts)[i].Value = v
	} else {
		if err := limit("points", len(*pts), MaxPoints); err != nil {
			return err
		}

		*pts = append(*pts, Point{At: at, Value: v})
		sortPoints(*pts)
	}

	c.SetEffective("value", v)

	return nil
}

type pointRemoveArgs struct {
	TrackID string `json:"track_id" pattern:"^atk_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Lane    string `json:"lane"                                                            enum:"volume,pan"`
	At      int    `json:"at"                                                                                min:"0"`
}

func applyPointRemove(_ *command.Context, d *Document, a *pointRemoveArgs) error {
	t, err := editableTrack(d, a.TrackID, "args.track_id")
	if err != nil {
		return err
	}

	pts, _, _ := lane(t, a.Lane)
	at := int64(a.At)

	i := slices.IndexFunc(*pts, func(p Point) bool { return p.At == at })
	if i < 0 {
		return command.Errorf(command.CodeNotFound, "The %s envelope of track %s has no point at sample %d.", a.Lane, t.ID, at).
			WithHint("Use the positions listed by the description of the sound.").
			WithPath("args.at")
	}

	*pts = slices.Delete(*pts, i, i+1)

	return nil
}

// chainOf finds the effect chain a target names: a track's, or the master's.
func chainOf(d *Document, target, path string) (*[]Fx, *command.Error) {
	if target == MasterTarget {
		return &d.Master.Fx, nil
	}

	t, err := editableTrack(d, target, path)
	if err != nil {
		return nil, err
	}

	return &t.Fx, nil
}

type fxAddArgs struct {
	Target  string             `json:"target"            desc:"A track id, or master."`
	Kind    string             `json:"kind"                                            enum:"eq,compressor,deesser,gate,noise_reduction,limiter,reverb,delay"`
	Params  map[string]float64 `json:"params,omitempty"`
	Index   *int               `json:"index,omitempty"                                                                                                        min:"0" max:"11"`
	Enabled *bool              `json:"enabled,omitempty"`
	ID      string             `json:"id,omitempty"                                                                                                                            pattern:"^afx_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
}

func applyFxAdd(c *command.Context, d *Document, a *fxAddArgs) error {
	chain, err := chainOf(d, a.Target, "args.target")
	if err != nil {
		return err
	}

	if err := limit("effects in the chain", len(*chain), MaxFx); err != nil {
		return err
	}

	fx := Fx{Kind: a.Kind, Enabled: a.Enabled == nil || *a.Enabled, Params: a.Params}
	if msg := CheckFx(fx); msg != "" {
		return invalid("args.params", "%s.", msg).WithHint("command_help lists the parameters of each kind.")
	}

	fx.Params = NormalizeParams(a.Kind, a.Params)

	if fx.ID, err = newID(c, d, PrefixFx, a.ID); err != nil {
		return err
	}

	at := len(*chain)
	if a.Index != nil {
		at = min(*a.Index, len(*chain))
	}

	*chain = slices.Insert(*chain, at, fx)

	c.SetEffective("fx_id", fx.ID)

	return nil
}

type fxSetArgs struct {
	FxID    string             `json:"fx_id"             pattern:"^afx_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Params  map[string]float64 `json:"params,omitempty"`
	Enabled *bool              `json:"enabled,omitempty"`
}

func fxFor(d *Document, id, path string) (*[]Fx, int, *command.Error) {
	if err := idForm(PrefixFx, path, id); err != nil {
		return nil, 0, err
	}

	chain, i, t, ok := FindFx(d, id)
	if !ok {
		return nil, 0, notFound("effect", id, path)
	}

	if t != nil && t.Locked {
		return nil, 0, command.Errorf(command.CodeInvalidState, "Track %s is locked.", t.ID).
			WithHint("Unlock it with track.update (locked false), then change its effects.").WithPath(path)
	}

	return chain, i, nil
}

func applyFxSet(_ *command.Context, d *Document, a *fxSetArgs) error {
	chain, i, err := fxFor(d, a.FxID, "args.fx_id")
	if err != nil {
		return err
	}

	if err := atLeastOne([]string{"params", "enabled"}, len(a.Params) > 0, a.Enabled != nil); err != nil {
		return err
	}

	fx := &(*chain)[i]

	merged := maps.Clone(fx.Params)
	if merged == nil {
		merged = map[string]float64{}
	}

	maps.Copy(merged, a.Params)

	probe := Fx{Kind: fx.Kind, Enabled: fx.Enabled, Params: merged}
	if msg := CheckFx(probe); msg != "" {
		return invalid("args.params", "%s.", msg).WithHint("command_help lists the parameters of each kind.")
	}

	fx.Params = NormalizeParams(fx.Kind, merged)

	if a.Enabled != nil {
		fx.Enabled = *a.Enabled
	}

	return nil
}

type fxMoveArgs struct {
	FxID  string `json:"fx_id" pattern:"^afx_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Index int    `json:"index"                                                        min:"0" max:"11"`
}

func applyFxMove(_ *command.Context, d *Document, a *fxMoveArgs) error {
	chain, i, err := fxFor(d, a.FxID, "args.fx_id")
	if err != nil {
		return err
	}

	fx := (*chain)[i]
	*chain = slices.Delete(*chain, i, i+1)
	*chain = slices.Insert(*chain, min(a.Index, len(*chain)), fx)

	return nil
}

type fxRemoveArgs struct {
	FxID string `json:"fx_id" pattern:"^afx_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
}

func applyFxRemove(_ *command.Context, d *Document, a *fxRemoveArgs) error {
	chain, i, err := fxFor(d, a.FxID, "args.fx_id")
	if err != nil {
		return err
	}

	*chain = slices.Delete(*chain, i, i+1)

	return nil
}

type fxPresetArgs struct {
	Target string `json:"target" desc:"A track id, or master."`
	Preset string `json:"preset"                               enum:"voice,voice_with_music,podcast,clean_noisy_room,studio,broadcast,room_rescue,warm_room,smooth_deesser"`
}

func applyFxPreset(c *command.Context, d *Document, a *fxPresetArgs) error {
	chain, err := chainOf(d, a.Target, "args.target")
	if err != nil {
		return err
	}

	fxs := PresetChain(a.Preset)
	if fxs == nil {
		return invalid("args.preset", "args.preset %q is not a preset.", a.Preset).
			WithHint("Use one of %s.", strings.Join(FxPresets, ", "))
	}

	// The effects of the chain being replaced give their ids back before the new ones are made.
	*chain = nil

	ids := make([]string, 0, len(fxs))

	for _, fx := range fxs {
		id, err := newID(c, d, PrefixFx, "")
		if err != nil {
			return err
		}

		fx.ID = id
		fx.Params = NormalizeParams(fx.Kind, fx.Params)
		*chain = append(*chain, fx)

		ids = append(ids, id)
	}

	c.SetEffective("fx_ids", ids)

	return nil
}

type masterTargetArgs struct {
	TargetLUFS *float64 `json:"target_lufs,omitempty"  min:"-70" max:"0"`
	CeilingDB  *float64 `json:"ceiling_dbtp,omitempty" min:"-12" max:"0"`
	GainDB     *float64 `json:"gain_db,omitempty"      min:"-60" max:"24"`
	Clear      bool     `json:"clear,omitempty"`
}

func applyMasterTarget(c *command.Context, d *Document, a *masterTargetArgs) error {
	if err := atLeastOne([]string{"target_lufs", "ceiling_dbtp", "gain_db", "clear"},
		a.TargetLUFS != nil, a.CeilingDB != nil, a.GainDB != nil, a.Clear); err != nil {
		return err
	}

	if a.Clear && a.TargetLUFS != nil {
		return invalid("args.clear", "clear and target_lufs together say two things.").
			WithHint("Send target_lufs to set a target, or clear to remove it.")
	}

	if a.Clear {
		d.Master.TargetLUFS = nil
	}

	if a.TargetLUFS != nil {
		v := roundTo(*a.TargetLUFS, 1)
		d.Master.TargetLUFS = &v
		c.SetEffective("target_lufs", v)
	}

	if a.CeilingDB != nil {
		d.Master.CeilingDB = roundTo(*a.CeilingDB, 1)
	}

	if a.GainDB != nil {
		d.Master.GainDB = roundTo(*a.GainDB, 1)
	}

	return nil
}

type normalizeArgs struct {
	TargetLUFS *float64 `json:"target_lufs,omitempty"  min:"-70" max:"0"`
	Preset     string   `json:"preset,omitempty"                         enum:"youtube,podcast_stereo,podcast_mono,broadcast"`
	CeilingDB  *float64 `json:"ceiling_dbtp,omitempty" min:"-12" max:"0"`
}

func applyNormalize(c *command.Context, d *Document, a *normalizeArgs) error {
	if (a.TargetLUFS == nil) == (a.Preset == "") {
		return invalid("args", "Give one of target_lufs and preset.").
			WithHint("Send target_lufs (-70 to 0), or preset: %s.", strings.Join(LoudnessPresetNames, ", "))
	}

	target := 0.0

	if a.Preset != "" {
		v, ok := LoudnessPresets[a.Preset]
		if !ok {
			return invalid("args.preset", "args.preset %q is not a loudness preset.", a.Preset).
				WithHint("Use one of %s.", strings.Join(LoudnessPresetNames, ", "))
		}

		target = v
	} else {
		target = roundTo(*a.TargetLUFS, 1)
	}

	d.Master.TargetLUFS = &target

	switch {
	case a.CeilingDB != nil:
		d.Master.CeilingDB = roundTo(*a.CeilingDB, 1)
	case d.Master.CeilingDB > DefaultCeilingDB:
		d.Master.CeilingDB = DefaultCeilingDB
	}

	c.SetEffective("target_lufs", target)
	c.SetEffective("ceiling_dbtp", d.Master.CeilingDB)

	return nil
}

type markerAddArgs struct {
	At      int    `json:"at"                min:"0"`
	Name    string `json:"name"              min:"1" max:"120"`
	Chapter bool   `json:"chapter,omitempty"`
	ID      string `json:"id,omitempty"                        pattern:"^amk_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
}

func applyMarkerAdd(c *command.Context, d *Document, a *markerAddArgs) error {
	if err := limit("markers", len(d.Markers), MaxMarkers); err != nil {
		return err
	}

	name := strings.TrimSpace(a.Name)
	if name == "" {
		return invalid("args.name", "args.name is empty.").WithHint("Send a name of 1 to 120 characters.")
	}

	id, err := newID(c, d, PrefixMarker, a.ID)
	if err != nil {
		return err
	}

	d.Markers = append(d.Markers, Marker{ID: id, At: int64(a.At), Name: name, Chapter: a.Chapter})
	c.SetEffective("marker_id", id)

	return nil
}

type markerSetArgs struct {
	MarkerID string  `json:"marker_id"         pattern:"^amk_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	At       *int    `json:"at,omitempty"                                                             min:"0"`
	Name     *string `json:"name,omitempty"                                                                   max:"120"`
	Chapter  *bool   `json:"chapter,omitempty"`
}

func markerFor(d *Document, id string) (*Marker, *command.Error) {
	if err := idForm(PrefixMarker, "args.marker_id", id); err != nil {
		return nil, err
	}

	m, ok := FindMarker(d, id)
	if !ok {
		return nil, notFound("marker", id, "args.marker_id")
	}

	return m, nil
}

func applyMarkerSet(_ *command.Context, d *Document, a *markerSetArgs) error {
	m, err := markerFor(d, a.MarkerID)
	if err != nil {
		return err
	}

	if err := atLeastOne([]string{"at", "name", "chapter"}, a.At != nil, a.Name != nil, a.Chapter != nil); err != nil {
		return err
	}

	if a.Name != nil {
		name := strings.TrimSpace(*a.Name)
		if name == "" {
			return invalid("args.name", "args.name is empty.").WithHint("Send a name of 1 to 120 characters.")
		}

		m.Name = name
	}

	if a.At != nil {
		m.At = int64(*a.At)
	}

	if a.Chapter != nil {
		m.Chapter = *a.Chapter
	}

	return nil
}

type markerRemoveArgs struct {
	MarkerID string `json:"marker_id" pattern:"^amk_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
}

func applyMarkerRemove(_ *command.Context, d *Document, a *markerRemoveArgs) error {
	if _, err := markerFor(d, a.MarkerID); err != nil {
		return err
	}

	d.Markers = slices.DeleteFunc(d.Markers, func(m Marker) bool { return m.ID == a.MarkerID })

	return nil
}
