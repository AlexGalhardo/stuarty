package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	coreaudio "github.com/AlexGalhardo/stuarty/core/audio"
	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/core/lint"
	"github.com/AlexGalhardo/stuarty/core/timeline"
	"github.com/AlexGalhardo/stuarty/service/textview"
)

const (
	defaultSoundLimit = 20
	maxSoundLimit     = 100
)

func soundNotFound(id string) *Error {
	return newError(command.CodeNotFound, "there is no sound %s.", id).
		withHint("list the sounds with sound:list")
}

func validSoundID(id string) bool { return timeline.ValidID(coreaudio.PrefixAudio, id) }

// soundAuthorize is authorize for the sound operations: a key limited to one project reaches no sound, as for an
// image: a document belongs to its owner, and its link to a project is a property of the document.
func (s *svc) soundAuthorize(ctx context.Context, method string) (Caller, error) {
	c, err := s.authorize(ctx, method, "")
	if err != nil {
		return Caller{}, err
	}

	if c.ProjectID != "" {
		return Caller{}, newError(CodeForbidden, "the key is limited to one project and cannot use sounds.").
			withHint("use a key without a project limit")
	}

	return c, nil
}

// loadSound reads a document the caller may see.
func (s *svc) loadSound(
	ctx context.Context,
	repo SoundRepo,
	c Caller,
	id string,
) (SoundRow, *coreaudio.Document, error) {
	if !validSoundID(id) {
		return SoundRow{}, nil, soundNotFound(id)
	}

	row, err := repo.Get(ctx, id)
	if errors.Is(err, ErrNotFound) || err == nil && !visible(c, row.OwnerUserID) {
		return SoundRow{}, nil, soundNotFound(id)
	}

	if err != nil {
		return SoundRow{}, nil, asError(err)
	}

	doc, derr := coreaudio.Decode(row.Document)
	if derr != nil {
		return SoundRow{}, nil, internalError()
	}

	return row, doc, nil
}

func soundUpdate(doc *coreaudio.Document, now int64) SoundUpdate {
	canon, _ := coreaudio.Canonical(doc)
	tracks, _ := coreaudio.Counts(doc)

	return SoundUpdate{
		Name: doc.Name, SchemaVersion: doc.SchemaVersion, Document: canon, DocSHA256: sha256Hex(canon),
		SampleRate: doc.SampleRate, DurationSamples: coreaudio.Duration(doc), Tracks: tracks, UpdatedMs: now,
	}
}

func durationMS(doc *coreaudio.Document) int64 {
	return coreaudio.Duration(doc) * 1000 / int64(doc.SampleRate)
}

// SoundCreate makes an audio document: blank, or with one clip of a file of the workspace on a voice track.
func (s *svc) SoundCreate(ctx context.Context, req SoundCreateRequest) (*SoundCreateResult, error) {
	c, err := s.soundAuthorize(ctx, "SoundCreate")
	if err != nil {
		return nil, err
	}

	if cerr := s.checkSoundCreate(c, &req); cerr != nil {
		return nil, cerr
	}

	if req.Hash != "" || req.Path != "" {
		return s.createFromFile(ctx, c, &req, nil)
	}

	return s.createSound(ctx, c, &req, "", nil)
}

func (s *svc) checkSoundCreate(c Caller, req *SoundCreateRequest) error {
	if req.Hash != "" && req.Path != "" {
		return newError(command.CodeValidation, "give a hash or a path, not both.").
			withPath("path").withHint("use hash for a file asset:list shows, or path for a file on this machine")
	}

	if req.SampleRate != 0 && req.SampleRate != coreaudio.Rate48k && req.SampleRate != coreaudio.Rate44k {
		return newError(command.CodeValidation, "sample_rate is %d; use 48000 or 44100.", req.SampleRate).
			withPath("sample_rate")
	}

	if req.WaitMS < 0 || req.WaitMS > maxWaitMS {
		return newError(command.CodeValidation, "wait_ms is %d; it must be 0 to %d.", req.WaitMS, maxWaitMS).
			withPath("wait_ms")
	}

	if req.Hash != "" {
		if _, err := parseHash(req.Hash); err != nil {
			return err
		}
	}

	// In network mode the server picks the identifier: a client-chosen one would answer E_ID_EXISTS for the
	// sound of another user (an existence oracle).
	if c.OwnerUserID != "" && req.ID != "" {
		return newError(command.CodeValidation, "the id of a sound is chosen by the server.").
			withPath("id").withHint("leave id out")
	}

	if req.ID != "" && !validSoundID(req.ID) {
		return newError(command.CodeValidation, "the id %q is not a sound id.", req.ID).withPath("id").
			withHint("a sound id is aud_ and 10 characters from 0-9 and a-z, without i, l, o and u")
	}

	return nil
}

