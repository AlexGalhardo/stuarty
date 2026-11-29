// Package gdrive is the Google Drive connector (SDD-014 section 14.2): the user's own Google project
// signs in, folders and media files are listed and downloaded with the Drive API v3, and a finished
// export goes up through the resumable upload, only with proof that a person approved it (ADR-0032).
// Every request goes through the gated client of its connection; no credential is in an error.
package gdrive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"time"

	coreconn "github.com/AlexGalhardo/stuarty/core/connection"
	"github.com/AlexGalhardo/stuarty/internal/outbound"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/connections/oauth"
)

// Limits of the connector (SDD-014 section 14.2).
const (
	maxListBody = 4 << 20
	maxMetaBody = 1 << 20
	maxErrBody  = 64 << 10
	// DefaultChunk is the size of an upload chunk: a multiple of 256 KiB, as the page requires.
	DefaultChunk = 8 << 20
	chunkUnit    = 256 << 10
	// MaxName is the longest file name sent to Drive.
	MaxName = 255
)

// The kinds of a Drive failure (SDD-014 section 14.2). The body of an answer is never in an error.
const (
	KindAuth        = "auth"
	KindQuota       = "quota"
	KindNotFound    = "not_found"
	KindInvalid     = "invalid"
	KindTooLarge    = "too_large"
	KindUnavailable = "unavailable"
	KindRefused     = "refused"
)

// Errors of the approval and of the setting of the person.
var (
	// ErrNotApproved is an upload without the proof that a person approved it.
	ErrNotApproved = &Error{Kind: "not_approved", Reason: "no_approval"}
	// ErrExportDisabled is an upload on a connection whose person did not allow exports.
	ErrExportDisabled = &Error{Kind: KindRefused, Reason: "export_disabled"}
)

// Error is a failure of Drive or of a rule of the connector: a kind, a short code and the status.
type Error struct {
	Kind   string
	Reason string
	Status int
}

func (e *Error) Error() string {
	s := "gdrive: " + e.Kind
	if e.Reason != "" {
		s += " (" + e.Reason + ")"
	}

	if e.Status != 0 {
		s += fmt.Sprintf(" status %d", e.Status)
	}

	return s
}

func fail(kind, reason string, status int) *Error {
	return &Error{Kind: kind, Reason: reason, Status: status}
}

// Config holds the addresses the connector uses. The product uses Default; a test points them at a
// fake server, which then is the one host the connection of the test lists.
type Config struct {
	APIBase    string // https://www.googleapis.com
	UploadBase string // https://www.googleapis.com/upload
	TokenURL   string
	// ChunkSize of an upload, a multiple of 256 KiB; Resumes is how many times a failed chunk is resumed.
	ChunkSize int64
	Resumes   int
	// Backoff is the wait before the first resume; it doubles at each one.
	Backoff time.Duration
}

// Default is the production configuration.
func Default() Config {
	return Config{ //nolint:gosec // G101: public addresses of Google, no credential
		APIBase: "https://www.googleapis.com", UploadBase: "https://www.googleapis.com/upload",
		TokenURL:  "https://oauth2.googleapis.com/token",
		ChunkSize: DefaultChunk, Resumes: 5, Backoff: time.Second,
	}
}

// Client is the Drive connector.
type Client struct{ cfg Config }

var _ connections.Connector = (*Client)(nil)

// New returns the connector; a zero field of cfg takes its default.
func New(cfg Config) *Client {
	d := Default()
	if cfg.APIBase == "" {
		cfg.APIBase = d.APIBase
	}

	if cfg.UploadBase == "" {
		cfg.UploadBase = d.UploadBase
	}

	if cfg.TokenURL == "" {
		cfg.TokenURL = d.TokenURL
	}

	if cfg.ChunkSize <= 0 || cfg.ChunkSize%chunkUnit != 0 {
		cfg.ChunkSize = d.ChunkSize
	}

	if cfg.Resumes <= 0 {
		cfg.Resumes = d.Resumes
	}

	if cfg.Backoff <= 0 {
		cfg.Backoff = d.Backoff
	}

	return &Client{cfg: cfg}
}

func gateError(err error) bool {
	return errors.Is(err, outbound.ErrNoConnection) || errors.Is(err, outbound.ErrDestination) ||
		errors.Is(err, outbound.ErrNotPublic)
}

// transport turns a failure to reach the network into an error. The refusal of the gate and the end of
// the context keep their identity, because the service maps them to their own codes, but not the error
// that carries them: the text of a *url.Error holds the address, and the address of an upload session is
// all it takes to write to it.
func transport(err error) error {
	for _, known := range []error{
		outbound.ErrNoConnection, outbound.ErrDestination, outbound.ErrNotPublic, context.Canceled,
		context.DeadlineExceeded,
	} {
		if errors.Is(err, known) {
			return known
		}
	}

	return fail(KindUnavailable, "network", 0)
}

