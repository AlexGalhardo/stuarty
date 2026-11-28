package audio

import (
	"slices"
	"strconv"
	"strings"

	"github.com/AlexGalhardo/stuarty/core/command"
)

func init() {
	register(
		command.DefineIn(command.Spec{
			Name:    "track.add",
			Summary: "Adds a track to the mix.",
			Description: "kind is voice, music, sfx or bus (a bus holds no clips); index is the final position, 0 is the " +
				"top, and absent means at the bottom. effective.track_id names it.",
			Example: `{"kind": "voice", "name": "Host"}`,
			Errors:  []string{command.CodeValidation, command.CodeIDExists, command.CodeLimit},
			Scope:   command.ScopeEdit,
		}, applyTrackAdd),
		command.DefineIn(command.Spec{
			Name:    "track.update",
			Summary: "Changes the name, the gain, the pan or the lock of a track.",
			Description: "gain_db is -60 to 24, pan is -100 (left) to 100 (right). A locked track refuses edits of its " +
				"clips and effects until it is unlocked here.",
			Example: `{"track_id": "atk_a1b2c3d4e5", "gain_db": -3, "pan": 20}`,
			Errors:  []string{command.CodeValidation, command.CodeNotFound},
			Scope:   command.ScopeEdit,
		}, applyTrackUpdate),
		command.DefineIn(command.Spec{
			Name:        "track.move",
			Summary:     "Changes the position of a track in the list.",
			Description: "index is the final position, 0 is the top.",
			Example:     `{"track_id": "atk_a1b2c3d4e5", "index": 0}`,
			Errors:      []string{command.CodeValidation, command.CodeNotFound},
			Scope:       command.ScopeEdit,
		}, applyTrackMove),
		command.DefineIn(command.Spec{
			Name:        "track.remove",
			Summary:     "Removes a track with its clips and effects.",
			Description: "Undo puts the track back with everything on it. A locked track cannot be removed.",
			Example:     `{"track_id": "atk_a1b2c3d4e5"}`,
			Errors:      []string{command.CodeValidation, command.CodeNotFound, command.CodeInvalidState},
			Scope:       command.ScopeEdit,
		}, applyTrackRemove),
		command.DefineIn(command.Spec{
			Name:        "track.solo",
			Summary:     "Solos or unsolos a track.",
			Description: "While any track is soloed the tracks that are not are silent in the preview and in the export.",
			Example:     `{"track_id": "atk_a1b2c3d4e5", "solo": true}`,
			Errors:      []string{command.CodeValidation, command.CodeNotFound},
			Scope:       command.ScopeEdit,
		}, applyTrackSolo),
		command.DefineIn(command.Spec{
			Name:        "track.mute",
			Summary:     "Mutes or unmutes a track.",
			Description: "A muted track is silent in the preview and in the export.",
			Example:     `{"track_id": "atk_a1b2c3d4e5", "mute": true}`,
			Errors:      []string{command.CodeValidation, command.CodeNotFound},
			Scope:       command.ScopeEdit,
		}, applyTrackMute),
	)
}

type trackAddArgs struct {
	Kind   string   `json:"kind"              enum:"voice,music,sfx,bus"`
	Name   string   `json:"name,omitempty"                               max:"120"`
	ID     string   `json:"id,omitempty"                                           pattern:"^atk_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Index  *int     `json:"index,omitempty"                              max:"15"                                                         min:"0"`
	GainDB *float64 `json:"gain_db,omitempty"                            max:"24"                                                         min:"-60"`
}

func applyTrackAdd(c *command.Context, d *Document, a *trackAddArgs) error {
	if err := limit("tracks", len(d.Tracks), MaxTracks); err != nil {
		return err
	}

	if !slices.Contains(TrackKinds, a.Kind) {
		return invalid("args.kind", "args.kind %q is not a kind of track.", a.Kind).
			WithHint("Use one of %s.", strings.Join(TrackKinds, ", "))
	}

	id, err := newID(c, d, PrefixTrack, a.ID)
	if err != nil {
		return err
	}

	name := strings.TrimSpace(a.Name)
	if name == "" {
		n := 1

		for i := range d.Tracks {
			if d.Tracks[i].Kind == a.Kind {
				n++
			}
		}

		name = strings.ToUpper(a.Kind[:1]) + a.Kind[1:] + " " + strconv.Itoa(n)
	}

	t := Track{ID: id, Name: name, Kind: a.Kind, Clips: []Clip{}}
	if a.GainDB != nil {
		t.GainDB = roundTo(*a.GainDB, 1)
	}

	at := len(d.Tracks)
	if a.Index != nil {
		at = min(*a.Index, len(d.Tracks))
	}

	d.Tracks = slices.Insert(d.Tracks, at, t)
	renumber(d)

	c.SetEffective("track_id", id)

	return nil
}

func renumber(d *Document) {
	for i := range d.Tracks {
		d.Tracks[i].Order = i
	}
}

type trackUpdateArgs struct {
	TrackID string   `json:"track_id"          pattern:"^atk_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Name    *string  `json:"name,omitempty"                                                           max:"120"`
	GainDB  *float64 `json:"gain_db,omitempty"                                                        max:"24"  min:"-60"`
	Pan     *int     `json:"pan,omitempty"                                                            max:"100" min:"-100"`
	Locked  *bool    `json:"locked,omitempty"`
}

