package contract

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/service"
)

// The operations of an audio document (SDD-026 section 9) on the four drivers: the Service, the HTTP client, the
// MCP tools image, edit and history with domain audio (the id travels in image_id), and the sound:* commands.
// Revert, diff and the checkpoints are those of an image with the id of the sound.

func init() {
	for _, call := range []string{
		"SoundEdit", "SoundUndo", "SoundRedo", "SoundExport", "SoundCheckpointCreate", "SoundCheckpointRename",
		"SoundCheckpointRemove",
	} {
		renderedByAdapter[call] = true
	}
}

// TestSoundScenarioIsTheSameThroughEverySurface: a blank sound made, a track, a chapter and a loudness target
// added, a checkpoint, a stale base refused, the diff, undo, redo, a revert to the checkpoint, the rename and the
// removal of the checkpoint, the description, the analysis and an unknown id. The results are the same on the four
// surfaces.
func TestSoundScenarioIsTheSameThroughEverySurface(t *testing.T) {
	sameThroughEverySurface(t, "sound")
}

// The scenario above would pass if every surface answered nothing: this reads what the steps must hold.
func TestSoundScenarioSaysWhatItShould(t *testing.T) {
	steps, fixtures := loadScenario(t, "sound")
	got := run(t, newDirect(t), steps, fixtures)

	for i, want := range map[int][]string{
		0:  {`"sound_id":"aud_0000000001"`, `"revision":1`},
		2:  {`"applied":true`, `"revision":2`},
		3:  {`"revision":3`},
		4:  {`"name":"with intro"`, `"note":"the first chapter"`},
		9:  {`"kind":"undo"`},
		10: {`"kind":"redo"`},
		11: {`"applied":true`},
		14: {`"name":"Episode 12"`, `"revision":7`},
	} {
		for _, frag := range want {
			if !strings.Contains(got[i].result, frag) {
				t.Errorf("step %d (%s) lacks %s: %s", i, steps[i].Call, frag, got[i].result)
			}
		}
	}

	// The revert went back to the checkpoint: the chapter has its first name again and the target stayed.
	for _, frag := range []string{"Intro", "-16"} {
		if !strings.Contains(got[14].text, frag) {
			t.Errorf("step 14 (SoundDescribe) text lacks %s: %s", frag, got[14].text)
		}
	}

	for _, i := range []int{6, 16} {
		if got[i].fail == "" {
			t.Errorf("step %d (%s) was accepted", i, steps[i].Call)
		}
	}
}

// soundCall runs a step on a Service. ok is false when the step is not a sound operation.
func soundCall(ctx context.Context, svc service.Service, s step) (res any, ok bool, err error) {
	switch s.Call {
	case "SoundCreate":
		res, err = invoke(ctx, s, svc.SoundCreate)
	case "SoundList":
		res, err = invoke(ctx, s, svc.SoundList)
	case "SoundDescribe":
		res, err = invoke(ctx, s, svc.SoundDescribe)
	case "SoundEdit":
		res, err = invoke(ctx, s, svc.SoundEdit)
	case "SoundUndo":
		res, err = invoke(ctx, s, svc.SoundUndo)
	case "SoundRedo":
		res, err = invoke(ctx, s, svc.SoundRedo)
	case "SoundExport":
		res, err = invoke(ctx, s, svc.SoundExport)
	case "SoundAnalyze":
		res, err = invoke(ctx, s, svc.SoundAnalyze)
	case "SoundRevert":
		res, err = invoke(ctx, s, svc.SoundRevert)
	case "SoundDiff":
		res, err = invoke(ctx, s, svc.SoundDiff)
	case "SoundCheckpointCreate":
		res, err = invoke(ctx, s, svc.SoundCheckpointCreate)
	case "SoundCheckpointList":
		res, err = invoke(ctx, s, svc.SoundCheckpointList)
	case "SoundCheckpointRename":
		res, err = invoke(ctx, s, svc.SoundCheckpointRename)
	case "SoundCheckpointRemove":
		res, err = invoke(ctx, s, svc.SoundCheckpointRemove)
	default:
		return nil, false, nil
	}

	return res, true, err
}

// soundStep is every member a step of a sound operation can carry, as the Service names them.
type soundStep struct {
	SoundID        string          `json:"sound_id"`
	Name           string          `json:"name"`
	Hash           string          `json:"hash"`
	Path           string          `json:"path"`
	ProjectID      string          `json:"project_id"`
	SampleRate     int64           `json:"sample_rate"`
	BaseRevision   int64           `json:"base_revision"`
	Operations     json.RawMessage `json:"operations"`
	IdempotencyKey string          `json:"idempotency_key"`
	DryRun         bool            `json:"dry_run"`
	Format         string          `json:"format"`
	BitDepth       int64           `json:"bit_depth"`
	BitrateKbps    int64           `json:"bitrate_kbps"`
	VBRQuality     *int64          `json:"vbr_quality"`
	Title          string          `json:"title"`
	Artist         string          `json:"artist"`
	Album          string          `json:"album"`
	Date           string          `json:"date"`
	Comment        string          `json:"comment"`
	WaitMS         int64           `json:"wait_ms"`
	ID             string          `json:"id"`
	Cursor         string          `json:"cursor"`
	Limit          int64           `json:"limit"`
	ToLibrary      bool            `json:"to_library"`
	Series         bool            `json:"series"`
	FxID           string          `json:"fx_id"`
	Revision       int64           `json:"revision"`
	Checkpoint     string          `json:"checkpoint"`
	From           int64           `json:"from"`
	FromCheckpoint string          `json:"from_checkpoint"`
	Until          int64           `json:"until"`
	NewName        string          `json:"new_name"`
	Note           *string         `json:"note"`
}

