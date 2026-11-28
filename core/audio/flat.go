package audio

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sort"

	"github.com/AlexGalhardo/stuarty/core/command"
)

// The collections of the flat form of a document (SDD-026 section 4).
const (
	CollDocument = "document"
	CollTracks   = "tracks"
	CollClips    = "clips"
	CollFx       = "fx"
	CollMarkers  = "markers"
	CollAssets   = "assets"
)

// The kinds of Change of an audio diff.
const (
	KindDocumentUpdated = "document.updated"
	KindTrackAdded      = "track.added"
	KindTrackUpdated    = "track.updated"
	KindTrackRemoved    = "track.removed"
	KindClipAdded       = "clip.added"
	KindClipUpdated     = "clip.updated"
	KindClipRemoved     = "clip.removed"
	KindFxAdded         = "fx.added"
	KindFxUpdated       = "fx.updated"
	KindFxRemoved       = "fx.removed"
	KindMarkerAdded     = "marker.added"
	KindMarkerUpdated   = "marker.updated"
	KindMarkerRemoved   = "marker.removed"
	KindAssetAdded      = "asset.added"
	KindAssetRemoved    = "asset.removed"
)

type collInfo struct {
	name                    string
	added, updated, removed string
}

var collections = []collInfo{
	{CollTracks, KindTrackAdded, KindTrackUpdated, KindTrackRemoved},
	{CollClips, KindClipAdded, KindClipUpdated, KindClipRemoved},
	{CollFx, KindFxAdded, KindFxUpdated, KindFxRemoved},
	{CollMarkers, KindMarkerAdded, KindMarkerUpdated, KindMarkerRemoved},
	{CollAssets, KindAssetAdded, "", KindAssetRemoved},
}

// Flat is a document as objects with identifiers: the fields of the document, and each track, clip, effect,
// marker and asset as one object, so that the unit of a change is the object (ADR-0006).
type Flat struct {
	Doc  map[string]any
	Objs map[string]map[string]map[string]any // collection -> id -> object
}

func newFlat() Flat {
	f := Flat{Doc: map[string]any{}, Objs: map[string]map[string]map[string]any{}}
	for _, c := range collections {
		f.Objs[c.name] = map[string]map[string]any{}
	}

	return f
}

// tree encodes any value as a decoded JSON tree whose numbers are json.Number.
func tree(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		panic("audio: a value does not encode: " + err.Error())
	}

	var out any

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()

	if err := dec.Decode(&out); err != nil {
		panic("audio: a value does not decode: " + err.Error())
	}

	return out
}

func object(v any) map[string]any {
	m, _ := tree(v).(map[string]any)
	if m == nil {
		m = map[string]any{}
	}

	return m
}

// Flatten returns the flat form of a document.
func Flatten(d *Document) Flat {
	head := *d
	head.Tracks, head.Markers, head.Assets = nil, nil, nil
	head.Master.Fx = nil

	f := newFlat()
	f.Doc = object(head)
	delete(f.Doc, "tracks")
	delete(f.Doc, "markers")
	delete(f.Doc, "assets")

	flatFx := func(chain []Fx, target string) {
		for i, fx := range chain {
			m := object(fx)
			m["target"] = target
			m["order"] = i
			f.Objs[CollFx][fx.ID] = m
		}
	}

	flatFx(d.Master.Fx, MasterTarget)

	for i := range d.Tracks {
		t := &d.Tracks[i]
		flat := *t
		flat.Clips, flat.Fx = nil, nil
		m := object(flat)
		delete(m, "clips")
		delete(m, "fx")
		f.Objs[CollTracks][t.ID] = m

		flatFx(t.Fx, t.ID)

		for _, c := range t.Clips {
			cm := object(c)
			cm["track"] = t.ID
			f.Objs[CollClips][c.ID] = cm
		}
	}

	for _, m := range d.Markers {
		f.Objs[CollMarkers][m.ID] = object(m)
	}

	for h, a := range d.Assets {
		f.Objs[CollAssets][h] = object(a)
	}

	return f
}

