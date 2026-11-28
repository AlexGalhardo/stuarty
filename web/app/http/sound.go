package httpapi

import (
	"context"
	"encoding/json"
	"os"
	"strconv"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/service"

	"github.com/AlexGalhardo/vukem/web"
)

// The audio documents of SDD-026: the HTTP face of the sound operations of the Service. Each handler parses its
// input, calls one method and formats the result; the rules are in core/audio and the engine.

type soundCreateIn struct {
	Name       string `json:"name,omitempty"        doc:"1 to 120 characters; default the name of the file, or Untitled sound."`
	SampleRate int    `json:"sample_rate,omitempty" doc:"48000 (default) or 44100."`
	Hash       string `json:"hash,omitempty"        doc:"sha256: and 64 hex characters: a sound or a video of the workspace, to put on a voice track."`
	Path       string `json:"path,omitempty"        doc:"An absolute path to an audio or video file on the machine of the server, read with the rules of media:import."`
	ProjectID  string `json:"project_id,omitempty"  doc:"Link the sound to this project."`
	WaitMS     int    `json:"wait_ms,omitempty"     doc:"How long to wait for the ingest of a path, 0 to 25000; default 10000."`
	ID         string `json:"id,omitempty"          doc:"An id of your own (local mode); E_ID_EXISTS when taken."`
}

type soundListIn struct {
	ProjectID string `json:"project_id,omitempty" doc:"Only the sounds linked to this project."`
	pageIn
}

type soundIDIn struct {
	ID string `json:"id" validate:"required"`
}

// SoundOperation is one operation of a sound batch: the command name and its arguments. The OpenAPI document
// replaces args by the schema of each command of the audio registry.
type SoundOperation struct {
	Op   string         `json:"op"             validate:"required" doc:"A command name, as listed by GET /commands?domain=audio."`
	Args map[string]any `json:"args,omitempty"                     doc:"The arguments of the command."`
}

type soundEditIn struct {
	ID             string           `json:"id"                        validate:"required"`
	BaseRevision   int64            `json:"base_revision"             validate:"required"               doc:"The revision the batch was planned against."`
	Operations     []SoundOperation `json:"operations"                validate:"required,min=1,max=200"`
	IdempotencyKey string           `json:"idempotency_key,omitempty"                                   doc:"8 to 64 characters; the Idempotency-Key header is the same."`
	DryRun         any              `json:"dry_run,omitempty"`
}

type soundExportIn struct {
	ID          string `json:"id"                     validate:"required"`
	Format      string `json:"format,omitempty"                           doc:"wav (default), flac, mp3, aac or opus."`
	BitDepth    int    `json:"bit_depth,omitempty"                        doc:"16, 24 or 32 for a wav; 16 or 24 for a flac; default 24."`
	BitrateKbps int    `json:"bitrate_kbps,omitempty"                     doc:"24 to 320, for mp3, aac and opus."`
	VBRQuality  *int   `json:"vbr_quality,omitempty"                      doc:"0 (best) to 9, for mp3, instead of a bit rate."`
	Title       string `json:"title,omitempty"                            doc:"The title tag; default the name of the sound."`
	Artist      string `json:"artist,omitempty"`
	Album       string `json:"album,omitempty"`
	Date        string `json:"date,omitempty"`
	Comment     string `json:"comment,omitempty"`
	ToLibrary   bool   `json:"to_library,omitempty"                       doc:"Also keep the file as a Sound Asset."`
}

type soundAnalyzeIn struct {
	ID     string `json:"id"               validate:"required"`
	From   int64  `json:"from,omitempty"                       doc:"Samples of the sound; default the start."`
	Until  int64  `json:"until,omitempty"                      doc:"Samples of the sound; default the end."`
	Series string `json:"series,omitempty"                     doc:"true for one point per 100 ms of the meters and the spectrum."`
	FxID   string `json:"fx_id,omitempty"                      doc:"The id of an eq effect: its response is returned."`
}

