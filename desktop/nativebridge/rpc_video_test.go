package nativebridge

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/service"
)

func TestNativeBridgeVideoEditorFlow(t *testing.T) {
	s := unlockSession(t)

	// 1. Standalone video session without a pre-created project.
	var standalone service.StandaloneVideoResult
	callOK(t, s, "video.standalone_create", service.StandaloneVideoCreateRequest{
		Name:   "Quick Edit",
		Preset: "9:16",
		FPS:    "30",
	}, &standalone)
	if standalone.ProjectID == "" || !standalone.Standalone {
		t.Fatalf("expected standalone video project, got %+v", standalone)
	}

	// 2. Edit batch: add a text track and a title item over service.Edit.
	var edited service.EditResult
	callOK(t, s, "video.edit", service.EditRequest{
		ProjectID:    standalone.ProjectID,
		BaseRevision: standalone.Revision,
		Operations: []command.Operation{
			{
				Op:   "track.add",
				Args: json.RawMessage(`{"kind":"visual","name":"Titles"}`),
			},
		},
	}, &edited)
	if edited.Revision <= standalone.Revision {
		t.Fatalf("expected revision advance, got %+v", edited)
	}

	// 3. Snap points, undo, redo, checkpoint, history, and revert.
	var snaps service.SnapPointsResult
	callOK(t, s, "video.snap_points", service.SnapPointsRequest{
		ProjectID: standalone.ProjectID,
	}, &snaps)

	var undone service.UndoResult
	callOK(t, s, "video.undo", service.UndoRequest{ProjectID: standalone.ProjectID}, &undone)
	if undone.Revision <= edited.Revision {
		t.Fatalf("expected undo revision advance, got %+v", undone)
	}

	var redone service.UndoResult
	callOK(t, s, "video.redo", service.UndoRequest{ProjectID: standalone.ProjectID}, &redone)
	if redone.Revision <= undone.Revision {
		t.Fatalf("expected redo revision advance, got %+v", redone)
	}

	var cp service.Checkpoint
	callOK(t, s, "video.checkpoint_create", service.CheckpointCreateRequest{
		ProjectID: standalone.ProjectID,
		Name:      "v1-rough-cut",
	}, &cp)
	if cp.Name != "v1-rough-cut" {
		t.Fatalf("unexpected checkpoint: %+v", cp)
	}

	var cps service.CheckpointListResult
	callOK(t, s, "video.checkpoint_list", service.CheckpointListRequest{
		ProjectID: standalone.ProjectID,
	}, &cps)
	if len(cps.Checkpoints) != 1 {
		t.Fatalf("expected 1 checkpoint, got %+v", cps)
	}

	var hist service.HistoryListResult
	callOK(t, s, "video.history_list", service.HistoryListRequest{
		ProjectID: standalone.ProjectID,
	}, &hist)
	if len(hist.Entries) == 0 {
		t.Fatal("expected history entries")
	}

	var reverted service.HistoryRevertResult
	callOK(t, s, "video.history_revert", service.HistoryRevertRequest{
		ProjectID:  standalone.ProjectID,
		Checkpoint: "v1-rough-cut",
	}, &reverted)

	// 4. Export presets and promote standalone session to a full project.
	var presets service.ExportPresetListResult
	callOK(t, s, "video.export_presets", service.ExportPresetListRequest{Codecs: true}, &presets)
	if len(presets.Presets) == 0 {
		t.Fatal("expected export presets")
	}

	var promoted service.ProjectUpdateResult
	callOK(t, s, "video.standalone_promote", service.StandalonePromoteRequest{
		ProjectID:   standalone.ProjectID,
		Name:        "Promoted Production",
		Description: "Promoted from a standalone native video editing session to a full project.",
		Kind:        "video",
		Goal: service.ProjectGoal{
			Specific:   "Export one final 9:16 vertical video episode",
			Measurable: "Deliver one edited MP4 ready for channel publishing",
			Achievable: "Edit and export locally inside Stuarty native desktop",
			Relevant:   "Serve our independent creator audience this season",
			TimeBound:  "Finish the complete edited cut before the end of the week",
			Due:        time.Now().AddDate(1, 0, 0).Format(time.DateOnly),
		},
	}, &promoted)
	if promoted.Name != "Promoted Production" {
		t.Fatalf("expected promoted project, got %+v", promoted)
	}
}
