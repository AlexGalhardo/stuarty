package mcpclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/AlexGalhardo/stuarty/internal/outbound"
	"github.com/AlexGalhardo/stuarty/service/connections"
)

// The headers of Streamable HTTP (the page basic/transports of the specification, read 2026-11-28).
const (
	headerSession  = "MCP-Session-Id"
	headerProtocol = "MCP-Protocol-Version"
)

// httpTransport is the Streamable HTTP transport over the gated client of a connection. It makes no
// connection of its own: the client refuses a host the connection does not list, and follows no redirect.
type httpTransport struct {
	cl       connections.Doer
	endpoint string
	token    string
	lim      Limits

	mu      sync.Mutex
	session string
	version string
	once    sync.Once
}

func gateError(err error) bool {
	return errors.Is(err, outbound.ErrNoConnection) || errors.Is(err, outbound.ErrDestination) ||
		errors.Is(err, outbound.ErrNotPublic)
}

func (t *httpTransport) post(ctx context.Context, line []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, bytes.NewReader(line))
	if err != nil {
		return nil, fail(KindStart, "endpoint")
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")

	t.mu.Lock()
	if t.session != "" {
		req.Header.Set(headerSession, t.session)
	}

	if t.version != "" {
		req.Header.Set(headerProtocol, t.version)
	}
	t.mu.Unlock()

	if t.token != "" {
		req.Header.Set("Authorization", "Bearer "+t.token)
	}

	res, err := t.cl.Do(req)
	if err != nil {
		switch {
		case gateError(err):
			return nil, err
		case errors.Is(err, context.DeadlineExceeded):
			return nil, fail(KindTimeout, "http")
		case errors.Is(err, context.Canceled):
			return nil, err
		default:
			return nil, fail(KindUnavailable, "network")
		}
	}

	return res, nil
}

// statusError turns a status that is not a success into an error. The body is not read for anything
// that is shown.
func (t *httpTransport) statusError(res *http.Response) error {
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))

	t.mu.Lock()
	hadSession := t.session != ""
	t.mu.Unlock()

	switch {
	case res.StatusCode == http.StatusNotFound && hadSession:
		return errSessionExpired
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return &Error{Kind: KindAuth, Status: res.StatusCode}
	case res.StatusCode >= http.StatusInternalServerError:
		return &Error{Kind: KindUnavailable, Status: res.StatusCode}
	default:
		return &Error{Kind: KindProtocol, Reason: "http_status", Status: res.StatusCode}
	}
}

func (t *httpTransport) request(ctx context.Context, id int64, method string, params any) (json.RawMessage, error) {
	line, err := requestLine(id, method, params)
	if err != nil {
		return nil, fail(KindProtocol, "encode")
	}

	if len(line) > t.lim.MaxLine {
		return nil, fail(KindTooLarge, "request")
	}

	res, err := t.post(ctx, line)
	if err != nil {
		return nil, err
	}

	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK {
		return nil, t.statusError(res)
	}

	if method == "initialize" {
		if sid := res.Header.Get(headerSession); validSession(sid) {
			t.mu.Lock()
			t.session = sid
			t.mu.Unlock()
		}
	}

	mt, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))

	switch mt {
	case "application/json":
		return t.readJSON(res.Body, id)
	case "text/event-stream":
		return t.readStream(res.Body, id)
	default:
		return nil, fail(KindProtocol, "content_type")
	}
}

// validSession accepts a session id of visible ASCII only, as the specification requires, and bounded.
func validSession(s string) bool {
	if s == "" || len(s) > 256 {
		return false
	}

	for i := range len(s) {
		if s[i] < 0x21 || s[i] > 0x7E {
			return false
		}
	}

	return true
}

func (t *httpTransport) readJSON(r io.Reader, id int64) (json.RawMessage, error) {
	body, err := io.ReadAll(io.LimitReader(r, int64(t.lim.MaxLine)+1))
	if err != nil {
		return nil, fail(KindUnavailable, "read")
	}

	if len(body) > t.lim.MaxLine {
		return nil, fail(KindTooLarge, "response")
	}

	var m message
	if json.Unmarshal(body, &m) != nil || !m.answers(id) {
		return nil, fail(KindProtocol, "response")
	}

	return m.outcome()
}

