package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/AlexGalhardo/stuarty/core/asset"
	"github.com/AlexGalhardo/stuarty/core/command"
	assetlib "github.com/AlexGalhardo/stuarty/service/assets"
	"github.com/AlexGalhardo/stuarty/service/textview"
)

// AssetImportService is the operations that bring a file into the library with no project, and take one out
// (SDD-011 section 14.13, epic 106).
type AssetImportService interface {
	AssetImport(ctx context.Context, req AssetImportRequest) (*AssetImportResult, error)
	AssetUpload(ctx context.Context, req AssetUploadRequest) (*AssetImportResult, error)
	AssetUnlink(ctx context.Context, req AssetUnlinkRequest) (*AssetUnlinkResult, error)
}

// AssetImportRequest brings files into the library by server path, or keeps in it files the caller already holds
// (Hashes). With a ProjectID the files are also linked to that project.
type AssetImportRequest struct {
	Paths  []string `json:"paths,omitempty"`
	Hashes []string `json:"hashes,omitempty"`
	// SaveToLibrary says whether the files are kept in the library; nil is yes. A file that is not kept needs a
	// project.
	SaveToLibrary *bool `json:"save_to_library,omitempty"`
	// ProjectID and TimelineID link the files to a project as MediaImport does.
	ProjectID  string        `json:"project_id,omitempty"`
	TimelineID string        `json:"timeline_id,omitempty"`
	WaitMS     int           `json:"wait_ms,omitempty"` // 0 to 25000
	DryRun     bool          `json:"dry_run,omitempty"`
	Origin     *asset.Origin `json:"origin,omitempty"`
	Info       *AssetInfo    `json:"info,omitempty"`
}

// AssetUploadRequest brings the bytes of one file, sent by a browser, into the library.
type AssetUploadRequest struct {
	FileName      string // a label, never a path: only its base name is kept
	Body          io.Reader
	Size          int64 // the declared length, or -1 when it is not known
	SaveToLibrary *bool
	ProjectID     string
	TimelineID    string
	WaitMS        int
	DryRun        bool
	Origin        *asset.Origin
	Info          *AssetInfo
}

// AssetImportResult answers AssetImport and AssetUpload.
type AssetImportResult struct {
	Envelope
	Assets        []ImportedAsset `json:"assets"`
	Imported      int             `json:"imported"`
	Failed        int             `json:"failed"`
	SaveToLibrary bool            `json:"save_to_library"`
	ProjectID     string          `json:"project_id,omitempty"`
	Text          string          `json:"text"`
}

// AssetUnlinkRequest takes a file out of one project or, with no ProjectID, out of the library.
type AssetUnlinkRequest struct {
	Hash      string `json:"hash"`
	ProjectID string `json:"project_id,omitempty"`
}

// AssetUnlinkResult says what was taken out.
type AssetUnlinkResult struct {
	Envelope
	Hash        string `json:"hash"`
	ProjectID   string `json:"project_id,omitempty"`
	InLibrary   bool   `json:"in_library"`  // the library still lists the file (a project or the owner keeps it)
	Allocations int    `json:"allocations"` // how many timelines still use the file
	Text        string `json:"text"`
}

// libraryCaller authorizes a call that works on the library of the caller: its scope, and never a key limited to
// one project unless the call names that project, since the library of such a key is that project's files only.
func (s *svc) libraryCaller(ctx context.Context, method, projectID string) (Caller, error) {
	var (
		c   Caller
		err error
	)

	if projectID != "" {
		c, err = s.authorizeProject(ctx, method, projectID)
	} else {
		c, err = s.authorize(ctx, method, "")
	}

	if err != nil {
		return Caller{}, err
	}

	if projectID == "" && c.ProjectID != "" {
		return Caller{}, newError(CodeForbidden, "the key is limited to one project and cannot add to the library.").
			withHint("use a key without a project limit, or name the project")
	}

	return c, nil
}

// keepAllowed refuses a library copy to a key limited to one project: its library is that project's files only,
// so it may use a file in its project but never keep one for the owner (SDD-007 section 7, T-184).
func keepAllowed(c Caller, plan asset.ImportPlan) error {
	if plan.KeepInLibrary && c.ProjectID != "" {
		return newError(CodeForbidden, "the key is limited to one project and cannot keep a copy in the library.").
			withPath("save_to_library").withHint("send save_to_library false to use the file only in the project")
	}

	return nil
}

func checkWait(ms int) error {
	if ms < 0 || ms > maxWaitMS {
		return newError(command.CodeValidation, "wait_ms is %d; it must be 0 to %d.", ms, maxWaitMS).withPath("wait_ms")
	}

	return nil
}

