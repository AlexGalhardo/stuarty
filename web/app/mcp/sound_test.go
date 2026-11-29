package mcp

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/service"
)

// TestSoundRoutesThroughTheDocumentTools: an audio document is made, edited, undone, checkpointed and read on the
// tools that serve documents (SDD-003 section 2.5.2); no tool was added for it.
func TestSoundRoutesThroughTheDocumentTools(t *testing.T) {
	t.Parallel()

	cs := connect(t, newService(t), Options{}, "claude-code")

	made := structured(
		t,
		ok(t, call(t, cs, "image", map[string]any{"domain": "audio", "action": "create", "name": "Take"})),
	)

	id, _ := made["sound_id"].(string)
	if !strings.HasPrefix(id, "aud_") {
		t.Fatalf("no sound id in %v", made)
	}

	rename := []any{map[string]any{"op": "audio.set", "args": map[string]any{"name": "Episode"}}}

	res := ok(t, call(t, cs, "edit", map[string]any{
		"domain": "audio", "image_id": id, "base_revision": 1, "operations": rename,
	}))
	if !strings.Contains(textOf(t, res), id) {
		t.Errorf("the edit said %q", textOf(t, res))
	}

	if shown := textOf(t, ok(t, call(t, cs, "image", map[string]any{
		"domain": "audio", "action": "show", "image_id": id,
	}))); !strings.Contains(shown, "Episode") {
		t.Errorf("the sound was not renamed: %q", shown)
	}

	if listed := textOf(
		t,
		ok(t, call(t, cs, "image", map[string]any{"domain": "audio", "action": "list"})),
	); !strings.Contains(
		listed,
		id,
	) {
		t.Errorf("the list has no %s: %q", id, listed)
	}

	ok(t, call(t, cs, "history", map[string]any{
		"domain": "audio", "image_id": id, "action": "checkpoint", "name": "first",
	}))

	if cps := textOf(t, ok(t, call(t, cs, "history", map[string]any{
		"domain": "audio", "image_id": id, "action": "checkpoints",
	}))); !strings.Contains(cps, "first") {
		t.Errorf("the checkpoints: %q", cps)
	}

	ok(t, call(t, cs, "history", map[string]any{"domain": "audio", "image_id": id, "action": "undo"}))

	// a call is one domain's: the project members, and a sound action the tool does not have, are refused.
	for name, tc := range map[string]struct {
		tool string
		args map[string]any
	}{
		"a project on an audio edit": {"edit", map[string]any{
			"domain": "audio", "image_id": id, "project_id": "prj_0000000001", "base_revision": 2, "operations": rename,
		}},
		"no id on an audio edit": {"edit", map[string]any{
			"domain": "audio", "base_revision": 2, "operations": rename,
		}},
		"a list on the history of a sound": {"history", map[string]any{"domain": "audio", "image_id": id, "action": "list"}},
		"a layer action on a sound":        {"image", map[string]any{"domain": "audio", "action": "import", "image_id": id}},
		"an unknown domain":                {"image", map[string]any{"domain": "video", "action": "list"}},
	} {
		if r := call(t, cs, tc.tool, tc.args); !r.IsError {
			t.Errorf("%s was accepted", name)
		}
	}
}

// TestSoundOptionsAreRefusedByName: `options` of the image tool carries the options HTTP and the CLI have as
// members; one the action does not use, an unknown one and a wrong type are refused with their name, and an image
// has no `options`.
func TestSoundOptionsAreRefusedByName(t *testing.T) {
	t.Parallel()

	cs := connect(t, newService(t), Options{}, "claude-code")

	ok(t, call(t, cs, "image", map[string]any{
		"domain": "audio", "action": "create", "name": "Take", "options": map[string]any{"sample_rate": 44100},
	}))

	ok(t, call(t, cs, "image", map[string]any{
		"domain": "audio", "action": "list", "options": map[string]any{"limit": 1},
	}))

	for name, tc := range map[string]map[string]any{
		"an export option on a list": {
			"domain": "audio", "action": "list", "options": map[string]any{"bit_depth": 16},
		},
		"an unknown option": {
			"domain": "audio", "action": "create", "options": map[string]any{"volume": 3},
		},
		"a wrong type": {
			"domain": "audio", "action": "create", "options": map[string]any{"sample_rate": "high"},
		},
		"options that are not an object": {"domain": "audio", "action": "list", "options": []any{1}},
		"options on an image":            {"domain": "image", "action": "list", "options": map[string]any{"limit": 1}},
	} {
		r := call(t, cs, "image", tc)
		if !r.IsError {
			t.Errorf("%s was accepted", name)
		}
	}

	// The first option that is refused, by name, is the one that is named.
	for path, options := range map[string]map[string]any{
		"options.bit_depth": {"to_library": true, "limit": 1, "bit_depth": 16},
		"options.limit":     {"limit": "many"},
		"options.cursor":    {"cursor": 3},
	} {
		text := textOf(t, call(t, cs, "image", map[string]any{
			"domain": "audio", "action": "list", "options": options,
		}))
		if !strings.Contains(text, path) || strings.Contains(text, "Go ") {
			t.Errorf("the refusal of %v does not say %s in plain words: %q", options, path, text)
		}
	}
}

