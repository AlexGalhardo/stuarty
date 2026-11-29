package gdrive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/internal/outbound"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/connections/connectionstest"
)

// The fake server speaks Google's documented formats (the pages of SDD-014 section 14.2, read
// 2026-11-28). Its answers are built from those pages: they are not recordings of real calls.

const (
	canaryID     = "CANARY-CLIENT-ID"
	canarySecret = "CANARY-CLIENT-SECRET"
	canaryRefr   = "CANARY-REFRESH-TOKEN"
	accessToken  = "at-1"
)

type seen struct {
	method, path, rawQuery, auth, contentRange string
	body                                       []byte
	length                                     int64 // the Content-Length, or -1 when there was none
}

type fakeDrive struct {
	srv *httptest.Server

	mu   sync.Mutex
	reqs []seen

	listBody   string
	listStatus int
	meta       map[string]string // file id -> metadata JSON
	media      map[string][]byte // file id -> content
	mediaLies  bool              // the metadata says small, the stream is big

	received    bytes.Buffer
	failChunk   int // the 1-based chunk number that answers 503 once
	chunks      int
	failed      bool
	sessionHost string // when set, the Location header names this host
	stall       bool   // every chunk is answered 308 with no Range
	finalID     string
	keep        int    // when set, how much of the first chunk Drive keeps
	claim       string // when set, the Range every answer to a chunk claims
	early       bool   // the first chunk is answered as if it ended the upload
	failAsks    int    // how many questions about the state answer 503
}

func newDrive(t *testing.T) *fakeDrive {
	t.Helper()

	d := &fakeDrive{meta: map[string]string{}, media: map[string][]byte{}, finalID: "up123456789"}
	d.srv = httptest.NewServer(http.HandlerFunc(d.handle))
	t.Cleanup(d.srv.Close)

	return d
}

func (d *fakeDrive) count(prefix string) int {
	d.mu.Lock()
	defer d.mu.Unlock()

	n := 0

	for _, r := range d.reqs {
		if strings.HasPrefix(r.path, prefix) {
			n++
		}
	}

	return n
}