// checkSoundProject says whether the caller may link a document to a project.
func (s *svc) checkSoundProject(ctx context.Context, c Caller, id string) error {
	if id == "" {
		return nil
	}

	if _, err := s.authorizeProject(ctx, "SoundCreate", id); err != nil {
		return newError(command.CodeNotFound, "there is no project %s.", id).withPath("project_id").
			withHint("list the projects with project:list")
	}

	if _, err := s.store.Projects().Get(ctx, id); err != nil {
		return newError(command.CodeNotFound, "there is no project %s.", id).withPath("project_id").
			withHint("list the projects with project:list")
	}

	_ = c

	return nil
}

// createSound makes the document in one transaction: audio.create, and when a file is given a voice track with
// a clip of it. file is the ready asset, or nil for a blank sound.
func (s *svc) createSound(
	ctx context.Context,
	c Caller,
	req *SoundCreateRequest,
	hash string,
	file *soundFile,
) (*SoundCreateResult, error) {
	if perr := s.checkSoundProject(ctx, c, req.ProjectID); perr != nil {
		return nil, perr
	}

	if derr := s.checkDisk(); derr != nil {
		return nil, forCaller(c, derr)
	}

	var res *SoundCreateResult

	err := s.store.Write(ctx, func(ctx context.Context, tx Tx) error {
		id := req.ID
		if id == "" {
			id = s.newIDs(coreaudio.PrefixAudio)
		}

		rate := req.SampleRate
		if rate == 0 {
			rate = coreaudio.Rate48k
		}

		doc, ops, aerr := s.firstSound(ctx, tx, c, req, id, rate, hash, file)
		if aerr != nil {
			return aerr
		}

		now := s.nowMs()
		u := soundUpdate(doc, now)

		var owner, project *string

		if c.OwnerUserID != "" {
			o := c.OwnerUserID
			owner = &o
		}

		if req.ProjectID != "" {
			p := req.ProjectID
			project = &p
		}

		row := SoundRow{
			ID:              id,
			Name:            u.Name,
			Revision:        1,
			SchemaVersion:   u.SchemaVersion,
			SampleRate:      rate,
			DurationSamples: u.DurationSamples,
			Tracks:          u.Tracks,
			ProjectID:       project,
			CreatedMs:       now,
			UpdatedMs:       now,
			CreatedBy:       c.Actor,
			OwnerUserID:     owner,
			Document:        u.Document, DocSHA256: u.DocSHA256,
		}

		if err := tx.Sounds().Create(ctx, row); err != nil {
			if errors.Is(err, ErrExists) {
				return newError(command.CodeIDExists, "the sound %s already exists.", id).withPath("id")
			}

			return err
		}

		if err := tx.Sounds().AppendOp(ctx, SoundOpRow{
			SoundID: id, Revision: 1, Kind: OpEdit, Actor: c.Actor, BaseRevision: 0, AtMs: now, Ops: marshalOr(ops),
			Inverse: json.RawMessage("[]"), Diff: json.RawMessage("[]"), DocSHA256: u.DocSHA256,
		}); err != nil {
			return err
		}

		findings := coreaudio.Lint(doc, coreaudio.LintEnv{})
		res = &SoundCreateResult{
			UntrustedNotice: UntrustedNotice, State: SoundReady, SoundID: id, Revision: 1, Applied: true, Hash: hash,
			Findings: findings, Lint: totals(findings), Text: coreaudio.Describe(doc, 1, findings),
		}

		if req.ProjectID != "" {
			res.ProjectID = req.ProjectID
		}

		if len(doc.Tracks) > 0 && len(doc.Tracks[0].Clips) > 0 {
			res.TrackID, res.ClipID = doc.Tracks[0].ID, doc.Tracks[0].Clips[0].ID
		}

		return nil
	})
	if err != nil {
		return nil, asError(err)
	}

	return res, nil
}

