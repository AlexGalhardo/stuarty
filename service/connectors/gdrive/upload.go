package gdrive

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	coreconn "github.com/AlexGalhardo/stuarty/core/connection"
	"github.com/AlexGalhardo/stuarty/service/connections"
)

// Operation is the exact upload a person approved: which bytes go where, and under which name.
type Operation struct {
	ConnectionID string
	Name         string
	MimeType     string
	FolderID     string
	Size         int64
	// SHA256 is the digest of the content, as Digest writes it.
	SHA256 string
}

// Approval is the proof that a person, or a rule a person wrote, approved one upload (ADR-0032). Only
// Approved makes one, and it is called by the runner of the approved job of kind drive.export. It is good
// for that upload and for one use: a zero Approval, one of another operation and one already used are
// refused before any request is built.
type Approval struct{ proof *proof }

type proof struct {
	id   string
	op   Operation
	used atomic.Bool
}

// Approved returns the proof for the approval request id, which approved op. It is for the runner of an
// approved job and for nothing else: the surfaces never call it. The runner takes op from the input that
// was stored when the approval was asked for, never from the file or the connection it is about to use.
func Approved(id string, op Operation) Approval { return Approval{proof: &proof{id: id, op: op}} }

// ID is the approval request the proof came from, for the audit row.
func (a Approval) ID() string {
	if a.proof == nil {
		return ""
	}

	return a.proof.id
}

// Digest is the SHA-256 of the first size bytes of body, in lower-case hex. A body that is shorter is an
// error.
func Digest(ctx context.Context, body io.ReaderAt, size int64) (string, error) {
	sum := sha256.New()
	section := io.NewSectionReader(body, 0, size)

	for left := size; left > 0; {
		if err := ctx.Err(); err != nil {
			return "", err
		}

		n, err := io.CopyN(sum, section, min(left, DefaultChunk))
		if err != nil {
			return "", fmt.Errorf("gdrive: read the file: %w", err)
		}

		left -= n
	}

	return hex.EncodeToString(sum.Sum(nil)), nil
}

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
	if r.Approval.ID() == "" {
		return ErrNotApproved
	}

	if n := utf8.RuneCountInString(r.Name); n < 1 || n > MaxName || !utf8.ValidString(r.Name) ||
		strings.ContainsFunc(r.Name, unicode.IsControl) || strings.ContainsAny(r.Name, `/\`) {
		return fail(KindInvalid, "name", 0)
	}

	if _, ok := coreconn.DriveMedia(r.MimeType); !ok {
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

// authorize checks that the approval is of exactly this upload, content included, and uses it up. It runs
// after check, which has seen that there is an approval.
func (r *UploadRequest) authorize(ctx context.Context, connectionID string) error {
	p := r.Approval.proof

	got := Operation{
		ConnectionID: connectionID, Name: r.Name, MimeType: r.MimeType, FolderID: r.FolderID, Size: r.Size,
		SHA256: p.op.SHA256,
	}
	if connectionID == "" || got != p.op || p.used.Load() {
		return ErrNotApproved
	}

	digest, err := Digest(ctx, r.Body, r.Size)
	if err != nil {
		return err
	}

	if digest != p.op.SHA256 || !p.used.CompareAndSwap(false, true) {
		return ErrNotApproved
	}

	return nil
}

// Upload puts one file in Drive with the resumable upload. It refuses, before any request, a request
// without the proof that this exact upload was approved and a connection whose person did not allow
// exports.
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

	if err := req.authorize(ctx, cred.Connection.ID); err != nil {
		return File{}, err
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
	// offset is what Drive says it holds, and sent the end of the furthest chunk given to it.
	var offset, sent int64

	wait := c.cfg.Backoff
	ask := false

	for resumes := 0; ; {
		h := http.Header{}

		var body io.Reader = http.NoBody

		asked := ask || offset == req.Size
		if asked {
			h.Set("Content-Range", fmt.Sprintf("bytes */%d", req.Size))
		} else {
			end := min(offset+c.cfg.ChunkSize, req.Size)
			sent = max(sent, end)
			body = io.NewSectionReader(req.Body, offset, end-offset)

			h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, end-1, req.Size))
			h.Set("Content-Type", req.MimeType)
		}

		next, file, done, err := c.put(ctx, cred, session, body, h, req.Size)

		switch {
		case err != nil && !retryable(err):
			return File{}, err
		case err == nil && (done && sent < req.Size || !done && next > sent):
			// Drive cannot hold what was not sent: going on would leave a hole in the file.
			return File{}, fail(KindInvalid, "range", 0)
		case done:
			return file, nil
		case err == nil && progressed(asked, offset, next, req.Size):
			offset, ask = next, false

			continue
		case err == nil:
			err = fail(KindUnavailable, "stalled", http.StatusPermanentRedirect)
			offset, ask = next, false
		default:
			ask = true
		}

		if resumes == c.cfg.Resumes {
			return File{}, err
		}

		resumes++

		if err := pause(ctx, wait); err != nil {
			return File{}, err
		}

		wait *= 2
	}
}

// progressed says whether an answer moves the upload on, so that it does not count as a resume: the state
// that was asked for, when bytes are still missing, or a chunk of which Drive kept at least 256 KiB or the
// whole rest of the file. The page manage-uploads says to go on from what Drive kept, which may be less
// than what was sent. The minimum bounds the number of requests by the size of the file.
func progressed(asked bool, offset, next, size int64) bool {
	if asked {
		return next >= offset && next < size
	}

	return next-offset >= chunkUnit || next > offset && next == size
}

// pause waits before a resume, or until the context ends.
func pause(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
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
		// The time limit of the client is for one request: while the operation itself may go on, the chunk
		// is resumed.
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			err = fail(KindUnavailable, "timeout", 0)
		}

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

		f.Size = ""
		if view, ok := f.view(); ok {
			file = view
		}

		file.ID, file.Size = f.ID, total

		return total, file, true, nil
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

	last, ok := strings.CutPrefix(h, "bytes=0-")
	if !ok {
		return 0, fail(KindUnavailable, "range", http.StatusPermanentRedirect)
	}

	n, err := strconv.ParseInt(last, 10, 64)
	if err != nil || n < 0 || n >= total {
		return 0, fail(KindUnavailable, "range", http.StatusPermanentRedirect)
	}

	return n + 1, nil
}