func (d *fakeDrive) handle(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()

	body, _ := io.ReadAll(r.Body)
	d.reqs = append(d.reqs, seen{
		method: r.Method, path: r.URL.Path, rawQuery: r.URL.RawQuery, auth: r.Header.Get("Authorization"),
		contentRange: r.Header.Get("Content-Range"), body: body, length: r.ContentLength,
	})

	switch {
	case r.URL.Path == "/token":
		_, _ = w.Write([]byte(`{"access_token":"` + accessToken + `","expires_in":3599,"token_type":"Bearer"}`))
	case r.URL.Path == "/drive/v3/files":
		if d.listStatus != 0 {
			w.WriteHeader(d.listStatus)
			_, _ = w.Write(
				[]byte(`{"error":{"errors":[{"reason":"rateLimitExceeded"}],"message":"` + canarySecret + `"}}`),
			)

			return
		}

		_, _ = w.Write([]byte(d.listBody))
	case strings.HasPrefix(r.URL.Path, "/drive/v3/files/"):
		id := strings.TrimPrefix(r.URL.Path, "/drive/v3/files/")
		if r.URL.Query().Get("alt") == "media" {
			content, ok := d.media[id]
			if !ok {
				http.NotFound(w, r)

				return
			}

			if d.mediaLies {
				content = bytes.Repeat([]byte("x"), 5000)
			}

			_, _ = w.Write(content)

			return
		}

		m, ok := d.meta[id]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"errors":[{"reason":"notFound"}]}}`))

			return
		}

		_, _ = w.Write([]byte(m))
	case r.URL.Path == "/upload/drive/v3/files":
		host := d.srv.URL
		if d.sessionHost != "" {
			host = d.sessionHost
		}

		w.Header().Set("Location", host+"/upload/session/abc?upload_id=xyz")
		w.WriteHeader(http.StatusOK)
	case r.URL.Path == "/upload/session/abc":
		d.chunk(w, r, body)
	default:
		http.NotFound(w, r)
	}
}

// chunk plays the resumable session: it keeps the bytes it holds and answers 308 until the last one.
func (d *fakeDrive) chunk(w http.ResponseWriter, r *http.Request, body []byte) {
	cr := r.Header.Get("Content-Range")

	if strings.HasPrefix(cr, "bytes */") {
		if d.failAsks > 0 {
			d.failAsks--

			w.WriteHeader(http.StatusBadGateway)

			return
		}

		d.answerHeld(w, cr)

		return
	}

	d.chunks++

	switch {
	case d.stall:
		w.WriteHeader(http.StatusPermanentRedirect)

		return
	case d.claim != "":
		w.Header().Set("Range", d.claim)
		w.WriteHeader(http.StatusPermanentRedirect)

		return
	case d.early:
		_, _ = fmt.Fprintf(w, `{"id":%q}`, d.finalID)

		return
	case !strings.HasPrefix(cr, fmt.Sprintf("bytes %d-", d.received.Len())):
		// A chunk that does not start where the last one ended would leave a hole.
		w.WriteHeader(http.StatusBadRequest)

		return
	case d.keep > 0 && d.chunks == 1:
		body = body[:d.keep]
	}

	if d.failChunk == d.chunks && !d.failed {
		d.failed = true

		w.WriteHeader(http.StatusServiceUnavailable)

		return
	}

	d.received.Write(body)
	d.answerHeld(w, cr)
}

func (d *fakeDrive) answerHeld(w http.ResponseWriter, cr string) {
	_, total, _ := strings.Cut(cr, "/")
	n, _ := strconv.Atoi(total)

	if d.received.Len() >= n {
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w, `{"id":%q,"name":"final.mp4","mimeType":"video/mp4"}`, d.finalID)

		return
	}

	if d.received.Len() > 0 {
		w.Header().Set("Range", fmt.Sprintf("bytes=0-%d", d.received.Len()-1))
	}

	w.WriteHeader(http.StatusPermanentRedirect)
}

func driveSecret(refresh string, export bool) string {
	return fmt.Sprintf(
		`{"format":"stuarty-gdrive","client_id":%q,"client_secret":%q,"refresh_token":%q,"allow_export":%t,"account":""}`,
		canaryID,
		canarySecret,
		refresh,
		export,
	)
}

func (d *fakeDrive) client(chunk int64) *Client {
	return New(Config{
		APIBase:    d.srv.URL,
		UploadBase: d.srv.URL + "/upload",
		TokenURL:   d.srv.URL + "/token",
		ChunkSize:  chunk,
		Resumes:    2,
		Backoff:    time.Millisecond,
	})
}

func (d *fakeDrive) cred(secret string) connections.Credential {
	return connections.Credential{
		Secret: []byte(secret), Client: d.srv.Client(), Connection: connections.Connection{ID: connectionstest.ID},
	}
}

const listJSON = `{
 "nextPageToken": "next-1",
 "files": [
  {"id": "fold1", "name": "Shots", "mimeType": "application/vnd.google-apps.folder"},
  {"id": "vid1", "name": "clip.mp4", "mimeType": "video/mp4", "size": "1234", "modifiedTime": "2026-11-01T10:00:00Z", "md5Checksum": "abc"},
  {"id": "doc1", "name": "notes", "mimeType": "application/vnd.google-apps.document"},
  {"id": "txt1", "name": "a.txt", "mimeType": "text/plain", "size": "3"},
  {"id": "old1", "name": "gone.png", "mimeType": "image/png", "size": "5", "trashed": true},
  {"id": "bad id", "name": "x", "mimeType": "image/png", "size": "5"},
  {"id": "aud1", "name": "song.wav", "mimeType": "audio/wav", "size": "99"}
 ]
}`

func TestListKeepsFoldersAndMediaAndBuildsTheQuery(t *testing.T) {
	t.Parallel()

	d := newDrive(t)
	d.listBody = listJSON

	res, err := d.client(0).List(context.Background(), d.cred(driveSecret("rt", false)), ListRequest{
		FolderID: "folderABC", Query: `it's`, Cursor: "cur", PageSize: 20,
	})
	if err != nil {
		t.Fatal(err)
	}

	var ids []string
	for _, f := range res.Files {
		ids = append(ids, f.ID+":"+f.Kind)
	}

	if got, want := strings.Join(ids, ","), "fold1:folder,vid1:video,aud1:audio"; got != want {
		t.Errorf("files %s, want %s", got, want)
	}

	if res.NextCursor != "next-1" || res.Files[1].Size != 1234 {
		t.Errorf("result %+v", res)
	}

	var list seen

	for _, r := range d.reqs {
		if r.path == "/drive/v3/files" {
			list = r
		}
	}

	q, _ := url.ParseQuery(list.rawQuery)
	if q.Get("q") != `'folderABC' in parents and trashed = false and name contains 'it\'s'` {
		t.Errorf("q = %s", q.Get("q"))
	}

	if q.Get("pageSize") != "20" || q.Get("pageToken") != "cur" || q.Get("supportsAllDrives") != "true" ||
		!strings.HasPrefix(q.Get("fields"), "nextPageToken,files(") {
		t.Errorf("query %v", q)
	}

	if list.auth != "Bearer "+accessToken {
		t.Errorf("the list was sent with %q", list.auth)
	}
}