// AssetImport brings files into the library of the caller with no project: server paths go through the guard of
// MediaImport, and hashes name files the caller already holds. With a project the call is MediaImport for that
// project, and the files are kept in the library besides when SaveToLibrary says so.
func (s *svc) AssetImport(ctx context.Context, req AssetImportRequest) (*AssetImportResult, error) {
	c, err := s.libraryCaller(ctx, "AssetImport", req.ProjectID)
	if err != nil {
		return nil, err
	}

	plan, rerr := asset.PlanImport(req.SaveToLibrary, req.ProjectID)
	if rerr != nil {
		return nil, ruleError(rerr)
	}

	if kerr := keepAllowed(c, plan); kerr != nil {
		return nil, kerr
	}

	if n := len(req.Paths) + len(req.Hashes); n < 1 || n > maxImportFiles {
		return nil, newError(command.CodeValidation, "the call has %d files; it must have 1 to %d.", n, maxImportFiles).
			withPath("paths")
	}

	if werr := checkWait(req.WaitMS); werr != nil {
		return nil, werr
	}

	files := make([]ImportFile, 0, len(req.Paths)+len(req.Hashes))
	for _, p := range req.Paths {
		files = append(files, ImportFile{Path: p})
	}

	for _, h := range req.Hashes {
		files = append(files, ImportFile{Hash: h})
	}

	mreq := MediaImportRequest{
		ProjectID: req.ProjectID, TimelineID: req.TimelineID, Files: files, WaitMS: req.WaitMS, DryRun: req.DryRun,
		Origin: req.Origin, Info: req.Info,
	}

	rec, cerr := checkImportBlocks(&mreq)
	if cerr != nil {
		return nil, cerr
	}

	if req.ProjectID != "" {
		return s.importIntoProject(ctx, c, &mreq, plan)
	}

	res := &AssetImportResult{
		UntrustedNotice: UntrustedNotice, SaveToLibrary: plan.KeepInLibrary, Assets: make([]ImportedAsset, len(files)),
	}

	for i, f := range files {
		res.Assets[i] = s.importOneLoose(ctx, c, f, req.DryRun, &rec)
	}

	s.finishLoose(ctx, c, res, req.WaitMS)

	// As in MediaImport, a call of one file that was refused is that refusal.
	if len(res.Assets) == 1 && res.Failed == 1 {
		return nil, res.Assets[0].Error
	}

	return res, nil
}

// importIntoProject is the project side of an import: MediaImport, then the library row of each file that went in.
func (s *svc) importIntoProject(
	ctx context.Context,
	c Caller,
	mreq *MediaImportRequest,
	plan asset.ImportPlan,
) (*AssetImportResult, error) {
	mres, err := s.MediaImport(ctx, *mreq)
	if err != nil {
		return nil, err
	}

	res := &AssetImportResult{
		UntrustedNotice: UntrustedNotice, Assets: mres.Assets, Failed: mres.Failed, Imported: mres.Imported,
		SaveToLibrary: plan.KeepInLibrary, ProjectID: mres.ProjectID, Text: mres.Text,
	}

	if plan.KeepInLibrary && !mreq.DryRun {
		for i := range res.Assets {
			a := &res.Assets[i]
			if a.Error != nil || a.Hash == "" {
				continue
			}

			if kerr := s.keepInLibrary(ctx, c, a.Hash, a.Name, a.Kind); kerr != nil {
				a.Error, res.Failed, res.Imported = asErr(kerr), res.Failed+1, res.Imported-1
			}
		}
	}

	return res, nil
}

// keepInLibrary writes the library row of a file the caller holds or just stored.
func (s *svc) keepInLibrary(ctx context.Context, c Caller, hash, name, kind string) error {
	return s.store.Write(ctx, func(ctx context.Context, tx Tx) error {
		if err := tx.AssetLibrary().PutLoose(ctx, assetlib.Loose{
			Owner: c.OwnerUserID, Hash: hash, Name: name, Kind: kind, CreatedMs: s.nowMs(),
		}); err != nil {
			return err
		}

		return tx.AssetLibrary().Reindex(ctx, c.OwnerUserID, hash)
	})
}