func applyTrackUpdate(c *command.Context, d *Document, a *trackUpdateArgs) error {
	t, err := trackFor(d, a.TrackID, "args.track_id")
	if err != nil {
		return err
	}

	if err := atLeastOne([]string{"name", "gain_db", "pan", "locked"},
		a.Name != nil, a.GainDB != nil, a.Pan != nil, a.Locked != nil); err != nil {
		return err
	}

	if a.Name != nil {
		name := strings.TrimSpace(*a.Name)
		if name == "" {
			return invalid("args.name", "args.name is empty.").WithHint("Send a name of 1 to 120 characters.")
		}

		t.Name = name
	}

	if a.GainDB != nil {
		t.GainDB = roundTo(*a.GainDB, 1)
		c.SetEffective("gain_db", t.GainDB)
	}

	if a.Pan != nil {
		t.Pan = *a.Pan
	}

	if a.Locked != nil {
		t.Locked = *a.Locked
	}

	return nil
}

func atLeastOne(names []string, given ...bool) *command.Error {
	for _, g := range given {
		if g {
			return nil
		}
	}

	return invalid("args", "Give at least one of: %s.", strings.Join(names, ", ")).
		WithHint("Add one of %s to the arguments.", strings.Join(names, ", "))
}

type trackMoveArgs struct {
	TrackID string `json:"track_id" pattern:"^atk_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Index   int    `json:"index"                                                           min:"0" max:"15"`
}

func applyTrackMove(_ *command.Context, d *Document, a *trackMoveArgs) error {
	t, err := trackFor(d, a.TrackID, "args.track_id")
	if err != nil {
		return err
	}

	from := slices.IndexFunc(d.Tracks, func(x Track) bool { return x.ID == t.ID })
	moved := d.Tracks[from]
	d.Tracks = slices.Delete(d.Tracks, from, from+1)
	d.Tracks = slices.Insert(d.Tracks, min(a.Index, len(d.Tracks)), moved)
	renumber(d)

	return nil
}

type trackIDArgs struct {
	TrackID string `json:"track_id" pattern:"^atk_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
}

func applyTrackRemove(_ *command.Context, d *Document, a *trackIDArgs) error {
	t, err := editableTrack(d, a.TrackID, "args.track_id")
	if err != nil {
		return err
	}

	d.Tracks = slices.DeleteFunc(d.Tracks, func(x Track) bool { return x.ID == t.ID })
	renumber(d)

	return nil
}

type trackSoloArgs struct {
	TrackID string `json:"track_id" pattern:"^atk_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Solo    bool   `json:"solo"`
}

func applyTrackSolo(_ *command.Context, d *Document, a *trackSoloArgs) error {
	t, err := trackFor(d, a.TrackID, "args.track_id")
	if err != nil {
		return err
	}

	t.Solo = a.Solo

	return nil
}

type trackMuteArgs struct {
	TrackID string `json:"track_id" pattern:"^atk_[0123456789abcdefghjkmnpqrstvwxyz]{10}$"`
	Mute    bool   `json:"mute"`
}

func applyTrackMute(_ *command.Context, d *Document, a *trackMuteArgs) error {
	t, err := trackFor(d, a.TrackID, "args.track_id")
	if err != nil {
		return err
	}

	t.Mute = a.Mute

	return nil
}
