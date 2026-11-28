package service

import (
	"context"
	"fmt"

	coreaudio "github.com/AlexGalhardo/stuarty/core/audio"
	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/service/textview"
)

// The revert, the checkpoints, the diff and the log of an audio document (SDD-026 section 4): those of the image and
// the timeline, with the same code and the same rules.

const (
	soundNoun           = "sound"
	soundRevertOp       = "audio.revert"
	defaultSoundHistory = 30
	maxSoundHistory     = 100
)

// SoundRevert takes a sound back to the document it had at a revision, as one new revision of the caller.
func (s *svc) SoundRevert(ctx context.Context, req SoundRevertRequest) (*SoundRevertResult, error) {
	c, err := s.soundAuthorize(ctx, "SoundRevert")
	if err != nil {
		return nil, err
	}

	if (req.Revision != 0) == (req.Checkpoint != "") {
		return nil, newError(command.CodeValidation, "name one revision to go back to: revision or checkpoint.").
			withPath("revision").withHint("send revision, or checkpoint with the name of a checkpoint")
	}

	if req.BaseRevision < 0 {
		return nil, newError(command.CodeValidation, "base_revision is %d; it cannot be negative.", req.BaseRevision).
			withPath("base_revision")
	}

	if derr := s.checkDisk(); derr != nil && !req.DryRun {
		return nil, forCaller(c, derr)
	}

	var res *SoundRevertResult

	err = s.store.Write(ctx, func(ctx context.Context, tx Tx) error {
		row, doc, lerr := s.loadSound(ctx, tx.Sounds(), c, req.SoundID)
		if lerr != nil {
			return lerr
		}

		target, terr := revertTarget(ctx, tx.SoundCheckpoints(), soundNoun, row.ID, req.Revision, req.Checkpoint)
		if terr != nil {
			return terr
		}

		want, rerr := s.soundAt(ctx, tx.Sounds(), row.ID, doc, row.Revision, target, "revision")
		if rerr != nil {
			return rerr
		}

		out := coreaudio.Revert(doc, want)

		base, berr := s.checkSoundRevertBase(ctx, tx, c.Actor, &req, row.Revision, doc, &out)
		if berr != nil {
			return berr
		}

		edit := SoundEditRequest{SoundID: row.ID, BaseRevision: base}
		er := s.soundEditResult(ctx, c.Actor, &edit, row.Revision, doc, &out)
		er.Effective = []OpEffect{}
		res = &SoundRevertResult{SoundEditResult: *er, Kind: "revert", Target: target}

		switch {
		case out.NoOp():
			res.Applied, res.DryRun, res.Same = false, req.DryRun, true
			res.Text = soundRevertText(res)

			return nil
		case req.DryRun:
			res.Revision, res.Applied, res.DryRun = row.Revision+1, false, true
			res.Text = soundRevertText(res)

			return nil
		}

		ops := []command.Operation{{Op: soundRevertOp, Args: marshalOr(map[string]int64{"revision": target})}}

		rev, err := s.commitSound(ctx, tx, &row, &soundBatch{
			kind: OpEdit, actor: c.Actor, base: base, ops: ops, doc: out.Doc, inverse: out.Inverse, diff: out.Diff,
			closeRedo: true, checkpoint: true,
		})
		if err != nil {
			return err
		}

		res.Revision, res.Applied = rev, true
		res.Text = soundRevertText(res)

		return nil
	})
	if err != nil {
		return nil, asError(err)
	}

	return res, nil
}

func soundRevertText(r *SoundRevertResult) string {
	if r.Same {
		return fmt.Sprintf("reverted nothing: the sound already equals r%d", r.Target)
	}

	state := "reverted"
	if r.DryRun {
		state = "dry run, would revert as"
	}

	text := fmt.Sprintf("%s r%d (base r%d) by %s: changes=%d, to r%d", state, r.Revision, r.BaseRevision, r.Actor,
		len(r.Diff), r.Target)

	if r.Description != "" {
		text += "\n" + r.Description
	}

	text += fmt.Sprintf("\nlint errors=%d warnings=%d", r.Lint.Errors, r.Lint.Warnings)

	return withNote(text)
}