func TestListRefusesBadInputBeforeAnyRequest(t *testing.T) {
	t.Parallel()

	d := newDrive(t)
	c := d.client(0)

	for _, req := range []ListRequest{
		{FolderID: "a' or '1'='1"}, {PageSize: 101}, {Cursor: strings.Repeat("c", 3000)}, {Query: "a\nb"},
	} {
		if _, err := c.List(context.Background(), d.cred(driveSecret("rt", false)), req); err == nil {
			t.Errorf("%+v accepted", req)
		}
	}

	if len(d.reqs) != 0 {
		t.Errorf("%d requests were made for bad input", len(d.reqs))
	}
}

func TestSignInNotFinishedAndBadDocument(t *testing.T) {
	t.Parallel()

	d := newDrive(t)

	_, err := d.client(0).List(context.Background(), d.cred(driveSecret("", false)), ListRequest{})
	if e, ok := errors.AsType[*Error](err); !ok || e.Kind != KindAuth || e.Reason != "needs_sign_in" {
		t.Errorf("unfinished sign-in: %v", err)
	}

	_, err = d.client(0).List(context.Background(), d.cred(`{"nope":1}`), ListRequest{})
	if e, ok := errors.AsType[*Error](err); !ok || e.Kind != KindAuth {
		t.Errorf("bad document: %v", err)
	}

	if len(d.reqs) != 0 {
		t.Error("a request was made without a valid credential")
	}
}

func fileMeta(id, mime string, size int, extra string) string {
	return fmt.Sprintf(`{"id":%q,"name":"n","mimeType":%q,"size":"%d"%s}`, id, mime, size, extra)
}

func TestDownloadBounds(t *testing.T) {
	t.Parallel()

	d := newDrive(t)
	d.meta["vid1"] = fileMeta("vid1", "video/mp4", 10, "")
	d.media["vid1"] = []byte("0123456789")
	d.meta["big1"] = fileMeta("big1", "video/mp4", 5000, "")
	d.media["big1"] = bytes.Repeat([]byte("x"), 5000)
	d.meta["liar"] = fileMeta("liar", "video/mp4", 10, "")
	d.media["liar"] = []byte("0123456789")
	d.meta["doc1"] = fileMeta("doc1", "application/vnd.google-apps.document", 0, "")
	d.meta["fold1"] = fileMeta("fold1", "application/vnd.google-apps.folder", 0, "")
	d.meta["trash"] = fileMeta("trash", "video/mp4", 10, `,"trashed":true`)
	d.meta["nodl"] = fileMeta("nodl", "video/mp4", 10, `,"capabilities":{"canDownload":false}`)

	c := d.client(0)
	cred := d.cred(driveSecret("rt", false))

	var out bytes.Buffer

	f, err := c.Download(context.Background(), cred, "vid1", &out, 100)
	if err != nil || out.String() != "0123456789" || f.Size != 10 || f.Kind != "video" {
		t.Fatalf("download: %v %q %+v", err, out.String(), f)
	}

	cases := map[string]struct{ kind, reason string }{
		"big1":  {KindTooLarge, "size"},
		"doc1":  {KindInvalid, "not_media"},
		"fold1": {KindInvalid, "not_media"},
		"trash": {KindNotFound, "trashed"},
		"nodl":  {KindRefused, "not_downloadable"},
		"nope1": {KindNotFound, "notFound"},
	}

	for id, want := range cases {
		out.Reset()

		_, err := c.Download(context.Background(), cred, id, &out, 100)

		e, ok := errors.AsType[*Error](err)
		if !ok || e.Kind != want.kind || e.Reason != want.reason {
			t.Errorf("%s: %v, want %v", id, err, want)
		}

		if out.Len() != 0 {
			t.Errorf("%s: bytes were written", id)
		}
	}

	// A server that states a small size and sends more is cut at the limit.
	d.mediaLies = true
	out.Reset()

	_, err = c.Download(context.Background(), cred, "liar", &out, 100)
	if e, ok := errors.AsType[*Error](err); !ok || e.Kind != KindTooLarge {
		t.Errorf("lying server: %v", err)
	}

	if out.Len() > 101 {
		t.Errorf("%d bytes were read past a limit of 100", out.Len())
	}

	if _, err := c.Download(context.Background(), cred, "../etc", &out, 100); err == nil {
		t.Error("a path in the file id was accepted")
	}
}