// firstSound is the first revision of a document and the operations the log keeps for it.
func (s *svc) firstSound(
	ctx context.Context,
	tx Tx,
	c Caller,
	req *SoundCreateRequest,
	id string,
	rate int,
	hash string,
	file *soundFile,
) (*coreaudio.Document, []command.Operation, error) {
	args := map[string]any{"sample_rate": rate}
	if req.Name != "" {
		args["name"] = req.Name
	}

	ops := []command.Operation{{Op: "audio.create", Args: marshalOr(args)}}

	if hash != "" {
		ops = append(ops,
			command.Operation{Op: "track.add", Args: marshalOr(map[string]any{"kind": "voice", "name": "Voice"})},
		)
	}

	env := s.soundEnv(ctx, tx, c, rate, s.newIDs)

	doc := coreaudio.New(id, "", rate)

	out, err := coreaudio.ApplyBatch(doc, ops, env)
	if err != nil {
		return nil, nil, fromCommand(err)
	}

	if hash == "" {
		return out.Doc, ops, nil
	}

	clipOp := command.Operation{Op: "clip.add", Args: marshalOr(map[string]any{
		"track_id": out.Doc.Tracks[0].ID, "asset": hash, "start": 0,
	})}

	ops = append(ops, clipOp)

	out, err = coreaudio.ApplyBatch(out.Doc, []command.Operation{clipOp}, env)
	if err != nil {
		return nil, nil, fromCommand(err)
	}

	if req.Name == "" && file != nil && file.name != "" {
		renamed, rerr := coreaudio.ApplyBatch(out.Doc, []command.Operation{
			{Op: "audio.set", Args: marshalOr(map[string]string{"name": file.name})},
		}, env)
		if rerr == nil {
			out = renamed
		}
	}

	return out.Doc, ops, nil
}

// SoundList lists the documents the caller may see, newest first.
func (s *svc) SoundList(ctx context.Context, req SoundListRequest) (*SoundListResult, error) {
	c, err := s.soundAuthorize(ctx, "SoundList")
	if err != nil {
		return nil, err
	}

	if err := checkLimit(req.Limit); err != nil {
		return nil, err
	}

	off := 0

	if req.Cursor != "" {
		o, derr := decodeOffset(req.Cursor, "sounds", req.ProjectID)
		if derr != nil {
			return nil, derr
		}

		off = o
	}

	limit := clampLimit(req.Limit, defaultSoundLimit, maxSoundLimit)

	heads, err := s.store.Sounds().List(ctx, SoundQuery{
		OwnerUserID: c.OwnerUserID, ProjectID: req.ProjectID, Offset: off, Limit: limit,
	})
	if err != nil {
		return nil, asError(err)
	}

	res := &SoundListResult{UntrustedNotice: UntrustedNotice, Sounds: []SoundSummary{}}

	if len(heads) > limit {
		heads = heads[:limit]
		next := offsetCursor("sounds", req.ProjectID, off+limit)
		res.NextCursor = &next
	}

	var b strings.Builder

	fmt.Fprintf(&b, "sounds: %d", len(heads))

	for i := range heads {
		h := &heads[i]
		res.Sounds = append(res.Sounds, SoundSummary{
			SoundID: h.ID, Name: h.Name, Revision: h.Revision, SampleRate: h.SampleRate,
			DurationSamples: h.DurationSamples, DurationMS: h.DurationSamples * 1000 / int64(max(h.SampleRate, 1)),
			Tracks: h.Tracks, ProjectID: h.ProjectID, UpdatedMs: h.UpdatedMs,
		})
		fmt.Fprintf(&b, "\n%s r%d %s %s tracks=%d", h.ID, h.Revision, textview.Quote(h.Name, 60),
			coreaudio.Seconds(h.SampleRate, h.DurationSamples), h.Tracks)
	}

	res.Text = withNote(b.String())

	return res, nil
}