// Unflatten rebuilds a document from its flat form.
func Unflatten(f Flat) (*Document, error) {
	var d Document

	if err := fromTree(f.Doc, &d); err != nil {
		return nil, err
	}

	d.Tracks, d.Markers = []Track{}, []Marker{}

	steps := []func(Flat, *Document) error{
		unflattenAssets,
		unflattenTracks,
		unflattenClips,
		unflattenFx,
		unflattenMarkers,
	}
	for _, step := range steps {
		if err := step(f, &d); err != nil {
			return nil, err
		}
	}

	Normalize(&d)

	return &d, nil
}

func unflattenAssets(f Flat, d *Document) error {
	if len(f.Objs[CollAssets]) == 0 {
		return nil
	}

	d.Assets = map[string]AssetRef{}

	for h, m := range f.Objs[CollAssets] {
		var a AssetRef
		if err := fromTree(m, &a); err != nil {
			return err
		}

		d.Assets[h] = a
	}

	return nil
}

func unflattenTracks(f Flat, d *Document) error {
	for id, m := range f.Objs[CollTracks] {
		var t Track
		if err := fromTree(m, &t); err != nil {
			return err
		}

		if t.ID != id {
			return fmt.Errorf("the track stored as %s says it is %s", id, t.ID)
		}

		t.Clips = []Clip{}
		d.Tracks = append(d.Tracks, t)
	}

	sort.Slice(d.Tracks, func(i, j int) bool {
		if d.Tracks[i].Order != d.Tracks[j].Order {
			return d.Tracks[i].Order < d.Tracks[j].Order
		}

		return d.Tracks[i].ID < d.Tracks[j].ID
	})

	return nil
}

func trackIndex(d *Document) map[string]int {
	byID := map[string]int{}
	for i := range d.Tracks {
		byID[d.Tracks[i].ID] = i
	}

	return byID
}

func unflattenClips(f Flat, d *Document) error {
	byID := trackIndex(d)

	for id, m := range f.Objs[CollClips] {
		track, _ := m["track"].(string)
		rest := maps.Clone(m)
		delete(rest, "track")

		var c Clip
		if err := fromTree(rest, &c); err != nil {
			return err
		}

		if c.ID != id {
			return fmt.Errorf("the clip stored as %s says it is %s", id, c.ID)
		}

		ti, ok := byID[track]
		if !ok {
			return errors.New("a clip names a track that is not in the document")
		}

		d.Tracks[ti].Clips = append(d.Tracks[ti].Clips, c)
	}

	return nil
}

type orderedFx struct {
	fx    Fx
	order float64
}

func unflattenFx(f Flat, d *Document) error {
	byID := trackIndex(d)
	chains := map[string][]orderedFx{}

	for id, m := range f.Objs[CollFx] {
		target, _ := m["target"].(string)
		order, _ := numberOf(m["order"])
		rest := maps.Clone(m)
		delete(rest, "target")
		delete(rest, "order")

		var fx Fx
		if err := fromTree(rest, &fx); err != nil {
			return err
		}

		if fx.ID != id {
			return fmt.Errorf("the effect stored as %s says it is %s", id, fx.ID)
		}

		if _, ok := byID[target]; !ok && target != MasterTarget {
			return errors.New("an effect names a track that is not in the document")
		}

		chains[target] = append(chains[target], orderedFx{fx, order})
	}

	for target, list := range chains {
		sort.Slice(list, func(i, j int) bool {
			if list[i].order != list[j].order {
				return list[i].order < list[j].order
			}

			return list[i].fx.ID < list[j].fx.ID
		})

		fxs := make([]Fx, len(list))
		for i, o := range list {
			fxs[i] = o.fx
		}

		if target == MasterTarget {
			d.Master.Fx = fxs
		} else {
			d.Tracks[byID[target]].Fx = fxs
		}
	}

	return nil
}