type soundWaveformIn struct {
	ID      string `json:"id"                validate:"required"`
	ClipID  string `json:"clip_id,omitempty"                     doc:"The peaks of the part of its file that this clip plays; default the mix."`
	From    int64  `json:"from,omitempty"                        doc:"Samples of the sound; default the start."`
	Until   int64  `json:"until,omitempty"                       doc:"Samples of the sound; default the end."`
	Buckets int    `json:"buckets,omitempty"                     doc:"1 to 8192; default 800."`
	Rev     int64  `json:"rev,omitempty"                         doc:"Only a cache key of the caller."`
}

type soundSpectrogramIn struct {
	ID      string `json:"id"                validate:"required"`
	From    int64  `json:"from,omitempty"`
	Until   int64  `json:"until,omitempty"`
	Columns int    `json:"columns,omitempty"                     doc:"1 to 4096; default 400."`
	Bins    int    `json:"bins,omitempty"                        doc:"1 to 512; default 128."`
	Rev     int64  `json:"rev,omitempty"                         doc:"Only a cache key of the caller."`
}

type soundPreviewIn struct {
	ID  string `json:"id"            validate:"required"`
	Rev int64  `json:"rev,omitempty"                     doc:"The revision the caller expects; another one is E_REVISION_CONFLICT."`
}

type soundHistoryIn struct {
	ID    string `json:"id"              validate:"required"`
	Limit int    `json:"limit,omitempty"                     doc:"1 to 100; default 30."`
}

type soundFileIn struct {
	ID   string `json:"id"   validate:"required"`
	Name string `json:"name" validate:"required" doc:"The file name SoundExport returned: <revision>-<12 hex>.<ext>."`
}

func (h *apiHandler) soundCreate(c *web.Ctx, in soundCreateIn) (service.SoundCreateResult, error) {
	res, err := h.Service.SoundCreate(c.Context(), service.SoundCreateRequest{
		Name: in.Name, SampleRate: in.SampleRate, Hash: in.Hash, Path: in.Path, ProjectID: in.ProjectID,
		WaitMS: in.WaitMS, ID: in.ID,
	})
	if res != nil && res.SoundID != "" {
		revisionHeader(c, res.Revision)
	}

	return deref(res), err
}

func (h *apiHandler) soundList(c *web.Ctx, in soundListIn) (service.SoundListResult, error) {
	res, err := h.Service.SoundList(
		c.Context(),
		service.SoundListRequest{ProjectID: in.ProjectID, Page: page(in.pageIn)},
	)

	return deref(res), err
}

func (h *apiHandler) soundGet(c *web.Ctx, in soundIDIn) (service.SoundDescribeResult, error) {
	res, err := h.Service.SoundDescribe(c.Context(), service.SoundDescribeRequest{SoundID: in.ID})
	if res != nil {
		revisionHeader(c, res.Revision)
	}

	return deref(res), err
}

// idempotencyKey is the key of a request: the member, or the header, which may not differ.
func idempotencyKey(c *web.Ctx, member string) (string, error) {
	header := c.Header("Idempotency-Key")
	if header == "" {
		return member, nil
	}

	if member != "" && member != header {
		return "", &service.Error{
			Code: command.CodeValidation, Path: "idempotency_key",
			Message: "the Idempotency-Key header and the idempotency_key member differ.",
		}
	}

	return header, nil
}

func (h *apiHandler) soundEdit(c *web.Ctx, in soundEditIn) (service.SoundEditResult, error) {
	key, err := idempotencyKey(c, in.IdempotencyKey)
	if err != nil {
		return service.SoundEditResult{}, err
	}

	ops := make([]command.Operation, len(in.Operations))

	for i, o := range in.Operations {
		args := o.Args
		if args == nil {
			args = map[string]any{}
		}

		raw, merr := json.Marshal(args)
		if merr != nil {
			return service.SoundEditResult{}, &service.Error{
				Code: command.CodeValidation, Path: "operations", Message: "the arguments are not valid JSON.",
			}
		}

		ops[i] = command.Operation{Op: o.Op, Args: raw}
	}

	dryRun, err := readDryRun(c, in.DryRun)
	if err != nil {
		return service.SoundEditResult{}, err
	}

	res, err := h.Service.SoundEdit(c.Context(), service.SoundEditRequest{
		SoundID: in.ID, BaseRevision: in.BaseRevision, Operations: ops, IdempotencyKey: key, DryRun: dryRun,
	})
	if err != nil {
		return service.SoundEditResult{}, err
	}

	revisionHeader(c, res.Revision)

	return *res, nil
}