// SoundDescribe reads a document: its structure, its findings and the text view.
func (s *svc) SoundDescribe(ctx context.Context, req SoundDescribeRequest) (*SoundDescribeResult, error) {
	c, err := s.soundAuthorize(ctx, "SoundDescribe")
	if err != nil {
		return nil, err
	}

	row, doc, lerr := s.loadSound(ctx, s.store.Sounds(), c, req.SoundID)
	if lerr != nil {
		return nil, lerr
	}

	findings := s.soundFindings(ctx, doc)

	return &SoundDescribeResult{
		UntrustedNotice: UntrustedNotice, SoundID: row.ID, Revision: row.Revision, Name: doc.Name,
		SampleRate: doc.SampleRate, DurationMS: durationMS(doc), ProjectID: row.ProjectID, Document: row.Document,
		Findings: findings, Lint: totals(findings), Text: coreaudio.Describe(doc, row.Revision, findings),
	}, nil
}

// soundFindings is the lint of a document: the structural rules always, and the rules that read the levels of the
// mix when the render of the revision is in the cache (the lint never starts a render).
func (s *svc) soundFindings(ctx context.Context, doc *coreaudio.Document) []lint.Finding {
	return coreaudio.Lint(doc, coreaudio.LintEnv{Measure: s.cachedLevels(ctx)})
}

// SoundEdit applies a batch of audio operations.
func (s *svc) SoundEdit(ctx context.Context, req SoundEditRequest) (*SoundEditResult, error) {
	c, err := s.soundAuthorize(ctx, "SoundEdit")
	if err != nil {
		return nil, err
	}

	hash, cerr := s.checkSoundBatch(c, &req)
	if cerr != nil {
		return nil, cerr
	}

	// The files a clip.add names are made ready before the transaction: a video gives its sound to a file first.
	if perr := s.prepareSoundAssets(ctx, c, req.Operations); perr != nil {
		return nil, perr
	}

	if derr := s.checkDisk(); derr != nil && !req.DryRun {
		return nil, forCaller(c, derr)
	}

	var res, replayed *SoundEditResult

	err = s.store.Write(ctx, func(ctx context.Context, tx Tx) error {
		row, doc, lerr := s.loadSound(ctx, tx.Sounds(), c, req.SoundID)
		if lerr != nil {
			return lerr
		}

		if stored, rerr := s.replaySound(ctx, tx, c.Actor, &req, hash); rerr != nil || stored != nil {
			replayed = stored
			if rerr == nil {
				rerr = errReplay
			}

			return rerr
		}

		if err := s.checkSoundBase(ctx, tx, c.Actor, &req, row.Revision, doc); err != nil {
			return err
		}

		out, aerr := coreaudio.ApplyBatch(doc, req.Operations, s.soundEnv(ctx, tx, c, doc.SampleRate, s.newIDs))
		if aerr != nil {
			return fromCommand(aerr)
		}

		res = s.soundEditResult(ctx, c.Actor, &req, row.Revision, doc, &out)

		switch {
		case out.NoOp():
			res.Applied, res.DryRun = false, req.DryRun

			return nil
		case req.DryRun:
			res.Revision, res.Applied, res.DryRun = row.Revision+1, false, true

			return nil
		}

		rev, err := s.commitSound(ctx, tx, &row, &soundBatch{
			kind:       OpEdit,
			actor:      c.Actor,
			base:       req.BaseRevision,
			ops:        req.Operations,
			doc:        out.Doc,
			inverse:    out.Inverse,
			diff:       out.Diff,
			key:        req.IdempotencyKey,
			hash:       hash,
			closeRedo:  true,
			checkpoint: true,
			result: func(rev int64) json.RawMessage {
				stored := *res
				stored.Revision = rev

				return marshalOr(&stored)
			},
		})
		if err != nil {
			return err
		}

		res.Revision, res.Applied = rev, true

		return nil
	})

	switch {
	case errors.Is(err, errReplay):
		replayed.Replayed = true

		return replayed, nil
	case err != nil:
		return nil, asError(err)
	}

	return res, nil
}

