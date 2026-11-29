package mcp

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/service"
)

// The audio documents of SDD-026 on the tools that already serve documents (SDD-003 section 2.5.2): no tool is
// added, because the budget of NFR-020 has no room for a 22nd.

// soundMembers are the members each action of the image tool uses with domain=audio: the others are refused and
// the required ones must be there.
var soundMembers = map[string]struct{ required, optional []string }{
	"create":  {nil, []string{"name", "hash", "path", "options"}},
	"list":    {nil, []string{"options"}},
	"show":    {[]string{"image_id"}, nil},
	"edit":    {[]string{"image_id", "base_revision", "operations"}, []string{"idempotency_key", "dry_run"}},
	"undo":    {[]string{"image_id"}, []string{"dry_run"}},
	"redo":    {[]string{"image_id"}, []string{"dry_run"}},
	"export":  {[]string{"image_id"}, []string{"format", "options"}},
	"analyze": {[]string{"image_id"}, []string{"options"}},
}

func checkSoundMembers(action string, raw json.RawMessage) error {
	want, known := soundMembers[action]
	if !known {
		return &service.Error{
			Code: command.CodeValidation, Path: "action", Message: "action " + action + " is not a sound action.",
			Hint: "use create, list, show, edit, undo, redo, export or analyze",
		}
	}

	var given map[string]json.RawMessage
	if err := json.Unmarshal(raw, &given); err != nil {
		return &service.Error{Code: command.CodeValidation, Message: "the arguments are not valid."}
	}

	for name := range given {
		if name != "action" && name != "domain" && !slices.Contains(want.required, name) &&
			!slices.Contains(want.optional, name) {
			return &service.Error{
				Code: command.CodeValidation, Path: name, Message: name + " is not used by the action " + action + ".",
			}
		}
	}

	for _, name := range want.required {
		if _, ok := given[name]; !ok {
			return &service.Error{
				Code: command.CodeValidation, Path: name, Message: name + " is required by the action " + action + ".",
			}
		}
	}

	return nil
}

// soundTool is the image tool in the domain audio.
func soundTool(ctx context.Context, svc service.Service, raw json.RawMessage, in *imageArgs) (*toolOutput, error) {
	if err := checkSoundMembers(in.Action, raw); err != nil {
		return nil, err
	}

	opts, err := parseSoundOptions(in.Action, in.Options)
	if err != nil {
		return nil, err
	}

	switch in.Action {
	case "create":
		res, err := svc.SoundCreate(ctx, service.SoundCreateRequest{
			Name: in.Name, Hash: in.Hash, Path: in.Path, ProjectID: opts.ProjectID, SampleRate: opts.SampleRate,
			WaitMS: opts.WaitMS, ID: opts.ID,
		})
		if err != nil {
			return nil, err
		}

		return &toolOutput{value: res, text: res.Text}, nil
	case "list":
		res, err := svc.SoundList(ctx, service.SoundListRequest{
			ProjectID: opts.ProjectID, Cursor: opts.Cursor, Limit: opts.Limit,
		})
		if err != nil {
			return nil, err
		}

		return &toolOutput{value: res, text: res.Text}, nil
	case "show":
		res, err := svc.SoundDescribe(ctx, service.SoundDescribeRequest{SoundID: in.ImageID})
		if err != nil {
			return nil, err
		}

		return &toolOutput{value: res, text: res.Text}, nil
	case "edit":
		return soundEdit(ctx, svc, in.ImageID, in.BaseRevision, in.Operations, in.IdempotencyKey, in.DryRun)
	case "undo", "redo":
		req := service.SoundStepRequest{SoundID: in.ImageID, DryRun: in.DryRun}

		var (
			res *service.SoundStepResult
			err error
		)

		if in.Action == "undo" {
			res, err = svc.SoundUndo(ctx, req)
		} else {
			res, err = svc.SoundRedo(ctx, req)
		}

		if err != nil {
			return nil, err
		}

		return &toolOutput{value: res, text: service.SoundStepText(res)}, nil
	case "analyze":
		res, err := svc.SoundAnalyze(ctx, service.SoundAnalyzeRequest{
			SoundID: in.ImageID, From: opts.From, Until: opts.Until, Series: opts.Series, FxID: opts.FxID,
		})
		if err != nil {
			return nil, err
		}

		return &toolOutput{value: res, text: res.Text}, nil
	}

	res, err := svc.SoundExport(ctx, service.SoundExportRequest{
		SoundID: in.ImageID, Format: in.Format, BitDepth: opts.BitDepth, BitrateKbps: opts.BitrateKbps,
		VBRQuality: opts.VBRQuality, Title: opts.Title, Artist: opts.Artist, Album: opts.Album, Date: opts.Date,
		Comment: opts.Comment, ToLibrary: opts.ToLibrary,
	})
	if err != nil {
		return nil, err
	}

	return &toolOutput{value: res, text: service.SoundExportText(res)}, nil
}

