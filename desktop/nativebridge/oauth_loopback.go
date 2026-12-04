package nativebridge

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"
)

// EphemeralOAuthResult is the validated authorization code received by the loopback callback.
type EphemeralOAuthResult struct {
	Code  string `json:"code"`
	State string `json:"state"`
}

// EphemeralOAuthListener binds strictly to 127.0.0.1:0 ONLY while an explicit user OAuth flow
// is active and closes immediately upon callback, cancel, or timeout (SDD-007 T-313).
type EphemeralOAuthListener struct {
	ln       net.Listener
	srv      *http.Server
	expected string
	resultCh chan EphemeralOAuthResult
	closeMu  sync.Once
}

// StartEphemeralOAuth opens a loopback-only callback listener expecting `expectedState`.
func StartEphemeralOAuth(expectedState string) (*EphemeralOAuthListener, error) {
	if expectedState == "" {
		return nil, errors.New("expected OAuth state is required")
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	l := &EphemeralOAuthListener{
		ln:       ln,
		expected: expectedState,
		resultCh: make(chan EphemeralOAuthResult, 1),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", l.handleCallback)
	l.srv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		_ = l.srv.Serve(ln)
	}()
	return l, nil
}

// CallbackURL returns the ephemeral loopback callback URL.
func (l *EphemeralOAuthListener) CallbackURL() string {
	return "http://" + l.ln.Addr().String() + "/callback"
}

func (l *EphemeralOAuthListener) handleCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	state := q.Get("state")
	code := q.Get("code")
	if subtle.ConstantTimeCompare([]byte(state), []byte(l.expected)) != 1 || code == "" {
		http.Error(w, "invalid OAuth state or missing code", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("Stuarty received the authorization code. You may close this tab."))
	select {
	case l.resultCh <- EphemeralOAuthResult{Code: code, State: state}:
	default:
	}
	go func() {
		_ = l.Close()
	}()
}

// Wait blocks until a valid callback arrives or ctx is cancelled/timed out, then closes the socket.
func (l *EphemeralOAuthListener) Wait(ctx context.Context) (EphemeralOAuthResult, error) {
	defer func() { _ = l.Close() }()
	select {
	case res := <-l.resultCh:
		return res, nil
	case <-ctx.Done():
		return EphemeralOAuthResult{}, ctx.Err()
	}
}

// Close closes the loopback listener and HTTP server immediately.
func (l *EphemeralOAuthListener) Close() error {
	var err error
	l.closeMu.Do(func() {
		err = l.srv.Close()
	})
	return err
}