func readSoundStep(s step) (soundStep, error) {
	var a soundStep

	if len(s.Args) > 0 {
		if err := json.Unmarshal(s.Args, &a); err != nil {
			return a, err
		}
	}

	return a, nil
}

var soundImageActions = map[string]string{
	"SoundCreate": "create", "SoundList": "list", "SoundDescribe": "show", "SoundExport": "export",
	"SoundAnalyze": "analyze",
}

var soundHistoryActions = map[string]string{
	"SoundUndo": "undo", "SoundRedo": "redo", "SoundRevert": "revert", "SoundDiff": "diff",
	"SoundCheckpointList": "checkpoints", "SoundCheckpointCreate": "checkpoint",
	"SoundCheckpointRename": "rename_checkpoint", "SoundCheckpointRemove": "remove_checkpoint",
}

// soundTool maps a step to a call of an MCP tool with domain audio. A member the tool does not carry for that
// action (a base_revision on the history tool) is not encodable and fails the step.
func soundTool(s step) (tool string, args map[string]any, ok bool, err error) {
	if !strings.HasPrefix(s.Call, "Sound") {
		return "", nil, false, nil
	}

	a, err := readSoundStep(s)
	if err != nil {
		return "", nil, true, err
	}

	args = map[string]any{"domain": "audio"}
	set := func(k string, v any) {
		switch x := v.(type) {
		case string:
			if x != "" {
				args[k] = x
			}
		case int64:
			if x != 0 {
				args[k] = x
			}
		case bool:
			if x {
				args[k] = x
			}
		}
	}

	set("image_id", a.SoundID)

	if action, image := soundImageActions[s.Call]; image {
		args["action"] = action

		if opts := soundToolOptions(a); len(opts) > 0 {
			args["options"] = opts
		}

		set("name", a.Name)
		set("hash", a.Hash)
		set("path", a.Path)
		set("format", a.Format)

		return "image", args, true, nil
	}

	if s.Call == "SoundEdit" {
		set("base_revision", a.BaseRevision)
		set("idempotency_key", a.IdempotencyKey)
		set("dry_run", a.DryRun)

		if len(a.Operations) > 0 {
			args["operations"] = a.Operations
		}

		return "edit", args, true, nil
	}

	action, history := soundHistoryActions[s.Call]
	if !history {
		return "", nil, false, nil
	}

	args["action"] = action

	switch s.Call {
	case "SoundUndo", "SoundRedo":
		set("dry_run", a.DryRun)
	case "SoundRevert":
		set("revision", a.Revision)
		set("name", a.Checkpoint)
		set("dry_run", a.DryRun)
	case "SoundDiff":
		set("revision", a.From)
		set("name", a.FromCheckpoint)
		set("until", a.Until)
	case "SoundCheckpointCreate":
		set("name", a.Name)
		set("revision", a.Revision)
	case "SoundCheckpointRename":
		set("name", a.Name)
		set("new_name", a.NewName)
	case "SoundCheckpointRemove":
		set("name", a.Name)
	}

	if a.Note != nil {
		set("note", *a.Note)
	}

	if a.BaseRevision != 0 {
		return "", nil, true, errNoBaseOnTools
	}

	return "history", args, true, nil
}

// soundToolOptions are the members of a step that the image tool carries in its `options` object.
func soundToolOptions(a soundStep) map[string]any {
	opts := map[string]any{}
	set := func(k string, v any) {
		switch x := v.(type) {
		case string:
			if x != "" {
				opts[k] = x
			}
		case int64:
			if x != 0 {
				opts[k] = x
			}
		case bool:
			if x {
				opts[k] = x
			}
		}
	}

	set("project_id", a.ProjectID)
	set("sample_rate", a.SampleRate)
	set("wait_ms", a.WaitMS)
	set("id", a.ID)
	set("cursor", a.Cursor)
	set("limit", a.Limit)
	set("bit_depth", a.BitDepth)
	set("bitrate_kbps", a.BitrateKbps)
	set("title", a.Title)
	set("artist", a.Artist)
	set("album", a.Album)
	set("date", a.Date)
	set("comment", a.Comment)
	set("to_library", a.ToLibrary)
	set("series", a.Series)
	set("fx_id", a.FxID)
	set("from", a.From)
	set("until", a.Until)

	if a.VBRQuality != nil {
		opts["vbr_quality"] = *a.VBRQuality
	}

	return opts
}

