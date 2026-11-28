package cli

import (
	"context"

	"github.com/AlexGalhardo/stuarty/service"
)

// The stub of the purity test answers the sound operations too.

func (s stub) SoundCreate(context.Context, service.SoundCreateRequest) (*service.SoundCreateResult, error) {
	return reply[service.SoundCreateResult](s.err)
}

func (s stub) SoundList(context.Context, service.SoundListRequest) (*service.SoundListResult, error) {
	return reply[service.SoundListResult](s.err)
}

func (s stub) SoundDescribe(context.Context, service.SoundDescribeRequest) (*service.SoundDescribeResult, error) {
	return reply[service.SoundDescribeResult](s.err)
}

func (s stub) SoundEdit(context.Context, service.SoundEditRequest) (*service.SoundEditResult, error) {
	return reply[service.SoundEditResult](s.err)
}

func (s stub) SoundUndo(context.Context, service.SoundStepRequest) (*service.SoundStepResult, error) {
	return reply[service.SoundStepResult](s.err)
}

func (s stub) SoundRedo(context.Context, service.SoundStepRequest) (*service.SoundStepResult, error) {
	return reply[service.SoundStepResult](s.err)
}

func (s stub) SoundExport(context.Context, service.SoundExportRequest) (*service.SoundExportResult, error) {
	return reply[service.SoundExportResult](s.err)
}

func (s stub) SoundAnalyze(context.Context, service.SoundAnalyzeRequest) (*service.SoundAnalyzeResult, error) {
	return reply[service.SoundAnalyzeResult](s.err)
}

func (s stub) SoundRevert(context.Context, service.SoundRevertRequest) (*service.SoundRevertResult, error) {
	return reply[service.SoundRevertResult](s.err)
}

func (s stub) SoundDiff(context.Context, service.SoundDiffRequest) (*service.SoundDiffResult, error) {
	return reply[service.SoundDiffResult](s.err)
}

func (s stub) SoundCheckpointCreate(
	context.Context,
	service.SoundCheckpointCreateRequest,
) (*service.Checkpoint, error) {
	return reply[service.Checkpoint](s.err)
}

func (s stub) SoundCheckpointList(
	context.Context,
	service.SoundCheckpointListRequest,
) (*service.SoundCheckpointListResult, error) {
	return reply[service.SoundCheckpointListResult](s.err)
}

func (s stub) SoundCheckpointRename(
	context.Context,
	service.SoundCheckpointRenameRequest,
) (*service.Checkpoint, error) {
	return reply[service.Checkpoint](s.err)
}

func (s stub) SoundCheckpointRemove(
	context.Context,
	service.SoundCheckpointRemoveRequest,
) (*service.Checkpoint, error) {
	return reply[service.Checkpoint](s.err)
}
