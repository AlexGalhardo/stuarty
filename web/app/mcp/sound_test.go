package mcp

import (
	"strings"
	"testing"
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
