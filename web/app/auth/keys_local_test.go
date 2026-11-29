package auth_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/core/timeline"
	"github.com/AlexGalhardo/stuarty/internal/testfs"
	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/workspace"
	"github.com/AlexGalhardo/stuarty/web/app/auth"
	"github.com/AlexGalhardo/stuarty/web/app/store"

	vauth "github.com/AlexGalhardo/vukem/auth"
	"github.com/AlexGalhardo/vukem/auth/hash"
)

// keyEnv is one workspace database read by both modes: the keys of local mode and the network credentials.
type keyEnv struct {
	st    *store.Store
	local *auth.LocalKeys
	net   *auth.Network
	now   atomic.Int64 // seconds added to the clock
}

func (e *keyEnv) clock() time.Time { return time.Now().Add(time.Duration(e.now.Load()) * time.Second) }

func newKeyEnv(t *testing.T) *keyEnv {
	t.Helper()

	dir, err := workspace.Resolve(func(string) string { return filepath.Join(testfs.TempDir(t), "ws") })
	if err != nil {
		t.Fatal(err)
	}

	if err := dir.EnsureLayout(); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(context.Background(), dir, store.Options{SchemaVersion: timeline.CurrentSchemaVersion})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = st.Close() })

	e := &keyEnv{st: st}
	e.local = auth.NewLocalKeys(st.DB(), e.clock, nil)

	e.net, err = auth.NewNetwork(st.DB(), auth.NetworkOptions{Now: e.clock, Hasher: hash.Fake()})
	if err != nil {
		t.Fatal(err)
	}

	return e
}

var created atomic.Int64

// localTokens is the token store of the keys, as the key stores build it, for the tests that write a row by hand.
func (e *keyEnv) localTokens(t *testing.T) *vauth.Tokens {
	t.Helper()

	tokens := vauth.NewTokens(e.st.DB())
	tokens.Prefix = auth.KeyPrefix
	tokens.Now = e.clock

	return tokens
}