func (h *apiHandler) soundStep(
	c *web.Ctx,
	in stepIn,
	fn func(ctx context.Context, req service.SoundStepRequest) (*service.SoundStepResult, error),
) (service.SoundStepResult, error) {
	dryRun, err := readDryRun(c, in.DryRun)
	if err != nil {
		return service.SoundStepResult{}, err
	}

	res, err := fn(c.Context(), service.SoundStepRequest{SoundID: in.ID, DryRun: dryRun})
	if err != nil {
		return service.SoundStepResult{}, err
	}

	revisionHeader(c, res.Revision)

	return *res, nil
}

func (h *apiHandler) soundExport(c *web.Ctx, in soundExportIn) (service.SoundExportResult, error) {
	res, err := h.Service.SoundExport(c.Context(), service.SoundExportRequest{
		SoundID:     in.ID,
		Format:      in.Format,
		BitDepth:    in.BitDepth,
		BitrateKbps: in.BitrateKbps,
		VBRQuality:  in.VBRQuality,
		Title:       in.Title,
		Artist:      in.Artist,
		Album:       in.Album,
		Date:        in.Date,
		Comment:     in.Comment,
		ToLibrary:   in.ToLibrary,
	})

	return deref(res), err
}

func (h *apiHandler) soundAnalyze(c *web.Ctx, in soundAnalyzeIn) (service.SoundAnalyzeResult, error) {
	res, err := h.Service.SoundAnalyze(c.Context(), service.SoundAnalyzeRequest{
		SoundID: in.ID, From: in.From, Until: in.Until, Series: in.Series == "true", FxID: in.FxID,
	})
	if res != nil {
		revisionHeader(c, res.Revision)
	}

	return deref(res), err
}

// soundImportFile is POST /audio-docs/import/file (SDD-026 section 9): the body is the file or the microphone take,
// the other members are the query. As for an image the route binds no input, so the framework never parses the
// body; the limit of the router is replaced by the one of a sound upload and the Service reads at most that many
// bytes into the content store.
func (h *apiHandler) soundImportFile(c *web.Ctx, _ noIn) (service.SoundCreateResult, error) {
	r := c.Request()
	web.LimitBody(c.Writer(), r, service.MaxSoundFileBytes+1)

	number := func(name string) (int64, error) {
		raw := c.Query(name)
		if raw == "" {
			return 0, nil
		}

		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			return 0, &service.Error{
				Code: command.CodeValidation, Path: name, Message: name + " must be a whole number of 0 or more.",
			}
		}

		return n, nil
	}

	var vals [4]int64

	for i, name := range []string{"sample_rate", "wait_ms", "start", "base_revision"} {
		n, err := number(name)
		if err != nil {
			return service.SoundCreateResult{}, err
		}

		vals[i] = n
	}

	key, err := idempotencyKey(c, c.Query("idempotency_key"))
	if err != nil {
		return service.SoundCreateResult{}, err
	}

	res, err := h.Service.SoundImportFile(c.Context(), service.SoundImportFileRequest{
		Name: c.Query("name"), SampleRate: int(vals[0]), WaitMS: int(vals[1]), ProjectID: c.Query("project_id"),
		SoundID: c.Query("sound_id"), TrackID: c.Query("track_id"), Start: vals[2], BaseRevision: vals[3],
		IdempotencyKey: key, FileName: c.Query("file_name"), Body: r.Body, Size: r.ContentLength,
	})
	if err != nil {
		return service.SoundCreateResult{}, err
	}

	if res.SoundID != "" {
		revisionHeader(c, res.Revision)
	}

	return *res, nil
}

func (h *apiHandler) soundWaveform(c *web.Ctx, in soundWaveformIn) (service.SoundWaveformResult, error) {
	res, err := h.Service.SoundWaveform(c.Context(), service.SoundWaveformRequest{
		SoundID: in.ID, ClipID: in.ClipID, From: in.From, Until: in.Until, Buckets: in.Buckets,
	})
	if res != nil {
		revisionHeader(c, res.Revision)
	}

	return deref(res), err
}

