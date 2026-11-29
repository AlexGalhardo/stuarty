package store

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/AlexGalhardo/vukem/database"
)

// A backup holds no key of the installation, not even its hash, so a restore brings back none and cannot revive
// one that was revoked after the copy; the keys of users are copied as they were (SDD-007 section 3.11 item 14,
// T-304).
func TestSecurity_T304_ABackupHoldsNoKey(t *testing.T) {
	d := newDir(t)
	s := openStore(t, d, Options{})

	const (
		localToken = "tokenlocalaaaaaaaaaaaaaaaaaa"
		userToken  = "tokenuserbbbbbbbbbbbbbbbbbbb"
		localHash  = "1111111111111111111111111111111111111111111111111111111111111111"
		userHash   = "2222222222222222222222222222222222222222222222222222222222222222"
	)

	for _, q := range []struct {
		sql  string
		args []any
	}{
		{
			`INSERT INTO access_tokens (id, user_id, name, hash, abilities, created_at) VALUES (?, 'installation', 'a', ?, '["read"]', ?)`,
			[]any{localToken, localHash, "2026-11-29T00:00:00Z"},
		},
		{
			`INSERT INTO api_keys (id, token_id, user_id, name, created_ms) VALUES ('key_local00001', ?, 'installation', 'a', 1)`,
			[]any{localToken},
		},
		{
			`INSERT INTO access_tokens (id, user_id, name, hash, abilities, created_at) VALUES (?, 'usr_0000000001', 'b', ?, '["read"]', ?)`,
			[]any{userToken, userHash, "2026-11-29T00:00:00Z"},
		},
		{
			`INSERT INTO api_keys (id, token_id, user_id, name, created_ms) VALUES ('key_user000001', ?, 'usr_0000000001', 'b', 1)`,
			[]any{userToken},
		},
	} {
		if _, err := s.DB().ExecContext(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}

	dest := filepath.Join(t.TempDir(), "db.sqlite")
	if err := SnapshotDatabase(ctx, d.Path("db.sqlite"), dest); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}

	for _, gone := range []string{localToken, localHash, "key_local00001"} {
		if bytes.Contains(raw, []byte(gone)) {
			t.Errorf("the copy still holds %q of a key of the installation", gone)
		}
	}

	for _, kept := range []string{userToken, "key_user000001"} {
		if !bytes.Contains(raw, []byte(kept)) {
			t.Errorf("the copy lost %q, a key of a user", kept)
		}
	}

	copyDB, err := database.Open(ctx, "file:"+filepath.ToSlash(dest))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = copyDB.Close() }()

	for table, want := range map[string]int{"api_keys": 1, "access_tokens": 1} {
		var n int
		if err := copyDB.QueryRowContext(ctx, `SELECT count(*) FROM `+table).Scan(&n); err != nil || n != want {
			t.Errorf("%s in the copy = %d, %v; want %d", table, n, err, want)
		}
	}

	// The workspace itself is not touched by the copy.
	var live int
	if err := s.DB().
		QueryRowContext(ctx, `SELECT count(*) FROM api_keys WHERE user_id = 'installation'`).
		Scan(&live); err != nil ||
		live != 1 {
		t.Errorf("the live database lost its key: %d, %v", live, err)
	}
}