// soundSpy keeps the requests of the sound operations that take options.
type soundSpy struct {
	service.Service

	create  service.SoundCreateRequest
	list    service.SoundListRequest
	export  service.SoundExportRequest
	analyze service.SoundAnalyzeRequest
}

func (s *soundSpy) SoundCreate(
	_ context.Context, r service.SoundCreateRequest,
) (*service.SoundCreateResult, error) {
	s.create = r

	return &service.SoundCreateResult{}, nil
}

func (s *soundSpy) SoundList(_ context.Context, r service.SoundListRequest) (*service.SoundListResult, error) {
	s.list = r

	return &service.SoundListResult{}, nil
}

func (s *soundSpy) SoundExport(
	_ context.Context, r service.SoundExportRequest,
) (*service.SoundExportResult, error) {
	s.export = r

	return &service.SoundExportResult{}, nil
}

func (s *soundSpy) SoundAnalyze(
	_ context.Context, r service.SoundAnalyzeRequest,
) (*service.SoundAnalyzeResult, error) {
	s.analyze = r

	return &service.SoundAnalyzeResult{}, nil
}

// Every option reaches the service: the four surfaces can only answer the same if none is dropped on the way, and a
// refused export or a blank sound would not show which tags or which range were lost.
func TestSoundOptionsReachTheService(t *testing.T) {
	t.Parallel()

	spy := &soundSpy{Service: newService(t)}
	cs := connect(t, spy, Options{}, "claude-code")
	vbr := 0

	for action, options := range map[string]map[string]any{
		"create": {"project_id": "prj_0000000001", "sample_rate": 44100, "wait_ms": 7, "id": "aud_aaaaaaaaaa"},
		"list":   {"project_id": "prj_0000000001", "cursor": "c", "limit": 3},
		"export": {
			"bit_depth": 16, "bitrate_kbps": 192, "vbr_quality": vbr, "title": "T", "artist": "A", "album": "B",
			"date": "2026", "comment": "C", "to_library": true,
		},
		"analyze": {"from": 480, "until": 960, "series": true, "fx_id": "afx_aaaaaaaaaa"},
	} {
		args := map[string]any{"domain": "audio", "action": action, "options": options}
		if action == "export" || action == "analyze" {
			args["image_id"] = "aud_aaaaaaaaaa"
		}

		call(t, cs, "image", args)
	}

	want := soundSpy{
		Service: spy.Service,
		create: service.SoundCreateRequest{
			ProjectID: "prj_0000000001", SampleRate: 44100, WaitMS: 7, ID: "aud_aaaaaaaaaa",
		},
		list: service.SoundListRequest{ProjectID: "prj_0000000001", Page: service.Page{Cursor: "c", Limit: 3}},
		export: service.SoundExportRequest{
			SoundID: "aud_aaaaaaaaaa", BitDepth: 16, BitrateKbps: 192, VBRQuality: &vbr, Title: "T", Artist: "A",
			Album: "B", Date: "2026", Comment: "C", ToLibrary: true,
		},
		analyze: service.SoundAnalyzeRequest{
			SoundID: "aud_aaaaaaaaaa", From: 480, Until: 960, Series: true, FxID: "afx_aaaaaaaaaa",
		},
	}
	if !reflect.DeepEqual(*spy, want) {
		t.Errorf("the requests are\n%+v\nwant\n%+v", *spy, want)
	}
}
