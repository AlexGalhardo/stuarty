package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/AlexGalhardo/stuarty/core/asset"
	"github.com/AlexGalhardo/stuarty/service/account"
	"github.com/AlexGalhardo/stuarty/service/assets"

	"github.com/AlexGalhardo/vukem/database"
)

// assetLibraryRepo is assets.Store over the tables asset_info, asset_tags and asset_search (SDD-005 section 5.5.1).
type assetLibraryRepo struct{ ex database.Executor }

// maxSearchHits bounds the hashes a full-text query returns.
const maxSearchHits = 5000

// manyChunk is how many hashes one IN list holds, below the variable limit of SQLite.
const manyChunk = 400

const infoColumns = `owner_user_id, asset_hash, origin_kind, source, provider, model, prompt, cost_micros, rights_note, description,
 reusable, created_by, created_ms, updated_ms, engine, engine_version, render_key, sound_kind`

// promptKey is the row key of the sealed prompt of a file of the library.
func promptKey(owner, hash string) string { return owner + "/" + hash }

// openPrompt opens the prompt that generated a file: the words of the person, the same ones the job and the
// approval request seal (SDD-005 section 5.17.2). While the studio is locked it reads as empty, as a summary does.
func openPrompt(sl account.Sealer, owner, hash, stored string) (string, error) {
	if stored == "" {
		return "", nil
	}

	plain, err := openField(sl, "asset_info", "prompt", promptKey(owner, hash), stored)
	if errors.Is(err, account.ErrLocked) {
		return "", nil
	}

	return plain, err
}

// openNote opens the description or the rights note of a file of the library (ADR-0053): the words of the person,
// sealed like the prompt. While the studio is locked it reads as empty, as the prompt does.
func openNote(ex database.Executor, column, owner, hash, stored string) (string, error) {
	if stored == "" {
		return "", nil
	}

	plain, err := openDoc(ex, "asset_info", column, promptKey(owner, hash), stored)
	if errors.Is(err, account.ErrLocked) {
		return "", nil
	}

	return plain, err
}

func scanInfo(sc interface{ Scan(...any) error }, ex database.Executor) (assets.Row, error) {
	sl := sealerOf(ex)
	var (
		r    assets.Row
		kind string
		cost sql.NullInt64
		re   int
	)

	if err := sc.Scan(
		&r.Owner, &r.Hash, &kind, &r.Origin.Source, &r.Origin.Provider, &r.Origin.Model, &r.Origin.Prompt, &cost,
		&r.Origin.RightsNote, &r.Description, &re, &r.CreatedBy, &r.CreatedMs, &r.UpdatedMs,
		&r.Origin.Engine, &r.Origin.EngineVersion, &r.Origin.RenderKey, &r.SoundKind,
	); err != nil {
		return r, err
	}

	var err error
	if r.Origin.Prompt, err = openPrompt(sl, r.Owner, r.Hash, r.Origin.Prompt); err != nil {
		return r, err
	}

	if r.Description, err = openNote(ex, "description", r.Owner, r.Hash, r.Description); err != nil {
		return r, err
	}

	if r.Origin.RightsNote, err = openNote(ex, "rights_note", r.Owner, r.Hash, r.Origin.RightsNote); err != nil {
		return r, err
	}

	r.Origin.Kind = asset.OriginKind(kind)
	r.Origin.CostMicros = ptrInt64(cost)
	r.Reusable = re == 1

	return r, nil
}

func (r assetLibraryRepo) Get(ctx context.Context, owner, hash string) (assets.Row, error) {
	row, err := scanInfo(
		r.ex.QueryRowContext(ctx, `SELECT `+infoColumns+` FROM asset_info WHERE owner_user_id = ? AND asset_hash = ?`,
			owner, hash),
		r.ex,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return row, assets.ErrNotFound
	}

	if err != nil {
		return row, err
	}

	tags, err := r.tags(ctx, owner, []string{hash})
	row.Tags = tags[hash]

	return row, err
}

func (r assetLibraryRepo) tags(ctx context.Context, owner string, hashes []string) (map[string][]string, error) {
	out := map[string][]string{}

	for start := 0; start < len(hashes); start += manyChunk {
		part := hashes[start:min(start+manyChunk, len(hashes))]

		err := r.query(
			ctx,
			`SELECT asset_hash, tag FROM asset_tags WHERE owner_user_id = ? AND asset_hash IN (`+placeholders(
				len(part),
			)+`) ORDER BY asset_hash, tag`,
			append([]any{owner}, anys(part)...),
			func(sc *sql.Rows) error {
				var h, t string
				if err := sc.Scan(&h, &t); err != nil {
					return err
				}

				out[h] = append(out[h], t)

				return nil
			},
		)
		if err != nil {
			return nil, err
		}
	}

	return out, nil
}

// query runs a read and hands every row to each.
func (r assetLibraryRepo) query(ctx context.Context, q string, args []any, each func(*sql.Rows) error) error {
	rows, err := r.ex.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		if err := each(rows); err != nil {
			return err
		}
	}

	return rows.Err()
}

func (r assetLibraryRepo) GetMany(ctx context.Context, owner string, hashes []string) (map[string]assets.Row, error) {
	out := map[string]assets.Row{}

	for start := 0; start < len(hashes); start += manyChunk {
		part := hashes[start:min(start+manyChunk, len(hashes))]

		err := r.query(
			ctx,
			`SELECT `+infoColumns+` FROM asset_info WHERE owner_user_id = ? AND asset_hash IN (`+placeholders(
				len(part),
			)+`)`,
			append([]any{owner}, anys(part)...),
			func(sc *sql.Rows) error {
				row, err := scanInfo(sc, r.ex)
				if err != nil {
					return err
				}

				out[row.Hash] = row

				return nil
			},
		)
		if err != nil {
			return nil, err
		}
	}

	tags, err := r.tags(ctx, owner, hashes)
	if err != nil {
		return nil, err
	}

	for h := range out {
		row := out[h]
		row.Tags = tags[h]
		out[h] = row
	}

	return out, nil
}

