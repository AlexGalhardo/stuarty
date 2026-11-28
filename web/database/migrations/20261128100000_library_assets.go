package migrations

import "github.com/AlexGalhardo/vukem/schema"

// m20261128100000LibraryAssets adds the files an owner keeps in the library with no project (SDD-005 section
// 5.5.2, SDD-011 section 14.13, epic 106). A row says "keep this file"; the bytes are the row of `assets`.
func m20261128100000LibraryAssets() schema.Migration {
	return schema.Migration{
		ID: "20261128100000_library_assets",
		Up: func(s *schema.Schema) error {
			if err := s.Raw(`CREATE TABLE library_assets (
  owner_user_id TEXT    NOT NULL DEFAULT '',
  asset_hash    TEXT    NOT NULL REFERENCES assets (id) ON DELETE CASCADE,
  name          TEXT    NOT NULL,
  kind          TEXT    NOT NULL DEFAULT '',
  created_ms    INTEGER NOT NULL,
  trashed_ms    INTEGER,
  PRIMARY KEY (owner_user_id, asset_hash)
)`); err != nil {
				return err
			}

			return s.Raw(`CREATE INDEX library_assets_active_index ON library_assets (owner_user_id, created_ms)
 WHERE trashed_ms IS NULL`)
		},
		Down: func(s *schema.Schema) error {
			if err := s.Raw(`DROP INDEX IF EXISTS library_assets_active_index`); err != nil {
				return err
			}

			return s.Raw(`DROP TABLE library_assets`)
		},
	}
}