// approval is the proof that request id approved exactly r.
func approval(id string, r UploadRequest) Approval {
	digest, err := Digest(context.Background(), r.Body, r.Size)
	if err != nil {
		panic(err)
	}

	return Approved(id, Operation{
		ConnectionID: connectionstest.ID, Name: r.Name, MimeType: r.MimeType, FolderID: r.FolderID, Size: r.Size,
		SHA256: digest,
	})
}

// upload is a request to put a file of size bytes in Drive, approved by id unless it is empty.
func upload(_ *fakeDrive, size int, id string) UploadRequest {
	r := UploadRequest{
		Name: "final.mp4", MimeType: "video/mp4", FolderID: "folderABC",
		Body: bytes.NewReader(bytes.Repeat([]byte("v"), size)), Size: int64(size),
	}
	if id != "" {
		r.Approval = approval(id, r)
	}

	return r
}

func TestUploadSendsChunksOfTheDocumentedSizeAndFinishes(t *testing.T) {
	t.Parallel()

	d := newDrive(t)
	size := 600 << 10

	f, err := d.client(chunkUnit).
		Upload(context.Background(), d.cred(driveSecret("rt", true)), upload(d, size, "apr_1"))
	if err != nil || f.ID != d.finalID {
		t.Fatalf("upload: %v %+v", err, f)
	}

	if d.received.Len() != size {
		t.Errorf("Drive holds %d bytes, want %d", d.received.Len(), size)
	}

	var init seen

	var ranges []string

	for _, r := range d.reqs {
		if r.path == "/upload/drive/v3/files" {
			init = r
		}

		if r.path == "/upload/session/abc" {
			ranges = append(ranges, r.contentRange)

			if r.auth != "" {
				t.Errorf("the session PUT carried an Authorization header")
			}
		}
	}

	want := []string{
		fmt.Sprintf("bytes 0-%d/%d", chunkUnit-1, size),
		fmt.Sprintf("bytes %d-%d/%d", chunkUnit, 2*chunkUnit-1, size),
		fmt.Sprintf("bytes %d-%d/%d", 2*chunkUnit, size-1, size),
	}
	if strings.Join(ranges, "|") != strings.Join(want, "|") {
		t.Errorf("ranges %v, want %v", ranges, want)
	}

	var meta map[string]any
	if json.Unmarshal(init.body, &meta) != nil || meta["name"] != "final.mp4" {
		t.Errorf("metadata %s", init.body)
	}

	if p, _ := meta["parents"].([]any); len(p) != 1 || p[0] != "folderABC" {
		t.Errorf("parents %v", meta["parents"])
	}

	if init.auth != "Bearer "+accessToken || !strings.Contains(init.rawQuery, "uploadType=resumable") {
		t.Errorf("init auth %q query %q", init.auth, init.rawQuery)
	}
}

func TestUploadResumesAFailedChunkFromWhatDriveHolds(t *testing.T) {
	t.Parallel()

	d := newDrive(t)
	d.failChunk = 2
	size := 600 << 10

	f, err := d.client(chunkUnit).
		Upload(context.Background(), d.cred(driveSecret("rt", true)), upload(d, size, "apr_1"))
	if err != nil || f.ID != d.finalID {
		t.Fatalf("upload: %v", err)
	}

	if d.received.Len() != size {
		t.Errorf("Drive holds %d bytes, want %d (a chunk was lost or duplicated)", d.received.Len(), size)
	}
}