// soundCommand maps a step to a sound:* command of the CLI.
func soundCommand(s step) (name string, argv []string, stdin string, ok bool, err error) {
	if !strings.HasPrefix(s.Call, "Sound") {
		return "", nil, "", false, nil
	}

	a, err := readSoundStep(s)
	if err != nil {
		return "", nil, "", true, err
	}

	flag := func(k, v string) {
		if v != "" {
			argv = append(argv, "--"+k, v)
		}
	}
	number := func(k string, n int64) {
		if n != 0 {
			flag(k, strconv.FormatInt(n, 10))
		}
	}
	boolean := func(k string, b bool) {
		if b {
			argv = append(argv, "--"+k)
		}
	}

	switch s.Call {
	case "SoundCreate":
		flag("name", a.Name)
		flag("hash", a.Hash)
		flag("path", a.Path)
		flag("project", a.ProjectID)
		number("rate", a.SampleRate)
		number("wait-ms", a.WaitMS)
		flag("id", a.ID)

		return "sound:create", argv, "", true, nil
	case "SoundList":
		flag("project", a.ProjectID)
		flag("cursor", a.Cursor)
		number("limit", a.Limit)

		return "sound:list", argv, "", true, nil
	case "SoundEdit":
		return "sound:edit", []string{a.SoundID, "--ops", "-"}, withoutKey(s.Args, "sound_id"), true, nil
	}

	argv = []string{a.SoundID}

	switch s.Call {
	case "SoundDescribe":
		return "sound:show", argv, "", true, nil
	case "SoundUndo", "SoundRedo":
		boolean("dry-run", a.DryRun)

		return "sound:" + strings.ToLower(strings.TrimPrefix(s.Call, "Sound")), argv, "", true, nil
	case "SoundExport":
		flag("format", a.Format)
		number("depth", a.BitDepth)
		number("bitrate", a.BitrateKbps)
		flag("title", a.Title)
		flag("artist", a.Artist)
		flag("album", a.Album)
		flag("date", a.Date)
		flag("comment", a.Comment)

		if a.VBRQuality != nil {
			flag("vbr", strconv.FormatInt(*a.VBRQuality, 10))
		}

		boolean("to-library", a.ToLibrary)

		return "sound:export", argv, "", true, nil
	case "SoundAnalyze":
		flag("fx", a.FxID)
		boolean("series", a.Series)
		number("from", a.From)
		number("until", a.Until)

		return "sound:analyze", argv, "", true, nil
	case "SoundRevert":
		number("revision", a.Revision)
		flag("checkpoint", a.Checkpoint)
		number("base", a.BaseRevision)
		boolean("dry-run", a.DryRun)

		return "sound:revert", argv, "", true, nil
	case "SoundDiff":
		number("from", a.From)
		flag("from-checkpoint", a.FromCheckpoint)
		number("until", a.Until)

		return "sound:diff", argv, "", true, nil
	case "SoundCheckpointList":
		return "sound:checkpoint:list", argv, "", true, nil
	case "SoundCheckpointCreate":
		flag("name", a.Name)
		number("revision", a.Revision)

		if a.Note != nil {
			argv = append(argv, "--note", *a.Note)
		}

		return "sound:checkpoint:create", argv, "", true, nil
	case "SoundCheckpointRename":
		flag("name", a.Name)
		flag("new-name", a.NewName)

		if a.Note != nil {
			argv = append(argv, "--note", *a.Note)
		}

		return "sound:checkpoint:rename", argv, "", true, nil
	case "SoundCheckpointRemove":
		flag("name", a.Name)

		return "sound:checkpoint:remove", argv, "", true, nil
	}

	return "", nil, "", false, nil
}

// TestSoundOptionsAreTheSameThroughEverySurface: the options that HTTP and the CLI carry as members (the sample
// rate, the page, the series, the effect of the analysis, the bit depth, the bit rate, the VBR quality, the tags
// and to_library) travel in the `options` object of the image tool, and the four surfaces answer the same.
func TestSoundOptionsAreTheSameThroughEverySurface(t *testing.T) {
	sameThroughEverySurface(t, "sound-options")
}

// A surface that dropped an option would answer a default instead: this reads what the options must change.
func TestSoundOptionsSayWhatTheyShould(t *testing.T) {
	steps, fixtures := loadScenario(t, "sound-options")
	got := run(t, newDirect(t), steps, fixtures)

	if !strings.Contains(got[0].result, `"sample_rate":44100`) && !strings.Contains(got[0].text, "44100") {
		t.Errorf("step 0 did not keep the sample rate: %s", got[0].result)
	}

	if strings.Count(got[2].result, `"sound_id"`) != 1 {
		t.Errorf("step 2 did not page to one sound: %s", got[2].result)
	}

	for _, i := range []int{3, 6, 7, 8, 9} {
		if got[i].fail == "" {
			t.Errorf("step %d (%s) was accepted", i, steps[i].Call)
		}
	}
}
