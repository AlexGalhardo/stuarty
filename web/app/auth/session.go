package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"
)

// Session lifetimes (SDD-007 section 3.4 item 6).
const (
	sessionIdle     = 24 * time.Hour
	sessionMax      = 7 * 24 * time.Hour
	sessionShortMax = 12 * time.Hour
)

// SessionShortMax is the server-side maximum lifetime of a non-remembered person session.
const SessionShortMax = sessionShortMax

// CookieName is the cookie of local mode (SDD-007 section 3.5).
const CookieName = "stuarty_session"

// LocalCookieName is the cookie of local mode for the server that the browser reached at port. A
// cookie is shared by every port of a host, so two local servers would overwrite each other's session
// under one name; the port keeps them apart (VV-170). An unknown port gives the bare CookieName.
func LocalCookieName(port string) string {
	if port == "" {
		return CookieName
	}

	return CookieName + "_" + port
}

// SessionMaxAge is the Max-Age of the cookie in seconds.
const SessionMaxAge = int(sessionMax / time.Second)

type session struct {
	created, seen time.Time
	max           time.Duration
	privileged    bool
}

// Sessions are the browser sessions of local mode: in memory, keyed by the
// SHA-256 of the identifier, so a memory dump alone does not hold a usable
// cookie value.
type Sessions struct {
	mu  sync.Mutex
	now func() time.Time
	m   map[[32]byte]*session
}

// NewSessions makes an empty store. now may be nil.
func NewSessions(now func() time.Time) *Sessions {
	if now == nil {
		now = time.Now
	}

	return &Sessions{now: now, m: map[[32]byte]*session{}}
}

// Create starts a session with the default 7-day maximum lifetime and returns the cookie value.
// A privileged session carries the browser-only privileges (SDD-007 section 5.3).
func (s *Sessions) Create(privileged bool) (string, error) {
	return s.CreateWithMax(privileged, sessionMax)
}

// CreateWithMax starts a session whose server-side maximum lifetime is capped at maxAge
// (clamped to sessionMax when maxAge <= 0 or maxAge > sessionMax).
func (s *Sessions) CreateWithMax(privileged bool, maxAge time.Duration) (string, error) {
	if maxAge <= 0 || maxAge > sessionMax {
		maxAge = sessionMax
	}

	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}

	id := hex.EncodeToString(raw[:])
	t := s.now()

	s.mu.Lock()
	defer s.mu.Unlock()

	s.m[sha256.Sum256([]byte(id))] = &session{
		created:    t,
		seen:       t,
		max:        maxAge,
		privileged: privileged,
	}

	return id, nil
}

// Lookup reports whether the cookie value is a live session, and whether that
// session is privileged. It renews the idle time.
func (s *Sessions) Lookup(id string) (valid, privileged bool) {
	key := sha256.Sum256([]byte(id))
	t := s.now()

	s.mu.Lock()
	defer s.mu.Unlock()

	sess, ok := s.m[key]
	if !ok {
		return false, false
	}

	maxAge := sess.max
	if maxAge <= 0 {
		maxAge = sessionMax
	}

	if t.Sub(sess.seen) > sessionIdle || t.Sub(sess.created) > maxAge {
		delete(s.m, key)
		return false, false
	}

	sess.seen = t

	return true, sess.privileged
}

// Clear ends every session (token rotation).
func (s *Sessions) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()

	clear(s.m)
}
