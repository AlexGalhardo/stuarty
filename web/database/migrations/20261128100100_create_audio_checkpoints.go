package migrations

import "github.com/AlexGalhardo/vukem/schema"

// The checkpoints of an audio document (SDD-005 section 5.13.1, SDD-026 section 4): the table of
// image_checkpoints (section 5.14.1) for a sound, with the same rules: a name and a note on a revision of the
// append-only log, made by a person or an agent, or by the service before an agent's first edit of the day. A
// checkpoint holds no copy of the document and no foreign key to the log, only to its document, which removes it
// with its own row.
func m20261128100100CreateAudioCheckpoints() schema.Migration {
	return schema.Migration{
		ID: "20261128100100_create_audio_checkpoints",
		Up: func(s *schema.Schema) error {
			stmts := []string{
				`CREATE TABLE audio_checkpoints (
  audio_id TEXT    NOT NULL REFERENCES audio_documents (id) ON DELETE CASCADE,
  name     TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 240),
  note     TEXT    NOT NULL DEFAULT '',
  revision INTEGER NOT NULL CHECK (revision >= 1),
  actor    TEXT    NOT NULL,
  auto     INTEGER NOT NULL DEFAULT 0 CHECK (auto IN (0,1)),
  at_ms    INTEGER NOT NULL,
  PRIMARY KEY (audio_id, name)
)`,
				`CREATE INDEX audio_checkpoints_revision_index ON audio_checkpoints (audio_id, revision DESC)`,
			}

			for _, q := range stmts {
				if err := s.Raw(q); err != nil {
					return err
				}
			}

			return nil
		},
		Down: func(s *schema.Schema) error { return s.DropIfExists("audio_checkpoints") },
	}
}