func (s *svc) checkSoundBatch(c Caller, req *SoundEditRequest) (string, error) {
	switch n := len(req.Operations); {
	case n == 0:
		return "", newError(command.CodeValidation, "the batch has no operations.").
			withPath("operations").withHint("send 1 to %d operations", maxOperationsPerBatch)
	case n > maxOperationsPerBatch:
		return "", newError(
			CodePayloadTooLarge,
			"the batch has %d operations; the limit is %d.",
			n,
			maxOperationsPerBatch,
		).
			withHint("split it into batches of at most %d operations", maxOperationsPerBatch).
			withLimit("batch_operations", n, maxOperationsPerBatch)
	}

	size := 0
	for _, op := range req.Operations {
		size += len(op.Op) + len(op.Args)
	}

	if size > maxBatchBytes {
		return "", newError(CodePayloadTooLarge, "the batch is %d bytes; the limit is %d.", size, maxBatchBytes).
			withHint("split it into smaller batches").withLimit("batch_bytes", size, maxBatchBytes)
	}

	if req.BaseRevision < 0 {
		return "", newError(command.CodeValidation, "base_revision is %d; it cannot be negative.", req.BaseRevision).
			withPath("base_revision")
	}

	if req.IdempotencyKey != "" && !idempotencyKeyOK(req.IdempotencyKey) {
		return "", newError(command.CodeValidation,
			"the idempotency key must have 8 to 64 characters from A-Z a-z 0-9 . _ ~ -.").withPath("idempotency_key")
	}

	reg := coreaudio.Registry()

	for i, op := range req.Operations {
		cmd, ok := reg.Get(op.Op)
		if !ok {
			idx := i
			e := fromCommand(command.AsError(reg.Unknown(op.Op)))
			e.OpIndex = &idx

			return "", e
		}

		if need := string(cmd.Scope); !slices.Contains(c.Scopes, need) {
			idx := i
			ferr := newError(CodeForbidden, "the caller lacks the %q scope that %s needs.", need, op.Op).
				withHint("use a key with the %s scope", need).withPath(fmt.Sprintf("operations[%d].op", i))
			ferr.OpIndex = &idx

			return "", ferr
		}
	}

	hash, err := requestHash(req.Operations)
	if err != nil {
		return "", newError(command.CodeValidation, "the arguments of an operation are not valid JSON.").
			withPath("operations")
	}

	return hash, nil
}

func (s *svc) replaySound(
	ctx context.Context, tx Tx, actor string, req *SoundEditRequest, hash string,
) (*SoundEditResult, error) {
	if req.IdempotencyKey == "" {
		return nil, nil
	}

	stored, err := tx.Sounds().ByKey(ctx, req.SoundID, actor, req.IdempotencyKey)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	if stored.RequestHash != hash {
		return nil, newError(
			command.CodeIdempotencyMismatch,
			"the idempotency key was used with different operations.",
		).
			withHint("use a new key for a different batch").
			withPath("idempotency_key")
	}

	var res SoundEditResult
	if err := json.Unmarshal(stored.Result, &res); err != nil {
		return nil, internalError()
	}

	return &res, nil
}

// checkSoundBase is the base revision against the current one, and the conflict check against what other actors did
// in between (SDD-002 section A.7).
func (s *svc) checkSoundBase(
	ctx context.Context, tx Tx, actor string, req *SoundEditRequest, current int64, doc *coreaudio.Document,
) error {
	switch {
	case req.BaseRevision > current:
		return newError(command.CodeValidation, "base_revision %d is ahead of the sound, which is at revision %d.",
			req.BaseRevision, current).withPath("base_revision").
			withHint("read the sound with sound:show and use its revision")
	case req.BaseRevision == current:
		return nil
	case req.BaseRevision < current-maxConflictLag:
		return newError(command.CodeRevisionConflict, "base_revision %d is more than %d revisions behind revision %d.",
			req.BaseRevision, maxConflictLag, current).
			withHint("read the sound again with sound:show and plan the batch against its current revision").
			withDetail("base_revision", req.BaseRevision).withDetail("current_revision", current)
	}

	ops, err := tx.Sounds().OpsSince(ctx, req.SoundID, req.BaseRevision)
	if err != nil {
		return err
	}

	var intervening, all []command.Change

	for i := range ops {
		d := decodeDiff(ops[i].Diff)

		all = append(all, d...)

		if ops[i].Actor != actor {
			intervening = append(intervening, d...)
		}
	}

	conflict := coreaudio.Conflicts(req.Operations, intervening)
	if conflict == nil {
		return nil
	}

	return newError(command.CodeRevisionConflict,
		"the batch refers to %s %s, which another actor changed after revision %d.",
		conflict.Collection, conflict.ID, req.BaseRevision).
		withHint("%s", hintConflict).
		withDetail("base_revision", req.BaseRevision).
		withDetail("current_revision", current).
		withDetail("conflict", map[string]any{"collection": conflict.Collection, "id": conflict.ID}).
		withDetail("diff", coreaudio.DescribeDiff(doc, all))
}

