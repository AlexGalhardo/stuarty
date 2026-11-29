// Package figma is the Figma connector (SDD-014 section 14.3): the user's own personal access token or
// Figma app reads the pages and frames of a file with the REST API v1 and renders frames to PNG or JPEG
// images. Every request goes through the gated client of its connection; a rendered image is fetched
// only from a host the connection lists, without the credential; no credential is in an error.
package figma

import (
	"context"
	"encoding/base64"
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
)

// Limits of the connector (SDD-014 section 14.3).
const (
	maxFileBody  = 16 << 20
	maxJSONBody  = 1 << 20
	maxErrBody   = 64 << 10
	maxFrames    = 5000 // pages and frames together
	maxName      = 255
	refreshAhead = 60 * time.Second
	// defaultLife is the life of an access token whose answer gives none that makes sense, above maxLife
	// included: it is short, so that the token is renewed and not used after its end.
	defaultLife = time.Hour
	maxLife     = 366 * 24 * time.Hour
	// MaxImageBytes is the largest rendered image kept: Figma renders at most 32 megapixels.
	MaxImageBytes = 64 << 20
	// MaxImportBytes is the most one import keeps in all its images.
	MaxImportBytes = 256 << 20
)

// The kinds of a Figma failure (SDD-014 section 14.3). The body of an answer is never in an error.
const (
	KindAuth        = "auth"
	KindQuota       = "quota"
	KindNotFound    = "not_found"
	KindInvalid     = "invalid"
	KindTooLarge    = "too_large"
	KindUnavailable = "unavailable"
	KindRefused     = "refused"
)

// ReasonImageHostNotListed is the reason of an image whose host the connection does not list.
const ReasonImageHostNotListed = "image_host_not_listed"

// Error is a failure of Figma or of a rule of the connector: a kind, a short code and the status. Host
// is set only for ReasonImageHostNotListed, cleaned, and is untrusted text.
type Error struct {
	Kind   string
	Reason string
	Status int
	Host   string
}

func (e *Error) Error() string {
	s := "figma: " + e.Kind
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

// Config holds the addresses the connector uses. The product uses Default; a test points APIBase at a
// fake server, which then is the host the connection of the test lists.
type Config struct {
	APIBase string // https://api.figma.com
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// MaxImage and MaxImport bound one image and one import; zero is MaxImageBytes and MaxImportBytes.
	MaxImage  int64
	MaxImport int64
}

// Default is the production configuration.
func Default() Config { return Config{APIBase: "https://api.figma.com"} }

// Client is the Figma connector.
type Client struct{ cfg Config }

var _ connections.Connector = (*Client)(nil)

// New returns the connector; a zero field of cfg takes its default.
func New(cfg Config) *Client {
	if cfg.APIBase == "" {
		cfg.APIBase = Default().APIBase
	}

	if cfg.MaxImage <= 0 {
		cfg.MaxImage = MaxImageBytes
	}

	if cfg.MaxImport <= 0 {
		cfg.MaxImport = MaxImportBytes
	}

	if cfg.Now == nil {
		cfg.Now = time.Now
	}

	return &Client{cfg: cfg}
}

func gateError(err error) bool {
	return errors.Is(err, outbound.ErrNoConnection) || errors.Is(err, outbound.ErrDestination) ||
		errors.Is(err, outbound.ErrNotPublic)
}

// transport turns a failure to reach the network into an error. The refusal of the gate and the end of
// the context keep their identity, because the service maps them to their own codes, but not the error
// that carries them: the text of a *url.Error holds the address, and the address of a rendered image is
// text of an answer that can carry its own signature.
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

// classify turns a status into an Error; the body of the answer is not read for anything shown.
func classify(status int) *Error {
	switch {
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return fail(KindAuth, "", status)
	case status == http.StatusNotFound:
		return fail(KindNotFound, "", status)
	case status == http.StatusTooManyRequests:
		return fail(KindQuota, "", status)
	case status >= http.StatusInternalServerError:
		return fail(KindUnavailable, "", status)
	default:
		return fail(KindInvalid, "", status)
	}
}

func failed(res *http.Response) *Error {
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, maxErrBody))

	return classify(res.StatusCode)
}

// auth is how a request to the API proves who asks: the header and its value, never shown.
type auth struct{ header, value string }

func (c *Client) api(path string, q url.Values) string {
	u := strings.TrimSuffix(c.cfg.APIBase, "/") + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}

	return u
}

func (c *Client) do(
	ctx context.Context, cl connections.Doer, a *auth, method, rawURL string, body io.Reader, header http.Header,
) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return nil, fail(KindInvalid, "request", 0)
	}

	maps.Copy(req.Header, header)

	if a != nil {
		req.Header.Set(a.header, a.value)
	}

	res, err := cl.Do(req)
	if err != nil {
		return nil, transport(err)
	}

	return res, nil
}

