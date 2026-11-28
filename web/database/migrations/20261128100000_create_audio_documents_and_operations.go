package migrations

import "github.com/AlexGalhardo/vukem/schema"

// The audio documents and their log of batches (SDD-005 section 5.13.1, SDD-026 section 8). They follow the image
// tables with the columns a sound needs and no more; owner_user_id is NULL in local mode and project_id is NULL for
// a standalone document.
func m20261128100000CreateAudioDocumentsAndOperations() schema.Migration {
	return schema.Migration{
		ID: "20261128100000_create_audio_documents_and_operations",
		Up: func(s *schema.Schema) error {
			stmts := []string{
				`CREATE TABLE audio_documents (
  id               TEXT    NOT NULL,
  name             TEXT    NOT NULL,
  revision         INTEGER NOT NULL DEFAULT 0,
  schema_version   INTEGER NOT NULL,
  document         TEXT    NOT NULL,
  doc_sha256       TEXT    NOT NULL,
  sample_rate      INTEGER NOT NULL CHECK (sample_rate IN (44100, 48000)),
  duration_samples INTEGER NOT NULL DEFAULT 0,
  tracks           INTEGER NOT NULL DEFAULT 0,
  project_id       TEXT    REFERENCES projects (id) ON DELETE SET NULL,
  created_ms       INTEGER NOT NULL,
  updated_ms       INTEGER NOT NULL,
  created_by       TEXT    NOT NULL,
  owner_user_id    TEXT,
  PRIMARY KEY (id)
)`,
				`CREATE INDEX audio_documents_updated_ms_index ON audio_documents (updated_ms)`,
				`CREATE INDEX audio_documents_project_index ON audio_documents (project_id) WHERE project_id IS NOT NULL`,
				`CREATE TABLE audio_operations (
  audio_id        TEXT    NOT NULL REFERENCES audio_documents (id) ON DELETE CASCADE,
  revision        INTEGER NOT NULL CHECK (revision >= 1),
  kind            TEXT    NOT NULL CHECK (kind IN ('edit','undo','redo')),
  actor           TEXT    NOT NULL,
  base_revision   INTEGER NOT NULL,
  target_revision INTEGER,
  at_ms           INTEGER NOT NULL,
  ops             TEXT    NOT NULL,
  inverse         TEXT    NOT NULL,
  diff            TEXT    NOT NULL,
  skipped         TEXT,
  doc_sha256      TEXT    NOT NULL,
  closed_by       INTEGER,
  idempotency_key TEXT,
  request_hash    TEXT,
  result          TEXT,
  PRIMARY KEY (audio_id, revision)
)`,
				`CREATE INDEX audio_operations_actor_index ON audio_operations (audio_id, actor, revision)`,
				`CREATE UNIQUE INDEX audio_operations_key_index ON audio_operations (audio_id, actor, idempotency_key)
  WHERE idempotency_key IS NOT NULL`,
				`CREATE TRIGGER audio_operations_append_only
BEFORE UPDATE ON audio_operations
FOR EACH ROW
WHEN OLD.closed_by IS NOT NULL
  OR NEW.audio_id IS NOT OLD.audio_id
  OR NEW.revision IS NOT OLD.revision
  OR NEW.kind IS NOT OLD.kind
  OR NEW.actor IS NOT OLD.actor
  OR NEW.base_revision IS NOT OLD.base_revision
  OR NEW.target_revision IS NOT OLD.target_revision
  OR NEW.at_ms IS NOT OLD.at_ms
  OR NEW.ops IS NOT OLD.ops
  OR NEW.inverse IS NOT OLD.inverse
  OR NEW.diff IS NOT OLD.diff
  OR NEW.skipped IS NOT OLD.skipped
  OR NEW.doc_sha256 IS NOT OLD.doc_sha256
  OR NEW.idempotency_key IS NOT OLD.idempotency_key
  OR NEW.request_hash IS NOT OLD.request_hash
  OR NEW.result IS NOT OLD.result
BEGIN
  SELECT RAISE(ABORT, 'audio_operations is append-only');
END`,
			}

			for _, q := range stmts {
				if err := s.Raw(q); err != nil {
					return err
				}
			}

			return nil
		},
		Down: func(s *schema.Schema) error {
			if err := s.DropIfExists("audio_operations"); err != nil {
				return err
			}

			return s.DropIfExists("audio_documents")
		},
	}
}
