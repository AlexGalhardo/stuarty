package audio

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"sort"
)

// SchemaVersion is the version of the stored document (SDD-026 section 2).
const SchemaVersion = 1

// Identifier prefixes of SDD-000 section 2.
const (
	PrefixAudio  = "aud"
	PrefixTrack  = "atk"
	PrefixClip   = "acl"
	PrefixFx     = "afx"
	PrefixMarker = "amk"
)

// The kinds of track.
const (
	TrackVoice = "voice"
	TrackMusic = "music"
	TrackSFX   = "sfx"
	TrackBus   = "bus"
)

// TrackKinds lists the kinds of track in the order of SDD-000 section 21.
var TrackKinds = []string{TrackVoice, TrackMusic, TrackSFX, TrackBus}

// The lanes of an envelope.
const (
	LaneVolume = "volume"
	LanePan    = "pan"
)

// MasterTarget is the value of the target of an effect chain that names the master.
const MasterTarget = "master"

// The sample rates a document may have.
const (
	Rate48k = 48000
	Rate44k = 44100
)

// Limits (SDD-026 sections 2 and 11).
const (
	MaxTracks        = 16
	MaxClips         = 500
	MaxClipsPerTrack = 200
	MaxPoints        = 256
	MaxFx            = 12
	MaxMarkers       = 200
	MaxAssets        = 64
	MaxName          = 120
	MaxOps           = 200

	MinGainDB   = -60.0
	MaxGainDB   = 24.0
	MinSpeed    = 500
	MaxSpeed    = 2000
	NormalSpeed = 1000
)

// DefaultCeilingDB is the true-peak ceiling of a new document.
const DefaultCeilingDB = -1.0

// Document is an audio mix: tracks of clips, a master and markers.
type Document struct {
	SchemaVersion int                 `json:"schema_version"`
	ID            string              `json:"id"`
	Name          string              `json:"name"`
	SampleRate    int                 `json:"sample_rate"`
	Tracks        []Track             `json:"tracks"`
	Master        Master              `json:"master"`
	Markers       []Marker            `json:"markers"`
	Assets        map[string]AssetRef `json:"assets,omitempty"`
}

// AssetRef is a file the document uses, by content hash: what the core needs of it without reading it. Samples
// is the length of the file in samples of the document rate.
type AssetRef struct {
	Name     string `json:"name"`
	Samples  int64  `json:"samples"`
	Channels int    `json:"channels"`
}

// Track is a lane of clips with its own effects, gain, pan and envelopes.
type Track struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Kind   string  `json:"kind"`
	Order  int     `json:"order"`
	GainDB float64 `json:"gain_db"`
	Pan    int     `json:"pan"`
	Mute   bool    `json:"mute"`
	Solo   bool    `json:"solo"`
	Locked bool    `json:"locked"`
	Volume []Point `json:"volume,omitempty"`
	PanEnv []Point `json:"pan_env,omitempty"`
	Fx     []Fx    `json:"fx,omitempty"`
	Clips  []Clip  `json:"clips"`
}

// Point is a point of an envelope: a sample of the time line and a value (dB for the volume, -100 to 100 for
// the pan).
type Point struct {
	At    int64   `json:"at"`
	Value float64 `json:"value"`
}

// Clip is a slice of a file placed on a track. Start and Length are on the time line; SourceIn is where in the
// file it begins, in samples of the document rate; Speed is in thousandths (1000 plays the file as it is).
type Clip struct {
	ID       string  `json:"id"`
	Asset    string  `json:"asset"`
	Start    int64   `json:"start"`
	SourceIn int64   `json:"source_in"`
	Length   int64   `json:"length"`
	GainDB   float64 `json:"gain_db"`
	FadeIn   int64   `json:"fade_in"`
	FadeOut  int64   `json:"fade_out"`
	Reverse  bool    `json:"reverse"`
	Speed    int     `json:"speed"`
}

// End is the first sample after the clip on the time line.
func (c Clip) End() int64 { return c.Start + c.Length }

// SourceSpan is how many samples of the file the clip consumes.
func (c Clip) SourceSpan() int64 { return c.Length * int64(c.Speed) / NormalSpeed }

// Fx is one effect of a chain. Params holds only the values that differ from the default of the parameter.
type Fx struct {
	ID      string             `json:"id"`
	Kind    string             `json:"kind"`
	Enabled bool               `json:"enabled"`
	Params  map[string]float64 `json:"params,omitempty"`
}

// Master is the end of the mix: its effects, its gain and the loudness the render aims at. TargetLUFS is nil
// when the mix has no target.
type Master struct {
	Fx         []Fx     `json:"fx,omitempty"`
	GainDB     float64  `json:"gain_db"`
	TargetLUFS *float64 `json:"target_lufs"`
	CeilingDB  float64  `json:"ceiling_dbtp"`
}

// Marker is a named point of the time line; a chapter is one that is also written to the exported file.
type Marker struct {
	ID      string `json:"id"`
	At      int64  `json:"at"`
	Name    string `json:"name"`
	Chapter bool   `json:"chapter"`
}

