package migrations

import "github.com/AlexGalhardo/vukem/schema"

// m20261128200000ChatProviderSessions adds, to a workspace that already has chat profiles, sessions and a cost
// ledger, what a provider chat session needs (ADR-0054, SDD-005 section 5.19). It is additive: every new column
// has a default that reads as a local agent, the ledger gets only an index, and no row is rebuilt or changed.
func m20261128200000ChatProviderSessions() schema.Migration {
	return schema.Migration{
		ID: "20261128200000_chat_provider_sessions",
		Up: func(s *schema.Schema) error {
			for _, stmt := range []string{
				`ALTER TABLE agent_profiles ADD COLUMN mode TEXT NOT NULL DEFAULT 'local_acp'`,
				`ALTER TABLE agent_profiles ADD COLUMN connection_id TEXT NOT NULL DEFAULT ''`,
				`ALTER TABLE agent_profiles ADD COLUMN model TEXT NOT NULL DEFAULT ''`,
				`ALTER TABLE chat_sessions ADD COLUMN mode TEXT NOT NULL DEFAULT 'local_acp'`,
				`ALTER TABLE chat_sessions ADD COLUMN connection_id TEXT NOT NULL DEFAULT ''`,
				`ALTER TABLE chat_sessions ADD COLUMN model TEXT NOT NULL DEFAULT ''`,
				`ALTER TABLE chat_sessions ADD COLUMN budget_request_id TEXT NOT NULL DEFAULT ''`,
				`ALTER TABLE chat_sessions ADD COLUMN budget_micros INTEGER NOT NULL DEFAULT 0 CHECK (budget_micros >= 0)`,
				`ALTER TABLE chat_sessions ADD COLUMN budget_currency TEXT NOT NULL DEFAULT ''`,
				`ALTER TABLE chat_sessions ADD COLUMN max_steps INTEGER NOT NULL DEFAULT 0 CHECK (max_steps >= 0)`,
				`CREATE INDEX cost_ledger_request_id_index ON cost_ledger (request_id)`,
			} {
				if err := s.Raw(stmt); err != nil {
					return err
				}
			}

			return nil
		},
		Down: func(s *schema.Schema) error {
			for _, stmt := range []string{
				`DROP INDEX IF EXISTS cost_ledger_request_id_index`,
				`ALTER TABLE chat_sessions DROP COLUMN max_steps`,
				`ALTER TABLE chat_sessions DROP COLUMN budget_currency`,
				`ALTER TABLE chat_sessions DROP COLUMN budget_micros`,
				`ALTER TABLE chat_sessions DROP COLUMN budget_request_id`,
				`ALTER TABLE chat_sessions DROP COLUMN model`,
				`ALTER TABLE chat_sessions DROP COLUMN connection_id`,
				`ALTER TABLE chat_sessions DROP COLUMN mode`,
				`ALTER TABLE agent_profiles DROP COLUMN model`,
				`ALTER TABLE agent_profiles DROP COLUMN connection_id`,
				`ALTER TABLE agent_profiles DROP COLUMN mode`,
			} {
				if err := s.Raw(stmt); err != nil {
					return err
				}
			}

			return nil
		},
	}
}