// soundEdit is the edit tool in the domain audio, and the edit action of the image tool.
func soundEdit(
	ctx context.Context, svc service.Service, id string, base int64, ops []command.Operation, key string, dry bool,
) (*toolOutput, error) {
	res, err := svc.SoundEdit(ctx, service.SoundEditRequest{
		SoundID: id, BaseRevision: base, Operations: ops, IdempotencyKey: key, DryRun: dry,
	})
	if err != nil {
		return nil, err
	}

	return &toolOutput{value: res, text: service.SoundEditText(res)}, nil
}

// soundHistory is the history tool in the domain audio: undo, redo, revert, the diff and the checkpoints. The
// members an action does not use are refused; an undo and a redo take dry_run on a sound.
func soundHistory(ctx context.Context, svc service.Service, raw json.RawMessage, in *historyArgs) (*toolOutput, error) {
	uses, known := historyMembers[in.Action]
	if !known || in.Action == "list" {
		return nil, &service.Error{
			Code: command.CodeValidation, Path: "action", Message: "a sound has no change log to list on this tool.",
			Hint: "use undo, redo, revert, diff, checkpoints, checkpoint, rename_checkpoint or remove_checkpoint " +
				"with domain audio",
		}
	}

	refused := []string{"project_id", "timeline_id"}

	for _, name := range historyMemberNames {
		if name == "image_id" || name == "project_id" || name == "timeline_id" {
			continue
		}

		if !slices.Contains(uses, name) {
			refused = append(refused, name)
		}
	}

	if err := checkMembers("history", command.DomainAudio, raw, []string{"image_id"}, refused); err != nil {
		return nil, err
	}

	switch in.Action {
	case "undo", "redo":
		req := service.SoundStepRequest{SoundID: in.ImageID, DryRun: in.DryRun}

		var (
			res *service.SoundStepResult
			err error
		)

		if in.Action == "undo" {
			res, err = svc.SoundUndo(ctx, req)
		} else {
			res, err = svc.SoundRedo(ctx, req)
		}

		if err != nil {
			return nil, err
		}

		return &toolOutput{value: res, text: service.SoundStepText(res)}, nil
	case "revert":
		res, err := svc.SoundRevert(ctx, service.SoundRevertRequest{
			SoundID: in.ImageID, Revision: in.Revision, Checkpoint: in.Name, DryRun: in.DryRun,
		})
		if err != nil {
			return nil, err
		}

		return &toolOutput{value: res, text: res.Text}, nil
	case "diff":
		res, err := svc.SoundDiff(ctx, service.SoundDiffRequest{
			SoundID: in.ImageID, From: in.Revision, FromCheckpoint: in.Name, Until: in.Until,
		})
		if err != nil {
			return nil, err
		}

		return &toolOutput{value: res, text: res.Text}, nil
	}

	return soundCheckpointAction(ctx, svc, in)
}

func soundCheckpointAction(ctx context.Context, svc service.Service, in *historyArgs) (*toolOutput, error) {
	var (
		cp    *service.Checkpoint
		err   error
		state string
	)

	switch in.Action {
	case "checkpoints":
		res, lerr := svc.SoundCheckpointList(ctx, service.SoundCheckpointListRequest{SoundID: in.ImageID})
		if lerr != nil {
			return nil, lerr
		}

		return &toolOutput{value: res, text: res.Text}, nil
	case "checkpoint":
		state = "created"
		cp, err = svc.SoundCheckpointCreate(ctx, service.SoundCheckpointCreateRequest{
			SoundID: in.ImageID, Name: in.Name, Note: in.Note, Revision: in.Revision,
		})
	case "rename_checkpoint":
		state = "renamed"
		req := service.SoundCheckpointRenameRequest{SoundID: in.ImageID, Name: in.Name, NewName: in.NewName}

		if in.Note != "" {
			req.Note = &in.Note
		}

		cp, err = svc.SoundCheckpointRename(ctx, req)
	default:
		state = "removed"
		cp, err = svc.SoundCheckpointRemove(
			ctx,
			service.SoundCheckpointRemoveRequest{SoundID: in.ImageID, Name: in.Name},
		)
	}

	if err != nil {
		return nil, err
	}

	return &toolOutput{value: cp, text: service.CheckpointText(state, cp)}, nil
}
