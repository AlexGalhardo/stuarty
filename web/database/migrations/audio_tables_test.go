package migrations

import (
	"context"
	"testing"
)

// The audio tables (SDD-005 section 5.13.1): the rate is one of two, a name is unique in its document, a document
// takes its checkpoints and its log with it, a closed row of the log cannot change, and the project link is
// released, not cascaded, when the project is deleted.
func TestAudioTables(t *testing.T) {
	db := openMigrated(t)
	ctx := context.Background()

	execAll(
		t,
		db,
		`INSERT INTO audio_documents (id, name, revision, schema_version, document, doc_sha256, sample_rate, created_ms, updated_ms, created_by)
 VALUES ('aud_a', 'a', 3, 1, '{}', 'x', 48000, 1, 1, 'u')`,
		`INSERT INTO audio_checkpoints (audio_id, name, revision, actor, at_ms) VALUES ('aud_a', 'before the agent', 2, 'u', 1)`,
		`INSERT INTO audio_operations (audio_id, revision, kind, actor, base_revision, at_ms, ops, inverse, diff, doc_sha256)
 VALUES ('aud_a', 1, 'edit', 'u', 0, 1, '[]', '[]', '[]', 'x')`,
	)

	for name, q := range map[string]string{
		"a rate that is not 44100 or 48000": `INSERT INTO audio_documents (id, name, schema_version, document, doc_sha256, sample_rate, created_ms, updated_ms, created_by)
 VALUES ('aud_b', 'b', 1, '{}', 'x', 22050, 1, 1, 'u')`,
		"a second checkpoint of the same name": `INSERT INTO audio_checkpoints (audio_id, name, revision, actor, at_ms)
 VALUES ('aud_a', 'before the agent', 3, 'u', 1)`,
		"a checkpoint of no document": `INSERT INTO audio_checkpoints (audio_id, name, revision, actor, at_ms)
 VALUES ('aud_none', 'x', 1, 'u', 1)`,
		"an empty checkpoint name": `INSERT INTO audio_checkpoints (audio_id, name, revision, actor, at_ms)
 VALUES ('aud_a', '', 1, 'u', 1)`,
		"a revision of zero": `INSERT INTO audio_operations (audio_id, revision, kind, actor, base_revision, at_ms, ops, inverse, diff, doc_sha256)
 VALUES ('aud_a', 0, 'edit', 'u', 0, 1, '[]', '[]', '[]', 'x')`,
		"a kind that is not edit, undo or redo": `INSERT INTO audio_operations (audio_id, revision, kind, actor, base_revision, at_ms, ops, inverse, diff, doc_sha256)
 VALUES ('aud_a', 2, 'revert', 'u', 0, 1, '[]', '[]', '[]', 'x')`,
		"a change of the ops of a row": `UPDATE audio_operations SET ops = '[1]' WHERE revision = 1`,
		"a document that names a project that is not there": `INSERT INTO audio_documents (id, name, schema_version, document, doc_sha256, sample_rate, project_id, created_ms, updated_ms, created_by)
 VALUES ('aud_c', 'c', 1, '{}', 'x', 48000, 'prj_none', 1, 1, 'u')`,
	} {
		if _, err := db.ExecContext(ctx, q); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}

	// Closing a row is the one change the log allows, once.
	execAll(t, db, `UPDATE audio_operations SET closed_by = 2 WHERE revision = 1`)

	if _, err := db.ExecContext(ctx, `UPDATE audio_operations SET closed_by = 3 WHERE revision = 1`); err == nil {
		t.Error("a closed row of the log was changed")
	}

	execAll(t, db, `DELETE FROM audio_documents WHERE id = 'aud_a'`)

	var n int
	if err := db.QueryRowContext(
		ctx,
		`SELECT (SELECT COUNT(*) FROM audio_checkpoints) + (SELECT COUNT(*) FROM audio_operations)`,
	).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a document left %d rows behind: %v", n, err)
	}
}