// checkSoundRevertBase is the conflict check of a revert: with a base revision older than the current one, a revert
// conflicts when another actor changed, since then, an object that the revert changes.
func (s *svc) checkSoundRevertBase(
	ctx context.Context, tx Tx, actor string, req *SoundRevertRequest, current int64, doc *coreaudio.Document,
	out *coreaudio.BatchResult,
) (int64, error) {
	base := req.BaseRevision
	if base == 0 {
		return current, nil
	}

	ids := make([]string, 0, len(out.Diff))
	ops := []command.Operation{}

	for _, ch := range out.Diff {
		if ch.Kind == coreaudio.KindDocumentUpdated {
			ops = append(ops, command.Operation{Op: "audio.set"})
		} else {
			ids = append(ids, ch.ID)
		}
	}

	ops = append(ops, command.Operation{Op: soundRevertOp, Args: marshalOr(map[string][]string{"ids": ids})})
	asEdit := SoundEditRequest{SoundID: req.SoundID, BaseRevision: base, Operations: ops}

	return base, s.checkSoundBase(ctx, tx, actor, &asEdit, current, doc)
}

// SoundDiff returns the difference between two revisions of a sound. It compares the two documents rebuilt from the
// log, never the log itself, so it is right across undo and redo.
func (s *svc) SoundDiff(ctx context.Context, req SoundDiffRequest) (*SoundDiffResult, error) {
	c, err := s.soundAuthorize(ctx, "SoundDiff")
	if err != nil {
		return nil, err
	}

	if (req.From != 0) == (req.FromCheckpoint != "") {
		return nil, newError(command.CodeValidation, "name where the diff starts: from or from_checkpoint.").
			withPath("from").withHint("send from with a revision, or from_checkpoint with the name of a checkpoint")
	}

	row, cur, lerr := s.loadSound(ctx, s.store.Sounds(), c, req.SoundID)
	if lerr != nil {
		return nil, lerr
	}

	from, ferr := revertTarget(ctx, s.store.SoundCheckpoints(), soundNoun, row.ID, req.From, req.FromCheckpoint)
	if ferr != nil {
		return nil, ferr
	}

	to := req.Until
	if to == 0 {
		to = row.Revision
	}

	a, aerr := s.soundAt(ctx, s.store.Sounds(), row.ID, cur, row.Revision, from, "from")
	if aerr != nil {
		return nil, aerr
	}

	b, berr := s.soundAt(ctx, s.store.Sounds(), row.ID, cur, row.Revision, to, "until")
	if berr != nil {
		return nil, berr
	}

	entries := coreaudio.DiffEntries(a, b)
	lines := make([]string, len(entries))

	for i := range entries {
		lines[i] = entries[i].Line
	}

	return &SoundDiffResult{
		UntrustedNotice: UntrustedNotice,
		SoundID:         row.ID,
		Revision:        row.Revision,
		From:            from,
		To:              to,
		Count: len(
			entries,
		),
		Entries: append([]DiffEntry{}, entries...),
		Text:    textview.ImageDiff(row.ID, from, to, lines),
	}, nil
}

// soundAt is the document of a sound at a revision, rebuilt from the log by walking back from the current one.
func (s *svc) soundAt(
	ctx context.Context,
	repo SoundRepo,
	id string,
	current *coreaudio.Document,
	currentRev, target int64,
	path string,
) (*coreaudio.Document, error) {
	var rows []SoundOpRow

	log := &revisionLog[*coreaudio.Document]{
		noun: soundNoun, idKey: "sound_id", id: id, current: current, revision: currentRev,
		canonical: func(d *coreaudio.Document) []byte {
			b, _ := coreaudio.Canonical(d)

			return b
		},
		rebuild: coreaudio.Rebuild,
		row: func(ctx context.Context, rev int64) (logRow, error) {
			if rows == nil {
				got, err := repo.OpsSince(ctx, id, target-1)
				if err != nil {
					return logRow{}, err
				}

				rows = got
			}

			if i := rev - target; i < 0 || i >= int64(len(rows)) || rows[i].Revision != rev {
				return logRow{}, internalError().withDetail("sound_id", id).withDetail("revision", rev)
			}

			r := &rows[rev-target]

			return logRow{Kind: r.Kind, Inverse: r.Inverse, DocSHA256: r.DocSHA256}, nil
		},
		blocks: func(kind OperationKind) string {
			if kind == OpEdit || kind == OpUndo || kind == OpRedo {
				return ""
			}

			return "a step of kind " + string(kind)
		},
	}

	return rebuildAt(ctx, log, target, path)
}