func TestUploadGivesUpOnAStalledSession(t *testing.T) {
	t.Parallel()

	d := newDrive(t)
	d.stall = true

	_, err := d.client(chunkUnit).
		Upload(context.Background(), d.cred(driveSecret("rt", true)), upload(d, 300<<10, "apr_1"))
	if e, ok := errors.AsType[*Error](err); !ok || e.Kind != KindUnavailable {
		t.Fatalf("stalled: %v", err)
	}
}

func TestSecurity_T223_AnUploadNeverRunsWithoutApprovalOrWithoutTheExportSetting(t *testing.T) {
	t.Parallel()

	d := newDrive(t)
	c := d.client(0)

	// No proof of approval: refused before the token is even asked for.
	_, err := c.Upload(context.Background(), d.cred(driveSecret("rt", true)), upload(d, 10, ""))
	if !errors.Is(err, ErrNotApproved) {
		t.Fatalf("no approval: %v", err)
	}

	// Approved, but the person never allowed exports: the scope drive.file was never asked for.
	_, err = c.Upload(context.Background(), d.cred(driveSecret("rt", false)), upload(d, 10, "apr_1"))
	if !errors.Is(err, ErrExportDisabled) {
		t.Fatalf("export disabled: %v", err)
	}

	// An approval with an empty id is no proof.
	noID := upload(d, 10, "")
	noID.Approval = approval("", noID)

	_, err = c.Upload(context.Background(), d.cred(driveSecret("rt", true)), noID)
	if !errors.Is(err, ErrNotApproved) {
		t.Fatalf("empty approval id: %v", err)
	}

	if len(d.reqs) != 0 {
		t.Fatalf("%d requests reached Drive without an approval", len(d.reqs))
	}

	// With both, it goes through.
	if _, err := c.Upload(
		context.Background(),
		d.cred(driveSecret("rt", true)),
		upload(d, 10, "apr_1"),
	); err != nil {
		t.Fatal(err)
	}
}

func TestUploadRefusesBadRequests(t *testing.T) {
	t.Parallel()

	d := newDrive(t)
	c := d.client(0)

	for name, mut := range map[string]func(*UploadRequest){
		"slash in name": func(r *UploadRequest) { r.Name = "a/b.mp4" },
		"empty name":    func(r *UploadRequest) { r.Name = "" },
		"control name":  func(r *UploadRequest) { r.Name = "a\nb" },
		"not media":     func(r *UploadRequest) { r.MimeType = "application/zip" },
		"header mime":   func(r *UploadRequest) { r.MimeType = "video/mp4\r\nX: y" },
		"bad folder":    func(r *UploadRequest) { r.FolderID = "a b" },
		"empty":         func(r *UploadRequest) { r.Size = 0 },
		"no body":       func(r *UploadRequest) { r.Body = nil },
	} {
		req := upload(d, 10, "apr_1")
		mut(&req)

		// The approval is of the bad request itself, so it is not what refuses it.
		if req.Body != nil {
			req.Approval = approval("apr_1", req)
		}

		if _, err := c.Upload(context.Background(), d.cred(driveSecret("rt", true)), req); err == nil {
			t.Errorf("%s accepted", name)
		}
	}

	if len(d.reqs) != 0 {
		t.Errorf("%d requests for bad uploads", len(d.reqs))
	}
}

func TestUploadRefusesASessionOnAnotherHost(t *testing.T) {
	t.Parallel()

	d := newDrive(t)
	other := newDrive(t)
	d.sessionHost = other.srv.URL

	_, err := d.client(0).
		Upload(context.Background(), d.cred(driveSecret("rt", true)), upload(d, 10, "apr_1"))
	if e, ok := errors.AsType[*Error](err); !ok || e.Reason != "session_host" {
		t.Fatalf("session on another host: %v", err)
	}

	if other.count("/") != 0 {
		t.Error("the other host received a request")
	}
}

