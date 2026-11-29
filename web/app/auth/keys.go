package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AlexGalhardo/stuarty/service"

	"github.com/AlexGalhardo/vukem/auth"
	"github.com/AlexGalhardo/vukem/database"
)

// KeyPrefix starts the secret of every API key, so secret scanners recognise a
// leak (SDD-007 section 4.2).
const KeyPrefix = "vvk_"

// ErrBadKey is a credential that is not a live key of a live user.
var ErrBadKey = errors.New("the key is not valid")

// Keys is the service.KeyStore of network mode: the secret and its SHA-256 are
// vukem's auth.Tokens, and api_keys adds the key id, the owner and the optional
// project limit (SDD-005 section 5.10).
func (n *Network) Keys() service.KeyStore { return keyStore{db: n.db, tokens: n.tokens, now: n.now} }

// keyStore is both stores: the owner of a row says which mode it belongs to (SDD-007 section 3.11 item 3). With
// installation set it reads the rows of the installation and nothing else; without it, the rows of users.
type keyStore struct {
	db           *database.DB
	tokens       *auth.Tokens
	now          func() time.Time
	installation bool
}

// Installation implements service.KeyStore.
func (s keyStore) Installation() bool { return s.installation }

// ownerClause keeps the two modes apart: local mode reads the rows of the installation only, and network mode
// never reads them, so an administrator who revokes "a key of any owner" does not reach one.
func (s keyStore) ownerClause() string {
	if s.installation {
		return `k.user_id = '` + service.InstallationKeyOwner + `'`
	}

	return `k.user_id <> '` + service.InstallationKeyOwner + `'`
}

// LocalKeys is the credential side of the keys of local mode (SDD-007 section 3.11): the same table and the
// same vukem tokens as network mode, with the installation as the owner.
type LocalKeys struct {
	db     *database.DB
	tokens *auth.Tokens
	now    func() time.Time
}

// NewLocalKeys builds the keys of local mode over db. now is the clock of the expiry and of the last use.
func NewLocalKeys(db *database.DB, now func() time.Time, log *slog.Logger) *LocalKeys {
	if now == nil {
		now = time.Now
	}

	if log == nil {
		log = slog.Default()
	}

	tokens := auth.NewTokens(db)
	tokens.Prefix = KeyPrefix
	tokens.Now = now
	tokens.Log = log

	return &LocalKeys{db: db, tokens: tokens, now: now}
}

// Store is the service.KeyStore of local mode.
func (l *LocalKeys) Store() service.KeyStore {
	return keyStore{db: l.db, tokens: l.tokens, now: l.now, installation: true}
}

// Caller authenticates a bearer key of local mode. The token row and the api_keys row must both belong to the
// installation: a key of a user is the same ErrBadKey as an unknown one. The scopes are the key's, narrowed to
// the four a key of this mode may hold, so a row written by hand never gives more. The caller has no owner and
// is never a person (SDD-007 section 3.11).
func (l *LocalKeys) Caller(ctx context.Context, secret string) (service.Caller, error) {
	tok, keyID, project, err := findKey(ctx, l.db, l.tokens, secret, true)
	if err != nil {
		return service.Caller{}, err
	}

	var scopes []string

	for _, sc := range []string{service.ScopeRead, service.ScopeEdit, service.ScopeMedia, service.ScopeRender} {
		if tok.Can(sc) {
			scopes = append(scopes, sc)
		}
	}

	return service.Caller{Actor: "key:" + keyID, Scopes: scopes, ProjectID: project}, nil
}

// tokenID is the id that names the token in a secret, read as vukem reads it (auth.Tokens.Find).
func tokenID(secret string) (string, bool) {
	id, rest, ok := strings.Cut(secret, ".")
	if i := strings.LastIndexByte(id, '_'); i >= 0 {
		id = id[i+1:]
	}

	return id, ok && id != "" && rest != ""
}