// importOneLoose is the import of one file with no project: a path read through the guard, or a hash that the
// caller already holds. It never fails the call: a refusal is the Error of the entry.
func (s *svc) importOneLoose(
	ctx context.Context,
	c Caller,
	f ImportFile,
	dryRun bool,
	rec *libraryRecord,
) ImportedAsset {
	out := ImportedAsset{Name: displayName(f.Path), State: string(IngestPending)}

	refuse := func(err error) ImportedAsset {
		out.State = string(IngestFailed)
		out.Error = fromEngine(err)

		return out
	}

	if f.Hash != "" {
		h, hash, err := s.heldFile(ctx, c, f.Hash)
		if err != nil {
			return refuse(err)
		}

		out.Hash, out.Name, out.Kind, out.Deduplicated = hash, h.Name, h.MediaKind, true
		out.State = string(IngestReady)

		if !dryRun {
			if kerr := s.keepInLibrary(ctx, c, hash, h.Name, h.MediaKind); kerr != nil {
				return refuse(libraryRefusal(kerr))
			}
		}

		return out
	}

	if s.media.Guard == nil || s.media.Content == nil {
		return refuse(internalError())
	}

	file, err := s.media.Guard.OpenImport(f.Path)
	if err != nil {
		return refuse(s.withRootsHint(c, err))
	}

	defer func() { _ = file.Close() }()

	st, err := file.Stat()
	if err != nil {
		return refuse(err)
	}

	if lerr := s.checkImportSize(st.Size()); lerr != nil {
		return refuse(forCaller(c, lerr))
	}

	if dryRun {
		return out
	}

	return s.putLoose(ctx, c, file, out, rec)
}

// putLoose copies the bytes into the content store and, in one transaction, writes the asset row, its ingest job,
// the library side and the library row of the owner. It never fails the call.
func (s *svc) putLoose(
	ctx context.Context,
	c Caller,
	body io.Reader,
	out ImportedAsset,
	rec *libraryRecord,
) ImportedAsset {
	refuse := func(err error) ImportedAsset {
		out.State = string(IngestFailed)
		out.Error = fromEngine(err)

		return out
	}

	if derr := s.checkDisk(); derr != nil {
		return refuse(forCaller(c, derr))
	}

	s.storeMu.RLock()
	defer s.storeMu.RUnlock()

	put, perr := s.media.Content.Put(ctx, body, s.limits.MaxImportBytes)
	if perr != nil {
		return refuse(forCaller(c, fromEngine(perr)))
	}

	if put.Size == 0 {
		return refuse(forCaller(c, s.checkImportSize(0)))
	}

	hash := "sha256:" + put.Hash
	out.Hash, out.Deduplicated = hash, put.Deduplicated

	var ar AssetRow

	werr := s.store.Write(ctx, func(ctx context.Context, tx Tx) error {
		now := s.nowMs()

		var uerr error

		ar, _, uerr = tx.Assets().Upsert(ctx, AssetRow{
			Hash: hash, SizeBytes: put.Size, OriginalName: out.Name, IngestState: IngestPending,
			CreatedMs: now, UpdatedMs: now,
		})
		if uerr != nil {
			return uerr
		}

		if ar.IngestState == IngestFailed {
			if err := tx.Assets().SetIngest(ctx, hash, IngestPending, 0, nil, now); err != nil {
				return err
			}

			ar.IngestState = IngestPending
		}

		if ar.IngestState != IngestReady {
			id, jerr := s.ensureIngestJob(ctx, tx, hash, c.Actor, now)
			if jerr != nil {
				return jerr
			}

			out.JobID = id
		}

		if err := assetlib.RecordImport(ctx, tx.AssetLibrary(), c.OwnerUserID, hash, rec.origin, rec.info,
			c.Actor, now); err != nil {
			return err
		}

		if err := tx.AssetLibrary().PutLoose(ctx, assetlib.Loose{
			Owner: c.OwnerUserID, Hash: hash, Name: out.Name, Kind: ar.Kind, CreatedMs: now,
		}); err != nil {
			return err
		}

		return tx.AssetLibrary().Reindex(ctx, c.OwnerUserID, hash)
	})
	if werr != nil {
		return refuse(libraryRefusal(werr))
	}

	out.Kind, out.State = ar.Kind, string(ar.IngestState)

	return out
}

// finishLoose waits for the ingest of the files, refreshes each entry and counts the result.
func (s *svc) finishLoose(ctx context.Context, c Caller, res *AssetImportResult, waitMS int) *AssetImportResult {
	deadline := time.Now().Add(time.Duration(waitMS) * time.Millisecond)

	for i := range res.Assets {
		a := &res.Assets[i]
		if a.Hash == "" || a.Error != nil {
			continue
		}

		s.settleLoose(ctx, c, a, deadline)
	}

	lines := make([]textview.ImportLine, len(res.Assets))

	for i := range res.Assets {
		a := &res.Assets[i]
		if a.Error != nil {
			res.Failed++
		}

		lines[i] = textview.ImportLine{
			ID: a.Hash, Kind: a.Kind, State: a.State, Name: a.Name, Deduplicated: a.Deduplicated, JobID: a.JobID,
		}

		if a.Error != nil {
			lines[i].ErrorCode, lines[i].ErrorMessage, lines[i].ErrorHint = a.Error.Code, a.Error.Message, a.Error.Hint
		}
	}

	res.Imported = len(res.Assets) - res.Failed
	res.Text = textview.Import(lines)

	return res
}