func unflattenMarkers(f Flat, d *Document) error {
	for id, m := range f.Objs[CollMarkers] {
		var mk Marker
		if err := fromTree(m, &mk); err != nil {
			return err
		}

		if mk.ID != id {
			return fmt.Errorf("the marker stored as %s says it is %s", id, mk.ID)
		}

		d.Markers = append(d.Markers, mk)
	}

	return nil
}

func numberOf(v any) (float64, bool) {
	switch n := v.(type) {
	case json.Number:
		f, err := n.Float64()

		return f, err == nil
	case float64:
		return n, true
	case int:
		return float64(n), true
	}

	return 0, false
}

func fromTree(m map[string]any, into any) error {
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	return dec.Decode(into)
}

func jsonEqual(a, b any) bool { return reflect.DeepEqual(a, b) }

func fieldChanges(before, after map[string]any) map[string]command.Pair {
	out := map[string]command.Pair{}

	for _, k := range unionKeys(before, after) {
		b, bok := before[k]
		a, aok := after[k]

		if bok && aok && jsonEqual(b, a) {
			continue
		}

		var p command.Pair
		if bok {
			p[0] = b
		}

		if aok {
			p[1] = a
		}

		out[k] = p
	}

	return out
}

func unionKeys[V any](a, b map[string]V) []string {
	seen := map[string]bool{}

	for k := range a {
		seen[k] = true
	}

	for k := range b {
		seen[k] = true
	}

	return slices.Sorted(maps.Keys(seen))
}

func patchBack(collection, id string, before, after map[string]any) (command.Primitive, bool) {
	p := command.Primitive{Type: command.PrimitivePatch, Collection: collection, ID: id}

	for k := range fieldChanges(before, after) {
		if v, ok := before[k]; ok {
			if p.Set == nil {
				p.Set = map[string]any{}
			}

			p.Set[k] = v
		} else {
			p.Unset = append(p.Unset, k)
		}
	}

	slices.Sort(p.Unset)

	return p, p.Set != nil || p.Unset != nil
}

// Compare returns the net difference between two documents as a diff and as the primitives that undo it
// (SDD-002 section A.5 and A.6): by object, remove what was added, put back what was removed, patch what
// changed back to its old values.
func Compare(before, after *Document) ([]command.Change, []command.Primitive) {
	fb, fa := Flatten(before), Flatten(after)

	var (
		diff    []command.Change
		inverse []command.Primitive
	)

	id := after.ID
	if id == "" {
		id = before.ID
	}

	if ch := fieldChanges(fb.Doc, fa.Doc); len(ch) > 0 {
		diff = append(diff, command.Change{Kind: KindDocumentUpdated, ID: id, Changes: ch})
	}

	if p, ok := patchBack(CollDocument, id, fb.Doc, fa.Doc); ok {
		inverse = append(inverse, p)
	}

	for _, g := range collections {
		bo, ao := fb.Objs[g.name], fa.Objs[g.name]

		for _, key := range unionKeys(bo, ao) {
			b, bok := bo[key]
			a, aok := ao[key]

			switch {
			case !bok:
				diff = append(diff, command.Change{Kind: g.added, ID: key, Object: a})
				inverse = append(inverse, command.Primitive{Type: command.PrimitiveRemove, Collection: g.name, ID: key})
			case !aok:
				diff = append(diff, command.Change{Kind: g.removed, ID: key, Object: b})
				inverse = append(inverse, command.Primitive{
					Type: command.PrimitivePut, Collection: g.name, ID: key, Object: b,
				})
			case !jsonEqual(b, a):
				if g.updated == "" {
					diff = append(diff,
						command.Change{Kind: g.removed, ID: key, Object: b},
						command.Change{Kind: g.added, ID: key, Object: a})
					inverse = append(inverse, command.Primitive{
						Type: command.PrimitivePut, Collection: g.name, ID: key, Object: b,
					})

					continue
				}

				diff = append(diff, command.Change{Kind: g.updated, ID: key, Changes: fieldChanges(b, a)})

				if p, ok := patchBack(g.name, key, b, a); ok {
					inverse = append(inverse, p)
				}
			}
		}
	}

	return diff, inverse
}