func TestErrorsAreAKindAndNeverTheBody(t *testing.T) {
	t.Parallel()

	for status, want := range map[int]string{
		http.StatusUnauthorized: KindAuth, http.StatusForbidden: KindQuota, http.StatusTooManyRequests: KindQuota,
		http.StatusNotFound: KindNotFound, http.StatusBadRequest: KindInvalid, http.StatusBadGateway: KindUnavailable,
	} {
		d := newDrive(t)
		d.listStatus = status

		_, err := d.client(0).List(context.Background(), d.cred(driveSecret("rt", false)), ListRequest{})

		e, ok := errors.AsType[*Error](err)
		if !ok || e.Kind != want {
			t.Errorf("status %d: %v, want %s", status, err, want)
		}

		if strings.Contains(err.Error(), canarySecret) {
			t.Errorf("status %d: the body is in the error", status)
		}
	}
}

func TestSecurity_T225_NoCredentialInTheErrorsOfDrive(t *testing.T) {
	t.Parallel()

	// The token endpoint refuses and echoes the credential; the list fails and echoes it; neither reaches
	// an error or the answer of the test.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write(
			[]byte(`{"error":"invalid_grant","error_description":"` + canaryRefr + canarySecret + canaryID + `"}`),
		)
	}))
	t.Cleanup(srv.Close)

	c := New(Config{APIBase: srv.URL, UploadBase: srv.URL + "/upload", TokenURL: srv.URL + "/token"})
	cred := connections.Credential{Secret: []byte(driveSecret(canaryRefr, true)), Client: srv.Client()}

	_, err := c.List(context.Background(), cred, ListRequest{})
	if err == nil {
		t.Fatal("expected an error")
	}

	res, terr := c.Test(context.Background(), cred)
	if terr != nil {
		t.Fatal(terr)
	}

	for _, s := range []string{err.Error(), res.Message} {
		for _, canary := range []string{canaryRefr, canarySecret, canaryID} {
			if strings.Contains(s, canary) {
				t.Errorf("%q holds %s", s, canary)
			}
		}
	}

	if res.OK {
		t.Error("a refused sign-in reported ok")
	}
}

func TestTestRunsOneListOfOneFile(t *testing.T) {
	t.Parallel()

	d := newDrive(t)
	d.listBody = `{"files":[]}`

	res, err := d.client(0).Test(context.Background(), d.cred(driveSecret("rt", false)))
	if err != nil || !res.OK || res.Status != http.StatusOK {
		t.Fatalf("test: %v %+v", err, res)
	}

	q, _ := url.ParseQuery(d.reqs[len(d.reqs)-1].rawQuery)
	if q.Get("pageSize") != "1" || q.Get("fields") != "files(id)" {
		t.Errorf("the test asked for %v", q)
	}
}

// The connector reaches Drive only through the gated client: a host the connection does not list is
// refused by the gate, and the refusal passes through unchanged for the service to map.
func TestTheGateRefusesAHostTheConnectionDoesNotList(t *testing.T) {
	t.Parallel()

	d := newDrive(t)
	other := newDrive(t)
	other.listBody = `{"files":[]}`

	h := connectionstest.New(t, "google_drive", d.srv.URL, driveSecret("rt", false))

	// The token endpoint is on the connection's host; the API is configured on another one.
	// The same server under another name: a host the connection (127.0.0.1) does not list.
	apiBase := strings.Replace(other.srv.URL, "127.0.0.1", "localhost", 1)
	c := New(Config{APIBase: apiBase, UploadBase: apiBase + "/upload", TokenURL: d.srv.URL + "/token"})

	h.Do(t, func(ctx context.Context, cred connections.Credential) {
		_, err := c.List(ctx, cred, ListRequest{})
		if !errors.Is(err, outbound.ErrDestination) {
			t.Errorf("an unlisted host: %v", err)
		}
	})

	if other.count("/") != 0 {
		t.Error("the unlisted host received a request")
	}
}

func TestEveryRequestCarriesTheTokenOnlyToTheListedHost(t *testing.T) {
	t.Parallel()

	d := newDrive(t)
	d.listBody = listJSON

	h := connectionstest.New(t, "google_drive", d.srv.URL, driveSecret("rt", false))

	h.Do(t, func(ctx context.Context, cred connections.Credential) {
		if _, err := d.client(0).List(ctx, cred, ListRequest{}); err != nil {
			t.Fatal(err)
		}
	})

	if d.count("/drive/v3/files") != 1 || d.count("/token") != 1 {
		t.Errorf("requests %v", d.reqs)
	}
}
