package gdrive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	coreconn "github.com/AlexGalhardo/stuarty/core/connection"
	"github.com/AlexGalhardo/stuarty/service/connections"
)

// Approval is the proof that a person, or a rule a person wrote, approved an upload (ADR-0032). Only
// Approved makes one, and it is called by the runner of the approved job of kind drive.export; a zero
// Approval is refused before any request is built.
type Approval struct{ id string }

// Approved returns the proof for the approval request id. It is for the runner of an approved job and
// for nothing else: the surfaces never call it.
func Approved(id string) Approval { return Approval{id: id} }

// ID is the approval request the proof came from, for the audit row.
func (a Approval) ID() string { return a.id }

// UploadRequest is one finished file to put in Drive.
type UploadRequest struct {
	Name     string
	MimeType string
	FolderID string
	// Body is read at any offset, so a failed chunk is sent again from the right place.
	Body io.ReaderAt
	Size int64
	// Approval is required.
	Approval Approval
}

func (r *UploadRequest) check() error {
	if r.Approval.id == "" {
		return ErrNotApproved
	}

	if n := utf8.RuneCountInString(r.Name); n < 1 || n > MaxName || strings.ContainsFunc(r.Name, unicode.IsControl) ||
		strings.ContainsAny(r.Name, `/\`) {
		return fail(KindInvalid, "name", 0)
	}

	if _, ok := coreconn.DriveMedia(r.MimeType); !ok || strings.ContainsAny(r.MimeType, "\r\n;,") {
		return fail(KindInvalid, "mime_type", 0)
	}

	if r.FolderID != "" && !coreconn.ValidDriveID(r.FolderID) {
		return fail(KindInvalid, "folder_id", 0)
	}

	if r.Body == nil || r.Size <= 0 {
		return fail(KindInvalid, "body", 0)
	}

	return nil
}

// Upload puts one file in Drive with the resumable upload. It refuses, before any request, a request
// without the proof of an approval and a connection whose person did not allow exports.
func (c *Client) Upload(ctx context.Context, cred connections.Credential, req UploadRequest) (File, error) {
	if err := req.check(); err != nil {
		return File{}, err
	}

	secret, ferr := coreconn.ParseDriveSecret(cred.Secret)
	if ferr != nil {
		return File{}, fail(KindAuth, "bad_credential", 0)
	}

	if !secret.AllowExport {
		return File{}, ErrExportDisabled
	}

	token, err := c.access(ctx, cred)
	if err != nil {
		return File{}, err
	}

	session, err := c.startUpload(ctx, cred, token, &req)
	if err != nil {
		return File{}, err
	}

	return c.sendChunks(ctx, cred, session, &req)
}

func (c *Client) startUpload(
	ctx context.Context,
	cred connections.Credential,
	token string,
	req *UploadRequest,
) (string, error) {
	meta := map[string]any{"name": req.Name}
	if req.FolderID != "" {
		meta["parents"] = []string{req.FolderID}
	}

	body, err := json.Marshal(meta)
	if err != nil {
		return "", fail(KindInvalid, "metadata", 0)
	}

	h := http.Header{}
	h.Set("Content-Type", "application/json; charset=UTF-8")
	h.Set("X-Upload-Content-Type", req.MimeType)
	h.Set("X-Upload-Content-Length", strconv.FormatInt(req.Size, 10))

	endpoint := strings.TrimSuffix(
		c.cfg.UploadBase,
		"/",
	) + "/drive/v3/files?uploadType=resumable&supportsAllDrives=true"

	res, err := c.do(ctx, cred.Client, token, http.MethodPost, endpoint, bytes.NewReader(body), h)
	if err != nil {
		return "", err
	}

	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK {
		return "", failed(res)
	}

	return c.sessionURL(res.Header.Get("Location"))
}

// sessionURL accepts the address of the upload session only on the host of the upload address: a
// host named by an answer is never followed (D-166).
func (c *Client) sessionURL(loc string) (string, error) {
	base, err := url.Parse(c.cfg.UploadBase)
	if err != nil {
		return "", fail(KindInvalid, "config", 0)
	}

	u, err := url.Parse(loc)
	if err != nil || u.User != nil || u.Scheme != base.Scheme || !strings.EqualFold(u.Host, base.Host) {
		return "", fail(KindRefused, "session_host", 0)
	}

	return u.String(), nil
}

func (c *Client) sendChunks(
	ctx context.Context,
	cred connections.Credential,
	session string,
	req *UploadRequest,
) (File, error) {
	var offset int64

	resumes := 0

	for {
		end := min(offset+c.cfg.ChunkSize, req.Size)
		h := http.Header{}
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, end-1, req.Size))
		h.Set("Content-Type", req.MimeType)

		body := io.NewSectionReader(req.Body, offset, end-offset)

		next, file, done, err := c.put(ctx, cred, session, body, h, req.Size)
		if err == nil && done {
			return file, nil
		}

		if err == nil {
			// A 308 that holds nothing new is no progress; it counts as a failed attempt.
			if next <= offset {
				if resumes >= c.cfg.Resumes {
					return File{}, fail(KindUnavailable, "stalled", http.StatusPermanentRedirect)
				}

				resumes++
			}

			offset = max(next, offset)

			continue
		}

		if !retryable(err) || resumes >= c.cfg.Resumes {
			return File{}, err
		}

		resumes++

		ask := http.Header{}
		ask.Set("Content-Range", fmt.Sprintf("bytes */%d", req.Size))

		next, file, done, serr := c.put(ctx, cred, session, http.NoBody, ask, req.Size)
		if serr != nil {
			return File{}, serr
		}

		if done {
			return file, nil
		}

		offset = next
	}
}

// put sends one PUT to the upload session and reads its answer. The session address carries its own
// authority, so no Authorization header goes with it.
func (c *Client) put(
	ctx context.Context,
	cred connections.Credential,
	session string,
	body io.Reader,
	h http.Header,
	total int64,
) (int64, File, bool, error) {
	res, err := c.do(ctx, cred.Client, "", http.MethodPut, session, body, h) //nolint:bodyclose // progress closes it
	if err != nil {
		return 0, File{}, false, err
	}

	return c.progress(res, total)
}

// retryable says whether a failed chunk may be resumed: a network failure or a server error.
func retryable(err error) bool {
	e, ok := errors.AsType[*Error](err)

	return ok && e.Kind == KindUnavailable
}

// progress reads the answer to a chunk: 308 says what Drive holds, 200 and 201 end the upload.
func (c *Client) progress(res *http.Response, total int64) (next int64, file File, done bool, err error) {
	defer func() { _ = res.Body.Close() }()

	switch res.StatusCode {
	case http.StatusOK, http.StatusCreated:
		body, _ := io.ReadAll(io.LimitReader(res.Body, maxMetaBody))

		var f apiFile
		if json.Unmarshal(body, &f) != nil || !coreconn.ValidDriveID(f.ID) {
			return 0, File{}, false, fail(KindUnavailable, "unreadable", res.StatusCode)
		}

		return total, File{ID: f.ID, Name: f.Name, MimeType: f.MimeType, Size: total}, true, nil
	case http.StatusPermanentRedirect:
		next, err = received(res.Header.Get("Range"), total)

		return next, File{}, false, err
	default:
		return 0, File{}, false, failed(res)
	}
}

// received reads the Range header of a 308: bytes=0-N means N+1 bytes are held; none means none.
func received(h string, total int64) (int64, error) {
	if h == "" {
		return 0, nil
	}

	_, last, ok := strings.Cut(strings.TrimPrefix(h, "bytes="), "-")
	if !ok {
		return 0, fail(KindUnavailable, "range", http.StatusPermanentRedirect)
	}

	n, err := strconv.ParseInt(last, 10, 64)
	if err != nil || n < 0 || n+1 > total {
		return 0, fail(KindUnavailable, "range", http.StatusPermanentRedirect)
	}

	return n + 1, nil
}