// New is an empty document at a rate.
func New(id, name string, rate int) *Document {
	return &Document{
		SchemaVersion: SchemaVersion, ID: id, Name: name, SampleRate: rate,
		Tracks: []Track{}, Markers: []Marker{}, Master: Master{CeilingDB: DefaultCeilingDB},
	}
}

// Clone is a deep copy: nothing is shared with the original.
func Clone(d *Document) *Document {
	out := *d
	out.Tracks = make([]Track, len(d.Tracks))

	for i := range d.Tracks {
		t := &d.Tracks[i]
		c := *t
		c.Volume = slices.Clone(t.Volume)
		c.PanEnv = slices.Clone(t.PanEnv)
		c.Fx = cloneFx(t.Fx)
		c.Clips = slices.Clone(t.Clips)

		if c.Clips == nil {
			c.Clips = []Clip{}
		}

		out.Tracks[i] = c
	}

	out.Master = d.Master
	out.Master.Fx = cloneFx(d.Master.Fx)

	if d.Master.TargetLUFS != nil {
		v := *d.Master.TargetLUFS
		out.Master.TargetLUFS = &v
	}

	out.Markers = slices.Clone(d.Markers)
	if out.Markers == nil {
		out.Markers = []Marker{}
	}

	out.Assets = maps.Clone(d.Assets)

	return &out
}

func cloneFx(fx []Fx) []Fx {
	if fx == nil {
		return nil
	}

	out := make([]Fx, len(fx))
	for i, f := range fx {
		out[i] = f
		out[i].Params = maps.Clone(f.Params)
	}

	return out
}

// Canonical is the stored encoding of a document: tracks by order, clips by start, markers by position, envelope
// points by position. Two equal documents have the same bytes.
func Canonical(d *Document) ([]byte, error) {
	c := Clone(d)
	Normalize(c)

	var buf bytes.Buffer

	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)

	if err := enc.Encode(c); err != nil {
		return nil, err
	}

	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// Normalize puts the lists of a document in their canonical order and renumbers the order of the tracks.
func Normalize(d *Document) {
	sort.SliceStable(d.Tracks, func(i, j int) bool { return d.Tracks[i].Order < d.Tracks[j].Order })

	for i := range d.Tracks {
		t := &d.Tracks[i]
		t.Order = i

		sort.SliceStable(t.Clips, func(a, b int) bool {
			if t.Clips[a].Start != t.Clips[b].Start {
				return t.Clips[a].Start < t.Clips[b].Start
			}

			return t.Clips[a].ID < t.Clips[b].ID
		})
		sortPoints(t.Volume)
		sortPoints(t.PanEnv)
	}

	sort.SliceStable(d.Markers, func(i, j int) bool {
		if d.Markers[i].At != d.Markers[j].At {
			return d.Markers[i].At < d.Markers[j].At
		}

		return d.Markers[i].ID < d.Markers[j].ID
	})
}

func sortPoints(p []Point) {
	sort.SliceStable(p, func(i, j int) bool { return p[i].At < p[j].At })
}

// Duration is the end of the last clip, in samples.
func Duration(d *Document) int64 {
	var end int64

	for i := range d.Tracks {
		for _, c := range d.Tracks[i].Clips {
			end = max(end, c.End())
		}
	}

	return end
}

// Counts returns the number of tracks and of clips of the document.
func Counts(d *Document) (tracks, clips int) {
	for i := range d.Tracks {
		clips += len(d.Tracks[i].Clips)
	}

	return len(d.Tracks), clips
}

// FindTrack finds a track by id.
func FindTrack(d *Document, id string) (*Track, bool) {
	for i := range d.Tracks {
		if d.Tracks[i].ID == id {
			return &d.Tracks[i], true
		}
	}

	return nil, false
}

// FindClip finds a clip and the track that holds it.
func FindClip(d *Document, id string) (*Clip, *Track, bool) {
	for i := range d.Tracks {
		for j := range d.Tracks[i].Clips {
			if d.Tracks[i].Clips[j].ID == id {
				return &d.Tracks[i].Clips[j], &d.Tracks[i], true
			}
		}
	}

	return nil, nil, false
}

// FindFx finds an effect by id and the chain that holds it: a track's, or the master's (track nil).
func FindFx(d *Document, id string) (chain *[]Fx, index int, track *Track, ok bool) {
	if i := slices.IndexFunc(d.Master.Fx, func(f Fx) bool { return f.ID == id }); i >= 0 {
		return &d.Master.Fx, i, nil, true
	}

	for t := range d.Tracks {
		if i := slices.IndexFunc(d.Tracks[t].Fx, func(f Fx) bool { return f.ID == id }); i >= 0 {
			return &d.Tracks[t].Fx, i, &d.Tracks[t], true
		}
	}

	return nil, 0, nil, false
}

// FindMarker finds a marker by id.
func FindMarker(d *Document, id string) (*Marker, bool) {
	for i := range d.Markers {
		if d.Markers[i].ID == id {
			return &d.Markers[i], true
		}
	}

	return nil, false
}
