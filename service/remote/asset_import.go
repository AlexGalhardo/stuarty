package remote

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/AlexGalhardo/stuarty/service"
)

// AssetImport implements service.Service.
func (c *Client) AssetImport(ctx context.Context, req service.AssetImportRequest) (*service.AssetImportResult, error) {
	return post[service.AssetImportResult](ctx, c, "/assets/import", req)
}

// AssetUpload implements service.Service.
func (c *Client) AssetUpload(ctx context.Context, req service.AssetUploadRequest) (*service.AssetImportResult, error) {
	q := url.Values{}
	setIf(q, "file_name", req.FileName)
	setIf(q, "project_id", req.ProjectID)
	setIf(q, "timeline_id", req.TimelineID)

	if req.SaveToLibrary != nil {
		q.Set("save_to_library", strconv.FormatBool(*req.SaveToLibrary))
	}

	if req.WaitMS > 0 {
		q.Set("wait_ms", strconv.Itoa(req.WaitMS))
	}

	if req.DryRun {
		q.Set("dry_run", "true")
	}

	out := new(service.AssetImportResult)
	if err := c.do(ctx, http.MethodPost, "/assets/upload", q, fileBody{r: req.Body, size: req.Size}, out); err != nil {
		return nil, err
	}

	return out, nil
}

// AssetUnlink implements service.Service.
func (c *Client) AssetUnlink(ctx context.Context, req service.AssetUnlinkRequest) (*service.AssetUnlinkResult, error) {
	return post[service.AssetUnlinkResult](ctx, c, assetPath(req.Hash, "/unlink"), req)
}