// settleLoose reads the state of a file's ingest until it ends or the deadline passes.
func (s *svc) settleLoose(ctx context.Context, c Caller, a *ImportedAsset, deadline time.Time) {
	for {
		ar, err := s.store.Assets().Get(ctx, a.Hash)
		if err != nil {
			return
		}

		a.State, a.Progress, a.Kind = string(ar.IngestState), ar.Progress, ar.Kind

		if ar.IngestState == IngestFailed {
			a.Error = forCaller(c, parseError(ar.IngestError))
		}

		if ar.IngestState == IngestReady {
			a.Progress = 1
		}

		if (ar.IngestState != IngestPending && ar.IngestState != IngestIngesting) ||
			time.Now().After(deadline) || ctx.Err() != nil {
			return
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(waitPollInterval):
		}
	}
}

// AssetUpload brings the bytes of one file into the library. The size is checked before the first byte is read and
// the body is streamed into the content store with the same cap, so a body over it keeps nothing (SDD-011 section
// 14.13). With a project the file is linked to it; without one it lives in the library.
func (s *svc) AssetUpload(ctx context.Context, req AssetUploadRequest) (*AssetImportResult, error) {
	c, err := s.libraryCaller(ctx, "AssetUpload", req.ProjectID)
	if err != nil {
		return nil, err
	}

	plan, rerr := asset.PlanImport(req.SaveToLibrary, req.ProjectID)
	if rerr != nil {
		return nil, ruleError(rerr)
	}

	if kerr := keepAllowed(c, plan); kerr != nil {
		return nil, kerr
	}

	if req.Body == nil {
		return nil, newError(command.CodeValidation, "the request carries no file.").
			withPath("body").withHint("send the bytes of the file as the body of the request")
	}

	if werr := checkWait(req.WaitMS); werr != nil {
		return nil, werr
	}

	if s.media.Content == nil {
		return nil, internalError()
	}

	name := displayName(req.FileName)
	if name == "" {
		name = "file"
	}

	rec, cerr := checkImportBlocks(&MediaImportRequest{
		Files: []ImportFile{{Path: name}}, Origin: req.Origin, Info: req.Info,
	})
	if cerr != nil {
		return nil, cerr
	}

	if req.Size >= 0 {
		if lerr := s.checkImportSize(req.Size); lerr != nil {
			return nil, forCaller(c, lerr)
		}
	}

	res := &AssetImportResult{UntrustedNotice: UntrustedNotice, SaveToLibrary: plan.KeepInLibrary}

	if req.DryRun {
		res.Assets = []ImportedAsset{{Name: name, State: string(IngestPending)}}
		res.Imported = 1
		res.Text = withNote(fmt.Sprintf("dry run: %q would be imported", name))

		return res, nil
	}

	if req.ProjectID != "" {
		return s.uploadIntoProject(ctx, c, &req, name, &rec, plan)
	}

	res.Assets = []ImportedAsset{
		s.putLoose(ctx, c, req.Body, ImportedAsset{Name: name, State: string(IngestPending)}, &rec),
	}

	if res.Assets[0].Error != nil && res.Assets[0].Hash == "" {
		return nil, res.Assets[0].Error
	}

	return s.finishLoose(ctx, c, res, req.WaitMS), nil
}

