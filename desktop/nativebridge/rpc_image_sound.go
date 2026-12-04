package nativebridge

import (
	"bytes"
	"context"
	"encoding/base64"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/service"
)

type soundImportWAVRequest struct {
	Name      string `json:"name,omitempty"`
	ProjectID string `json:"project_id,omitempty"`
	WAVBase64 string `json:"wav_base64"`
}

func (s *session) callImageEditor(ctx context.Context, method, payload string) (any, bool, error) {
	svc := s.owner.Service
	switch method {
	case "image.create":
		return runRPC(payload, func(r service.ImageCreateRequest) (*service.ImageCreateResult, error) {
			return svc.ImageCreate(ctx, r)
		})
	case "image.list":
		return runRPC(payload, func(r service.ImageListRequest) (*service.ImageListResult, error) {
			return svc.ImageList(ctx, r)
		})
	case "image.describe":
		return runRPC(payload, func(r service.ImageDescribeRequest) (*service.ImageDescribeResult, error) {
			return svc.ImageDescribe(ctx, r)
		})
	case "image.edit":
		return runRPC(payload, func(r service.ImageEditRequest) (*service.ImageEditResult, error) {
			return svc.ImageEdit(ctx, r)
		})
	case "image.undo":
		return runRPC(payload, func(r service.ImageStepRequest) (*service.ImageStepResult, error) {
			return svc.ImageUndo(ctx, r)
		})
	case "image.redo":
		return runRPC(payload, func(r service.ImageStepRequest) (*service.ImageStepResult, error) {
			return svc.ImageRedo(ctx, r)
		})
	case "image.revert":
		return runRPC(payload, func(r service.ImageRevertRequest) (*service.ImageRevertResult, error) {
			return svc.ImageRevert(ctx, r)
		})
	case "image.diff":
		return runRPC(payload, func(r service.ImageDiffRequest) (*service.ImageDiffResult, error) {
			return svc.ImageDiff(ctx, r)
		})
	case "image.checkpoint_create":
		return runRPC(payload, func(r service.ImageCheckpointCreateRequest) (*service.Checkpoint, error) {
			return svc.ImageCheckpointCreate(ctx, r)
		})
	case "image.checkpoint_list":
		return runRPC(payload, func(r service.ImageCheckpointListRequest) (*service.ImageCheckpointListResult, error) {
			return svc.ImageCheckpointList(ctx, r)
		})
	case "image.export":
		return runRPC(payload, func(r service.ImageExportRequest) (*service.ImageExportResult, error) {
			return svc.ImageExport(ctx, r)
		})
	case "image.import":
		return runRPC(payload, func(r service.ImageImportRequest) (*service.ImageImportResult, error) {
			return svc.ImageImport(ctx, r)
		})
	case "image.open_from_asset":
		return runRPC(payload, func(r service.ImageOpenFromAssetRequest) (*service.ImageImportResult, error) {
			return svc.ImageOpenFromAsset(ctx, r)
		})
	case "image.frame":
		return runRPC(payload, func(r service.ImageFrameRequest) (*service.ImageFrameResult, error) {
			return svc.ImageFrame(ctx, r)
		})
	case "image.history":
		return runRPC(payload, func(r service.ImageHistoryRequest) (*service.ImageHistoryResult, error) {
			return svc.ImageHistory(ctx, r)
		})
	case "image.model_edit":
		return runRPC(payload, func(r service.ImageModelEditRequest) (*service.Job, error) {
			return svc.ImageModelEdit(ctx, r)
		})
	default:
		return nil, false, nil
	}
}

func (s *session) callSoundEditor(ctx context.Context, method, payload string) (any, bool, error) {
	svc := s.owner.Service
	switch method {
	case "sound.create":
		return runRPC(payload, func(r service.SoundCreateRequest) (*service.SoundCreateResult, error) {
			return svc.SoundCreate(ctx, r)
		})
	case "sound.list":
		return runRPC(payload, func(r service.SoundListRequest) (*service.SoundListResult, error) {
			return svc.SoundList(ctx, r)
		})
	case "sound.describe":
		return runRPC(payload, func(r service.SoundDescribeRequest) (*service.SoundDescribeResult, error) {
			return svc.SoundDescribe(ctx, r)
		})
	case "sound.edit":
		return runRPC(payload, func(r service.SoundEditRequest) (*service.SoundEditResult, error) {
			return svc.SoundEdit(ctx, r)
		})
	case "sound.undo":
		return runRPC(payload, func(r service.SoundStepRequest) (*service.SoundStepResult, error) {
			return svc.SoundUndo(ctx, r)
		})
	case "sound.redo":
		return runRPC(payload, func(r service.SoundStepRequest) (*service.SoundStepResult, error) {
			return svc.SoundRedo(ctx, r)
		})
	case "sound.revert":
		return runRPC(payload, func(r service.SoundRevertRequest) (*service.SoundRevertResult, error) {
			return svc.SoundRevert(ctx, r)
		})
	case "sound.diff":
		return runRPC(payload, func(r service.SoundDiffRequest) (*service.SoundDiffResult, error) {
			return svc.SoundDiff(ctx, r)
		})
	case "sound.checkpoint_create":
		return runRPC(payload, func(r service.SoundCheckpointCreateRequest) (*service.Checkpoint, error) {
			return svc.SoundCheckpointCreate(ctx, r)
		})
	case "sound.checkpoint_list":
		return runRPC(payload, func(r service.SoundCheckpointListRequest) (*service.SoundCheckpointListResult, error) {
			return svc.SoundCheckpointList(ctx, r)
		})
	case "sound.export":
		return runRPC(payload, func(r service.SoundExportRequest) (*service.SoundExportResult, error) {
			return svc.SoundExport(ctx, r)
		})
	case "sound.analyze":
		return runRPC(payload, func(r service.SoundAnalyzeRequest) (*service.SoundAnalyzeResult, error) {
			return svc.SoundAnalyze(ctx, r)
		})
	case "sound.waveform":
		return runRPC(payload, func(r service.SoundWaveformRequest) (*service.SoundWaveformResult, error) {
			return svc.SoundWaveform(ctx, r)
		})
	case "sound.spectrogram":
		return runRPC(payload, func(r service.SoundSpectrogramRequest) (*service.SoundSpectrogramResult, error) {
			return svc.SoundSpectrogram(ctx, r)
		})
	case "sound.history":
		return runRPC(payload, func(r service.SoundHistoryRequest) (*service.SoundHistoryResult, error) {
			return svc.SoundHistory(ctx, r)
		})
	case "sound.import_wav":
		return runRPC(payload, func(r soundImportWAVRequest) (*service.SoundCreateResult, error) {
			raw, err := base64.StdEncoding.DecodeString(r.WAVBase64)
			if err != nil {
				return nil, &service.Error{Code: command.CodeValidation, Message: "invalid base64 WAV"}
			}
			name := r.Name
			if name == "" {
				name = "take.wav"
			}
			return svc.SoundImportFile(ctx, service.SoundImportFileRequest{
				Name:      name,
				FileName:  name,
				ProjectID: r.ProjectID,
				Body:      bytes.NewReader(raw),
				Size:      int64(len(raw)),
			})
		})
	default:
		return nil, false, nil
	}
}
