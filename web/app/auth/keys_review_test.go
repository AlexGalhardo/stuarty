package auth_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/web/app/auth"

	"github.com/AlexGalhardo/vukem/database"
)

// A key has the one spelling that was issued. vukem drops whatever precedes the last "_" of the id, so a key
// with more spellings would have a bucket of requests for each (SDD-007 section 3.11 item 9, T-308).
func TestSecurity_T308_AKeyHasOneSpelling(t *testing.T) {
	t.Parallel()

	e := newKeyEnv(t)
	ctx := t.Context()

	user, err := e.net.Users.Create(ctx, "ana@example.com", "correct horse battery", service.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}

	local, _ := e.newKey(t, e.local.Store(), service.InstallationKeyOwner, "read")
	network, _ := e.newKey(t, e.net.Keys(), user.ID, "read")

	for mode, c := range map[string]struct {
		secret string
		find   func(context.Context, string) (service.Caller, error)
	}{
		"local": {local, e.local.Caller}, "network": {network, e.net.KeyCaller},
	} {
		if _, err := c.find(ctx, c.secret); err != nil {
			t.Fatalf("%s: the key = %v", mode, err)
		}

		rest := strings.TrimPrefix(c.secret, auth.KeyPrefix)

		for _, spelling := range []string{
			auth.KeyPrefix + "1_" + rest, auth.KeyPrefix + "_" + rest, auth.KeyPrefix + auth.KeyPrefix + rest,
			"vk_" + rest, rest, strings.ToUpper(auth.KeyPrefix) + rest, strings.ToLower(c.secret),
			c.secret + ".", c.secret + " ", " " + c.secret, strings.Replace(c.secret, ".", "..", 1),
		} {
			if _, err := c.find(ctx, spelling); !errors.Is(err, auth.ErrBadKey) {
				t.Errorf("%s: another spelling of the key (%q before the id) = %v", mode,
					spelling[:min(len(spelling), 6)], err)
			}
		}
	}
}

// statements records the text of every statement that the database runs.
type statements struct {
	mu   sync.Mutex
	seen []string
}

func (s *statements) ObserveQuery(_ context.Context, q database.Query) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.seen = append(s.seen, q.SQL)
}

func (s *statements) take() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := strings.Join(s.seen, "\n")
	s.seen = nil

	return out
}

// Every reason a well-formed key is refused runs the same statements and records no use, so neither the work
// nor the list of keys tells a caller which reason it was (SDD-007 section 3.11 item 7, T-303).
func TestSecurity_T303_EveryRefusedKeyCostsTheSame(t *testing.T) {
	t.Parallel()

	e := newKeyEnv(t)
	ctx := t.Context()
	owner := service.InstallationKeyOwner

	user, err := e.net.Users.Create(ctx, "ana@example.com", "correct horse battery", service.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}

	local, network := e.local.Store(), e.net.Keys()
	live, _ := e.newKey(t, local, owner, "read")
	id, _, _ := strings.Cut(strings.TrimPrefix(live, auth.KeyPrefix), ".")

	revoked, revokedID := e.newKey(t, local, owner, "read")
	if _, err := local.RevokeKey(ctx, revokedID, owner); err != nil {
		t.Fatal(err)
	}

	orphan, orphanID := e.newKey(t, local, owner, "read")
	if _, err := e.st.DB().ExecContext(ctx, `DELETE FROM api_keys WHERE id = ?`, orphanID); err != nil {
		t.Fatal(err)
	}

	mixed, mixedID := e.newKey(t, local, owner, "read")
	if _, err := e.st.DB().ExecContext(ctx,
		`UPDATE access_tokens SET user_id = ? WHERE id = (SELECT token_id FROM api_keys WHERE id = ?)`,
		user.ID, mixedID); err != nil {
		t.Fatal(err)
	}

	other, _ := e.newKey(t, network, user.ID, "read")

	var seen statements

	e.st.DB().AddQueryObserver(&seen)

	zeros := strings.Repeat("0", 26)
	want := ""

	for _, c := range []struct{ name, secret string }{
		{"a wrong secret", auth.KeyPrefix + id + "." + zeros},
		{"an unknown id", auth.KeyPrefix + zeros + "." + zeros},
		{"a revoked key", revoked},
		{"a key with no row", orphan},
		{"a token and a row of two modes", mixed},
		{"a key of the other mode", other},
		{"the id of the other mode with a wrong secret", strings.Split(other, ".")[0] + "." + zeros},
	} {
		_, _ = e.local.Caller(ctx, c.secret) // the first call also looks for an optional column of the table

		seen.take()

		if _, err := e.local.Caller(ctx, c.secret); !errors.Is(err, auth.ErrBadKey) {
			t.Errorf("%s = %v", c.name, err)
		}

		got := seen.take()
		if want == "" {
			want = got
		}

		if got == "" || got != want {
			t.Errorf("%s runs\n%s\nand a wrong secret runs\n%s", c.name, got, want)
		}
	}

	e.now.Add(int64(2 * time.Hour / time.Second))

	if _, err := e.local.Caller(ctx, live); !errors.Is(err, auth.ErrBadKey) {
		t.Errorf("an expired key = %v", err)
	}

	if got := seen.take(); got != want {
		t.Errorf("an expired key runs\n%s\nand a wrong secret runs\n%s", got, want)
	}

	var used int
	if err := e.st.DB().QueryRowContext(ctx,
		`SELECT count(*) FROM access_tokens WHERE last_used_at IS NOT NULL`).Scan(&used); err != nil || used != 0 {
		t.Errorf("%d refused keys have a last use, %v", used, err)
	}
}