func (h *apiHandler) soundSpectrogram(c *web.Ctx, in soundSpectrogramIn) (service.SoundSpectrogramResult, error) {
	res, err := h.Service.SoundSpectrogram(c.Context(), service.SoundSpectrogramRequest{
		SoundID: in.ID, From: in.From, Until: in.Until, Columns: in.Columns, Bins: in.Bins,
	})
	if res != nil {
		revisionHeader(c, res.Revision)
	}

	return deref(res), err
}

// serveSound answers a file of the workspace with the Range support of http.ServeContent.
func (h *apiHandler) serveSound(c *web.Ctx, f *service.File, disposition, cache string) error {
	hd := c.Writer().Header()
	hd.Set("Content-Type", f.ContentType)
	hd.Set("Cache-Control", cache)
	hd.Set("ETag", f.ETag)

	if disposition != "" {
		hd.Set("Content-Disposition", disposition+`; filename="`+f.DownloadName+`"`)
	}

	return c.File(os.DirFS(string(h.Workspace)), f.Path)
}

// soundPreview is GET /audio-docs/{id}/preview: the rendered mix of the current revision, 16-bit WAV, with ranges.
func (h *apiHandler) soundPreview(c *web.Ctx, in soundPreviewIn) (noIn, error) {
	f, err := h.Service.SoundPreview(c.Context(), service.SoundPreviewRequest{SoundID: in.ID, Revision: in.Rev})
	if err != nil {
		return noIn{}, err
	}

	return noIn{}, h.serveSound(c, f, "inline", "private, no-cache")
}

// soundFile is GET /audio-docs/{id}/exports/{name}: the file as a download.
func (h *apiHandler) soundFile(c *web.Ctx, in soundFileIn) (noIn, error) {
	f, err := h.Service.SoundFile(c.Context(), service.SoundFileRequest{SoundID: in.ID, Name: in.Name})
	if err != nil {
		return noIn{}, err
	}

	return noIn{}, h.serveSound(c, f, "attachment", "private, max-age="+strconv.Itoa(f.MaxAge)+", immutable")
}

func (h *apiHandler) soundHistory(c *web.Ctx, in soundHistoryIn) (service.SoundHistoryResult, error) {
	res, err := h.Service.SoundHistory(c.Context(), service.SoundHistoryRequest{SoundID: in.ID, Limit: in.Limit})
	if res != nil {
		revisionHeader(c, res.Revision)
	}

	return deref(res), err
}

type soundRevertIn struct {
	ID           string `json:"id"                      validate:"required"`
	Revision     int64  `json:"revision,omitempty"                          doc:"The revision to go back to; or checkpoint."`
	Checkpoint   string `json:"checkpoint,omitempty"                        doc:"The name of a checkpoint to go back to; or revision."`
	BaseRevision int64  `json:"base_revision,omitempty"                     doc:"The revision the caller read; default the current one."`
	DryRun       any    `json:"dry_run,omitempty"`
}

type soundDiffIn struct {
	ID             string `json:"id"                        validate:"required"`
	From           int64  `json:"from,omitempty"                                doc:"The revision the diff starts from; or from_checkpoint."`
	FromCheckpoint string `json:"from_checkpoint,omitempty"                     doc:"The name of the checkpoint the diff starts from; or from."`
	Until          int64  `json:"until,omitempty"                               doc:"The revision the diff ends at; default the current one."`
}

type soundCheckpointCreateIn struct {
	ID       string `json:"id"                 validate:"required"`
	Name     string `json:"name"               validate:"required" doc:"1 to 60 characters, no slash."`
	Note     string `json:"note,omitempty"                         doc:"Up to 300 characters."`
	Revision int64  `json:"revision,omitempty"                     doc:"The revision to name; default the current one."`
}