func (e *keyEnv) newKey(t *testing.T, keys service.KeyStore, owner string, scopes ...string) (secret, id string) {
	t.Helper()

	id = fmt.Sprintf("key_%010d", created.Add(1))

	secret, key, err := keys.CreateKey(t.Context(), service.NewKey{
		KeyID: id, UserID: owner, Name: "k", Scopes: scopes, TTL: time.Hour,
		Now: e.clock(), MaxActive: 100, MaxRecent: 100, Window: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}

	return secret, key.KeyID
}

// A key of one mode never works in the other, in either direction, however the workspace is served: the stores
// read disjoint owners (SDD-007 section 3.11 item 3, T-304).
func TestSecurity_T304_AKeyNeverWorksInTheOtherMode(t *testing.T) {
	t.Parallel()

	e := newKeyEnv(t)
	ctx := t.Context()

	user, err := e.net.Users.Create(ctx, "ana@example.com", "correct horse battery", service.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}

	localSecret, localID := e.newKey(t, e.local.Store(), service.InstallationKeyOwner, "read", "edit")
	netSecret, netID := e.newKey(t, e.net.Keys(), user.ID, "read", "edit")

	// Each works in its own mode.
	if c, err := e.local.Caller(ctx, localSecret); err != nil || c.Actor != "key:"+localID || c.OwnerUserID != "" {
		t.Fatalf("the local key in local mode = %+v, %v", c, err)
	}

	if c, err := e.net.KeyCaller(ctx, netSecret); err != nil || c.Actor != "key:"+netID || c.OwnerUserID != user.ID {
		t.Fatalf("the network key in network mode = %+v, %v", c, err)
	}

	// And in no other.
	if _, err := e.local.Caller(ctx, netSecret); !errors.Is(err, auth.ErrBadKey) {
		t.Errorf("a key of a user in local mode = %v", err)
	}

	if _, err := e.net.KeyCaller(ctx, localSecret); !errors.Is(err, auth.ErrBadKey) {
		t.Errorf("a key of the installation in network mode = %v", err)
	}

	// An administrator who revokes a key of any owner does not reach the installation's, and the lists are apart.
	if _, err := e.net.Keys().RevokeKey(ctx, localID, ""); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("an administrator revoked a key of the installation: %v", err)
	}

	if _, err := e.local.Store().RevokeKey(ctx, netID, ""); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("local mode revoked a key of a user: %v", err)
	}

	for name, list := range map[string]func() ([]service.Key, error){
		"local by the installation": func() ([]service.Key, error) {
			return e.local.Store().ListKeys(ctx, service.InstallationKeyOwner)
		},
		"local by a user":   func() ([]service.Key, error) { return e.local.Store().ListKeys(ctx, user.ID) },
		"network by a user": func() ([]service.Key, error) { return e.net.Keys().ListKeys(ctx, user.ID) },
		"network by the installation": func() ([]service.Key, error) {
			return e.net.Keys().ListKeys(ctx, service.InstallationKeyOwner)
		},
	} {
		keys, err := list()
		if err != nil {
			t.Fatal(err)
		}

		want := map[string]int{"local by the installation": 1, "network by a user": 1}[name]
		if len(keys) != want {
			t.Errorf("%s lists %d keys, want %d", name, len(keys), want)
		}
	}

	// A store never writes the owner of the other mode.
	if _, _, err := e.local.Store().CreateKey(ctx, service.NewKey{
		KeyID: "key_cross00001", UserID: user.ID, Name: "x", Scopes: []string{"read"}, TTL: time.Hour,
		Now: e.clock(), MaxActive: 5, MaxRecent: 5, Window: time.Hour,
	}); err == nil {
		t.Error("the store of local mode wrote a key of a user")
	}

	if _, _, err := e.net.Keys().CreateKey(ctx, service.NewKey{
		KeyID:     "key_cross00002",
		UserID:    service.InstallationKeyOwner,
		Name:      "x",
		Scopes:    []string{"read"},
		TTL:       time.Hour,
		Now:       e.clock(),
		MaxActive: 5,
		MaxRecent: 5,
		Window:    time.Hour,
	}); err == nil {
		t.Error("the store of network mode wrote a key of the installation")
	}

	// A token and a row that disagree about the owner are a key of neither mode.
	for name, c := range map[string]struct{ tokenOwner, rowOwner string }{
		"an installation token on a row of a user": {service.InstallationKeyOwner, user.ID},
		"a token of a user on an installation row": {user.ID, service.InstallationKeyOwner},
	} {
		secret, tok, err := e.localTokens(t).Create(ctx, c.tokenOwner, "x", []string{"read"}, time.Hour)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := e.st.DB().ExecContext(ctx,
			`INSERT INTO api_keys (id, token_id, user_id, name, created_ms) VALUES (?, ?, ?, 'x', 0)`,
			"key_"+tok.ID[:8], tok.ID, c.rowOwner); err != nil {
			t.Fatal(err)
		}

		if _, err := e.local.Caller(ctx, secret); !errors.Is(err, auth.ErrBadKey) {
			t.Errorf("%s in local mode = %v", name, err)
		}

		if _, err := e.net.KeyCaller(ctx, secret); !errors.Is(err, auth.ErrBadKey) {
			t.Errorf("%s in network mode = %v", name, err)
		}
	}
}

// A key of the other mode is refused before vukem looks at its secret, so a refused request records no use of it.
func TestARefusedKeyOfTheOtherModeRecordsNoUse(t *testing.T) {
	t.Parallel()

	e := newKeyEnv(t)
	ctx := t.Context()

	user, err := e.net.Users.Create(ctx, "ana@example.com", "correct horse battery", service.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}

	secret, _ := e.newKey(t, e.net.Keys(), user.ID, "read")

	for range 3 {
		if _, err := e.local.Caller(ctx, secret); !errors.Is(err, auth.ErrBadKey) {
			t.Fatal(err)
		}
	}

	var used *time.Time
	if err := e.st.DB().
		QueryRowContext(ctx, `SELECT last_used_at FROM access_tokens WHERE user_id = ?`, user.ID).
		Scan(&used); err != nil ||
		used != nil {
		t.Errorf("last_used_at = %v, %v", used, err)
	}
}