// findKey finds the live token of a secret and the row of api_keys that names it, for the mode of the caller
// (installation true is local mode). Every reason a secret is not a live key of this mode is ErrBadKey. A key of
// the other mode is refused before vukem looks at its secret, so a refused request never records a use of it;
// for every other secret the comparison is vukem's, in constant time, and an id that names nothing costs what a
// known one does.
func findKey(ctx context.Context, db *database.DB, tokens *auth.Tokens, secret string, installation bool) (
	tok auth.Token, keyID, project string, err error,
) {
	if !strings.HasPrefix(secret, KeyPrefix) {
		return auth.Token{}, "", "", ErrBadKey
	}

	id, ok := tokenID(secret)
	if !ok {
		return auth.Token{}, "", "", ErrBadKey
	}

	var owner string

	switch err = db.QueryRowContext(ctx, `SELECT user_id FROM api_keys WHERE token_id = ?`, id).Scan(&owner); {
	case err == nil && (owner == service.InstallationKeyOwner) != installation:
		return auth.Token{}, "", "", ErrBadKey
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return auth.Token{}, "", "", err
	}

	tok, err = tokens.Find(ctx, secret)
	if errors.Is(err, auth.ErrInvalidToken) {
		return auth.Token{}, "", "", ErrBadKey
	}

	if err != nil {
		return auth.Token{}, "", "", err
	}

	var p sql.NullString

	err = db.QueryRowContext(ctx, `SELECT id, project_id, user_id FROM api_keys WHERE token_id = ?`, tok.ID).
		Scan(&keyID, &p, &owner)
	if errors.Is(err, sql.ErrNoRows) {
		return auth.Token{}, "", "", ErrBadKey
	}

	if err != nil {
		return auth.Token{}, "", "", err
	}

	// The token row and the key row must name the same mode (a row of the other mode never gets here).
	if (owner == service.InstallationKeyOwner) != installation ||
		(tok.UserID == service.InstallationKeyOwner) != installation {
		return auth.Token{}, "", "", ErrBadKey
	}

	return tok, keyID, p.String, nil
}

// keyMu makes the count of the limits and the insert one step. One process owns
// the workspace (its lock), so a mutex serialises every creation.
var keyMu sync.Mutex

const keySelect = `SELECT k.id, k.name, k.user_id, k.project_id, k.created_ms, t.abilities,
  t.last_used_at, t.expires_at, t.revoked_at, k.token_id
FROM api_keys k JOIN access_tokens t ON t.id = k.token_id `

// CreateKey issues the secret and records the key; a failure to record revokes
// the token again, so no secret exists without its row.
func (s keyStore) CreateKey(ctx context.Context, k service.NewKey) (string, service.Key, error) {
	// A store never writes a row of the other mode, whatever the caller says (SDD-007 section 3.11 item 3).
	if (k.UserID == service.InstallationKeyOwner) != s.installation {
		return "", service.Key{}, ErrBadKey
	}

	keyMu.Lock()
	defer keyMu.Unlock()

	counts, err := s.counts(ctx, k)
	if err != nil {
		return "", service.Key{}, err
	}

	if counts.Recent >= k.MaxRecent {
		counts.Rate = true
		return "", service.Key{}, counts
	}

	if counts.Active >= k.MaxActive {
		return "", service.Key{}, counts
	}

	secret, tok, err := s.tokens.Create(ctx, k.UserID, k.Name, k.Scopes, k.TTL)
	if err != nil {
		return "", service.Key{}, err
	}

	var project any
	if k.ProjectID != "" {
		project = k.ProjectID
	}

	_, err = s.db.ExecContext(ctx,
		`INSERT INTO api_keys (id, token_id, user_id, project_id, name, created_ms) VALUES (?, ?, ?, ?, ?, ?)`,
		k.KeyID, tok.ID, k.UserID, project, k.Name, s.now().UnixMilli())
	if err != nil {
		_ = s.tokens.Revoke(ctx, tok.ID)

		return "", service.Key{}, err
	}

	key, _, err := s.one(ctx, `WHERE k.id = ?`, k.KeyID)

	return secret, key, err
}

func (s keyStore) ListKeys(ctx context.Context, userID string) ([]service.Key, error) {
	keys, _, err := s.many(ctx, `WHERE k.user_id = ? AND `+s.ownerClause()+` ORDER BY k.created_ms DESC, k.id`, userID)

	return keys, err
}

