package audio

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/core/timeline"
)

var objectPrefixes = map[string]string{
	PrefixTrack: CollTracks, PrefixClip: CollClips, PrefixFx: CollFx, PrefixMarker: CollMarkers,
}

// Conflicts implements SDD-002 section A.7 step 2 for an audio document: it reports the first object that ops
// name in their arguments, in the order of the operations and of the arguments, that any of the changes committed
// in the meantime added, updated or removed. The unit is the object, not the property (ADR-0006): a track, a
// clip, an effect, a marker, or the document itself for an operation that renames it.
func Conflicts(ops []command.Operation, intervening []command.Change) *command.ConflictInfo {
	changed := map[string]command.Change{}

	for _, ch := range intervening {
		prefix := kindPrefix(ch.Kind)
		if prefix != "track" && prefix != "clip" && prefix != "fx" && prefix != "marker" && prefix != "document" {
			continue
		}

		key := prefix + " " + ch.ID
		if _, seen := changed[key]; !seen {
			changed[key] = ch
		}
	}

	for _, op := range ops {
		if op.Op == "audio.set" || op.Op == "audio.create" {
			for _, ch := range intervening {
				if ch.Kind == KindDocumentUpdated {
					return &command.ConflictInfo{Collection: CollDocument, ID: ch.ID, Kind: ch.Kind}
				}
			}
		}

		for _, id := range referencedIDs(op.Args) {
			prefix, _, _ := strings.Cut(id, "_")

			kind := map[string]string{PrefixTrack: "track", PrefixClip: "clip", PrefixFx: "fx", PrefixMarker: "marker"}[prefix]
			if ch, ok := changed[kind+" "+id]; ok {
				return &command.ConflictInfo{Collection: objectPrefixes[prefix], ID: id, Kind: ch.Kind}
			}
		}
	}

	return nil
}

// referencedIDs lists the object identifiers found anywhere in an arguments value, in document order, without
// repeats.
func referencedIDs(args json.RawMessage) []string {
	if len(bytes.TrimSpace(args)) == 0 {
		return nil
	}

	var tr any

	dec := json.NewDecoder(bytes.NewReader(args))
	dec.UseNumber()

	if err := dec.Decode(&tr); err != nil {
		return nil
	}

	var ids []string

	var walk func(v any)

	walk = func(v any) {
		switch x := v.(type) {
		case string:
			prefix, _, ok := strings.Cut(x, "_")
			if ok && objectPrefixes[prefix] != "" && timeline.ValidID(prefix, x) && !slices.Contains(ids, x) {
				ids = append(ids, x)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		case map[string]any:
			for _, k := range slices.Sorted(maps.Keys(x)) {
				walk(x[k])
			}
		}
	}

	walk(tr)

	return ids
}