// A creation that fails halfway leaves no token and no row, and does not count for the limits.
func TestAFailedCreationOfAKeyLeavesNothing(t *testing.T) {
	t.Parallel()

	e := newKeyEnv(t)
	ctx := t.Context()

	for _, q := range []string{
		`CREATE TRIGGER refuse_keys BEFORE INSERT ON api_keys BEGIN SELECT RAISE(ABORT, 'no'); END`,
	} {
		if _, err := e.st.DB().ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	secret, key, err := e.local.Store().CreateKey(ctx, service.NewKey{
		KeyID: "key_half000001", UserID: service.InstallationKeyOwner, Name: "k", Scopes: []string{"read"},
		TTL: time.Hour, Now: e.clock(), MaxActive: 1, MaxRecent: 1, Window: time.Hour,
	})
	if err == nil || secret != "" || key.KeyID != "" {
		t.Errorf("a creation that failed returned a secret of %d characters, %+v, %v", len(secret), key, err)
	}

	for _, table := range []string{"api_keys", "access_tokens"} {
		var n int
		if err := e.st.DB().QueryRowContext(ctx, `SELECT count(*) FROM `+table).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s holds %d rows after a failed creation, %v", table, n, err)
		}
	}

	if _, err := e.st.DB().ExecContext(ctx, `DROP TRIGGER refuse_keys`); err != nil {
		t.Fatal(err)
	}

	if _, _, err := e.local.Store().CreateKey(ctx, service.NewKey{
		KeyID: "key_half000002", UserID: service.InstallationKeyOwner, Name: "k", Scopes: []string{"read"},
		TTL: time.Hour, Now: e.clock(), MaxActive: 1, MaxRecent: 1, Window: time.Hour,
	}); err != nil {
		t.Errorf("the creation after a failed one = %v", err)
	}
}

// A key is never written for a project that is gone: it would reach a later project with the same id (T-302).
func TestSecurity_T302_NoKeyIsWrittenForAProjectThatIsGone(t *testing.T) {
	t.Parallel()

	e := newKeyEnv(t)

	_, _, err := e.local.Store().CreateKey(t.Context(), service.NewKey{
		KeyID: "key_gone000001", UserID: service.InstallationKeyOwner, Name: "k", Scopes: []string{"read"},
		ProjectID: "prj_zzzzzzzzzz", TTL: time.Hour, Now: e.clock(), MaxActive: 5, MaxRecent: 5, Window: time.Hour,
	})
	if !errors.Is(err, service.ErrNotFound) {
		t.Errorf("a key for a project that is gone = %v", err)
	}

	for _, table := range []string{"api_keys", "access_tokens"} {
		var n int
		if err := e.st.DB().QueryRowContext(t.Context(), `SELECT count(*) FROM `+table).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s holds %d rows, %v", table, n, err)
		}
	}
}

