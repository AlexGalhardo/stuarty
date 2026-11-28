package remote

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/service"
)

// The sound operations of SDD-026 section 9 over HTTP.

func soundPath(id, suffix string) string { return "/audio-docs/" + segment(id) + suffix }

// SoundCreate implements service.Service.
func (c *Client) SoundCreate(ctx context.Context, req service.SoundCreateRequest) (*service.SoundCreateResult, error) {
	return post[service.SoundCreateResult](ctx, c, "/audio-docs", req)
}

// SoundList implements service.Service.
func (c *Client) SoundList(ctx context.Context, req service.SoundListRequest) (*service.SoundListResult, error) {
	q := url.Values{}
	setIf(q, "project_id", req.ProjectID)

	return get[service.SoundListResult](ctx, c, "/audio-docs", pageQuery(q, req.Page))
}

// SoundDescribe implements service.Service.
func (c *Client) SoundDescribe(
	ctx context.Context, req service.SoundDescribeRequest,
) (*service.SoundDescribeResult, error) {
	return get[service.SoundDescribeResult](ctx, c, soundPath(req.SoundID, ""), nil)
}

// SoundEdit implements service.Service.
func (c *Client) SoundEdit(ctx context.Context, req service.SoundEditRequest) (*service.SoundEditResult, error) {
	return post[service.SoundEditResult](ctx, c, soundPath(req.SoundID, "/edit"), editBody{
		BaseRevision:   req.BaseRevision,
		Operations:     req.Operations,
		IdempotencyKey: req.IdempotencyKey,
		DryRun:         req.DryRun,
	})
}

// SoundUndo implements service.Service.
func (c *Client) SoundUndo(ctx context.Context, req service.SoundStepRequest) (*service.SoundStepResult, error) {
	return post[service.SoundStepResult](ctx, c, soundPath(req.SoundID, "/undo"), dryBody{req.DryRun})
}

// SoundRedo implements service.Service.
func (c *Client) SoundRedo(ctx context.Context, req service.SoundStepRequest) (*service.SoundStepResult, error) {
	return post[service.SoundStepResult](ctx, c, soundPath(req.SoundID, "/redo"), dryBody{req.DryRun})
}

// SoundRevert implements service.Service.
func (c *Client) SoundRevert(ctx context.Context, req service.SoundRevertRequest) (*service.SoundRevertResult, error) {
	body := struct {
		Revision     int64  `json:"revision,omitempty"`
		Checkpoint   string `json:"checkpoint,omitempty"`
		BaseRevision int64  `json:"base_revision,omitempty"`
		DryRun       bool   `json:"dry_run,omitempty"`
	}{req.Revision, req.Checkpoint, req.BaseRevision, req.DryRun}

	return post[service.SoundRevertResult](ctx, c, soundPath(req.SoundID, "/revert"), body)
}

// SoundDiff implements service.Service.
func (c *Client) SoundDiff(ctx context.Context, req service.SoundDiffRequest) (*service.SoundDiffResult, error) {
	q := url.Values{}
	setIf(q, "from_checkpoint", req.FromCheckpoint)

	if req.From > 0 {
		q.Set("from", strconv.FormatInt(req.From, 10))
	}

	if req.Until > 0 {
		q.Set("until", strconv.FormatInt(req.Until, 10))
	}

	return get[service.SoundDiffResult](ctx, c, soundPath(req.SoundID, "/diff"), q)
}

// SoundCheckpointCreate implements service.Service.
func (c *Client) SoundCheckpointCreate(
	ctx context.Context, req service.SoundCheckpointCreateRequest,
) (*service.Checkpoint, error) {
	body := struct {
		Name     string `json:"name"`
		Note     string `json:"note,omitempty"`
		Revision int64  `json:"revision,omitempty"`
	}{req.Name, req.Note, req.Revision}

	return post[service.Checkpoint](ctx, c, soundPath(req.SoundID, "/checkpoints"), body)
}

// SoundCheckpointList implements service.Service.
func (c *Client) SoundCheckpointList(
	ctx context.Context, req service.SoundCheckpointListRequest,
) (*service.SoundCheckpointListResult, error) {
	return get[service.SoundCheckpointListResult](ctx, c, soundPath(req.SoundID, "/checkpoints"), nil)
}

// SoundCheckpointRename implements service.Service.
func (c *Client) SoundCheckpointRename(
	ctx context.Context, req service.SoundCheckpointRenameRequest,
) (*service.Checkpoint, error) {
	body := struct {
		NewName string  `json:"new_name"`
		Note    *string `json:"note,omitempty"`
	}{req.NewName, req.Note}

	out := new(service.Checkpoint)
	if err := c.do(
		ctx,
		http.MethodPatch,
		soundPath(req.SoundID, "/checkpoints/"+segment(req.Name)),
		nil,
		body,
		out,
	); err != nil {
		return nil, err
	}

	return out, nil
}