// credential reads the document and returns the proof for the API: the personal access token, or the
// access token of the OAuth sign-in, renewed first when it is about to expire.
func (c *Client) credential(ctx context.Context, cred connections.Credential) (*auth, error) {
	s, ferr := coreconn.ParseFigmaSecret(cred.Secret)
	if ferr != nil {
		return nil, fail(KindAuth, "bad_credential", 0)
	}

	if s.Auth == coreconn.FigmaAuthToken {
		return &auth{header: "X-Figma-Token", value: s.Token}, nil
	}

	if s.RefreshToken == "" && s.AccessToken == "" {
		return nil, fail(KindAuth, "needs_sign_in", 0)
	}

	if s.AccessToken != "" && !c.expiring(s.ExpiresAt) {
		return &auth{header: "Authorization", value: "Bearer " + s.AccessToken}, nil
	}

	token, err := c.refresh(ctx, cred)
	if err != nil {
		return nil, err
	}

	return &auth{header: "Authorization", value: "Bearer " + token}, nil
}

func (c *Client) expiring(expiresAt string) bool {
	if expiresAt == "" {
		return false
	}

	t, err := time.Parse(time.RFC3339, expiresAt)

	return err != nil || !c.cfg.Now().Add(refreshAhead).Before(t)
}

// tokenCodes are the error codes of RFC 6749 section 5.2. A code is matched against the list and not only
// by its shape, because a client secret can have the shape of a code and an answer can echo it.
var tokenCodes = map[string]bool{
	"invalid_request": true, "invalid_client": true, "invalid_grant": true, "unauthorized_client": true,
	"unsupported_grant_type": true, "invalid_scope": true,
}

// tokenAnswer is the answer of the token and refresh endpoints (the page oauth-apps, 2026-11-28).
type tokenAnswer struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	Error        string `json:"error"`
}

// basic is the client authentication of both OAuth endpoints: Basic base64(client_id:client_secret).
func basic(id, secret string) *auth {
	return &auth{header: "Authorization", value: "Basic " + base64.StdEncoding.EncodeToString([]byte(id+":"+secret))}
}

func (c *Client) tokenCall(
	ctx context.Context,
	cl connections.Doer,
	path string,
	form url.Values,
	s *coreconn.FigmaSecret,
) (tokenAnswer, error) {
	h := http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}

	res, err := c.do(
		ctx,
		cl,
		basic(s.ClientID, s.ClientSecret),
		http.MethodPost,
		c.api(path, nil),
		strings.NewReader(form.Encode()),
		h,
	)
	if err != nil {
		return tokenAnswer{}, err
	}

	defer func() { _ = res.Body.Close() }()

	body, _ := io.ReadAll(io.LimitReader(res.Body, maxJSONBody))

	var a tokenAnswer

	// A member of the wrong type fails the decoding after others were set: none of them is used then.
	unreadable := json.Unmarshal(body, &a) != nil
	if res.StatusCode == http.StatusOK && (unreadable || !coreconn.ValidToken(a.AccessToken) ||
		a.RefreshToken != "" && !coreconn.ValidToken(a.RefreshToken)) {
		return tokenAnswer{}, fail(KindUnavailable, "unreadable", res.StatusCode)
	}

	if res.StatusCode != http.StatusOK {
		reason := "refused"
		if !unreadable && tokenCodes[a.Error] {
			reason = a.Error
		}

		e := classify(res.StatusCode)
		if e.Kind == KindInvalid || e.Kind == KindNotFound {
			e = fail(KindAuth, reason, res.StatusCode)
		}

		return tokenAnswer{}, e
	}

	return a, nil
}

// refresh returns an access token that is good now, renewed when it has to be (POST /v1/oauth/refresh). A
// new access token replaces the old one at Figma, so two renewals at once would leave one caller with a
// dead token. The renewal therefore runs under the lock of the connection, over the document the vault
// holds at that moment: a second caller finds the token the first one stored, and a sign-in made in the
// meantime is never overwritten. The new token is in the vault before it is used.
func (c *Client) refresh(ctx context.Context, cred connections.Credential) (string, error) {
	var (
		token    string
		renewErr error
	)

	update := func(current []byte) ([]byte, error) {
		var next []byte

		token, next, renewErr = c.renew(ctx, cred.Client, current)

		return next, renewErr
	}

	var err error
	if cred.Rotate != nil {
		err = cred.Rotate(update)
	} else {
		_, err = update(cred.Secret)
	}

	switch {
	case renewErr != nil:
		return "", renewErr
	case err != nil:
		return "", fail(KindUnavailable, "vault", 0)
	default:
		return token, nil
	}
}

