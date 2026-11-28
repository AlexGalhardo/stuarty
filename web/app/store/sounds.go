package store

import (
	"context"
	"database/sql"
	"strings"

	"github.com/AlexGalhardo/stuarty/service"

	"github.com/AlexGalhardo/vukem/database"
)

// soundRepo is the store of the audio documents (SDD-005 section 5.13.1): the image repository over `audio_documents`
// and `audio_operations`, with the same sealing of the document and of the columns of the log (ADR-0053).
type soundRepo struct{ ex database.Executor }

const soundHeadColumns = `id, name, revision, schema_version, sample_rate, duration_samples, tracks, project_id,
 created_ms, updated_ms, created_by, owner_user_id`

func scanSoundHead(sc interface{ Scan(...any) error }, h *service.SoundHead, extra ...any) error {
	var project, owner sql.NullString

	dest := append([]any{
		&h.ID, &h.Name, &h.Revision, &h.SchemaVersion, &h.SampleRate, &h.DurationSamples, &h.Tracks, &project,
		&h.CreatedMs, &h.UpdatedMs, &h.CreatedBy, &owner,
	}, extra...)

	if err := sc.Scan(dest...); err != nil {
		return err
	}

	h.ProjectID, h.OwnerUserID = ptrString(project), ptrString(owner)

	return nil
}

func (r soundRepo) Create(ctx context.Context, row service.SoundRow) error {
	doc, err := sealDoc(r.ex, "audio_documents", "document", row.ID, string(row.Document))
	if err != nil {
		return err
	}

	_, err = r.ex.ExecContext(ctx,
		`INSERT INTO audio_documents (`+soundHeadColumns+`, document, doc_sha256)
 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		row.ID, row.Name, row.Revision, row.SchemaVersion, row.SampleRate, row.DurationSamples, row.Tracks,
		row.ProjectID, row.CreatedMs, row.UpdatedMs, row.CreatedBy, row.OwnerUserID, doc, row.DocSHA256,
	)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return service.ErrExists
	}

	return err
}

func (r soundRepo) Get(ctx context.Context, id string) (service.SoundRow, error) {
	var (
		row service.SoundRow
		doc string
	)

	err := scanSoundHead(r.ex.QueryRowContext(ctx,
		`SELECT `+soundHeadColumns+`, document, doc_sha256 FROM audio_documents WHERE id = ?`, id,
	), &row.SoundHead, &doc, &row.DocSHA256)
	if err != nil {
		return service.SoundRow{}, mapNoRows(err)
	}

	plain, err := openDoc(r.ex, "audio_documents", "document", id, doc)
	if err != nil {
		return service.SoundRow{}, err
	}

	row.Document = []byte(plain)

	return row, nil
}

func (r soundRepo) List(ctx context.Context, q service.SoundQuery) ([]service.SoundHead, error) {
	where, args := []string{"1 = 1"}, []any{}

	if q.OwnerUserID != "" {
		where, args = append(where, "owner_user_id = ?"), append(args, q.OwnerUserID)
	}

	if q.ProjectID != "" {
		where, args = append(where, "project_id = ?"), append(args, q.ProjectID)
	}

	args = append(args, q.Limit+1, q.Offset)

	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+soundHeadColumns+` FROM audio_documents WHERE `+strings.Join(where, " AND ")+
			` ORDER BY updated_ms DESC, id LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, err
	}

	defer func() { _ = rows.Close() }()

	var out []service.SoundHead

	for rows.Next() {
		var h service.SoundHead
		if err := scanSoundHead(rows, &h); err != nil {
			return nil, err
		}

		out = append(out, h)
	}

	return out, rows.Err()
}

func (r soundRepo) Commit(ctx context.Context, id string, from int64, u service.SoundUpdate) error {
	doc, err := sealDoc(r.ex, "audio_documents", "document", id, string(u.Document))
	if err != nil {
		return err
	}

	n, err := rowsAffected(r.ex.ExecContext(ctx,
		`UPDATE audio_documents SET name = ?, revision = revision + 1, schema_version = ?, document = ?, doc_sha256 = ?,
 sample_rate = ?, duration_samples = ?, tracks = ?, updated_ms = ? WHERE id = ? AND revision = ?`,
		u.Name, u.SchemaVersion, doc, u.DocSHA256, u.SampleRate, u.DurationSamples, u.Tracks, u.UpdatedMs, id, from,
	))
	if err != nil {
		return err
	}

	if n == 0 {
		return service.ErrStale
	}

	return nil
}

const soundOpColumns = `audio_id, revision, kind, actor, base_revision, target_revision, at_ms, ops, inverse, diff, skipped,
 doc_sha256, closed_by, idempotency_key, request_hash, result`