func (s *svc) soundEditResult(
	ctx context.Context,
	actor string,
	req *SoundEditRequest,
	rev int64,
	before *coreaudio.Document,
	out *coreaudio.BatchResult,
) *SoundEditResult {
	effective := make([]OpEffect, len(req.Operations))
	for i, op := range req.Operations {
		var eff map[string]any
		if i < len(out.Effective) {
			eff = out.Effective[i]
		}

		effective[i] = OpEffect{Index: i, Op: op.Op, Effective: eff}
	}

	created := []string{}

	for _, ch := range out.Diff {
		if strings.HasSuffix(ch.Kind, ".added") && ch.Kind != coreaudio.KindAssetAdded {
			created = append(created, ch.ID)
		}
	}

	lb, la := s.soundFindings(ctx, before), s.soundFindings(ctx, out.Doc)
	t := totals(la)
	t.LintScope = LintScopeFast

	diff := out.Diff
	if diff == nil {
		diff = []command.Change{}
	}

	return &SoundEditResult{
		UntrustedNotice: UntrustedNotice, SoundID: req.SoundID, Revision: rev, BaseRevision: req.BaseRevision,
		Applied: true, Actor: actor, Created: created, Effective: effective, Diff: diff,
		Findings: newFindings(lb, la), Lint: t, Description: cutDescription(coreaudio.DescribeDiff(out.Doc, out.Diff)),
	}
}

// soundBatch is what the commit of a sound writes.
type soundBatch struct {
	kind       OperationKind
	actor      string
	base       int64
	target     *int64
	ops        []command.Operation
	doc        *coreaudio.Document
	inverse    []command.Primitive
	diff       []command.Change
	skipped    json.RawMessage
	key        string
	hash       string
	closeRedo  bool
	closeStep  bool
	checkpoint bool
	result     func(rev int64) json.RawMessage
}

// commitSound writes a batch inside the open transaction and returns the new revision.
func (s *svc) commitSound(ctx context.Context, tx Tx, row *SoundRow, b *soundBatch) (int64, error) {
	rev := row.Revision + 1
	now := s.nowMs()
	u := soundUpdate(b.doc, now)

	if b.checkpoint {
		if err := s.autoCheckpointOn(ctx, tx.SoundCheckpoints(), row.ID, b.actor, row.Revision); err != nil {
			return 0, err
		}
	}

	op := SoundOpRow{
		SoundID: row.ID, Revision: rev, Kind: b.kind, Actor: b.actor, BaseRevision: b.base, TargetRevision: b.target,
		AtMs: now, Ops: marshalOr(b.ops), Inverse: marshalOr(nonNilPrimitives(b.inverse)),
		Diff: marshalOr(nonNilChanges(b.diff)), Skipped: b.skipped, DocSHA256: u.DocSHA256,
	}

	if b.key != "" {
		key := b.key
		op.IdempotencyKey, op.RequestHash = &key, b.hash

		if b.result != nil {
			op.Result = b.result(rev)
		}
	}

	if err := tx.Sounds().AppendOp(ctx, op); err != nil {
		return 0, err
	}

	if b.closeStep && b.target != nil {
		if err := tx.Sounds().Close(ctx, row.ID, *b.target, rev); err != nil {
			return 0, err
		}
	}

	if b.closeRedo {
		if err := tx.Sounds().CloseOpenRedo(ctx, row.ID, b.actor, rev); err != nil {
			return 0, err
		}
	}

	if err := tx.Sounds().Commit(ctx, row.ID, row.Revision, u); err != nil {
		return 0, err
	}

	key := soundKey(b.doc)

	tx.AfterCommit(func() { s.dropSoundRenders(row.ID, key) })

	return rev, nil
}