// SoundCheckpointRemove implements service.Service.
func (c *Client) SoundCheckpointRemove(
	ctx context.Context, req service.SoundCheckpointRemoveRequest,
) (*service.Checkpoint, error) {
	out := new(service.Checkpoint)
	if err := c.do(
		ctx,
		http.MethodDelete,
		soundPath(req.SoundID, "/checkpoints/"+segment(req.Name)),
		nil,
		nil,
		out,
	); err != nil {
		return nil, err
	}

	return out, nil
}

// SoundExport implements service.Service.
func (c *Client) SoundExport(ctx context.Context, req service.SoundExportRequest) (*service.SoundExportResult, error) {
	// The document is in the path: the route refuses a body that names it as an unknown member.
	body := struct {
		Format      string `json:"format,omitempty"`
		BitDepth    int    `json:"bit_depth,omitempty"`
		BitrateKbps int    `json:"bitrate_kbps,omitempty"`
		VBRQuality  *int   `json:"vbr_quality,omitempty"`
		Title       string `json:"title,omitempty"`
		Artist      string `json:"artist,omitempty"`
		Album       string `json:"album,omitempty"`
		Date        string `json:"date,omitempty"`
		Comment     string `json:"comment,omitempty"`
		ToLibrary   bool   `json:"to_library,omitempty"`
	}{
		req.Format, req.BitDepth, req.BitrateKbps, req.VBRQuality, req.Title, req.Artist, req.Album, req.Date,
		req.Comment, req.ToLibrary,
	}

	return post[service.SoundExportResult](ctx, c, soundPath(req.SoundID, "/export"), body)
}

// SoundAnalyze implements service.Service.
func (c *Client) SoundAnalyze(
	ctx context.Context,
	req service.SoundAnalyzeRequest,
) (*service.SoundAnalyzeResult, error) {
	q := url.Values{}
	setIf(q, "fx_id", req.FxID)

	if req.From > 0 {
		q.Set("from", strconv.FormatInt(req.From, 10))
	}

	if req.Until > 0 {
		q.Set("until", strconv.FormatInt(req.Until, 10))
	}

	if req.Series {
		q.Set("series", "true")
	}

	return get[service.SoundAnalyzeResult](ctx, c, soundPath(req.SoundID, "/loudness"), q)
}

// SoundImportFile implements service.Service: the bytes of the file are the body, the other members the query.
func (c *Client) SoundImportFile(
	ctx context.Context, req service.SoundImportFileRequest,
) (*service.SoundCreateResult, error) {
	q := url.Values{}
	setIf(q, "file_name", req.FileName)
	setIf(q, "sound_id", req.SoundID)
	setIf(q, "track_id", req.TrackID)
	setIf(q, "name", req.Name)
	setIf(q, "project_id", req.ProjectID)
	setIf(q, "idempotency_key", req.IdempotencyKey)

	if req.Start > 0 {
		q.Set("start", strconv.FormatInt(req.Start, 10))
	}

	if req.SampleRate > 0 {
		q.Set("sample_rate", strconv.Itoa(req.SampleRate))
	}

	if req.WaitMS > 0 {
		q.Set("wait_ms", strconv.Itoa(req.WaitMS))
	}

	if req.BaseRevision > 0 {
		q.Set("base_revision", strconv.FormatInt(req.BaseRevision, 10))
	}

	out := new(service.SoundCreateResult)
	if err := c.do(
		ctx,
		http.MethodPost,
		"/audio-docs/import/file",
		q,
		fileBody{r: req.Body, size: req.Size},
		out,
	); err != nil {
		return nil, err
	}

	return out, nil
}

func (*Client) binary(what, route string) error {
	return &service.Error{
		Code: command.CodeInternal, Message: what + " is not read over this client.", Hint: "read it from " + route,
	}
}

// SoundWaveform implements service.Service. The peaks are read from their URL by the screen.
func (c *Client) SoundWaveform(context.Context, service.SoundWaveformRequest) (*service.SoundWaveformResult, error) {
	return nil, c.binary("the waveform of a sound", "GET /audio-docs/{id}/waveform")
}

// SoundSpectrogram implements service.Service.
func (c *Client) SoundSpectrogram(
	context.Context, service.SoundSpectrogramRequest,
) (*service.SoundSpectrogramResult, error) {
	return nil, c.binary("the spectrogram of a sound", "GET /audio-docs/{id}/spectrogram")
}

// SoundPreview implements service.Service.
func (c *Client) SoundPreview(context.Context, service.SoundPreviewRequest) (*service.File, error) {
	return nil, c.binary("the sound of a document", "GET /audio-docs/{id}/preview")
}

// SoundHistory implements service.Service.
func (c *Client) SoundHistory(
	ctx context.Context,
	req service.SoundHistoryRequest,
) (*service.SoundHistoryResult, error) {
	q := url.Values{}

	if req.Limit > 0 {
		q.Set("limit", strconv.Itoa(req.Limit))
	}

	return get[service.SoundHistoryResult](ctx, c, soundPath(req.SoundID, "/history"), q)
}

// SoundFile implements service.Service. A stored file is a path inside the workspace of the server.
func (c *Client) SoundFile(context.Context, service.SoundFileRequest) (*service.File, error) {
	return nil, c.binary("an exported sound", "GET /audio-docs/{id}/exports/{name}")
}
