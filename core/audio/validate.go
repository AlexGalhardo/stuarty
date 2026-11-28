package audio

import (
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/AlexGalhardo/stuarty/core/timeline"
)

// Violation is a way in which a document is not valid.
type Violation struct {
	Code    string // shape, limit, overlap, source
	Path    string
	Object  string // the id of the object, when there is one
	Message string
}

// String names a violation for logs.
func (v Violation) String() string { return fmt.Sprintf("%s %s: %s", v.Code, v.Path, v.Message) }

// Validate lists every way in which a document breaks the rules of SDD-026 section 2, in document order.
func Validate(d *Document) []Violation {
	v := &validator{d: d, seen: map[string]bool{}}

	v.header()

	for ti := range d.Tracks {
		v.track(ti, &d.Tracks[ti])
	}

	v.vs = append(v.vs, chain("master.fx", d.Master.Fx, v.dup)...)
	v.master()
	v.markers()

	return v.vs
}

type validator struct {
	d    *Document
	vs   []Violation
	seen map[string]bool
}

func (v *validator) add(code, path, obj, format string, a ...any) {
	v.vs = append(v.vs, Violation{Code: code, Path: path, Object: obj, Message: fmt.Sprintf(format, a...)})
}

func (v *validator) dup(path, id string) {
	if v.seen[id] {
		v.add("shape", path, id, "the id %s is used twice", id)
	}

	v.seen[id] = true
}

func (v *validator) header() {
	d := v.d

	if d.SampleRate != Rate48k && d.SampleRate != Rate44k {
		v.add("shape", "sample_rate", "", "the sample rate is %d, not 48000 or 44100", d.SampleRate)
	}

	if len(d.Name) > MaxName*4 || len([]rune(d.Name)) > MaxName {
		v.add("limit", "name", "", "the name is longer than %d characters", MaxName)
	}

	if len(d.Tracks) > MaxTracks {
		v.add("limit", "tracks", "", "the document has %d tracks; the limit is %d", len(d.Tracks), MaxTracks)
	}

	if len(d.Assets) > MaxAssets {
		v.add("limit", "assets", "", "the document uses %d files; the limit is %d", len(d.Assets), MaxAssets)
	}

	if len(d.Markers) > MaxMarkers {
		v.add("limit", "markers", "", "the document has %d markers; the limit is %d", len(d.Markers), MaxMarkers)
	}

	if _, clips := Counts(d); clips > MaxClips {
		v.add("limit", "tracks", "", "the document has %d clips; the limit is %d", clips, MaxClips)
	}
}

func (v *validator) track(ti int, t *Track) {
	tp := "tracks[" + strconv.Itoa(ti) + "]"

	v.dup(tp, t.ID)

	if !timeline.ValidID(PrefixTrack, t.ID) {
		v.add("shape", tp+".id", t.ID, "%q is not a track id", t.ID)
	}

	if !slices.Contains(TrackKinds, t.Kind) {
		v.add("shape", tp+".kind", t.ID, "the kind %q is not one of %v", t.Kind, TrackKinds)
	}

	if t.GainDB < MinGainDB || t.GainDB > MaxGainDB || math.IsNaN(t.GainDB) {
		v.add("shape", tp+".gain_db", t.ID, "the gain %v is out of range %v to %v dB", t.GainDB, MinGainDB, MaxGainDB)
	}

	if t.Pan < -100 || t.Pan > 100 {
		v.add("shape", tp+".pan", t.ID, "the pan %d is out of range -100 to 100", t.Pan)
	}

	if t.Kind == TrackBus && len(t.Clips) > 0 {
		v.add("shape", tp+".clips", t.ID, "a bus track holds no clips")
	}

	if len(t.Clips) > MaxClipsPerTrack {
		v.add("limit", tp+".clips", t.ID, "the track has %d clips; the limit is %d", len(t.Clips), MaxClipsPerTrack)
	}

	v.vs = append(v.vs, envelope(tp+".volume", t.ID, t.Volume, MinGainDB, MaxGainDB)...)
	v.vs = append(v.vs, envelope(tp+".pan_env", t.ID, t.PanEnv, -100, 100)...)
	v.vs = append(v.vs, chain(tp+".fx", t.Fx, v.dup)...)

	for ci := range t.Clips {
		cp := tp + ".clips[" + strconv.Itoa(ci) + "]"

		v.dup(cp, t.Clips[ci].ID)
		v.vs = append(v.vs, clip(v.d, cp, t.Clips[ci])...)
	}

	v.vs = append(v.vs, overlaps(tp, t)...)
}

func (v *validator) master() {
	m := v.d.Master

	if m.GainDB < MinGainDB || m.GainDB > MaxGainDB {
		v.add("shape", "master.gain_db", "", "the master gain %v is out of range", m.GainDB)
	}

	if m.CeilingDB < -12 || m.CeilingDB > 0 {
		v.add("shape", "master.ceiling_dbtp", "", "the ceiling %v is out of range -12 to 0 dBTP", m.CeilingDB)
	}

	if tl := m.TargetLUFS; tl != nil && (*tl < -70 || *tl > 0 || math.IsNaN(*tl)) {
		v.add("shape", "master.target_lufs", "", "the target %v is out of range -70 to 0 LUFS", *tl)
	}
}