// uploadIntoProject links an uploaded file to a project and keeps it in the library when the plan says so.
func (s *svc) uploadIntoProject(
	ctx context.Context,
	c Caller,
	req *AssetUploadRequest,
	name string,
	rec *libraryRecord,
	plan asset.ImportPlan,
) (*AssetImportResult, error) {
	id := req.ProjectID
	if err := s.useTimeline(ctx, c, &id, req.TimelineID); err != nil {
		return nil, err
	}

	row, lerr := s.loadProject(ctx, c, id)
	if lerr != nil {
		return nil, lerr
	}

	if row.State == ProjectTrashed {
		return nil, newError(command.CodeInvalidState, "the project %s is in the trash.", row.ID).
			withHint("%s", hintRestoreProject)
	}

	if err := s.checkDisk(); err != nil {
		return nil, forCaller(c, err)
	}

	got := s.putAndAttach(ctx, c.Actor, c.OwnerUserID, &row, req.Body, "", ImportedAsset{
		Name: name, State: string(IngestPending),
	}, rec)
	if got.Error != nil {
		return nil, got.Error
	}

	list := []ImportedAsset{got}

	if req.WaitMS > 0 {
		s.waitAssets(ctx, &row, list, time.Duration(req.WaitMS)*time.Millisecond)
	}

	s.refreshImported(ctx, c, &row, &list[0])

	if plan.KeepInLibrary {
		if kerr := s.keepInLibrary(ctx, c, list[0].Hash, name, list[0].Kind); kerr != nil {
			return nil, asError(kerr)
		}
	}

	res := &AssetImportResult{
		UntrustedNotice: UntrustedNotice, Assets: list, Imported: 1, SaveToLibrary: plan.KeepInLibrary,
		ProjectID: row.ID,
		Text: textview.Import([]textview.ImportLine{{
			ID: list[0].AssetID, Kind: list[0].Kind, State: list[0].State, Name: name,
			Deduplicated: list[0].Deduplicated, JobID: list[0].JobID,
		}}),
	}

	if list[0].Error != nil {
		res.Failed, res.Imported = 1, 0
	}

	return res, nil
}

// AssetUnlink takes a file out of one project, or out of the library when no project is named. Neither deletes
// bytes: the stored file stays while anything holds it, and the emptying of the trash takes the rest.
func (s *svc) AssetUnlink(ctx context.Context, req AssetUnlinkRequest) (*AssetUnlinkResult, error) {
	c, err := s.libraryCaller(ctx, "AssetUnlink", req.ProjectID)
	if err != nil {
		return nil, err
	}

	h, hash, ferr := s.heldFile(ctx, c, req.Hash)
	if ferr != nil {
		return nil, ferr
	}

	res := &AssetUnlinkResult{UntrustedNotice: UntrustedNotice, Hash: hash, ProjectID: req.ProjectID}

	if req.ProjectID == "" {
		rerr := s.store.Write(ctx, func(ctx context.Context, tx Tx) error {
			now := s.nowMs()
			if err := tx.AssetLibrary().RemoveLoose(ctx, c.OwnerUserID, hash, now); err != nil {
				return err
			}

			if err := appendAudit(ctx, tx, now, c.Actor, "asset.unlink", "", hash); err != nil {
				return err
			}

			return tx.AssetLibrary().Reindex(ctx, c.OwnerUserID, hash)
		})
		if errors.Is(rerr, assetlib.ErrNotFound) {
			return nil, newError(command.CodeNotFound, "the library does not keep the file %s on its own.", hash).
				withHint("a file a project holds is taken out of that project: give project_id")
		}

		if rerr != nil {
			return nil, asError(rerr)
		}

		res.Allocations = len(h.Holdings)
		res.InLibrary = res.Allocations > 0
		res.Text = withNote("the file is no longer kept in the library on its own")

		return res, nil
	}

	pid, perr := s.projectOfUnlink(ctx, c, &h, req.ProjectID)
	if perr != nil {
		return nil, perr
	}

	for _, hd := range h.Holdings {
		if hd.ProjectID != pid {
			continue
		}

		if _, terr := s.MediaTrash(ctx, MediaTrashRequest{ProjectID: hd.TimelineID, AssetID: hd.AssetID}); terr != nil {
			return nil, terr
		}
	}

	if left, _, lerr := s.heldFile(ctx, c, hash); lerr == nil {
		res.Allocations = len(left.Holdings)
	}

	_, kept := s.looseOf(ctx, c, hash)
	res.InLibrary = res.Allocations > 0 || kept
	res.Text = withNote("the file was taken out of the project " + pid)

	return res, nil
}

// projectOfUnlink checks that the file is used by the project named, which may be a timeline id.
func (s *svc) projectOfUnlink(ctx context.Context, c Caller, h *assetlib.Held, in string) (string, error) {
	id := in
	if err := s.useTimeline(ctx, c, &id, ""); err != nil {
		return "", err
	}

	if owner, err := s.store.Productions().ProjectOfTimeline(ctx, id); err == nil {
		id = owner
	}

	for _, hd := range h.Holdings {
		if hd.ProjectID == id {
			return id, nil
		}
	}

	return "", newError(command.CodeNotFound, "the project %s does not use the file.", in).withPath("project_id")
}

// looseOf reads the library row of a file for the caller.
func (s *svc) looseOf(ctx context.Context, c Caller, hash string) (assetlib.Loose, bool) {
	l, err := s.store.AssetLibrary().GetLoose(ctx, c.OwnerUserID, hash)

	return l, err == nil
}
