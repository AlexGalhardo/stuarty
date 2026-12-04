package nativebridge

import (
	"encoding/json"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/service"
)

func TestNativeBridgeImageAndSoundFlow(t *testing.T) {
	s := unlockSession(t)

	// 1. Image Editor: create blank canvas, add text layer, undo/redo, checkpoint, export PNG.
	var img service.ImageCreateResult
	callOK(t, s, "image.create", service.ImageCreateRequest{
		Name:       "Thumbnail Hero",
		Width:      1280,
		Height:     720,
		Background: "#15161c",
	}, &img)
	if img.ImageID == "" {
		t.Fatal("expected image_id")
	}

	var imgEdit service.ImageEditResult
	callOK(t, s, "image.edit", service.ImageEditRequest{
		ImageID:      img.ImageID,
		BaseRevision: img.Revision,
		Operations: []command.Operation{
			{
				Op: "layer.add_text",
				Args: json.RawMessage(
					`{"text":"STUARTY NATIVE","style":{"font_family":"Inter","size":72,"color":"#FFFFFF"}}`,
				),
			},
		},
	}, &imgEdit)
	if imgEdit.Revision <= img.Revision {
		t.Fatalf("expected image revision advance, got %+v", imgEdit)
	}

	var imgUndo service.ImageStepResult
	callOK(t, s, "image.undo", service.ImageStepRequest{ImageID: img.ImageID}, &imgUndo)
	var imgRedo service.ImageStepResult
	callOK(t, s, "image.redo", service.ImageStepRequest{ImageID: img.ImageID}, &imgRedo)

	var imgCP service.Checkpoint
	callOK(t, s, "image.checkpoint_create", service.ImageCheckpointCreateRequest{
		ImageID: img.ImageID,
		Name:    "hero-v1",
	}, &imgCP)
	if imgCP.Name != "hero-v1" {
		t.Fatalf("unexpected image checkpoint: %+v", imgCP)
	}

	var imgExport service.ImageExportResult
	callOK(t, s, "image.export", service.ImageExportRequest{
		ImageID: img.ImageID,
		Format:  "png",
	}, &imgExport)
	if imgExport.Format != "png" || imgExport.Bytes == 0 {
		t.Fatalf("expected non-empty PNG export, got %+v", imgExport)
	}

	// 2. Sound Editor: create audio document, add track, undo/redo, checkpoint, history.
	var snd service.SoundCreateResult
	callOK(t, s, "sound.create", service.SoundCreateRequest{
		Name:       "Podcast Intro",
		SampleRate: 48000,
	}, &snd)
	if snd.SoundID == "" {
		t.Fatal("expected sound_id")
	}

	var sndEdit service.SoundEditResult
	callOK(t, s, "sound.edit", service.SoundEditRequest{
		SoundID:      snd.SoundID,
		BaseRevision: snd.Revision,
		Operations: []command.Operation{
			{
				Op:   "track.add",
				Args: json.RawMessage(`{"name":"Voice","kind":"voice"}`),
			},
		},
	}, &sndEdit)
	if sndEdit.Revision <= snd.Revision {
		t.Fatalf("expected sound revision advance, got %+v", sndEdit)
	}

	var sndUndo service.SoundStepResult
	callOK(t, s, "sound.undo", service.SoundStepRequest{SoundID: snd.SoundID}, &sndUndo)
	var sndRedo service.SoundStepResult
	callOK(t, s, "sound.redo", service.SoundStepRequest{SoundID: snd.SoundID}, &sndRedo)

	var sndCP service.Checkpoint
	callOK(t, s, "sound.checkpoint_create", service.SoundCheckpointCreateRequest{
		SoundID: snd.SoundID,
		Name:    "master-v1",
	}, &sndCP)
	if sndCP.Name != "master-v1" {
		t.Fatalf("unexpected sound checkpoint: %+v", sndCP)
	}

	var sndHist service.SoundHistoryResult
	callOK(t, s, "sound.history", service.SoundHistoryRequest{SoundID: snd.SoundID}, &sndHist)
	if len(sndHist.Entries) == 0 {
		t.Fatal("expected sound history entries")
	}
}