func (r assetLibraryRepo) Put(ctx context.Context, row assets.Row) error {
	o := row.Origin
	if o.Kind == "" {
		o.Kind = asset.Imported
	}

	prompt, err := sealField(sealerOf(r.ex), "asset_info", "prompt", promptKey(row.Owner, row.Hash), o.Prompt)
	if err != nil {
		return err
	}

	description, err := sealDoc(r.ex, "asset_info", "description", promptKey(row.Owner, row.Hash), row.Description)
	if err != nil {
		return err
	}

	rights, err := sealDoc(r.ex, "asset_info", "rights_note", promptKey(row.Owner, row.Hash), o.RightsNote)
	if err != nil {
		return err
	}

	if _, err := r.ex.ExecContext(ctx,
		`INSERT INTO asset_info (`+infoColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
 ON CONFLICT (owner_user_id, asset_hash) DO UPDATE SET origin_kind = excluded.origin_kind, source = excluded.source,
 provider = excluded.provider, model = excluded.model, prompt = excluded.prompt, cost_micros = excluded.cost_micros,
 rights_note = excluded.rights_note, description = excluded.description, reusable = excluded.reusable,
 updated_ms = excluded.updated_ms, engine = excluded.engine, engine_version = excluded.engine_version,
 render_key = excluded.render_key, sound_kind = excluded.sound_kind`,
		row.Owner, row.Hash, string(o.Kind), o.Source, o.Provider, o.Model, prompt, o.CostMicros, rights,
		description, boolInt(row.Reusable), row.CreatedBy, row.CreatedMs, row.UpdatedMs,
		o.Engine, o.EngineVersion, o.RenderKey, row.SoundKind,
	); err != nil {
		return err
	}

	if _, err := r.ex.ExecContext(ctx, `DELETE FROM asset_tags WHERE owner_user_id = ? AND asset_hash = ?`,
		row.Owner, row.Hash); err != nil {
		return err
	}

	for _, t := range row.Tags {
		if _, err := r.ex.ExecContext(
			ctx,
			`INSERT INTO asset_tags (owner_user_id, asset_hash, tag) VALUES (?, ?, ?)`,
			row.Owner,
			row.Hash,
			t,
		); err != nil {
			return err
		}
	}

	return r.Reindex(ctx, row.Owner, row.Hash)
}

func (r assetLibraryRepo) Reindex(ctx context.Context, owner, hash string) error {
	if _, err := r.ex.ExecContext(
		ctx,
		`DELETE FROM asset_search WHERE owner_user_id = ? AND asset_hash = ?`,
		owner,
		hash,
	); err != nil {
		return err
	}

	// With an account the prompt is sealed and the index keeps none of it: a search matches the other fields, as the
	// index of the library keeps no body (SDD-005 section 5.17.2).
	promptTerm, descriptionTerm := "COALESCE(i.prompt, '')", "COALESCE(i.description, '')"
	if account.Sealing(sealerOf(r.ex)) {
		// The description is sealed too (ADR-0053, D-139 item 5): no SQL expression reads a sealed column, and the
		// search matches names, tags and the kind of origin only.
		promptTerm, descriptionTerm = "''", "''"
	}

	_, err := r.ex.ExecContext(ctx,
		`INSERT INTO asset_search (owner_user_id, asset_hash, name, tags, description, origin)
 SELECT ?, a.id,
        COALESCE((SELECT group_concat(DISTINCT p.name) FROM project_assets p JOIN projects pr ON pr.id = p.project_id
                  WHERE p.asset_hash = a.id AND COALESCE(pr.owner_user_id, '') = ?),
                 (SELECT l.name FROM library_assets l WHERE l.asset_hash = a.id AND l.owner_user_id = ?
                  AND l.trashed_ms IS NULL), a.original_name),
        COALESCE((SELECT group_concat(t.tag, ' ') FROM asset_tags t
                  WHERE t.asset_hash = a.id AND t.owner_user_id = ?), ''),
        `+descriptionTerm+`,
        TRIM(COALESCE(i.source, '') || ' ' || COALESCE(i.provider, '') || ' ' || COALESCE(i.model, '') || ' ' ||
             `+promptTerm+` || ' ' || COALESCE(i.engine, '') || ' ' || COALESCE(i.engine_version, ''))
 FROM assets a LEFT JOIN asset_info i ON i.asset_hash = a.id AND i.owner_user_id = ?
 WHERE a.id = ?`, owner, owner, owner, owner, owner, hash)

	return err
}

func (r assetLibraryRepo) Search(ctx context.Context, owner, match string) (map[string]bool, error) {
	rows, err := r.ex.QueryContext(ctx,
		`SELECT asset_hash FROM asset_search WHERE owner_user_id = ? AND asset_search MATCH ? LIMIT ?`,
		owner, match, maxSearchHits)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]bool{}

	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return nil, err
		}

		out[h] = true
	}

	return out, rows.Err()
}

func placeholders(n int) string {
	if n == 0 {
		return "NULL"
	}

	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func anys(in []string) []any {
	out := make([]any, len(in))
	for i, s := range in {
		out[i] = s
	}

	return out
}
