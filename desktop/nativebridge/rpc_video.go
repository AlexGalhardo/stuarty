package nativebridge

import (
	"context"

	"github.com/AlexGalhardo/stuarty/service"
)

func (s *session) callVideoEditor(ctx context.Context, method, payload string) (any, bool, error) {
	svc := s.owner.Service
	switch method {
	case "video.standalone_list":
		return runRPC(payload, func(r service.StandaloneVideoListRequest) (*service.ProjectListResult, error) {
			return svc.StandaloneVideoList(ctx, r)
		})
	case "video.standalone_create":
		return runRPC(payload, func(r service.StandaloneVideoCreateRequest) (*service.StandaloneVideoResult, error) {
			return svc.StandaloneVideoCreate(ctx, r)
		})
	case "video.standalone_promote":
		return runRPC(payload, func(r service.StandalonePromoteRequest) (*service.ProjectUpdateResult, error) {
			return svc.StandalonePromote(ctx, r)
		})
	case "video.edit":
		return runRPC(payload, func(r service.EditRequest) (*service.EditResult, error) {
			return svc.Edit(ctx, r)
		})
	case "video.undo":
		return runRPC(payload, func(r service.UndoRequest) (*service.UndoResult, error) {
			return svc.Undo(ctx, r)
		})
	case "video.redo":
		return runRPC(payload, func(r service.UndoRequest) (*service.UndoResult, error) {
			return svc.Redo(ctx, r)
		})
	case "video.snap_points":
		return runRPC(payload, func(r service.SnapPointsRequest) (*service.SnapPointsResult, error) {
			return svc.SnapPoints(ctx, r)
		})
	case "video.history_list":
		return runRPC(payload, func(r service.HistoryListRequest) (*service.HistoryListResult, error) {
			return svc.HistoryList(ctx, r)
		})
	case "video.history_revert":
		return runRPC(payload, func(r service.HistoryRevertRequest) (*service.HistoryRevertResult, error) {
			return svc.HistoryRevert(ctx, r)
		})
	case "video.history_diff":
		return runRPC(payload, func(r service.HistoryDiffRequest) (*service.HistoryDiffResult, error) {
			return svc.HistoryDiff(ctx, r)
		})
	default:
		return s.callVideoEditorMore(ctx, method, payload)
	}
}

func (s *session) callVideoEditorMore(ctx context.Context, method, payload string) (any, bool, error) {
	svc := s.owner.Service
	switch method {
	case "video.checkpoint_create":
		return runRPC(payload, func(r service.CheckpointCreateRequest) (*service.Checkpoint, error) {
			return svc.CheckpointCreate(ctx, r)
		})
	case "video.checkpoint_list":
		return runRPC(payload, func(r service.CheckpointListRequest) (*service.CheckpointListResult, error) {
			return svc.CheckpointList(ctx, r)
		})
	case "video.checkpoint_rename":
		return runRPC(payload, func(r service.CheckpointRenameRequest) (*service.Checkpoint, error) {
			return svc.CheckpointRename(ctx, r)
		})
	case "video.checkpoint_remove":
		return runRPC(payload, func(r service.CheckpointRemoveRequest) (*service.Checkpoint, error) {
			return svc.CheckpointRemove(ctx, r)
		})
	case "video.transcript_view":
		return runRPC(payload, func(r service.TranscriptViewRequest) (*service.TranscriptViewResult, error) {
			return svc.TranscriptView(ctx, r)
		})
	case "video.transcript_fillers":
		return runRPC(payload, func(r service.TranscriptDetectRequest) (*service.TranscriptDetectResult, error) {
			return svc.TranscriptDetectFillers(ctx, r)
		})
	case "video.export_presets":
		return runRPC(payload, func(r service.ExportPresetListRequest) (*service.ExportPresetListResult, error) {
			return svc.ExportPresetList(ctx, r)
		})
	case "video.export_check":
		return runRPC(payload, func(r service.ExportCheckRequest) (*service.ExportCheckResult, error) {
			return svc.ExportCheck(ctx, r)
		})
	case "video.export_batch":
		return runRPC(payload, func(r service.ExportBatchRequest) (*service.Job, error) {
			return svc.ExportBatch(ctx, r)
		})
	case "job.start":
		return runRPC(payload, func(r service.JobStartRequest) (*service.Job, error) {
			return svc.JobStart(ctx, r)
		})
	case "job.list":
		return runRPC(payload, func(r service.JobListRequest) (*service.JobListResult, error) {
			return svc.JobList(ctx, r)
		})
	case "job.get":
		return runRPC(payload, func(r service.JobGetRequest) (*service.Job, error) {
			return svc.JobGet(ctx, r)
		})
	case "job.cancel":
		return runRPC(payload, func(r service.JobCancelRequest) (*service.Job, error) {
			return svc.JobCancel(ctx, r)
		})
	default:
		return nil, false, nil
	}
}