// soundCheckpointScope is what every checkpoint operation of a sound starts with: the caller scope, and the
// revision of the sound it may see.
func (s *svc) soundCheckpointScope(ctx context.Context, method, id string) (Caller, int64, error) {
	c, err := s.soundAuthorize(ctx, method)
	if err != nil {
		return Caller{}, 0, err
	}

	row, err := s.store.Sounds().Get(ctx, id)
	if err != nil || !visible(c, row.OwnerUserID) {
		return Caller{}, 0, soundNotFound(id)
	}

	return c, row.Revision, nil
}

// SoundCheckpointCreate puts a name and a note on a revision of a sound.
func (s *svc) SoundCheckpointCreate(ctx context.Context, req SoundCheckpointCreateRequest) (*Checkpoint, error) {
	c, head, err := s.soundCheckpointScope(ctx, "SoundCheckpointCreate", req.SoundID)
	if err != nil {
		return nil, err
	}

	asTimeline := CheckpointCreateRequest{Name: req.Name, Note: req.Note, Revision: req.Revision}

	return s.createCheckpoint(ctx, s.store.SoundCheckpoints(), soundNoun, req.SoundID, c.Actor, head, &asTimeline)
}

// SoundCheckpointList lists the checkpoints of a sound, newest revision first.
func (s *svc) SoundCheckpointList(
	ctx context.Context, req SoundCheckpointListRequest,
) (*SoundCheckpointListResult, error) {
	_, head, err := s.soundCheckpointScope(ctx, "SoundCheckpointList", req.SoundID)
	if err != nil {
		return nil, err
	}

	cps, text, err := s.listCheckpoints(ctx, s.store.SoundCheckpoints(), req.SoundID, head)
	if err != nil {
		return nil, err
	}

	return &SoundCheckpointListResult{
		UntrustedNotice: UntrustedNotice, SoundID: req.SoundID, Revision: head, Checkpoints: cps, Text: text,
	}, nil
}

// SoundCheckpointRename changes the name of a checkpoint of a sound, and its note when given.
func (s *svc) SoundCheckpointRename(ctx context.Context, req SoundCheckpointRenameRequest) (*Checkpoint, error) {
	if _, _, err := s.soundCheckpointScope(ctx, "SoundCheckpointRename", req.SoundID); err != nil {
		return nil, err
	}

	return s.renameCheckpoint(ctx, s.store.SoundCheckpoints(), soundNoun, req.SoundID, req.Name, req.NewName, req.Note)
}

// SoundCheckpointRemove removes a checkpoint of a sound. No revision is removed.
func (s *svc) SoundCheckpointRemove(ctx context.Context, req SoundCheckpointRemoveRequest) (*Checkpoint, error) {
	if _, _, err := s.soundCheckpointScope(ctx, "SoundCheckpointRemove", req.SoundID); err != nil {
		return nil, err
	}

	return s.removeCheckpoint(ctx, s.store.SoundCheckpoints(), soundNoun, req.SoundID, req.Name)
}

// SoundHistory lists the latest batches of a sound, newest first (SDD-012 section 26).
func (s *svc) SoundHistory(ctx context.Context, req SoundHistoryRequest) (*SoundHistoryResult, error) {
	c, err := s.soundAuthorize(ctx, "SoundHistory")
	if err != nil {
		return nil, err
	}

	if req.Limit < 0 || req.Limit > maxSoundHistory {
		return nil, newError(
			command.CodeValidation,
			"the limit is %d; it must be 1 to %d.",
			req.Limit,
			maxSoundHistory,
		).
			withPath("limit")
	}

	limit := req.Limit
	if limit == 0 {
		limit = defaultSoundHistory
	}

	row, _, lerr := s.loadSound(ctx, s.store.Sounds(), c, req.SoundID)
	if lerr != nil {
		return nil, lerr
	}

	rows, oerr := s.store.Sounds().OpsSince(ctx, row.ID, max(row.Revision-int64(limit), 0))
	if oerr != nil {
		return nil, asError(oerr)
	}

	reg := coreaudio.Registry()
	entries := make([]SoundHistoryEntry, 0, len(rows))

	for i := len(rows) - 1; i >= 0; i-- {
		r := &rows[i]
		names := opNames(r.Ops)

		entries = append(entries, SoundHistoryEntry{
			Revision: r.Revision, Kind: string(r.Kind), Actor: r.Actor, AtMs: r.AtMs,
			Description: describeStep(reg, r.Kind, r.TargetRevision, r.Ops, names),
		})
	}

	return &SoundHistoryResult{SoundID: row.ID, Revision: row.Revision, Entries: entries}, nil
}