type soundCheckpointRenameIn struct {
	ID      string  `json:"id"             validate:"required"`
	Name    string  `json:"name"           validate:"required" doc:"The checkpoint to rename."`
	NewName string  `json:"new_name"       validate:"required" doc:"The new name."`
	Note    *string `json:"note,omitempty"                     doc:"Replaces the note when present."`
}

type soundCheckpointRemoveIn struct {
	ID   string `json:"id"   validate:"required"`
	Name string `json:"name" validate:"required" doc:"The checkpoint to remove."`
}

func (h *apiHandler) registerSounds() {
	register(h, "audio_docs.create", h.soundCreate)
	register(h, "audio_docs.list", h.soundList)
	register(h, "audio_docs.get", h.soundGet)
	register(h, "audio_docs.edit", h.soundEdit)
	register(h, "audio_docs.undo", func(c *web.Ctx, in stepIn) (service.SoundStepResult, error) {
		return h.soundStep(c, in, h.Service.SoundUndo)
	})
	register(h, "audio_docs.redo", func(c *web.Ctx, in stepIn) (service.SoundStepResult, error) {
		return h.soundStep(c, in, h.Service.SoundRedo)
	})
	register(h, "audio_docs.revert", func(c *web.Ctx, in soundRevertIn) (service.SoundRevertResult, error) {
		dryRun, err := readDryRun(c, in.DryRun)
		if err != nil {
			return service.SoundRevertResult{}, err
		}

		res, err := h.Service.SoundRevert(c.Context(), service.SoundRevertRequest{
			SoundID:      in.ID,
			Revision:     in.Revision,
			Checkpoint:   in.Checkpoint,
			BaseRevision: in.BaseRevision,
			DryRun:       dryRun,
		})
		if res != nil {
			revisionHeader(c, res.Revision)
		}

		return deref(res), err
	})
	register(h, "audio_docs.diff", func(c *web.Ctx, in soundDiffIn) (service.SoundDiffResult, error) {
		res, err := h.Service.SoundDiff(c.Context(), service.SoundDiffRequest{
			SoundID: in.ID, From: in.From, FromCheckpoint: in.FromCheckpoint, Until: in.Until,
		})

		return deref(res), err
	})
	register(
		h,
		"audio_docs.checkpoints.list",
		func(c *web.Ctx, in soundIDIn) (service.SoundCheckpointListResult, error) {
			res, err := h.Service.SoundCheckpointList(c.Context(), service.SoundCheckpointListRequest{SoundID: in.ID})

			return deref(res), err
		},
	)
	register(
		h,
		"audio_docs.checkpoints.create",
		func(c *web.Ctx, in soundCheckpointCreateIn) (service.Checkpoint, error) {
			res, err := h.Service.SoundCheckpointCreate(c.Context(), service.SoundCheckpointCreateRequest{
				SoundID: in.ID, Name: in.Name, Note: in.Note, Revision: in.Revision,
			})

			return deref(res), err
		},
	)
	register(
		h,
		"audio_docs.checkpoints.rename",
		func(c *web.Ctx, in soundCheckpointRenameIn) (service.Checkpoint, error) {
			res, err := h.Service.SoundCheckpointRename(c.Context(), service.SoundCheckpointRenameRequest{
				SoundID: in.ID, Name: in.Name, NewName: in.NewName, Note: in.Note,
			})

			return deref(res), err
		},
	)
	register(
		h,
		"audio_docs.checkpoints.remove",
		func(c *web.Ctx, in soundCheckpointRemoveIn) (service.Checkpoint, error) {
			res, err := h.Service.SoundCheckpointRemove(
				c.Context(), service.SoundCheckpointRemoveRequest{SoundID: in.ID, Name: in.Name},
			)

			return deref(res), err
		},
	)
	register(h, "audio_docs.export", h.soundExport)
	register(h, "audio_docs.loudness", h.soundAnalyze)
	register(h, "audio_docs.import_file", h.soundImportFile)
	register(h, "audio_docs.waveform", h.soundWaveform)
	register(h, "audio_docs.spectrogram", h.soundSpectrogram)
	register(h, "audio_docs.preview", h.soundPreview)
	register(h, "audio_docs.history", h.soundHistory)
	register(h, "audio_docs.exports.get", h.soundFile)
}
