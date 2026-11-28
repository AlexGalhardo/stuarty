package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/AlexGalhardo/stuarty/service/assets"
)

// The files an owner keeps with no project (SDD-005 section 5.5.2).

func (r assetLibraryRepo) PutLoose(ctx context.Context, row assets.Loose) error {
	_, err := r.ex.ExecContext(ctx,
		`INSERT INTO library_assets (owner_user_id, asset_hash, name, kind, created_ms, trashed_ms)
 VALUES (?, ?, ?, ?, ?, NULL)
 ON CONFLICT (owner_user_id, asset_hash) DO UPDATE SET
   name = CASE WHEN library_assets.trashed_ms IS NULL THEN library_assets.name ELSE excluded.name END,
   kind = CASE WHEN excluded.kind = '' THEN library_assets.kind ELSE excluded.kind END,
   created_ms = CASE WHEN library_assets.trashed_ms IS NULL THEN library_assets.created_ms ELSE excluded.created_ms END,
   trashed_ms = NULL`,
		row.Owner, row.Hash, row.Name, row.Kind, row.CreatedMs)

	return err
}

func (r assetLibraryRepo) ListLoose(ctx context.Context, owner string) ([]assets.Loose, error) {
	var out []assets.Loose

	err := r.query(ctx,
		`SELECT owner_user_id, asset_hash, name, kind, created_ms FROM library_assets
 WHERE owner_user_id = ? AND trashed_ms IS NULL ORDER BY created_ms, asset_hash`,
		[]any{owner},
		func(sc *sql.Rows) error {
			var l assets.Loose
			if err := sc.Scan(&l.Owner, &l.Hash, &l.Name, &l.Kind, &l.CreatedMs); err != nil {
				return err
			}

			out = append(out, l)

			return nil
		})

	return out, err
}

func (r assetLibraryRepo) GetLoose(ctx context.Context, owner, hash string) (assets.Loose, error) {
	var l assets.Loose

	err := r.ex.QueryRowContext(ctx,
		`SELECT owner_user_id, asset_hash, name, kind, created_ms FROM library_assets
 WHERE owner_user_id = ? AND asset_hash = ? AND trashed_ms IS NULL`, owner, hash).
		Scan(&l.Owner, &l.Hash, &l.Name, &l.Kind, &l.CreatedMs)
	if errors.Is(err, sql.ErrNoRows) {
		return l, assets.ErrNotFound
	}

	return l, err
}

func (r assetLibraryRepo) SetLooseName(ctx context.Context, owner, hash, name string) error {
	_, err := r.ex.ExecContext(ctx,
		`UPDATE library_assets SET name = ? WHERE owner_user_id = ? AND asset_hash = ? AND trashed_ms IS NULL`,
		name, owner, hash)

	return err
}

func (r assetLibraryRepo) RemoveLoose(ctx context.Context, owner, hash string, atMs int64) error {
	res, err := r.ex.ExecContext(ctx,
		`UPDATE library_assets SET trashed_ms = ? WHERE owner_user_id = ? AND asset_hash = ? AND trashed_ms IS NULL`,
		atMs, owner, hash)
	if err != nil {
		return err
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return assets.ErrNotFound
	}

	return nil
}
