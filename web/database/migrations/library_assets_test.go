package migrations

import (
	"context"
	"testing"

	"github.com/AlexGalhardo/vukem/schema"
)

// The table keeps one row per owner and hash, dies with its asset, and Down drops it with its index.
func TestLibraryAssetsUpAndDown(t *testing.T) {
	ctx := context.Background()
	db := openDB(t)

	const id = "20261128100000_library_assets"

	var before, through []schema.Migration

	for _, m := range allMigrations() {
		if m.ID < id {
			before = append(before, m)
		}

		if m.ID <= id {
			through = append(through, m)
		}
	}

	old, err := schema.NewMigrator(db, before)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := old.Up(ctx); err != nil {
		t.Fatal(err)
	}

	full, err := schema.NewMigrator(db, through)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := full.Up(ctx); err != nil {
		t.Fatal(err)
	}

	execAll(
		t,
		db,
		`PRAGMA foreign_keys = ON`,
		`INSERT INTO assets (id, kind, size_bytes, original_name, created_ms, updated_ms)
 VALUES ('sha256:aa', 'image', 1, 'a.png', 1, 1)`,
		`INSERT INTO library_assets (owner_user_id, asset_hash, name, kind, created_ms)
 VALUES ('', 'sha256:aa', 'a.png', 'image', 1), ('usr_1', 'sha256:aa', 'a.png', 'image', 1)`,
	)

	if _, err := db.ExecContext(ctx,
		`INSERT INTO library_assets (owner_user_id, asset_hash, name, created_ms) VALUES ('', 'sha256:aa', 'b', 2)`,
	); err == nil {
		t.Fatal("two rows for one owner and hash were accepted")
	}

	execAll(t, db, `DELETE FROM assets WHERE id = 'sha256:aa'`)

	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM library_assets`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rows after the asset went: %d, %v", n, err)
	}

	if rolled, err := full.Rollback(ctx, 1); err != nil || len(rolled) != 1 || rolled[0] != id {
		t.Fatalf("Rollback = %v, %v", rolled, err)
	}

	if _, err := db.ExecContext(ctx, `SELECT 1 FROM library_assets`); err == nil {
		t.Fatal("the table is still there after Down")
	}
}