// The codes an error may carry: the reasons the page handle-errors lists (read 2026-11-29), and the error
// codes of RFC 6749 section 5.2. A code is matched against the list and not only by its shape, because a
// credential can have the shape of a code and an answer can echo it.
var (
	quotaReasons = map[string]bool{
		"rateLimitExceeded": true, "userRateLimitExceeded": true, "dailyLimitExceeded": true,
		"sharingRateLimitExceeded": true, "storageQuotaExceeded": true,
	}
	otherReasons = map[string]bool{
		"badRequest": true, "authError": true, "appNotAuthorizedToFile": true, "insufficientFilePermissions": true,
		"domainPolicy": true, "notFound": true, "fileNotDownloadable": true, "teamDriveFileLimitExceeded": true,
		"activeItemCreationLimitExceeded": true, "numChildrenInNonRootLimitExceeded": true,
	}
	tokenCodes = map[string]bool{
		"invalid_request": true, "invalid_client": true, "invalid_grant": true, "unauthorized_client": true,
		"unsupported_grant_type": true, "invalid_scope": true,
	}
)

// classify turns a status and the body of an error answer into an Error. Only the reason code of
// Google's error document is kept, and only when it is a known one.
func classify(status int, body []byte) *Error {
	var doc struct {
		Error struct {
			Errors []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
		} `json:"error"`
	}

	reason := ""

	if json.Unmarshal(body, &doc) == nil && len(doc.Error.Errors) > 0 {
		if r := doc.Error.Errors[0].Reason; quotaReasons[r] || otherReasons[r] {
			reason = r
		}
	}

	switch {
	case status == http.StatusUnauthorized:
		return fail(KindAuth, reason, status)
	case status == http.StatusForbidden && quotaReasons[reason], status == http.StatusTooManyRequests:
		return fail(KindQuota, reason, status)
	case status == http.StatusForbidden:
		return fail(KindAuth, reason, status)
	case status == http.StatusNotFound:
		return fail(KindNotFound, reason, status)
	case status >= http.StatusInternalServerError:
		return fail(KindUnavailable, reason, status)
	default:
		return fail(KindInvalid, reason, status)
	}
}

// failed reads the body of a non-success answer, bounded, and classifies it.
func failed(res *http.Response) *Error {
	body, _ := io.ReadAll(io.LimitReader(res.Body, maxErrBody))

	return classify(res.StatusCode, body)
}

func tokenError(err error) error {
	te, ok := errors.AsType[*oauth.TokenError](err)
	if !ok {
		return transport(err)
	}

	switch {
	case te.Status >= http.StatusInternalServerError:
		return fail(KindUnavailable, "token", te.Status)
	case te.Status == http.StatusTooManyRequests:
		return fail(KindQuota, "token", te.Status)
	default:
		reason := "refused"
		if tokenCodes[te.Code] {
			reason = te.Code
		}

		return fail(KindAuth, reason, te.Status)
	}
}

// access reads the credential document and asks for an access token with its refresh token. The token
// is held for the length of one operation and never stored.
func (c *Client) access(ctx context.Context, cred connections.Credential) (string, error) {
	s, ferr := coreconn.ParseDriveSecret(cred.Secret)
	if ferr != nil {
		return "", fail(KindAuth, "bad_credential", 0)
	}

	if s.RefreshToken == "" {
		return "", fail(KindAuth, "needs_sign_in", 0)
	}

	tok, err := oauth.Refresh(ctx, cred.Client, c.cfg.TokenURL, s.ClientID, s.ClientSecret, s.RefreshToken)
	if err != nil {
		return "", tokenError(err)
	}

	if !coreconn.ValidToken(tok.AccessToken) {
		return "", fail(KindUnavailable, "token", http.StatusOK)
	}

	return tok.AccessToken, nil
}

func (c *Client) do(
	ctx context.Context, cl connections.Doer, token, method, rawURL string, body io.Reader, header http.Header,
) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return nil, fail(KindInvalid, "request", 0)
	}

	maps.Copy(req.Header, header)

	// net/http does not know the length of a section: without this, a chunk of an upload would go without
	// the Content-Length that the page manage-uploads requires.
	if chunk, ok := body.(*io.SectionReader); ok {
		req.ContentLength = chunk.Size()
	}

	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	res, err := cl.Do(req)
	if err != nil {
		return nil, transport(err)
	}

	return res, nil
}

func (c *Client) api(path string, q url.Values) string {
	u := strings.TrimSuffix(c.cfg.APIBase, "/") + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}

	return u
}

// Test implements connections.Connector: a list of one file, which proves the sign-in works and reads
// no name. The messages are fixed sentences, never the body of an answer.
func (c *Client) Test(ctx context.Context, cred connections.Credential) (connections.TestResult, error) {
	token, err := c.access(ctx, cred)
	if err != nil {
		return refusal(err)
	}

	q := url.Values{"pageSize": {"1"}, "fields": {"files(id)"}, "supportsAllDrives": {"true"}}

	res, err := c.do(ctx, cred.Client, token, http.MethodGet, c.api("/drive/v3/files", q), http.NoBody, nil)
	if err != nil {
		return refusal(err)
	}

	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK {
		return refusal(failed(res))
	}

	return connections.TestResult{
		OK:      true,
		Status:  res.StatusCode,
		Message: "Google Drive answered and the sign-in works.",
	}, nil
}

// refusal turns an error of the test into its result: the refusal of the gate is returned for the
// service to map, anything else is a fixed sentence with the kind.
func refusal(err error) (connections.TestResult, error) {
	if gateError(err) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return connections.TestResult{}, err
	}

	if e, ok := errors.AsType[*Error](err); ok {
		return connections.TestResult{
			Status:  e.Status,
			Message: "the test of Google Drive failed: " + e.Kind + ".",
		}, nil
	}

	return connections.TestResult{}, err
}