func (s keyStore) RevokeKey(ctx context.Context, keyID, userID string) (service.Key, error) {
	where, args := `WHERE k.id = ? AND `+s.ownerClause(), []any{keyID}
	if userID != "" {
		where, args = where+` AND k.user_id = ?`, append(args, userID)
	}

	key, tokenID, err := s.one(ctx, where, args...)
	if err != nil {
		return service.Key{}, err
	}

	if key.RevokedAt == nil {
		if err := s.tokens.Revoke(ctx, tokenID); err != nil {
			return service.Key{}, err
		}

		key, _, err = s.one(ctx, where, args...)
	}

	return key, err
}

// counts are the numbers of the limits for the owner of k.
func (s keyStore) counts(ctx context.Context, k service.NewKey) (*service.KeyLimitError, error) {
	keys, _, err := s.many(ctx, `WHERE k.user_id = ?`, k.UserID)
	if err != nil {
		return nil, err
	}

	c := &service.KeyLimitError{}
	since := k.Now.Add(-k.Window)

	for i := range keys {
		key := &keys[i]
		if key.RevokedAt == nil && (key.ExpiresAt == nil || key.ExpiresAt.After(k.Now)) {
			c.Active++
		}

		if !key.CreatedAt.Before(since) {
			c.Recent++

			if c.Oldest.IsZero() || key.CreatedAt.Before(c.Oldest) {
				c.Oldest = key.CreatedAt
			}
		}
	}

	return c, nil
}

func (s keyStore) one(ctx context.Context, where string, args ...any) (service.Key, string, error) {
	keys, tokens, err := s.many(ctx, where, args...)
	if err != nil {
		return service.Key{}, "", err
	}

	if len(keys) == 0 {
		return service.Key{}, "", service.ErrNotFound
	}

	return keys[0], tokens[0], nil
}

// many returns the keys and, alongside, the id of the token of each.
func (s keyStore) many(ctx context.Context, where string, args ...any) ([]service.Key, []string, error) {
	rows, err := s.db.QueryContext(ctx, keySelect+where, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var (
		keys   []service.Key
		tokens []string
	)

	for rows.Next() {
		var (
			k         service.Key
			project   sql.NullString
			abilities string
			created   int64
			token     string
		)

		if err := rows.Scan(&k.KeyID, &k.Name, &k.UserID, &project, &created, &abilities,
			&k.LastUsedAt, &k.ExpiresAt, &k.RevokedAt, &token); err != nil {
			return nil, nil, err
		}

		if project.Valid {
			p := project.String
			k.ProjectID = &p
		}

		k.CreatedAt = time.UnixMilli(created).UTC()
		k.Scopes = parseAbilities(abilities)
		keys, tokens = append(keys, k), append(tokens, token)
	}

	return keys, tokens, rows.Err()
}

func parseAbilities(raw string) []string {
	var out []string
	if json.Unmarshal([]byte(raw), &out) != nil || out == nil {
		return []string{}
	}

	return out
}

// KeyCaller authenticates a bearer key: the secret is checked in constant time
// against its stored SHA-256, and the effective scopes are the key's scopes
// intersected with the present role of its owner, so demoting a user narrows
// the keys at once (SDD-007 section 4.2). ErrBadKey is every reason a key is
// refused: unknown, malformed, revoked, expired, or its owner is gone.
func (n *Network) KeyCaller(ctx context.Context, secret string) (service.Caller, error) {
	tok, keyID, project, err := findKey(ctx, n.db, n.tokens, secret, false)
	if err != nil {
		return service.Caller{}, err
	}

	// A key of the installation is a key of no user, whatever else is true (SDD-007 section 3.11 item 3).
	if tok.UserID == service.InstallationKeyOwner {
		return service.Caller{}, ErrBadKey
	}

	user, err := n.Users.ByID(ctx, tok.UserID)
	if errors.Is(err, auth.ErrUserNotFound) {
		return service.Caller{}, ErrBadKey
	}

	if err != nil {
		return service.Caller{}, err
	}

	var scopes []string

	for _, sc := range user.Scopes() {
		if tok.Can(sc) {
			scopes = append(scopes, sc)
		}
	}

	slices.Sort(scopes)

	return service.Caller{
		Actor: "key:" + keyID, Scopes: scopes, OwnerUserID: user.ID, ProjectID: project,
	}, nil
}

// RevokeKeysOf revokes every key of a user at once.
func (n *Network) RevokeKeysOf(ctx context.Context, userID string) error {
	return n.tokens.RevokeAll(ctx, userID)
}