// A row written by hand, or by a later version, never gives a key more than a key of local mode may hold
// (SDD-007 section 3.11 item 5).
func TestSecurity_T301_AKeyNeverHoldsAdminOrPostsRead(t *testing.T) {
	t.Parallel()

	e := newKeyEnv(t)
	ctx := t.Context()

	// (The service refuses both scopes when the key is made: TestSecurity_T301_TheServiceMakesNoKeyWithAdminOrPostsRead.)
	// A token that holds them, written straight into the tables, is narrowed when it is used.
	secret, tok, err := e.localTokens(t).Create(ctx, service.InstallationKeyOwner, "x",
		[]string{"read", "admin", "posts:read", "*"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := e.st.DB().ExecContext(ctx,
		`INSERT INTO api_keys (id, token_id, user_id, name, created_ms) VALUES ('key_hand00001', ?, ?, 'x', 0)`,
		tok.ID, service.InstallationKeyOwner); err != nil {
		t.Fatal(err)
	}

	c, err := e.local.Caller(ctx, secret)
	if err != nil {
		t.Fatal(err)
	}

	if c.Browser || c.OwnerUserID != "" || c.Operator {
		t.Errorf("a key is a person or an owner: %+v", c)
	}

	// The wildcard of vukem's tokens grants every ability: it gives a key the four scopes and no more.
	if len(c.Scopes) != 4 {
		t.Errorf("scopes = %v, want the four of a key", c.Scopes)
	}

	for _, s := range c.Scopes {
		if s == service.ScopeAdmin || s == service.ScopePostsRead {
			t.Errorf("a key holds %s", s)
		}
	}
}

// Creations that arrive together cannot all pass the limit, and the limits are counted for the installation only
// (T-308).
func TestSecurity_T308_ConcurrentKeyCreationsOfTheInstallationStayWithinTheLimit(t *testing.T) {
	t.Parallel()

	e := newKeyEnv(t)

	var (
		wg sync.WaitGroup
		ok atomic.Int64
	)

	for i := range 30 {
		wg.Go(func() {
			_, _, err := e.local.Store().CreateKey(t.Context(), service.NewKey{
				KeyID:     fmt.Sprintf("key_conc%05d", i),
				UserID:    service.InstallationKeyOwner,
				Name:      "k",
				Scopes:    []string{"read"},
				TTL:       time.Hour,
				Now:       e.clock(),
				MaxActive: 7,
				MaxRecent: 100,
				Window:    time.Hour,
			})
			if err == nil {
				ok.Add(1)
			}
		})
	}

	wg.Wait()

	if ok.Load() != 7 {
		t.Errorf("%d keys were made, the limit is 7", ok.Load())
	}
}

// A workspace from an earlier version opens with no local key, keeps the keys of its users and still refuses them
// in local mode: epic 120 adds no migration, so the tables are the ones of that version.
func TestAWorkspaceOfAnEarlierVersionHasNoLocalKeyAndKeepsItsNetworkKeys(t *testing.T) {
	t.Parallel()

	e := newKeyEnv(t)
	ctx := t.Context()

	user, err := e.net.Users.Create(ctx, "ana@example.com", "correct horse battery", service.RoleMember)
	if err != nil {
		t.Fatal(err)
	}

	// A key made by the earlier version: the rows its code wrote, with the owner a user.
	old, _ := e.newKey(t, e.net.Keys(), user.ID, "read")

	keys, err := e.local.Store().ListKeys(ctx, service.InstallationKeyOwner)
	if err != nil || len(keys) != 0 {
		t.Fatalf("the local keys of an old workspace = %v, %v", keys, err)
	}

	if _, err := e.local.Caller(ctx, old); !errors.Is(err, auth.ErrBadKey) {
		t.Errorf("an old key in local mode = %v", err)
	}

	if _, err := e.net.KeyCaller(ctx, old); err != nil {
		t.Errorf("an old key in network mode = %v", err)
	}
}
