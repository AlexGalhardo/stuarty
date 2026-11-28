package audio

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/AlexGalhardo/stuarty/core/command"
)

// Decode reads a stored document: unknown fields are an error, so a document of a newer schema is not half read.
func Decode(raw []byte) (*Document, error) {
	var d Document

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&d); err != nil {
		return nil, err
	}

	if d.Tracks == nil {
		d.Tracks = []Track{}
	}

	if d.Markers == nil {
		d.Markers = []Marker{}
	}

	return &d, nil
}

// Diff is the change that turns document a into document b, in the form of a batch diff (SDD-002 A.5). It reads the
// two documents and never a log, so it is the same whatever sequence of edits, undos and redos led to them.
func Diff(a, b *Document) []command.Change {
	changes, _ := Compare(a, b)

	return changes
}

func show(v any) string {
	switch x := v.(type) {
	case nil:
		return "none"
	case string:
		return quote(x)
	case json.Number:
		return x.String()
	case map[string]any, []any:
		raw, err := json.Marshal(x)
		if err != nil {
			return fmt.Sprint(v)
		}

		return command.Compact(string(raw), 80)
	}

	return fmt.Sprint(v)
}

func pairs(changes map[string]command.Pair) string {
	keys := make([]string, 0, len(changes))
	for k := range changes {
		keys = append(keys, k)
	}

	slices.Sort(keys)

	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s %s -> %s", k, show(changes[k][0]), show(changes[k][1]))
	}

	return strings.Join(parts, ", ")
}

func nameOf(ch command.Change) string {
	if n, ok := ch.Object["name"].(string); ok {
		return " " + quote(n)
	}

	return ""
}

func line(ch command.Change) (verb, noun, text string) {
	noun = kindPrefix(ch.Kind)

	switch {
	case strings.HasSuffix(ch.Kind, ".added"):
		return "added", noun, fmt.Sprintf("%s %s added%s", noun, ch.ID, nameOf(ch))
	case strings.HasSuffix(ch.Kind, ".removed"):
		return "removed", noun, fmt.Sprintf("%s %s removed%s", noun, ch.ID, nameOf(ch))
	}

	return "changed", noun, fmt.Sprintf("%s %s: %s", noun, ch.ID, pairs(ch.Changes))
}

// DescribeDiff is one line per change of a batch, in English, for the result of an edit and the history.
func DescribeDiff(_ *Document, diff []command.Change) string {
	if len(diff) == 0 {
		return "nothing changed"
	}

	lines := make([]string, len(diff))
	for i, ch := range diff {
		_, _, lines[i] = line(ch)
	}

	return strings.Join(lines, "\n")
}

// DiffEntries is Diff with each change classified and described, the most significant first.
func DiffEntries(a, b *Document) []command.DiffEntry {
	changes := Diff(a, b)
	out := make([]command.DiffEntry, 0, len(changes))

	for _, ch := range changes {
		verb, noun, text := line(ch)

		weight := 1

		switch noun {
		case "clip", "track":
			weight = 3
		case "fx", "marker":
			weight = 2
		}

		if verb == "changed" {
			weight--
		}

		out = append(out, command.DiffEntry{Verb: verb, Noun: noun, Change: ch, Weight: weight, Line: text})
	}

	slices.SortStableFunc(out, func(x, y command.DiffEntry) int {
		if x.Weight != y.Weight {
			return y.Weight - x.Weight
		}

		if c := strings.Compare(x.Change.Kind, y.Change.Kind); c != 0 {
			return c
		}

		return strings.Compare(x.Change.ID, y.Change.ID)
	})

	return out
}
