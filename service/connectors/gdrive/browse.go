package gdrive

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"

	coreconn "github.com/AlexGalhardo/stuarty/core/connection"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/untrusted"
)

// File is a folder or a media file of Drive as the product shows it. The name is text of the account
// of the user, so it is untrusted (SDD-007 section 8).
type File struct {
	ID       string `json:"id"`
	Name     string `json:"name"      untrusted:"true"`
	MimeType string `json:"mime_type"`
	// Kind is folder, image, video or audio.
	Kind     string `json:"kind"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
	MD5      string `json:"md5,omitempty"`
}

// ListRequest asks for one page of a folder, or of the search across the Drive.
type ListRequest struct {
	FolderID string
	Query    string
	Cursor   string
	PageSize int
}

// ListResult is one page: folders and media files, and the cursor of the next page.
type ListResult struct {
	Files      []File `json:"files"`
	NextCursor string `json:"next_cursor,omitempty"`
}

// apiFile is the member of the answer of files.list and files.get.
type apiFile struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	MimeType     string `json:"mimeType"`
	Size         string `json:"size"`
	ModifiedTime string `json:"modifiedTime"`
	MD5          string `json:"md5Checksum"`
	Trashed      bool   `json:"trashed"`
	Capabilities struct {
		CanDownload *bool `json:"canDownload"`
	} `json:"capabilities"`
}

var md5Sum = regexp.MustCompile(`^[0-9a-f]{32}$`)

// cleanName is a file name as the product holds it: cleaned of control, bidirectional and invisible
// characters and cut. It is still untrusted text.
func cleanName(name string) string {
	kept, _ := untrusted.Cut(untrusted.Clean(name), MaxName)

	return kept
}

// view makes the file the product may hold. Only the name is free text: every other member is checked
// against its format, and an optional one that does not match is left out.
func (f *apiFile) view() (File, bool) {
	if !coreconn.ValidDriveID(f.ID) {
		return File{}, false
	}

	out := File{ID: f.ID, Name: cleanName(f.Name), MimeType: f.MimeType}

	if at, err := time.Parse(time.RFC3339, f.ModifiedTime); err == nil {
		out.Modified = at.UTC().Format(time.RFC3339)
	}

	if md5Sum.MatchString(f.MD5) {
		out.MD5 = f.MD5
	}

	if f.MimeType == coreconn.DriveFolderMime {
		out.Kind = "folder"

		return out, true
	}

	kind, ok := coreconn.DriveMedia(f.MimeType)
	if !ok {
		return File{}, false
	}

	out.Kind = kind

	if f.Size != "" {
		n, err := strconv.ParseInt(f.Size, 10, 64)
		if err != nil || n < 0 {
			return File{}, false
		}

		out.Size = n
	}

	return out, true
}

// List returns one page of folders and media files (files.list). Other files are dropped on the client:
// the pages read do not show which operators the mimeType term accepts (SDD-014 section 14.2).
func (c *Client) List(ctx context.Context, cred connections.Credential, req ListRequest) (ListResult, error) {
	q, err := coreconn.DriveQuery(req.FolderID, req.Query)
	if err != nil {
		return ListResult{}, fail(KindInvalid, "query", 0)
	}

	size, err := coreconn.DrivePageSize(req.PageSize)
	if err != nil {
		return ListResult{}, fail(KindInvalid, "page_size", 0)
	}

	if !coreconn.ValidCursor(req.Cursor) {
		return ListResult{}, fail(KindInvalid, "cursor", 0)
	}

	token, err := c.access(ctx, cred)
	if err != nil {
		return ListResult{}, err
	}

	params := url.Values{
		"q": {
			q,
		},
		"pageSize":                  {strconv.Itoa(size)},
		"supportsAllDrives":         {"true"},
		"includeItemsFromAllDrives": {"true"},
		"fields":                    {"nextPageToken,files(id,name,mimeType,size,modifiedTime,md5Checksum)"},
	}
	if req.Cursor != "" {
		params.Set("pageToken", req.Cursor)
	}

	res, err := c.do(ctx, cred.Client, token, http.MethodGet, c.api("/drive/v3/files", params), http.NoBody, nil)
	if err != nil {
		return ListResult{}, err
	}

	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK {
		return ListResult{}, failed(res)
	}

	body, err := io.ReadAll(io.LimitReader(res.Body, maxListBody+1))
	if err != nil {
		return ListResult{}, fail(KindUnavailable, "read", res.StatusCode)
	}

	if len(body) > maxListBody {
		return ListResult{}, fail(KindTooLarge, "list_body", res.StatusCode)
	}

	var doc struct {
		NextPageToken string    `json:"nextPageToken"`
		Files         []apiFile `json:"files"`
	}

	if json.Unmarshal(body, &doc) != nil {
		return ListResult{}, fail(KindUnavailable, "unreadable", res.StatusCode)
	}

	out := ListResult{Files: make([]File, 0, len(doc.Files))}

	for i := range doc.Files {
		if f, ok := doc.Files[i].view(); ok && !doc.Files[i].Trashed {
			out.Files = append(out.Files, f)
		}
	}

	// Without its cursor the rest of the folder would be missing and nobody would know.
	if !coreconn.ValidCursor(doc.NextPageToken) {
		return ListResult{}, fail(KindUnavailable, "cursor", res.StatusCode)
	}

	out.NextCursor = doc.NextPageToken

	return out, nil
}

// metadata reads the facts about one file that decide whether it may be downloaded.
func (c *Client) metadata(ctx context.Context, cred connections.Credential, token, id string) (File, error) {
	q := url.Values{
		"fields":            {"id,name,mimeType,size,modifiedTime,md5Checksum,trashed,capabilities/canDownload"},
		"supportsAllDrives": {"true"},
	}

	res, err := c.do(
		ctx,
		cred.Client,
		token,
		http.MethodGet,
		c.api("/drive/v3/files/"+url.PathEscape(id), q),
		http.NoBody,
		nil,
	)
	if err != nil {
		return File{}, err
	}

	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK {
		return File{}, failed(res)
	}

	body, _ := io.ReadAll(io.LimitReader(res.Body, maxMetaBody))

	var f apiFile
	if json.Unmarshal(body, &f) != nil {
		return File{}, fail(KindUnavailable, "unreadable", res.StatusCode)
	}

	switch {
	case f.ID != id:
		return File{}, fail(KindUnavailable, "another_file", res.StatusCode)
	case f.Trashed:
		return File{}, fail(KindNotFound, "trashed", res.StatusCode)
	case f.Capabilities.CanDownload != nil && !*f.Capabilities.CanDownload:
		return File{}, fail(KindRefused, "not_downloadable", res.StatusCode)
	}

	view, ok := f.view()
	if !ok || view.Kind == "folder" {
		return File{}, fail(KindInvalid, "not_media", res.StatusCode)
	}

	return view, nil
}

// Download streams one media file into dst, bounded by maxBytes. The size Drive states is checked
// first, and the stream is read through a limit of one byte more, so a server that lies about the size
// is still cut. A file of another size than the one stated is refused, because it was cut or changed
// on the way. After any error, dst may hold a partial file, which the caller discards.
func (c *Client) Download(
	ctx context.Context, cred connections.Credential, id string, dst io.Writer, maxBytes int64,
) (File, error) {
	if !coreconn.ValidDriveID(id) {
		return File{}, fail(KindInvalid, "file_id", 0)
	}

	if maxBytes <= 0 {
		return File{}, fail(KindInvalid, "limit", 0)
	}

	token, err := c.access(ctx, cred)
	if err != nil {
		return File{}, err
	}

	meta, err := c.metadata(ctx, cred, token, id)
	if err != nil {
		return File{}, err
	}

	if meta.Size > maxBytes {
		return File{}, fail(KindTooLarge, "size", 0)
	}

	q := url.Values{"alt": {"media"}, "supportsAllDrives": {"true"}}

	res, err := c.do(
		ctx,
		cred.Client,
		token,
		http.MethodGet,
		c.api("/drive/v3/files/"+url.PathEscape(id), q),
		http.NoBody,
		nil,
	)
	if err != nil {
		return File{}, err
	}

	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK {
		return File{}, failed(res)
	}

	if res.ContentLength > maxBytes {
		return File{}, fail(KindTooLarge, "size", res.StatusCode)
	}

	out := &sink{w: dst}

	// maxBytes+1 would overflow for a limit that means none.
	n, err := io.Copy(out, io.LimitReader(res.Body, min(maxBytes, math.MaxInt64-1)+1))

	switch {
	case out.err != nil:
		return File{}, fmt.Errorf("gdrive: write the file: %w", out.err)
	case err != nil:
		return File{}, transport(err)
	case n > maxBytes:
		return File{}, fail(KindTooLarge, "stream", res.StatusCode)
	case meta.Size != 0 && n != meta.Size:
		return File{}, fail(KindUnavailable, "incomplete", res.StatusCode)
	}

	meta.Size = n

	return meta, nil
}

// sink remembers a failure to write, such as a full disk, so that it is not reported as one of the network.
type sink struct {
	w   io.Writer
	err error
}

func (s *sink) Write(p []byte) (int, error) {
	n, err := s.w.Write(p)
	if err != nil {
		s.err = err
	}

	return n, err
}
