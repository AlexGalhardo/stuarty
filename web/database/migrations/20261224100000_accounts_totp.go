package migrations

import "github.com/AlexGalhardo/vukem/schema"

// m20261224100000AccountsTOTP adds optional TOTP second-factor authentication to the local account.
// totp_secret holds the AES-256-GCM sealed Base32 secret wrapped with the account data key.
func m20261224100000AccountsTOTP() schema.Migration {
	return schema.Migration{
		ID: "20261224100000_accounts_totp",
		Up: func(s *schema.Schema) error {
			if err := s.Raw(`ALTER TABLE accounts ADD COLUMN totp_secret BLOB`); err != nil {
				return err
			}

			return s.Raw(
				`ALTER TABLE accounts ADD COLUMN totp_enabled INTEGER NOT NULL DEFAULT 0 CHECK (totp_enabled IN (0, 1))`,
			)
		},
		Down: func(s *schema.Schema) error {
			if err := s.Raw(`ALTER TABLE accounts DROP COLUMN totp_enabled`); err != nil {
				return err
			}

			return s.Raw(`ALTER TABLE accounts DROP COLUMN totp_secret`)
		},
	}
}