func (r soundRepo) AppendOp(ctx context.Context, op service.SoundOpRow) error {
	const table = "audio_operations"

	key := opKey(op.SoundID, op.Revision)
	cols := make([]string, 3)

	for i, v := range []struct{ column, plain string }{
		{"ops", string(op.Ops)}, {"inverse", string(op.Inverse)}, {"diff", string(op.Diff)},
	} {
		var err error
		if cols[i], err = sealDoc(r.ex, table, v.column, key, v.plain); err != nil {
			return err
		}
	}

	skipped, err := sealNullable(r.ex, table, "skipped", key, op.Skipped)
	if err != nil {
		return err
	}

	result, err := sealNullable(r.ex, table, "result", key, op.Result)
	if err != nil {
		return err
	}

	_, err = r.ex.ExecContext(ctx,
		`INSERT INTO audio_operations (`+soundOpColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		op.SoundID, op.Revision, string(op.Kind), op.Actor, op.BaseRevision, op.TargetRevision, op.AtMs, cols[0],
		cols[1], cols[2], skipped, op.DocSHA256, op.ClosedBy, op.IdempotencyKey, nullString(op.RequestHash), result,
	)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return service.ErrExists
	}

	return err
}

func scanSoundOp(ex database.Executor, sc interface{ Scan(...any) error }) (service.SoundOpRow, error) {
	var (
		op                            service.SoundOpRow
		kind, ops, inverse, diff      string
		target, closed                sql.NullInt64
		skipped, key, reqHash, result sql.NullString
	)

	err := sc.Scan(&op.SoundID, &op.Revision, &kind, &op.Actor, &op.BaseRevision, &target, &op.AtMs, &ops, &inverse,
		&diff, &skipped, &op.DocSHA256, &closed, &key, &reqHash, &result)
	if err != nil {
		return service.SoundOpRow{}, err
	}

	const table = "audio_operations"

	rk := opKey(op.SoundID, op.Revision)
	plain := [3]string{ops, inverse, diff}

	for i, column := range []string{"ops", "inverse", "diff"} {
		var oerr error
		if plain[i], oerr = openDoc(ex, table, column, rk, plain[i]); oerr != nil {
			return service.SoundOpRow{}, oerr
		}
	}

	var oerr error

	if op.Skipped, oerr = openNullable(ex, table, "skipped", rk, skipped); oerr != nil {
		return service.SoundOpRow{}, oerr
	}

	if op.Result, oerr = openNullable(ex, table, "result", rk, result); oerr != nil {
		return service.SoundOpRow{}, oerr
	}

	op.Kind, op.Ops, op.Inverse, op.Diff = service.OperationKind(
		kind,
	), []byte(
		plain[0],
	), []byte(
		plain[1],
	), []byte(
		plain[2],
	)
	op.TargetRevision, op.ClosedBy, op.IdempotencyKey = ptrInt64(target), ptrInt64(closed), ptrString(key)
	op.RequestHash = reqHash.String

	return op, nil
}

func (r soundRepo) OpsSince(ctx context.Context, id string, revision int64) ([]service.SoundOpRow, error) {
	return r.OpsPage(ctx, id, revision, -1) // a negative limit is no limit in SQLite
}

func (r soundRepo) OpsPage(ctx context.Context, id string, revision int64, limit int) ([]service.SoundOpRow, error) {
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+soundOpColumns+` FROM audio_operations WHERE audio_id = ? AND revision > ? ORDER BY revision LIMIT ?`,
		id, revision, limit)
	if err != nil {
		return nil, err
	}

	defer func() { _ = rows.Close() }()

	var out []service.SoundOpRow

	for rows.Next() {
		op, err := scanSoundOp(r.ex, rows)
		if err != nil {
			return nil, err
		}

		out = append(out, op)
	}

	return out, rows.Err()
}

func (r soundRepo) LastOpen(
	ctx context.Context, id, actor string, kinds []service.OperationKind,
) (service.SoundOpRow, error) {
	marks := make([]string, len(kinds))
	args := []any{id, actor}

	for i, k := range kinds {
		marks[i] = "?"
		args = append(args, string(k))
	}

	op, err := scanSoundOp(r.ex, r.ex.QueryRowContext(ctx,
		`SELECT `+soundOpColumns+` FROM audio_operations
 WHERE audio_id = ? AND actor = ? AND revision > 1 AND closed_by IS NULL AND kind IN (`+strings.Join(marks, ",")+`)
 ORDER BY revision DESC LIMIT 1`, args...))
	if err != nil {
		return service.SoundOpRow{}, mapNoRows(err)
	}

	return op, nil
}

func (r soundRepo) Close(ctx context.Context, id string, revision, by int64) error {
	n, err := rowsAffected(r.ex.ExecContext(ctx,
		`UPDATE audio_operations SET closed_by = ? WHERE audio_id = ? AND revision = ? AND closed_by IS NULL`,
		by, id, revision))
	if err != nil {
		return err
	}

	if n == 0 {
		return service.ErrStale
	}

	return nil
}

func (r soundRepo) CloseOpenRedo(ctx context.Context, id, actor string, by int64) error {
	_, err := r.ex.ExecContext(
		ctx,
		`UPDATE audio_operations SET closed_by = ? WHERE audio_id = ? AND actor = ? AND kind = 'undo' AND closed_by IS NULL`,
		by,
		id,
		actor,
	)

	return err
}

func (r soundRepo) ByKey(ctx context.Context, id, actor, key string) (service.SoundOpRow, error) {
	op, err := scanSoundOp(r.ex, r.ex.QueryRowContext(ctx,
		`SELECT `+soundOpColumns+` FROM audio_operations WHERE audio_id = ? AND actor = ? AND idempotency_key = ?`,
		id, actor, key))
	if err != nil {
		return service.SoundOpRow{}, mapNoRows(err)
	}

	return op, nil
}