// readStream reads Server-Sent Events until the response to the request arrives. An event is at most
// MaxLine, the stream at most MaxStream, and the messages that are not the answer at most MaxNoise.
func (t *httpTransport) readStream(r io.Reader, id int64) (json.RawMessage, error) {
	br := bufio.NewReaderSize(io.LimitReader(r, t.lim.MaxStream), 64<<10)

	var data bytes.Buffer

	noise := 0

	for {
		line, err := readLine(br, t.lim.MaxLine)

		if err == nil && len(line) > 0 {
			if ferr := t.addData(&data, line); ferr != nil {
				return nil, ferr
			}

			continue
		}

		// A blank line ends an event; so does the end of the stream.
		answer, ferr := t.finishEvent(&data, id, &noise)
		if ferr != nil {
			return nil, ferr
		}

		if answer != nil {
			return answer.outcome()
		}

		if err != nil {
			return nil, streamFailure(err)
		}
	}
}

// addData adds the data field of one line of an event, bounded.
func (t *httpTransport) addData(data *bytes.Buffer, line []byte) error {
	field, value, _ := strings.Cut(string(line), ":")
	if field != "data" {
		return nil
	}

	if data.Len()+len(value) > t.lim.MaxLine {
		return fail(KindTooLarge, "event")
	}

	data.WriteString(strings.TrimPrefix(value, " "))
	data.WriteByte('\n')

	return nil
}

// finishEvent reads the event the data holds: the answer to the request, or nil for anything else. An
// event with no data is the priming event of the specification, not a message.
func (t *httpTransport) finishEvent(data *bytes.Buffer, id int64, noise *int) (*message, error) {
	payload := bytes.TrimSpace(data.Bytes())
	defer data.Reset()

	if len(payload) == 0 {
		return nil, nil //nolint:nilnil // no event is not a failure
	}

	var m message
	if json.Unmarshal(payload, &m) != nil {
		return nil, fail(KindProtocol, "event")
	}

	if m.answers(id) {
		return &m, nil
	}

	*noise++
	if *noise > t.lim.MaxNoise {
		return nil, fail(KindProtocol, "noise")
	}

	return nil, nil //nolint:nilnil // not the answer; keep reading
}

func streamFailure(err error) error {
	switch {
	case errors.Is(err, errLineTooLong):
		return fail(KindTooLarge, "event")
	case errors.Is(err, context.DeadlineExceeded):
		return fail(KindTimeout, "http")
	default:
		return fail(KindProtocol, "no_response")
	}
}

func (t *httpTransport) notify(ctx context.Context, method string, params any) error {
	line, err := notificationLine(method, params)
	if err != nil {
		return fail(KindProtocol, "encode")
	}

	res, err := t.post(ctx, line)
	if err != nil {
		return err
	}

	defer func() { _ = res.Body.Close() }()

	switch res.StatusCode {
	case http.StatusAccepted, http.StatusOK, http.StatusNoContent:
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))

		return nil
	default:
		return t.statusError(res)
	}
}

func (t *httpTransport) negotiated(version string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.version = version
}

func (t *httpTransport) reset() {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.session = ""
}

// close ends the session with DELETE, as the specification asks; a server may answer 405, and a failure
// here changes nothing.
func (t *httpTransport) close() {
	t.once.Do(func() {
		t.mu.Lock()
		sid := t.session
		t.mu.Unlock()

		if sid == "" {
			return
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		req, err := http.NewRequestWithContext(ctx, http.MethodDelete, t.endpoint, http.NoBody)
		if err != nil {
			return
		}

		req.Header.Set(headerSession, sid)

		t.mu.Lock()
		if t.version != "" {
			req.Header.Set(headerProtocol, t.version)
		}
		t.mu.Unlock()

		if t.token != "" {
			req.Header.Set("Authorization", "Bearer "+t.token)
		}

		if res, err := t.cl.Do(req); err == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
			_ = res.Body.Close()
		}
	})
}