func (v *validator) markers() {
	for mi, m := range v.d.Markers {
		mp := "markers[" + strconv.Itoa(mi) + "]"

		v.dup(mp, m.ID)

		if m.At < 0 {
			v.add("shape", mp+".at", m.ID, "a marker cannot be before the start")
		}

		if len([]rune(m.Name)) > MaxName {
			v.add("limit", mp+".name", m.ID, "the name is longer than %d characters", MaxName)
		}
	}
}

func envelope(path, obj string, pts []Point, lo, hi float64) []Violation {
	var vs []Violation

	if len(pts) > MaxPoints {
		vs = append(vs, Violation{
			Code: "limit", Path: path, Object: obj,
			Message: fmt.Sprintf("the envelope has %d points; the limit is %d", len(pts), MaxPoints),
		})
	}

	for i, p := range pts {
		switch {
		case p.At < 0:
			vs = append(vs, Violation{Code: "shape", Path: path, Object: obj, Message: "a point is before the start"})
		case p.Value < lo || p.Value > hi || math.IsNaN(p.Value):
			vs = append(vs, Violation{
				Code: "shape", Path: path, Object: obj,
				Message: fmt.Sprintf("the value %v is out of range %v to %v", p.Value, lo, hi),
			})
		case i > 0 && pts[i-1].At >= p.At:
			vs = append(vs, Violation{Code: "shape", Path: path, Object: obj, Message: "the points are not in order"})
		}
	}

	return vs
}

func chain(path string, fx []Fx, dup func(path, id string)) []Violation {
	var vs []Violation

	if len(fx) > MaxFx {
		vs = append(vs, Violation{
			Code: "limit", Path: path,
			Message: fmt.Sprintf("the chain has %d effects; the limit is %d", len(fx), MaxFx),
		})
	}

	for i, f := range fx {
		fp := path + "[" + strconv.Itoa(i) + "]"

		dup(fp, f.ID)

		if !timeline.ValidID(PrefixFx, f.ID) {
			vs = append(
				vs,
				Violation{Code: "shape", Path: fp + ".id", Object: f.ID, Message: f.ID + " is not an effect id"},
			)
		}

		if msg := CheckFx(f); msg != "" {
			vs = append(vs, Violation{Code: "shape", Path: fp, Object: f.ID, Message: msg})
		}
	}

	return vs
}

func clip(d *Document, path string, c Clip) []Violation {
	var vs []Violation

	add := func(code, field, format string, a ...any) {
		vs = append(
			vs,
			Violation{Code: code, Path: path + "." + field, Object: c.ID, Message: fmt.Sprintf(format, a...)},
		)
	}

	if !timeline.ValidID(PrefixClip, c.ID) {
		add("shape", "id", "%q is not a clip id", c.ID)
	}

	if c.Start < 0 {
		add("shape", "start", "a clip cannot start before 0")
	}

	if c.Length < 1 {
		add("shape", "length", "a clip is at least one sample long")
	}

	if c.SourceIn < 0 {
		add("shape", "source_in", "the start in the file cannot be negative")
	}

	if c.FadeIn < 0 || c.FadeOut < 0 || c.FadeIn > c.Length || c.FadeOut > c.Length {
		add("shape", "fade_in", "a fade is between 0 and the length of the clip")
	}

	if c.Speed < MinSpeed || c.Speed > MaxSpeed {
		add("shape", "speed", "the speed %d is out of range %d to %d", c.Speed, MinSpeed, MaxSpeed)
	}

	if c.GainDB < MinGainDB || c.GainDB > MaxGainDB || math.IsNaN(c.GainDB) {
		add("shape", "gain_db", "the gain %v is out of range %v to %v dB", c.GainDB, MinGainDB, MaxGainDB)
	}

	ref, ok := d.Assets[c.Asset]
	if !ok {
		add("shape", "asset", "the clip uses a file that the document does not list")

		return vs
	}

	if c.SourceIn+c.SourceSpan() > ref.Samples {
		add("source", "length", "the clip reaches %d samples into a file of %d", c.SourceIn+c.SourceSpan(), ref.Samples)
	}

	return vs
}

// overlaps checks the clips of one track, in order of start: two may overlap only by a crossfade, which both
// fades cover, and never three at one point.
func overlaps(path string, t *Track) []Violation {
	var vs []Violation

	cs := slices.Clone(t.Clips)
	slices.SortStableFunc(cs, func(a, b Clip) int {
		switch {
		case a.Start != b.Start:
			return cmpInt64(a.Start, b.Start)
		default:
			return cmpString(a.ID, b.ID)
		}
	})

	for i := 1; i < len(cs); i++ {
		prev, cur := cs[i-1], cs[i]

		o := prev.End() - cur.Start
		if o <= 0 {
			continue
		}

		if prev.FadeOut < o || cur.FadeIn < o {
			vs = append(vs, Violation{
				Code:   "overlap",
				Path:   path + ".clips",
				Object: cur.ID,
				Message: fmt.Sprintf(
					"clip %s overlaps %s by %d samples and the fades do not cover the overlap",
					cur.ID,
					prev.ID,
					o,
				),
			})
		}

		if i >= 2 && cs[i-2].End() > cur.Start {
			vs = append(vs, Violation{
				Code: "overlap", Path: path + ".clips", Object: cur.ID,
				Message: fmt.Sprintf("clip %s overlaps two clips at once", cur.ID),
			})
		}
	}

	return vs
}

func cmpInt64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}

	return 0
}

func cmpString(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}

	return 0
}