// renew returns the access token of a document and, when it had to be renewed, the new document.
func (c *Client) renew(ctx context.Context, cl connections.Doer, current []byte) (string, []byte, error) {
	s, ferr := coreconn.ParseFigmaSecret(current)

	switch {
	case ferr != nil || s.Auth != coreconn.FigmaAuthOAuth:
		return "", nil, fail(KindAuth, "bad_credential", 0)
	case s.AccessToken != "" && !c.expiring(s.ExpiresAt):
		return s.AccessToken, nil, nil
	case s.RefreshToken == "":
		return "", nil, fail(KindAuth, "needs_sign_in", 0)
	}

	a, err := c.tokenCall(ctx, cl, "/v1/oauth/refresh", url.Values{"refresh_token": {s.RefreshToken}}, &s)
	if err != nil {
		return "", nil, err
	}

	doc, err := c.withTokens(s, a)

	return a.AccessToken, doc, err
}

// withTokens is the document with the tokens of an answer. It is read again before it is returned: a
// document that cannot be read would lose the sign-in once it replaced the one in the vault.
func (c *Client) withTokens(s coreconn.FigmaSecret, a tokenAnswer) ([]byte, error) {
	life := time.Duration(a.ExpiresIn) * time.Second
	if a.ExpiresIn <= 0 || a.ExpiresIn > int64(maxLife/time.Second) {
		life = defaultLife
	}

	s.AccessToken, s.ExpiresAt = a.AccessToken, c.cfg.Now().Add(life).UTC().Format(time.RFC3339)
	if a.RefreshToken != "" {
		s.RefreshToken = a.RefreshToken
	}

	doc, err := s.Marshal()
	if err != nil {
		return nil, fail(KindUnavailable, "unreadable", 0)
	}

	if _, ferr := coreconn.ParseFigmaSecret(doc); ferr != nil {
		return nil, fail(KindUnavailable, "unreadable", 0)
	}

	return doc, nil
}

// Exchange trades the authorization code for tokens (POST /v1/oauth/token) and returns the new
// credential document for the service to put in the vault.
func (c *Client) Exchange(
	ctx context.Context,
	cred connections.Credential,
	code, verifier, redirectURI string,
) ([]byte, error) {
	s, ferr := coreconn.ParseFigmaSecret(cred.Secret)
	if ferr != nil || s.Auth != coreconn.FigmaAuthOAuth {
		return nil, fail(KindAuth, "bad_credential", 0)
	}

	// PKCE is not optional here: without the verifier, a code that was intercepted would be enough.
	if code == "" || verifier == "" || redirectURI == "" {
		return nil, fail(KindInvalid, "exchange", 0)
	}

	form := url.Values{
		"grant_type": {"authorization_code"}, "redirect_uri": {redirectURI},
		"code": {code}, "code_verifier": {verifier},
	}

	a, err := c.tokenCall(ctx, cred.Client, "/v1/oauth/token", form, &s)
	if err != nil {
		return nil, err
	}

	if a.RefreshToken == "" {
		return nil, fail(KindAuth, "no_refresh_token", http.StatusOK)
	}

	return c.withTokens(s, a)
}

// Test implements connections.Connector: GET /v1/me. Only the status is read, because the fields of the
// answer are on a page that was not read (SDD-014 section 14.3); the messages are fixed sentences.
func (c *Client) Test(ctx context.Context, cred connections.Credential) (connections.TestResult, error) {
	a, err := c.credential(ctx, cred)
	if err != nil {
		return refusal(err)
	}

	res, err := c.do(ctx, cred.Client, a, http.MethodGet, c.api("/v1/me", nil), http.NoBody, nil)
	if err != nil {
		return refusal(err)
	}

	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK {
		e := failed(res)
		if e.Kind == KindAuth {
			return connections.TestResult{
				Status:  e.Status,
				Message: "Figma does not accept the token: it is invalid, expired, or lacks the scope current_user:read.",
			}, nil
		}

		return refusal(e)
	}

	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, maxJSONBody))

	return connections.TestResult{OK: true, Status: res.StatusCode, Message: "Figma answered and the token works."}, nil
}

func refusal(err error) (connections.TestResult, error) {
	if gateError(err) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return connections.TestResult{}, err
	}

	if e, ok := errors.AsType[*Error](err); ok {
		return connections.TestResult{
			Status:  e.Status,
			Message: "the test of Figma failed: " + e.Kind + ".",
		}, nil
	}

	return connections.TestResult{}, err
}
