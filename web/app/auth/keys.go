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

	return &LocalKeys{db: db, tokens: keyTokens(db, now, log), now: now}
}

// keyTokens is vukem's token store as the keys use it, over the database or over one transaction of it.
func keyTokens(ex database.Executor, now func() time.Time, log *slog.Logger) *auth.Tokens {
	tokens := auth.NewTokens(ex)
	tokens.Prefix = KeyPrefix
	tokens.Now = now
	tokens.Log = log

	return tokens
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

// splitKey splits a key into the id of its token and its secret. It takes only the form that is issued, the
// prefix, the id, a dot and the secret: vukem also drops whatever precedes the last "_" of the id, and a key
// with more than one spelling would have more than one bucket of requests (SDD-007 section 4.4).
func splitKey(key string) (id, secret string, ok bool) {
	rest, ok := strings.CutPrefix(key, KeyPrefix)
	if !ok {
		return "", "", false
	}

	id, secret, ok = strings.Cut(rest, ".")

	return id, secret, ok && id != "" && secret != "" && !strings.Contains(id, "_")
}

// noToken is the id of no token: vukem generates none with this character and refuses it in a chosen id.
const noToken = "~"

// findKey finds the live token of a key and the row of api_keys that names it, for the mode of the caller
// (installation true is local mode). Every reason a key is not a live key of this mode is ErrBadKey. The two
// rows are read first. When either is missing or of the other mode, vukem compares the secret with that of no
// token: the refusal costs the same reads and comparison as a wrong secret, and it never records a use.
func findKey(ctx context.Context, db *database.DB, tokens *auth.Tokens, key string, installation bool) (
	tok auth.Token, keyID, project string, err error,
) {
	id, secret, ok := splitKey(key)
	if !ok {
		return auth.Token{}, "", "", ErrBadKey
	}

	var (
		keyOwner, tokenOwner string
		p                    sql.NullString
	)

	err = db.QueryRowContext(ctx, `SELECT k.id, k.project_id, k.user_id, t.user_id
FROM api_keys k JOIN access_tokens t ON t.id = k.token_id WHERE t.id = ?`, id).
		Scan(&keyID, &p, &keyOwner, &tokenOwner)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return auth.Token{}, "", "", err
	}

	ours := err == nil && (keyOwner == service.InstallationKeyOwner) == installation &&
		(tokenOwner == service.InstallationKeyOwner) == installation
	if !ours {
		key = KeyPrefix + noToken + "." + secret
	}

	tok, err = tokens.Find(ctx, key)

	switch {
	case err != nil && !errors.Is(err, auth.ErrInvalidToken):
		return auth.Token{}, "", "", err
	case err != nil || !ours:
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

// CreateKey counts, issues the secret, records the key and reads it back in one
// transaction, so a failure at any step leaves neither a token nor a row.
func (s keyStore) CreateKey(ctx context.Context, k service.NewKey) (string, service.Key, error) {
	// A store never writes a row of the other mode, whatever the caller says (SDD-007 section 3.11 item 3).
	if (k.UserID == service.InstallationKeyOwner) != s.installation {
		return "", service.Key{}, ErrBadKey
	}

	keyMu.Lock()
	defer keyMu.Unlock()

	var (
		secret string
		key    service.Key
	)

	err := s.db.Tx(ctx, func(tx *database.Tx) error {
		var err error

		secret, key, err = s.create(ctx, tx, k)

		return err
	})
	if err != nil {
		return "", service.Key{}, err
	}

	return secret, key, nil
}

// create is the body of CreateKey, in the transaction tx.
func (s keyStore) create(ctx context.Context, tx *database.Tx, k service.NewKey) (string, service.Key, error) {
	counts, err := keyCounts(ctx, tx, k)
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

	secret, tok, err := keyTokens(tx, s.now, s.tokens.Log).Create(ctx, k.UserID, k.Name, k.Scopes, k.TTL)
	if err != nil {
		return "", service.Key{}, err
	}

	var project any

	if k.ProjectID != "" {
		// The project may have been deleted since the Service found it. A key left behind would reach a later
		// project that is given the same id (SDD-007 section 3.11 item 12).
		var one int
		if err := tx.QueryRowContext(ctx, `SELECT 1 FROM projects WHERE id = ?`, k.ProjectID).Scan(&one); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				err = service.ErrNotFound
			}

			return "", service.Key{}, err
		}

		project = k.ProjectID
	}

	_, err = tx.ExecContext(ctx,
		`INSERT INTO api_keys (id, token_id, user_id, project_id, name, created_ms) VALUES (?, ?, ?, ?, ?, ?)`,
		k.KeyID, tok.ID, k.UserID, project, k.Name, s.now().UnixMilli())
	if err != nil {
		return "", service.Key{}, err
	}

	key, _, err := oneKey(ctx, tx, `WHERE k.id = ?`, k.KeyID)

	return secret, key, err
}

func (s keyStore) ListKeys(ctx context.Context, userID string) ([]service.Key, error) {
	keys, _, err := manyKeys(ctx, s.db,
		`WHERE k.user_id = ? AND `+s.ownerClause()+` ORDER BY k.created_ms DESC, k.id`, userID)

	return keys, err
}

func (s keyStore) RevokeKey(ctx context.Context, keyID, userID string) (service.Key, error) {
	where, args := `WHERE k.id = ? AND `+s.ownerClause(), []any{keyID}
	if userID != "" {
		where, args = where+` AND k.user_id = ?`, append(args, userID)
	}

	key, tokenID, err := oneKey(ctx, s.db, where, args...)
	if err != nil {
		return service.Key{}, err
	}

	if key.RevokedAt == nil {
		if err := s.tokens.Revoke(ctx, tokenID); err != nil {
			return service.Key{}, err
		}

		key, _, err = oneKey(ctx, s.db, where, args...)
	}

	return key, err
}

// keyCounts are the numbers of the limits for the owner of k.
func keyCounts(ctx context.Context, ex database.Executor, k service.NewKey) (*service.KeyLimitError, error) {
	keys, _, err := manyKeys(ctx, ex, `WHERE k.user_id = ?`, k.UserID)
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

func oneKey(ctx context.Context, ex database.Executor, where string, args ...any) (service.Key, string, error) {
	keys, tokens, err := manyKeys(ctx, ex, where, args...)
	if err != nil {
		return service.Key{}, "", err
	}

	if len(keys) == 0 {
		return service.Key{}, "", service.ErrNotFound
	}

	return keys[0], tokens[0], nil
}

// manyKeys returns the keys and, alongside, the id of the token of each.
func manyKeys(ctx context.Context, ex database.Executor, where string, args ...any) ([]service.Key, []string, error) {
	rows, err := ex.QueryContext(ctx, keySelect+where, args...)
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