// SoundUndo undoes the last step of the caller.
func (s *svc) SoundUndo(ctx context.Context, req SoundStepRequest) (*SoundStepResult, error) {
	return s.soundStep(ctx, "SoundUndo", req, false)
}

// SoundRedo redoes the last step the caller undid.
func (s *svc) SoundRedo(ctx context.Context, req SoundStepRequest) (*SoundStepResult, error) {
	return s.soundStep(ctx, "SoundRedo", req, true)
}

func (s *svc) soundStep(ctx context.Context, method string, req SoundStepRequest, redo bool) (*SoundStepResult, error) {
	c, err := s.soundAuthorize(ctx, method)
	if err != nil {
		return nil, err
	}

	var res *SoundStepResult

	err = s.store.Write(ctx, func(ctx context.Context, tx Tx) error {
		row, doc, lerr := s.loadSound(ctx, tx.Sounds(), c, req.SoundID)
		if lerr != nil {
			return lerr
		}

		kinds, code, word := []OperationKind{OpEdit, OpRedo}, CodeNothingToUndo, "undo"
		if redo {
			kinds, code, word = []OperationKind{OpUndo}, CodeNothingToRedo, "redo"
		}

		target, terr := tx.Sounds().LastOpen(ctx, row.ID, c.Actor, kinds)
		if errors.Is(terr, ErrNotFound) {
			return newError(code, "there is nothing for you to %s on sound %s.", word, row.ID).
				withHint("an actor undoes only its own steps, newest first")
		}

		if terr != nil {
			return terr
		}

		var prims []command.Primitive
		if err := json.Unmarshal(target.Inverse, &prims); err != nil {
			return internalError()
		}

		later, oerr := tx.Sounds().OpsSince(ctx, row.ID, target.Revision)
		if oerr != nil {
			return oerr
		}

		out, skipped := coreaudio.ApplyPrimitives(doc, prims, coreaudio.GuardFrom(soundOthersTouched(later, c.Actor)))
		if skipped == nil {
			skipped = []command.Skipped{}
		}

		edit := SoundEditRequest{SoundID: row.ID, BaseRevision: row.Revision}
		batch := coreaudio.BatchResult{Doc: out.Doc, Diff: out.Diff, Inverse: out.Inverse}
		base := s.soundEditResult(ctx, c.Actor, &edit, row.Revision, doc, &batch)
		base.Effective = []OpEffect{}

		res = &SoundStepResult{SoundEditResult: *base, Kind: word, Step: target.Revision, Skipped: skipped}

		if req.DryRun {
			res.Applied, res.DryRun = false, true
			if !batch.NoOp() {
				res.Revision = row.Revision + 1
			}

			return nil
		}

		kind, step := OpUndo, target.Revision
		if redo {
			kind = OpRedo
		}

		rev, cerr := s.commitSound(ctx, tx, &row, &soundBatch{
			kind: kind, actor: c.Actor, base: row.Revision, target: &step, doc: out.Doc, inverse: out.Inverse,
			diff: out.Diff, skipped: marshalOr(skipped), closeStep: true,
		})
		if cerr != nil {
			return cerr
		}

		res.Revision, res.Applied = rev, !batch.NoOp()

		return nil
	})
	if err != nil {
		return nil, asError(err)
	}

	return res, nil
}

// soundOthersTouched is what actors other than the caller committed, as the guard of an undo reads it.
func soundOthersTouched(rows []SoundOpRow, actor string) []coreaudio.Touched {
	var out []coreaudio.Touched

	for i := range rows {
		if rows[i].Actor != actor {
			out = append(out, coreaudio.Touched{
				Revision: rows[i].Revision, Actor: rows[i].Actor, Diff: decodeDiff(rows[i].Diff),
			})
		}
	}

	return out
}