// The limits at their exact edges, with the clock moved forward and back: a key is over at the instant it
// expires, a creation leaves the window just after an hour, and a clock that goes back gives no creation more.
func TestTheLimitsOfKeysAtTheirExactEdges(t *testing.T) {
	t.Parallel()

	e := newKeyEnv(t)
	start := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	now := start
	keys := auth.NewLocalKeys(e.st.DB(), func() time.Time { return now }, nil)
	made := 0

	create := func(maxActive, maxRecent int) (string, error) {
		made++

		secret, _, err := keys.Store().CreateKey(t.Context(), service.NewKey{
			KeyID: fmt.Sprintf("key_edge%06d", made), UserID: service.InstallationKeyOwner, Name: "k",
			Scopes: []string{"read"}, TTL: 2 * time.Hour,
			Now: now, MaxActive: maxActive, MaxRecent: maxRecent, Window: time.Hour,
		})

		return secret, err
	}

	secret, err := create(1, 1)
	if err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		name          string
		at            time.Duration
		active, limit int
		made, rate    bool
	}{
		{"a clock that went back", -24 * time.Hour, 100, 1, false, true},
		{"exactly an hour", time.Hour, 100, 1, false, true},
		{"just before the key expires", 2*time.Hour - time.Millisecond, 1, 1, false, false},
	} {
		now = start.Add(c.at)

		_, err := create(c.active, c.limit)

		limit, ok := errors.AsType[*service.KeyLimitError](err)
		if !ok || limit.Rate != c.rate {
			t.Errorf("%s: %v (%+v)", c.name, err, limit)
		}
	}

	for at, want := range map[time.Duration]bool{
		-24 * time.Hour: true, 0: true, 2*time.Hour - time.Nanosecond: true, 2 * time.Hour: false, 3 * time.Hour: false,
	} {
		now = start.Add(at)

		if _, err := keys.Caller(t.Context(), secret); (err == nil) != want {
			t.Errorf("the key at %v = %v, want it to work: %v", at, err, want)
		}
	}

	now = start.Add(2 * time.Hour)

	if _, err := create(1, 1); err != nil {
		t.Errorf("a creation at the instant the first key expires = %v", err)
	}

	now = start.Add(3*time.Hour + time.Millisecond)

	if _, err := create(2, 1); err != nil {
		t.Errorf("a creation just after the hour = %v", err)
	}
}

// Keys that are made, used and revoked at the same time: a use that starts after its revoke returned is
// refused, and no other key is touched (T-306).
func TestSecurity_T306_ConcurrentUsesAndRevokesOfKeys(t *testing.T) {
	t.Parallel()

	e := newKeyEnv(t)
	ctx := t.Context()
	store := e.local.Store()
	steady, _ := e.newKey(t, store, service.InstallationKeyOwner, "read")

	var wg sync.WaitGroup

	for i := range 8 {
		secret, id := e.newKey(t, store, service.InstallationKeyOwner, "read")
		revoked := make(chan struct{})

		wg.Go(func() {
			defer close(revoked)

			if _, err := store.RevokeKey(ctx, id, service.InstallationKeyOwner); err != nil {
				t.Errorf("revoke %d = %v", i, err)
			}
		})

		wg.Go(func() {
			for range 10 {
				if _, err := e.local.Caller(ctx, secret); err != nil && !errors.Is(err, auth.ErrBadKey) {
					t.Errorf("use %d = %v", i, err)
				}

				if _, err := e.local.Caller(ctx, steady); err != nil {
					t.Errorf("the key that nobody revoked = %v", err)
				}
			}

			<-revoked

			if _, err := e.local.Caller(ctx, secret); !errors.Is(err, auth.ErrBadKey) {
				t.Errorf("a use after the revoke of %d returned = %v", i, err)
			}
		})
	}

	wg.Wait()
}
